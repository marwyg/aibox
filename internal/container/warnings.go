package container

import (
	"fmt"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/host"
)

// NvidiaToolkitSetupCommands are the commands that make an NVIDIA graphics card
// usable for boxes on Fedora, one per line, indented for showing to the user.
// Installing the toolkit is enough: aibox asks its program for the description
// of the card every time it needs one (see NvidiaDescriptions).
const NvidiaToolkitSetupCommands = "" +
	"    sudo dnf install nvidia-container-toolkit\n"

// Warnings returns notes for the user about settings of the box that cannot take
// effect on this host. Each note says what is missing and what to do about it.
// CreateArguments leaves these settings out, so the box still works without them.
func Warnings(resolvedBox box.Box, hostFacts host.Host) []string {
	shared := whatIsShared(resolvedBox, hostFacts)
	wantsWayland := resolvedBox.Display.UsesWayland()
	wantsX11 := resolvedBox.Display.UsesX11()

	var warnings []string

	if wantsWayland && !shared.wayland {
		warnings = append(warnings,
			"This box is set to show windows through Wayland, but no Wayland socket was found, "+
				"so programs in the box cannot open windows that way. "+
				"This happens when aibox runs outside a desktop session, for example over SSH. "+
				"Run aibox from a terminal on your desktop and rebuild the box.")
	}

	if wantsX11 && hostFacts.HasX11() && !shared.x11 {
		// The X11 server is there, but whatIsShared holds it back: the box was set
		// up for a Wayland desktop, and there is no Wayland session.
		warnings = append(warnings,
			"This box is set to share the X11 server of a Wayland desktop for older programs. "+
				"Your host computer runs an X11 desktop, where the X11 server sees every keystroke and "+
				"every window, so it is not shared with the box. "+
				"To share it anyway, choose \"Yes — X11\" for \""+box.DisplaySettingTitle+"\".")
	}

	if wantsX11 && !hostFacts.HasX11() {
		warnings = append(warnings,
			"This box is set to show windows through X11, but no X11 socket was found, "+
				"so programs in the box cannot open windows that way. "+
				"This happens when aibox runs outside a desktop session, for example over SSH. "+
				"Run aibox from a terminal on your desktop and rebuild the box.")
	}

	if resolvedBox.GPU && !hostFacts.HasGPU() {
		warnings = append(warnings,
			"This box is set to use the graphics card, but no graphics card was found on your host computer "+
				"(/dev/dri is empty and no NVIDIA driver is loaded), "+
				"so programs in the box will draw without hardware acceleration. "+
				"If your host computer has a graphics card, check that its driver is installed, then rebuild the box. "+
				"Otherwise turn the graphics card setting off.")
	}

	if resolvedBox.GPU && hostFacts.NvidiaDriverLoaded && !shared.nvidia {
		warnings = append(warnings,
			"Your host computer has an NVIDIA graphics card, but the NVIDIA Container Toolkit is not "+
				"installed (its program nvidia-ctk was not found), "+
				"so the box cannot use NVIDIA's driver. To install it on Fedora, run:\n"+
				"\n"+
				NvidiaToolkitSetupCommands+
				"\n"+
				"Then rebuild the box. aibox never runs sudo itself.")
	}

	if MemoryLimitIsTooHigh(resolvedBox, hostFacts) {
		warnings = append(warnings, fmt.Sprintf(
			"The memory limit of this box is %d GB, but your host computer has %d GB, so the limit has no effect. "+
				"Choose a lower number for \"%s\", or 0 for no limit.",
			resolvedBox.MemoryLimitGB, hostFacts.MemoryGB, box.MemoryLimitSettingTitle))
	}

	if resolvedBox.MemoryLimitGB > 0 && !hostFacts.CanLimit("memory") {
		warnings = append(warnings,
			"This box has a memory limit, but podman cannot limit memory on your host computer, "+
				"because systemd does not allow it for your user. "+
				"Programs in the box can use all the memory there is. "+
				"To stop seeing this note, set \""+box.MemoryLimitSettingTitle+"\" to 0.")
	}

	return warnings
}

// MemoryLimitIsTooHigh reports whether the memory limit of a box is more than the
// host has, so that it never takes effect. It is not an error: the settings may
// come from a computer with more memory, and the box works.
func MemoryLimitIsTooHigh(draftOrBox box.Box, hostFacts host.Host) bool {
	return hostFacts.MemoryGB > 0 && draftOrBox.MemoryLimitGB > hostFacts.MemoryGB
}
