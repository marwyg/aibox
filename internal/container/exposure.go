package container

import (
	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/host"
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

// aibox is an alpha version that has run with real containers on one kind of
// computer only: GNOME on Wayland with the virtual graphics card of a test
// computer. What it says about anything else was never checked on real hardware.
// Such a statement is marked with the word "untested", always the same word, at
// the place where the user reads it. A mark goes away when the case was tested.
const (
	untestedDesktopNote = "Untested: aibox has not been tried on this desktop yet."

	// For KDE Plasma there is more than a lack of testing. KWin decides by the
	// program file which program may send input to others, and a box can install
	// the same program file. Nobody has tried it, so it is a warning, not a fact.
	untestedKDENote = untestedDesktopNote + " A box may be able to do more here, up to sending " +
		"keystrokes to other programs."

	untestedGraphicsCardNote = "Untested: aibox has only been tried with the virtual graphics card of a " +
		"test computer so far."

	untestedNvidiaNote = "Untested: aibox has been tried with one NVIDIA card only so far."
)

// UntestedDesktopNote returns the note for a desktop that aibox was never tried
// on, or "" for a tested desktop and for a host without a desktop session, about
// which nothing is known.
func UntestedDesktopNote(hostFacts host.Host) string {
	switch {
	case !hostFacts.HasWayland() && !hostFacts.HasX11(), hostFacts.DesktopIsTested():
		return ""
	case hostFacts.HasWayland() && hostFacts.WaylandProtection() == host.WaylandSharesClipboard:
		return untestedKDENote
	}
	return untestedDesktopNote
}

// UntestedGraphicsCardNote returns the note for a graphics card that aibox was
// never tried with, or "" for a tested one and for a host without any.
func UntestedGraphicsCardNote(hostFacts host.Host) string {
	switch {
	case !hostFacts.HasGPU(), hostFacts.GraphicsCardIsTested():
		return ""
	case hostFacts.NvidiaDriverLoaded:
		return untestedNvidiaNote
	}
	return untestedGraphicsCardNote
}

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
	if note := UntestedDesktopNote(hostFacts); note != "" {
		exposure += " " + note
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
	if note := UntestedGraphicsCardNote(hostFacts); note != "" {
		exposure += " " + note
	}
	return exposure
}

// nvidiaWindowsExposure says what a box gets when it has an NVIDIA card and may
// open windows. Windows drawn by the card need two of its devices that control
// monitors (see NvidiaDescriptions). The serial numbers were read in a box; that
// a box can take over the screen follows from the rules of the Linux kernel and
// was not tried, hence "may".
const nvidiaWindowsExposure = "With windows, the box also gets the NVIDIA devices that control your " +
	"monitors: programs in it can read their serial numbers and may take over the screen if your " +
	"desktop crashes."

// nvidiaWindowsPointer is the short form of nvidiaWindowsExposure for the
// display setting, which has the longest notes of the menu already.
const nvidiaWindowsPointer = "With the NVIDIA card, the box also gets its devices that control your " +
	"monitors (see Graphics card)."

// NvidiaWindowsExposure returns what a box with these settings gets in addition,
// because it has the NVIDIA card and may open windows, or "" when that is not
// so. The settings menu shows it at the graphics card setting.
func NvidiaWindowsExposure(draft box.Box, hostFacts host.Host) string {
	if !whatIsShared(draft, hostFacts).nvidiaWithWindows {
		return ""
	}
	return nvidiaWindowsExposure
}

// NvidiaWindowsPointer is the short form of NvidiaWindowsExposure, for the
// display setting.
func NvidiaWindowsPointer(draft box.Box, hostFacts host.Host) string {
	if !whatIsShared(draft, hostFacts).nvidiaWithWindows {
		return ""
	}
	return nvidiaWindowsPointer
}

// Summary lists what a box can reach on this host, one short entry per topic, for
// showing after the box was built. It describes what the box really gets, which
// can be less than its settings ask for when the host does not offer it.
//
// The entries are the short forms of the sentences above. The settings menu
// shows the full sentences where the user decides; after the build they would
// only repeat it and push the line that says how to enter the box off the screen.
// A box that was created without the menu still gets every topic named here.
func Summary(resolvedBox box.Box, hostFacts host.Host) []string {
	shared := whatIsShared(resolvedBox, hostFacts)

	summary := []string{
		"Shared folder " + resolvedBox.SharedFolder + ": programs in the box can read, change and delete " +
			"everything in it. Treat it like a download from a stranger.",
		"Network: the internet and your local network; aibox cannot restrict that yet.",
	}

	if portRange := resolvedBox.PortRange(); portRange != "" {
		summary = append(summary, "Forwarded ports "+portRange+": every program on your host computer can reach them, "+
			"other devices in your network cannot.")
	}

	if sharedDisplay := displayThatIsShared(shared); sharedDisplay != box.DisplayOff {
		entry := "Windows on your desktop: " + displaySummary(sharedDisplay, hostFacts)
		// The short form of the notes above; the menu and SECURITY.md have the rest.
		switch UntestedDesktopNote(hostFacts) {
		case "":
		case untestedKDENote:
			entry += " Untested on this desktop; a box may be able to do more."
		default:
			entry += " Untested on this desktop."
		}
		summary = append(summary, entry)
	}

	if len(shared.renderDevices) > 0 || shared.nvidia {
		entry := "Graphics card: direct access to the graphics driver of your host computer."
		if shared.nvidiaWithWindows {
			// The short form of nvidiaWindowsExposure.
			entry += " Because the box may open windows, it also gets the devices of the NVIDIA card " +
				"that control your monitors."
		}
		if UntestedGraphicsCardNote(hostFacts) != "" {
			entry += " Untested with this kind of card."
		}
		summary = append(summary, entry)
	}

	if shared.withoutSELinux && hostFacts.SELinuxEnforcing {
		summary = append(summary, "SELinux: switched off for this box; the other container protections stay active.")
	}
	return summary
}

// displaySummary is the short form of DisplayExposure for a display that is shared.
func displaySummary(display box.Display, hostFacts host.Host) string {
	if display == box.DisplayX11 {
		return "programs in the box can read every keystroke and window, and control other programs."
	}

	var summary string
	switch hostFacts.WaylandProtection() {
	case host.WaylandSeparatesPrograms:
		summary = "programs in the box can show windows and use the clipboard while focused; " +
			"they cannot see other windows or keystrokes."
	case host.WaylandSharesClipboard:
		summary = "programs in the box can show windows and read the clipboard at any time; " +
			"they cannot see other windows or keystrokes."
	default:
		summary = "programs in the box can capture your screen and send keystrokes to other programs."
	}
	if display == box.DisplayWaylandAndX11 {
		summary += " Through X11 they can also observe and control programs that still use X11."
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
