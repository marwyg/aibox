// Package box defines what a box is: the settings the user chose for one isolated
// development container. A Box is what the settings menu edits, what is saved as
// box.toml, and what the Containerfile and the podman arguments are generated from.
//
// A Box whose values may still be unfinished is called a draft: the name and the
// user may be empty, and the shared folder may contain "~" and "{name}". The
// user's defaults (from `aibox setup`), a file given with `aibox create --from`
// and whatever the settings menu is editing are drafts.
//
// A draft becomes a box in three steps:
//
//   - Resolve turns the draft into a real box: it fills in the user and writes
//     the shared folder as a full path, with symbolic links followed.
//   - Validate checks a real box. (ValidateDefaults checks the one draft that is
//     saved as it is, the user's defaults.)
//   - The forwarded ports are picked last, when the box is created.
package box

import (
	"cmp"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/marwyg/aibox/internal/distro"
	"github.com/marwyg/aibox/internal/host"
)

// Box holds every setting of one box.
type Box struct {
	// Name identifies the box. It is also the hostname inside the box.
	Name string `toml:"name,omitempty"`

	// Distribution and Release select the base image, for example "fedora" and "latest".
	Distribution string `toml:"distribution"`
	Release      string `toml:"release"`

	// Systemd decides whether the box boots systemd, so that services can be
	// managed with systemctl like on a normal installation.
	Systemd bool `toml:"systemd"`

	// Packages are installed when the box image is built.
	Packages []string `toml:"packages"`

	// Agents are the AI agents installed in the box, named by their keys in the
	// list of package agents, for example "claude-code". They are installed into
	// the home directory the first time the box runs after they were chosen.
	Agents []string `toml:"agents"`

	// User is the name of the user inside the box. In a draft it may be empty,
	// which means "the same name as the user has on the host".
	User string `toml:"user"`

	// SharedFolder is the folder on the host that the box can use as well. In a
	// draft it may start with "~" and contain "{name}".
	SharedFolder string `toml:"shared_folder"`

	// SharedFolderName is the name under which the shared folder appears in the
	// home directory of the box user. It may be empty, which means
	// DefaultSharedFolderName; that is also what a box has whose file was written
	// before this setting existed. SharedFolderInBox is the way to read it.
	SharedFolderName string `toml:"shared_folder_name"`

	// Display decides whether programs in the box may open windows on the host desktop.
	Display Display `toml:"display"`

	// GPU decides whether the host's graphics card is available inside the box.
	GPU bool `toml:"gpu"`

	// PortCount is how many ports are forwarded from the host into the box.
	// FirstPort is the first of them; the others follow directly after it. A port
	// has the same number on both sides. FirstPort is 0 until aibox has picked
	// free ports, which happens when the box is created.
	PortCount int `toml:"port_count"`
	FirstPort int `toml:"first_port,omitzero"`

	// MemoryLimitGB is how much memory, in GB, the programs in the box can use
	// together. 0 means no limit, which is also what a box has whose file was
	// written before this setting existed.
	MemoryLimitGB int `toml:"memory_limit_gb"`
}

// Display says how programs in the box may reach the host's display server.
type Display string

const (
	// DisplayOff: programs in the box cannot open windows.
	DisplayOff Display = "off"
	// DisplayWayland: the Wayland socket is shared. Programs in the box cannot see
	// other windows or read keystrokes meant for other programs.
	DisplayWayland Display = "wayland"
	// DisplayWaylandAndX11: additionally shares the X11 socket of a Wayland desktop
	// for older programs. Programs in the box can then observe other X11 programs.
	DisplayWaylandAndX11 Display = "wayland+x11"
	// DisplayX11: the X11 socket of an X11 desktop is shared. Programs in the box
	// can then observe the keystrokes and windows of every program on the desktop.
	DisplayX11 Display = "x11"
)

// UsesWayland reports whether the Wayland socket is shared with the box.
func (display Display) UsesWayland() bool {
	return display == DisplayWayland || display == DisplayWaylandAndX11
}

// UsesX11 reports whether the X11 socket is shared with the box.
func (display Display) UsesX11() bool {
	return display == DisplayX11 || display == DisplayWaylandAndX11
}

// DefaultSharedFolderName is the name that the shared folder has in a box unless
// the user chooses another one.
const DefaultSharedFolderName = "host-share"

// NamePlaceholder is replaced by the box name in the shared folder of a draft.
const NamePlaceholder = "{name}"

// MadeByAiboxLabel is the label, name and value, that is put on the image and the
// container of every box. It lets `aibox list` ask podman for all boxes at once.
// Everything else finds the podman objects of a box by their names, which follow
// from the box name.
const MadeByAiboxLabel = "aibox=true"

// SettingsLabel is the name of the label that holds, on the container of a box,
// the fingerprint of the settings the container was created with (see
// Box.SettingsFingerprint).
const SettingsLabel = "aibox.settings"

// NvidiaCardLabel is the name of the label that marks, with the value "true",
// the container of a box that was created with the NVIDIA graphics card. Such a
// box cannot start while the card is missing, for example an external card that
// is not connected, and aibox then says so in plain words.
const NvidiaCardLabel = "aibox.nvidia-card"

// DisplaySettingTitle is what the settings menu calls the Display setting.
// Messages that mention the setting use this name, so that the user finds it.
const DisplaySettingTitle = "Open windows on your desktop"

// MemoryLimitSettingTitle is what the settings menu calls the MemoryLimitGB setting.
const MemoryLimitSettingTitle = "Memory limit"

// ContainerName is the name of the box's podman container.
func (box Box) ContainerName() string {
	return "aibox-" + box.Name
}

// ImageName is the name of the image built from the box's Containerfile.
func (box Box) ImageName() string {
	return "localhost/aibox-" + box.Name
}

// HomeVolumeName is the name of the podman volume that holds the home directory.
// Keeping the home directory in a volume lets the box be rebuilt without losing it.
func (box Box) HomeVolumeName() string {
	return "aibox-" + box.Name + "-home"
}

// HomeInBox is the home directory of the box user inside the box.
func (box Box) HomeInBox() string {
	return "/home/" + box.User
}

// SharedFolderInBox is where the shared folder appears inside the box.
func (box Box) SharedFolderInBox() string {
	return box.HomeInBox() + "/" + box.sharedFolderNameOrDefault()
}

// SharedFolderInBoxForUser writes SharedFolderInBox the way the user reads and
// types it in the box, for example "~/host-share".
func (box Box) SharedFolderInBoxForUser() string {
	return "~/" + box.sharedFolderNameOrDefault()
}

func (box Box) sharedFolderNameOrDefault() string {
	return cmp.Or(box.SharedFolderName, DefaultSharedFolderName)
}

// ForwardedPorts lists the port numbers forwarded from the host into the box.
// It is empty while no ports have been picked yet.
func (box Box) ForwardedPorts() []int {
	// A box.toml can be edited by hand, so the numbers are not trusted here: a
	// port count outside the allowed range gives no ports instead of a crash.
	if box.FirstPort == 0 || box.PortCount < 1 || box.PortCount > MaximumPortCount {
		return nil
	}
	ports := make([]int, 0, box.PortCount)
	for offset := 0; offset < box.PortCount; offset++ {
		ports = append(ports, box.FirstPort+offset)
	}
	return ports
}

// PortRange writes the forwarded ports the way podman and the user read them:
// "20000-20002", "20000" for a single port, and "" when there are none.
func (box Box) PortRange() string {
	ports := box.ForwardedPorts()
	switch len(ports) {
	case 0:
		return ""
	case 1:
		return strconv.Itoa(ports[0])
	}
	return strconv.Itoa(ports[0]) + "-" + strconv.Itoa(ports[len(ports)-1])
}

// Features says which optional features of the box need extra packages.
func (box Box) Features() distro.Features {
	return distro.Features{
		Systemd: box.Systemd,
		Display: box.Display != DisplayOff,
		GPU:     box.GPU,
	}
}

// RecommendedDefaults returns the draft that `aibox setup` starts from.
//
// Everything that opens a box up is off: no windows on the desktop, no graphics
// card, no forwarded ports, no AI agent. A box made by just confirming is then
// the most closed box aibox can make, which is what a user expects of a program
// whose promise is isolation, and all that an agent in a terminal needs. Whoever
// wants more switches it on in the menu, where each setting says what it opens.
// Only the memory limit depends on the host.
func RecommendedDefaults(hostFacts host.Host) Box {
	distribution := distro.Default()

	return Box{
		Distribution: distribution.Name(),
		Release:      distribution.DefaultRelease(),
		Systemd:      true,
		Packages:     distribution.DefaultPackages(),
		// No AI agent: installing one downloads and runs a program from its maker,
		// which the user should choose to do.
		Agents:       nil,
		User:         "",
		SharedFolder: "~/aibox/" + NamePlaceholder,
		Display:      DisplayOff,
		GPU:          false,
		PortCount:    0,

		MemoryLimitGB: RecommendedMemoryLimitGB(hostFacts),
	}
}

// RecommendedMemoryLimitGB returns half of the host's memory. A host that runs out
// of memory hardly reacts any more, and an agent can cause that by accident, for
// example with a build that runs too many compilers. The other half is for the
// desktop and the browser. It returns 0, no limit, when the size of the memory is
// not known or podman cannot limit it.
func RecommendedMemoryLimitGB(hostFacts host.Host) int {
	if hostFacts.MemoryGB == 0 || !hostFacts.CanLimit("memory") {
		return 0
	}
	return max(1, hostFacts.MemoryGB/2)
}

// ChangeDistribution switches the draft to another distribution. Releases and
// package names differ between distributions, so the draft starts again from the
// defaults of the new one. Choosing the distribution the draft already has changes
// nothing, so that the user's package list is not lost by accident.
func (draft *Box) ChangeDistribution(distribution distro.Distro) {
	if draft.Distribution == distribution.Name() {
		return
	}
	draft.Distribution = distribution.Name()
	draft.Release = distribution.DefaultRelease()
	draft.Packages = distribution.DefaultPackages()
}

// Resolve turns a draft into a real box by filling in everything that depends on
// the box name and the host: the user name and the full path of the shared folder.
// Resolving a box that is already resolved changes nothing.
//
// Resolve looks at the disk to follow symbolic links in the shared folder. From
// here on the folder is known by its real location, so that the safety checks in
// Validate, the mount and a later deletion all mean the same folder.
func Resolve(draft Box, hostFacts host.Host) Box {
	resolvedBox := draft
	if resolvedBox.User == "" {
		resolvedBox.User = hostFacts.Username
	}
	resolvedBox.SharedFolder = resolveSharedFolder(draft.SharedFolder, draft.Name, hostFacts.HomeDirectory)
	if filepath.IsAbs(resolvedBox.SharedFolder) {
		resolvedBox.SharedFolder = host.RealLocation(resolvedBox.SharedFolder)
	}
	return resolvedBox
}

// SharedFolderOnDisk returns the path that deleting the shared folder of a saved
// box would remove: the real location of the folder that contains it, and its own
// name in there.
//
// Only the path up to the shared folder is resolved. A link in that part would
// make the checks in Validate look at another place than the one that is deleted.
// When the shared folder itself is a link, it is kept as it is written: deleting
// it removes the link and never touches the folder behind it.
func SharedFolderOnDisk(savedBox Box, hostFacts host.Host) string {
	folder := resolveSharedFolder(savedBox.SharedFolder, savedBox.Name, hostFacts.HomeDirectory)
	if !filepath.IsAbs(folder) {
		return folder
	}
	folder = filepath.Clean(folder)
	return filepath.Join(host.RealLocation(filepath.Dir(folder)), filepath.Base(folder))
}

func resolveSharedFolder(folder, boxName, homeDirectory string) string {
	folder = strings.ReplaceAll(folder, NamePlaceholder, boxName)
	if folder == "~" {
		return homeDirectory
	}
	if strings.HasPrefix(folder, "~/") {
		return homeDirectory + strings.TrimPrefix(folder, "~")
	}
	return folder
}
