package container

import (
	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/host"
)

// sharing says which parts of the host a box really gets. A setting of the box
// can only take effect when the host offers what it needs; Warnings tells the user
// about the settings that are left out.
type sharing struct {
	wayland       bool     // the Wayland socket
	x11           bool     // the X11 socket
	renderDevices []string // the GPU devices for rendering
	nvidia        bool     // the NVIDIA GPU, described with the help of the NVIDIA Container Toolkit

	// nvidiaWithWindows is true when the box gets the NVIDIA GPU together with
	// the two devices of it that control monitors (see NvidiaDescriptions).
	nvidiaWithWindows bool

	// withoutSELinux is true when the box has to run without SELinux confinement.
	withoutSELinux bool
}

// SharesX11 reports whether a box created on this host gets the X11 socket.
func SharesX11(resolvedBox box.Box, hostFacts host.Host) bool {
	return whatIsShared(resolvedBox, hostFacts).x11
}

// SharesNvidia reports whether a box created on this host gets the NVIDIA
// graphics card. Such a box needs aibox's description of the card before it is
// created or started (see NvidiaDescriptions).
func SharesNvidia(resolvedBox box.Box, hostFacts host.Host) bool {
	return whatIsShared(resolvedBox, hostFacts).nvidia
}

// whatIsShared decides, in one place, what a box gets from the host.
// CreateArguments, Warnings and Summary all read their answer from here.
func whatIsShared(resolvedBox box.Box, hostFacts host.Host) sharing {
	var shared sharing

	shared.wayland = resolvedBox.Display.UsesWayland() && hostFacts.HasWayland()

	switch resolvedBox.Display {
	case box.DisplayX11:
		shared.x11 = hostFacts.HasX11()
	case box.DisplayWaylandAndX11:
		// This setting is meant for a Wayland desktop, where the X11 server only
		// serves older programs. Without a Wayland session the X11 server found
		// here is the whole desktop, and sharing it would expose far more than
		// the setting promises.
		shared.x11 = hostFacts.HasX11() && shared.wayland
	}

	if resolvedBox.GPU {
		shared.renderDevices = hostFacts.RenderDevices
		shared.nvidia = hostFacts.NvidiaDriverLoaded && hostFacts.NvidiaContainerToolkitReady
	}

	// Windows drawn by an NVIDIA card need its devices that control monitors.
	// A box without windows has no use for them and does not get them.
	shared.nvidiaWithWindows = shared.nvidia && (shared.wayland || shared.x11)

	shared.withoutSELinux = shared.wayland || shared.x11 || shared.nvidia
	return shared
}
