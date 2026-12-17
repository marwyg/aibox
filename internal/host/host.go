// Package host describes the machine aibox runs on: who the user is, which display
// server is running, which GPUs exist. Everything aibox decides about a box is based
// on a Box (what the user wants) and a Host (what the machine offers).
package host

import (
	"slices"
	"strings"
)

// Host holds the facts about the host machine that influence how a box is built.
// Detect fills it in; tests build it by hand.
type Host struct {
	// Username and UserID identify the user who runs aibox. The box user gets the
	// same numeric id so that files in the shared folder belong to this user on
	// both sides.
	Username string
	UserID   int

	// HomeDirectory is the user's home directory on the host, for example
	// "/home/anna", with symbolic links followed. It comes from the HOME variable.
	// AccountHomeDirectory is the home directory written in the user account. The
	// two are almost always the same; when a program was started with another
	// HOME they differ, and then both hold private files.
	HomeDirectory        string
	AccountHomeDirectory string

	// Desktop is the value of XDG_CURRENT_DESKTOP, for example "GNOME", "KDE" or
	// "sway". Empty when there is no desktop session.
	Desktop string

	// WaylandSocket is the full path of the Wayland socket of the running desktop
	// session, for example "/run/user/1000/wayland-0". Empty when there is none.
	WaylandSocket string

	// X11Socket is the full path of the X11 socket, for example "/tmp/.X11-unix/X0",
	// and X11Display is the matching DISPLAY value, for example ":0". Both are empty
	// when no X server is reachable. On most Wayland desktops an X server (Xwayland)
	// is running as well, so both sockets can be present at the same time.
	X11Socket  string
	X11Display string

	// XAuthorityFile is the file that holds the key (the "cookie") with which
	// programs prove to the X server that they may connect, for example
	// "/run/user/1000/.mutter-Xwaylandauth.ABC123". It is the file that XAUTHORITY
	// names, or ~/.Xauthority. Empty when neither exists. GNOME and KDE create a new
	// file with a new key at every login.
	XAuthorityFile string

	// RenderDevices are the GPU devices for rendering, for example
	// "/dev/dri/renderD128". Passing them into a box is all that AMD and Intel
	// GPUs need. The "card" devices next to them control monitors; a box does not
	// need those and does not get them.
	RenderDevices []string

	// GPUDrivers are the names of the kernel drivers behind the render devices,
	// for example "amdgpu", "i915" or "virtio_gpu", each named once. They are only
	// shown to the user; nothing depends on them.
	GPUDrivers []string

	// NvidiaDriverLoaded is true when NVIDIA's own driver is loaded on the host. A
	// host with an NVIDIA card usually has render devices as well, so both can be
	// true. An NVIDIA card that runs on the community driver "nouveau" has only
	// its render device, and this field is false.
	// NvidiaContainerToolkitReady is true when the program of the NVIDIA Container
	// Toolkit, nvidia-ctk, is installed. aibox asks it which devices and libraries
	// the NVIDIA GPU needs in a box (see DescribeNvidiaCard). Without it, aibox can
	// only explain how to install it.
	NvidiaDriverLoaded          bool
	NvidiaContainerToolkitReady bool

	// SELinuxEnforcing is true when SELinux is enabled and in enforcing mode.
	SELinuxEnforcing bool

	// MemoryGB is the size of the host's memory in GB (of 1024 MB), rounded, or 0
	// when it is not known. The kernel keeps a little of the memory for itself, so
	// a computer sold with 32 GB has 31 here.
	MemoryGB int

	// LimitableResources are what the user's own programs, and so rootless podman,
	// may limit, under the kernel's names: "memory", "pids" (processes and their
	// threads) and "cpu". systemd hands them to every logged-in user. The list is
	// empty on a host without systemd; podman refuses a limit it cannot set.
	LimitableResources []string
}

// CanLimit reports whether podman can limit a resource on this host, for example
// "pids" (see LimitableResources).
func (host Host) CanLimit(resource string) bool {
	return slices.Contains(host.LimitableResources, resource)
}

// HasWayland reports whether a Wayland desktop session is available.
func (host Host) HasWayland() bool {
	return host.WaylandSocket != ""
}

// HasX11 reports whether an X11 server is available.
func (host Host) HasX11() bool {
	return host.X11Socket != ""
}

// X11DisplayNumber returns the number of the X11 display, such as "0" for the
// DISPLAY value ":0" or ":0.1". It is "" when there is no X11 server.
func (host Host) X11DisplayNumber() string {
	displayNumber, _ := localDisplayNumber(host.X11Display)
	return displayNumber
}

// HasRenderDevices reports whether the host has GPU devices for rendering.
func (host Host) HasRenderDevices() bool {
	return len(host.RenderDevices) > 0
}

// HasGPU reports whether the host has any GPU that could be passed into a box.
func (host Host) HasGPU() bool {
	return host.HasRenderDevices() || host.NvidiaDriverLoaded
}

// HomeDirectories lists every folder that is a home directory of the user: the
// one from the HOME variable and, when it differs, the one from the user account.
func (host Host) HomeDirectories() []string {
	var directories []string
	for _, directory := range []string{host.HomeDirectory, host.AccountHomeDirectory} {
		if directory != "" && !slices.Contains(directories, directory) {
			directories = append(directories, directory)
		}
	}
	return directories
}

// DesktopIsTested reports whether aibox has been run with real containers on the
// kind of desktop this host has. So far that is GNOME, KDE Plasma and Hyprland, all
// on Wayland (GNOME in a virtual machine with Fedora 44, KDE Plasma 6.6 in one with
// Kubuntu 26.04, Hyprland 0.57 on Fedora 45, the last two with windows through
// Wayland and through X11). What aibox says about every other desktop rests on that
// desktop's documentation, and aibox says so (see package container).
func (host Host) DesktopIsTested() bool {
	if !host.HasWayland() {
		return false
	}
	return host.WaylandProtection() != WaylandProtectsNothing || host.desktopIsNamed("hyprland")
}

// testedGraphicsDrivers are the kernel drivers of the graphics cards that aibox
// has been run with real containers on: the virtual card of a test computer, an
// AMD Radeon 780M and an NVIDIA RTX 5070 Ti in the same computer, and the Intel
// card of an Arrow Lake processor. Intel's newer driver "xe" was not tried.
var testedGraphicsDrivers = []string{"virtio_gpu", "amdgpu", "nvidia", "i915"}

// GraphicsCardIsTested reports whether aibox has been run with real containers
// on the kind of graphics card this host has: whether the driver of every card
// is one of testedGraphicsDrivers.
func (host Host) GraphicsCardIsTested() bool {
	if len(host.GPUDrivers) == 0 {
		return false
	}
	for _, driver := range host.GPUDrivers {
		if !slices.Contains(testedGraphicsDrivers, driver) {
			return false
		}
	}
	return true
}

// NvidiaCardIsUsable reports whether a box can get the NVIDIA graphics card now:
// its driver is loaded, and the NVIDIA Container Toolkit is there to describe it.
func (host Host) NvidiaCardIsUsable() bool {
	return host.NvidiaDriverLoaded && host.NvidiaContainerToolkitReady
}

// desktopIsNamed reports whether XDG_CURRENT_DESKTOP names this desktop. It can
// list several names separated by colons, such as "ubuntu:GNOME", and its
// spelling varies, so name is compared in lower case with each of them.
func (host Host) desktopIsNamed(name string) bool {
	return slices.Contains(strings.Split(strings.ToLower(host.Desktop), ":"), name)
}

// WaylandProtection says how well a Wayland desktop keeps the programs that show
// windows on it apart from each other. It decides how much a box gains when the
// Wayland socket is shared with it.
type WaylandProtection int

const (
	// WaylandProtectsNothing: any program on the desktop may capture the screen
	// and send keystrokes to other programs. This is the case on Sway, Hyprland
	// and other desktops built on wlroots. It is also assumed for every desktop
	// that aibox does not know, because that is the safe assumption.
	WaylandProtectsNothing WaylandProtection = iota

	// WaylandTrustsProgramFiles: any program can read and replace the clipboard
	// at any time, and the path of a program's file decides whether it may send
	// keystrokes to other programs. That holds back the programs of the host, but
	// not a box: it has its own filesystem and can put any program at a trusted
	// path. This is the case on KDE Plasma.
	WaylandTrustsProgramFiles

	// WaylandSeparatesPrograms: programs cannot see each other's windows or
	// keystrokes and reach the clipboard only while their own window is
	// focused. This is the case on GNOME.
	WaylandSeparatesPrograms
)

// WaylandProtection returns how well the desktop of this host keeps programs apart.
func (host Host) WaylandProtection() WaylandProtection {
	// XDG_CURRENT_DESKTOP can list several names separated by colons, such as
	// "ubuntu:GNOME", and its spelling varies.
	for _, name := range strings.Split(strings.ToLower(host.Desktop), ":") {
		switch name {
		case "gnome":
			return WaylandSeparatesPrograms
		case "kde":
			return WaylandTrustsProgramFiles
		}
	}
	return WaylandProtectsNothing
}
