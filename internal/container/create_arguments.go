// Package container decides how the container of a box is created, and says what
// follows from that for the user. It turns a box (what the user wants) and the
// host facts (what the machine offers) into three things:
//
//   - CreateArguments: the flags of `podman create`
//   - Warnings: notes about settings that cannot take effect on this host
//   - Summary and the Exposure texts: what programs in the box can reach
//
// All three read the same decision about what is shared (see sharing.go), so they
// cannot contradict each other. Nothing here runs podman; that is the job of the
// podman package.
package container

import (
	"strconv"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/host"
)

// waylandSocketInBox is where the host's Wayland socket appears inside the box.
// The place is aibox's own folder so that it cannot collide with anything the
// box itself puts into /run.
const waylandSocketInBox = "/run/aibox/wayland-0"

// XAuthorityFileInBox is where the box finds the key of the X server. aibox
// writes it there every time the box is started or entered, because desktops make
// a new key at every login (see podman.Client.CopyXAuthority).
const XAuthorityFileInBox = "/run/aibox/Xauthority"

// processLimit is how many processes and threads a box may have at once. Podman's
// own limit of 2048 is too low for a development box: the kernel counts every
// thread, and one build of a large Java project can start thousands. Without any
// limit, a program in the box that starts itself over and over could use up the
// processes of the whole login session, and no new program would start on the host.
const processLimit = 16384

// CreateArguments returns what `podman create` needs to create the container of a
// box: the flags, followed by the image name. The word "create" itself is not
// included; podman.Client.CreateContainer puts it in front. The box must be
// resolved and validated, and its ports must have been picked.
//
// Read it from top to bottom: every flag is one decision about the box, with the
// reason written above it.
func CreateArguments(resolvedBox box.Box, hostFacts host.Host) []string {
	shared := whatIsShared(resolvedBox, hostFacts)

	var arguments []string

	// The name is how aibox finds the container again.
	arguments = append(arguments, "--name="+resolvedBox.ContainerName())

	// The hostname shows up in the shell prompt, so the user sees which box a terminal is in.
	arguments = append(arguments, "--hostname="+resolvedBox.Name)

	// The box uses the time zone of the host, so that times in the box (date, logs,
	// cron, file listings) match the clock of the desktop.
	arguments = append(arguments, "--tz=local")

	// The label marks the container as made by aibox. `aibox list` uses it to ask
	// podman for the state of all boxes at once.
	arguments = append(arguments, "--label="+box.MadeByAiboxLabel)

	// The settings this container is created with, in short. aibox compares it
	// later with the saved settings to notice a box that was not rebuilt after
	// its settings changed.
	arguments = append(arguments, "--label="+box.SettingsLabel+"="+resolvedBox.SettingsFingerprint())

	// Podman gives a container its own network, process list, shared memory,
	// hostname and control groups by default, and none of the host's environment
	// variables. A containers.conf on the host can change each of these defaults,
	// so they are requested here: the isolation of a box must not depend on that file.
	//
	// --host-lo-to-ns-lo makes pasta deliver connections to a forwarded port on the
	// host's localhost to localhost in the box. Without it they arrive at the box's
	// network interface, and development servers that listen on localhost only, as
	// most do by default, cannot be reached.
	arguments = append(arguments,
		"--network=pasta:--host-lo-to-ns-lo",
		"--pid=private",
		"--ipc=private",
		"--uts=private",
		"--cgroupns=private",
		"--env-host=false",
	)

	if hostFacts.CanLimit("pids") {
		// Replaces podman's limit, which is too low for large builds (see processLimit).
		arguments = append(arguments, "--pids-limit="+strconv.Itoa(processLimit))
	}

	if resolvedBox.MemoryLimitGB > 0 && hostFacts.CanLimit("memory") {
		memoryLimit := strconv.Itoa(resolvedBox.MemoryLimitGB) + "g"
		// When the programs in the box need more than this together, the kernel ends
		// one of them, instead of the whole host running out of memory.
		arguments = append(arguments, "--memory="+memoryLimit)

		// This is the limit for memory and swap together, so the same number means no
		// swap. Podman would allow as much swap again, and a box that fills the swap
		// slows the host down as much as one that fills the memory.
		arguments = append(arguments, "--memory-swap="+memoryLimit)
	}

	// The box user gets the same numeric id as the user on the host, so files in the
	// shared folder belong to the user on both sides. Root in the box becomes an
	// unprivileged sub-id on the host.
	arguments = append(arguments, "--userns=keep-id")

	// With keep-id podman would start the first process as the box user, but the first
	// process (systemd, or the keep-alive sleep) must be root inside the box.
	// Interactive shells enter as the box user.
	arguments = append(arguments, "--user=0:0")

	if resolvedBox.Systemd {
		// Podman prepares the box for systemd (writable /run, /tmp and cgroups) no
		// matter what the first command of the image is called.
		arguments = append(arguments, "--systemd=always")
	} else {
		// Without systemd, a tiny init program becomes the first process and cleans
		// up finished ("zombie") processes that nothing else would collect.
		arguments = append(arguments, "--init")
	}

	// The home directory lives in a named volume, so the box can be rebuilt without losing it.
	arguments = append(arguments, "--volume="+resolvedBox.HomeVolumeName()+":"+resolvedBox.HomeInBox())

	// The shared folder is the only part of the host's files the box can see. ":Z"
	// gives it a private SELinux label so that this container, and no other, may use
	// it. Changing the label of a home directory or a system folder would break the
	// host; box.Resolve and box.Validate are what keeps those out of this argument.
	arguments = append(arguments, "--volume="+resolvedBox.SharedFolder+":"+resolvedBox.SharedFolderInBox()+":Z")

	if portRange := resolvedBox.PortRange(); portRange != "" {
		// The ports are bound to the loopback addresses only. Podman's default is every
		// network interface, which would expose the box's servers to the local network.
		arguments = append(arguments, "--publish=127.0.0.1:"+portRange+":"+portRange)

		// The ports are deliberately not forwarded on the IPv6 localhost, ::1, too.
		// Pasta would accept every connection there and pass it on to ::1 in the box,
		// where most servers do not listen (they listen on 127.0.0.1 or 0.0.0.0), and
		// the connection would be reset. curl, wget and most libraries do not try
		// 127.0.0.1 after a reset, only after a refused connection, which is what
		// happens when nothing listens on ::1 here. Servers started with "localhost"
		// listen on 127.0.0.1, because the box prefers IPv4 for "localhost" (see
		// /etc/gai.conf in the Containerfile). A box created with ::1 forwarded
		// could also not start after IPv6 was switched off.

		// Programs and the user can look up which ports are forwarded.
		arguments = append(arguments, "--env=AIBOX_PORTS="+portRange)
	}

	// Programs and scripts in the box can tell which box they are in.
	arguments = append(arguments, "--env=AIBOX_NAME="+resolvedBox.Name)

	if shared.wayland {
		// Only this one socket is shared, never the whole runtime directory, which
		// also holds the D-Bus session bus and the keyring sockets.
		arguments = append(arguments, "--volume="+hostFacts.WaylandSocket+":"+waylandSocketInBox)

		// Wayland programs accept a full path here and then need no runtime directory.
		arguments = append(arguments, "--env=WAYLAND_DISPLAY="+waylandSocketInBox)
	}

	if shared.x11 {
		// X programs look for the socket in /tmp/.X11-unix, so it keeps its path.
		arguments = append(arguments, "--volume="+hostFacts.X11Socket+":"+hostFacts.X11Socket)

		// DISPLAY tells X programs which of the sockets in /tmp/.X11-unix to use.
		arguments = append(arguments, "--env=DISPLAY="+hostFacts.X11Display)

		// The X server lets in only programs that show its key. GNOME and KDE accept
		// no others, not even programs of the same user. The key file cannot be
		// shared as a volume, because the desktop replaces it at every login.
		arguments = append(arguments, "--env=XAUTHORITY="+XAuthorityFileInBox)
	}

	if shared.wayland || shared.x11 {
		// Browsers crash with podman's small default (64 MB) of shared memory.
		arguments = append(arguments, "--shm-size=2g")
	}

	for _, renderDevice := range shared.renderDevices {
		// The render devices are the kernel's GPUs. AMD and Intel GPUs need nothing
		// else. They are passed one by one, because the folder they are in also
		// holds the devices that control monitors, which a box has no use for.
		arguments = append(arguments, "--device="+renderDevice)
	}

	if shared.nvidia {
		// NVIDIA's driver also needs its own device files and libraries inside the
		// box. aibox describes them to podman under its own name, in two ways: for
		// a box without windows without the devices that control monitors, and for
		// a box that may open windows with them, because windows drawn by the card
		// need them (see NvidiaDescriptions). Podman reads the description from
		// aibox's folder, which podman.Client names at every create and start.
		access := nvidiaForComputing
		if shared.nvidiaWithWindows {
			access = nvidiaForWindows
		}
		arguments = append(arguments, access.deviceArgument())

		// The box cannot start without the card; the label lets aibox say why.
		arguments = append(arguments, "--label="+box.NvidiaCardLabel+"=true")
	}

	if shared.withoutSELinux {
		// SELinux does not let a confined container connect to the desktop's sockets,
		// and NVIDIA's documentation requires this option for its GPUs. It removes the
		// SELinux layer for this box. User namespaces, seccomp and the dropped
		// capabilities still separate the box from the host.
		arguments = append(arguments, "--security-opt=label=disable")
	}

	// The image built from the box's Containerfile always comes last.
	arguments = append(arguments, resolvedBox.ImageName())
	return arguments
}
