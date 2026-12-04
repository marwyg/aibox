package container

import (
	"aibox/internal/box"
	"aibox/internal/host"
)

// This file holds, in one place, the sentences that tell the user what a program
// inside a box can reach. The settings menu shows them next to each choice, and
// Summary shows them after a box was built.

// SELinuxExposure is added wherever a setting makes aibox switch off SELinux for a box.
const SELinuxExposure = "On your host computer aibox also has to switch off SELinux confinement for this " +
	"box; the other container protections stay active."

// SharedFolderExposure says what sharing a folder means. Running a file is not
// the only way to run it: git reads the settings and hooks of a repository on
// commands as harmless as `git status`, and editors load project settings.
const SharedFolderExposure = "Programs in the box can read, change and delete everything in this folder. " +
	"Treat it like a download from a stranger: what the box writes there acts with your full rights " +
	"when you run it on your host computer, and git or an editor can run it just by opening the folder."

// SharedFolderLabelNote says what sharing does to a folder on a host with SELinux.
const SharedFolderLabelNote = "Sharing a folder changes its SELinux label for good, so that the box may use it."

// PortsExposure says who can reach the forwarded ports.
const PortsExposure = "Every program on your host computer can reach these apps, including web pages " +
	"open in your browser. Other devices in your network cannot."

// NetworkExposure says what every box can reach over the network.
const NetworkExposure = "Programs in the box can reach the internet, the devices in your local network, " +
	"and servers on your host computer that listen on all network interfaces (not those that listen " +
	"on localhost only)."

// NetworkReminder is the short form of NetworkExposure for the settings menu. The
// network is no setting, so no row of the menu explains it; the menu says it
// where the user confirms.
const NetworkReminder = "Like every box, it can reach the internet and your local network; " +
	"aibox cannot restrict that yet."

// DisplayExposure says what programs in a box can do on the desktop of this host
// when the box has the given display setting. It is "" for a box without display.
func DisplayExposure(display box.Display, hostFacts host.Host) string {
	var exposure string
	switch display {
	case box.DisplayWayland:
		exposure = waylandExposure(hostFacts)
	case box.DisplayWaylandAndX11:
		exposure = waylandExposure(hostFacts) + " Through X11 they can also observe and control programs " +
			"that still use X11, such as many Electron programs. If one of them is a terminal, " +
			"they can run commands as you."
	case box.DisplayX11:
		exposure = "Programs in the box can read every keystroke and every window on your desktop, " +
			"including your browser, and can send input to other programs. This removes the " +
			"isolation from your running programs."
	default:
		return ""
	}

	if hostFacts.SELinuxEnforcing {
		exposure += " " + SELinuxExposure
	}
	return exposure
}

// waylandExposure says what a program can do with the Wayland socket. That depends
// on the desktop: Wayland itself keeps programs apart, but several desktops add
// their own ways for programs to capture the screen or send input.
func waylandExposure(hostFacts host.Host) string {
	if !hostFacts.HasWayland() {
		// There is no session to look at, for example over SSH, so every case is named.
		return "What programs in the box can do then depends on the desktop: on GNOME they are " +
			"kept apart from other programs, on KDE Plasma they can also read the clipboard at " +
			"any time, and on Sway, Hyprland and similar desktops they can capture the screen " +
			"and send keystrokes."
	}

	switch hostFacts.WaylandProtection() {
	case host.WaylandSeparatesPrograms:
		return "Programs in the box can show windows, also ones that imitate other programs, and " +
			"use the clipboard while their window is focused. They cannot see other windows or " +
			"read keys typed into other programs."
	case host.WaylandSharesClipboard:
		return "Programs in the box can show windows, also ones that imitate other programs, and " +
			"read or replace the clipboard at any time, including passwords you copy. They " +
			"cannot see other windows or read keys typed into other programs."
	}
	return "This desktop does not keep programs apart the way GNOME and KDE Plasma do: programs " +
		"in the box can capture your screen and send keystrokes to other programs, which amounts " +
		"to control of your desktop session."
}

// GPUExposure says what access to the graphics card means on this host.
func GPUExposure(hostFacts host.Host) string {
	exposure := "Programs in the box get direct access to the graphics driver of your host computer. " +
		"That is a larger attack surface than a box without it."
	if hostFacts.NvidiaDriverLoaded && hostFacts.NvidiaContainerToolkitReady && hostFacts.SELinuxEnforcing {
		exposure += " " + SELinuxExposure
	}
	return exposure
}

// Summary lists what a box can reach on this host, one entry per topic, for
// showing after the box was built. It describes what the box really gets, which
// can be less than its settings ask for when the host does not offer it.
func Summary(resolvedBox box.Box, hostFacts host.Host) []string {
	shared := whatIsShared(resolvedBox, hostFacts)

	summary := []string{
		"Shared folder " + resolvedBox.SharedFolder + ": " + SharedFolderExposure,
		"Network: " + NetworkExposure,
	}

	if portRange := resolvedBox.PortRange(); portRange != "" {
		summary = append(summary, "Forwarded ports "+portRange+": "+PortsExposure)
	}

	if sharedDisplay := displayThatIsShared(shared); sharedDisplay != box.DisplayOff {
		summary = append(summary, "Windows on your desktop: "+DisplayExposure(sharedDisplay, hostFacts))
	}

	if len(shared.renderDevices) > 0 || shared.nvidia {
		summary = append(summary, "Graphics card: "+GPUExposure(hostFacts))
	}
	return summary
}

// displayThatIsShared names the display setting that matches what the box really gets.
func displayThatIsShared(shared sharing) box.Display {
	switch {
	case shared.wayland && shared.x11:
		return box.DisplayWaylandAndX11
	case shared.wayland:
		return box.DisplayWayland
	case shared.x11:
		return box.DisplayX11
	}
	return box.DisplayOff
}
