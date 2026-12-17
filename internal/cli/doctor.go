package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/marwyg/aibox/internal/container"
	"github.com/marwyg/aibox/internal/host"
	"github.com/marwyg/aibox/internal/podman"
)

func newDoctorCommand(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check that your host computer is ready for aibox",
		Long: "Check podman, the desktop session and the graphics card, and explain what to do about\n" +
			"anything that is missing.",
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return app.doctor()
		},
	}
}

// finding is one line of the doctor's report.
type finding struct {
	level findingLevel

	// summary starts with the topic and a colon, for example "Desktop: X11 session found."
	summary string

	advice string // what to do about it; empty when nothing needs doing
}

type findingLevel string

const (
	levelGood    findingLevel = "ok"
	levelNote    findingLevel = "note"
	levelProblem findingLevel = "problem"
)

func (app *App) doctor() error {
	findings := []finding{
		app.checkPodman(),
		app.checkDisplay(),
		app.checkX11Key(),
		app.checkGraphicsCard(),
		app.checkSELinux(),
		app.checkDefaults(),
	}

	hasProblem := false
	for _, reportLine := range findings {
		if reportLine.summary == "" {
			// The check does not apply to this computer.
			continue
		}
		app.say("%s", reportText(string(reportLine.level), reportLine.summary, reportLine.advice, app.outputWidth()))
		if reportLine.level == levelProblem {
			hasProblem = true
		}
	}

	if hasProblem {
		return errors.New("aibox cannot work until the problem above is solved")
	}
	return nil
}

// untestedAdvice ends every finding about something aibox was never tried with.
// The word "untested" is the same in the menu, in the summary after a build and
// in docs/SECURITY.md.
const untestedAdvice = "Untested means: aibox has not been tried with this yet.\n" +
	"`scripts/host-test.sh` checks it on your host computer; please report\n" +
	"what it says."

func (app *App) checkPodman() finding {
	version, err := app.Podman.Version()
	if err != nil {
		return finding{levelProblem, "Podman: does not work for your user.", err.Error()}
	}
	if podman.IsTooOld(version) {
		return finding{levelProblem,
			fmt.Sprintf("Podman: version %s is too old. aibox needs podman %d or newer.", version, podman.MinimumMajorVersion),
			"aibox has not been tried with older versions, and creating a box will probably fail.\n" +
				"Update podman with the package manager of your distribution."}
	}
	return finding{level: levelGood, summary: "Podman: version " + version + " works for your user."}
}

func (app *App) checkDisplay() finding {
	switch {
	case app.Host.HasWayland() && app.Host.WaylandProtection() == host.WaylandProtectsNothing:
		warning := "This desktop does not keep programs apart the way GNOME does: a box that may\n" +
			"open windows can capture your screen, read the clipboard and send keystrokes to other\n" +
			"programs. aibox therefore does not recommend letting boxes open windows here."
		if app.Host.DesktopIsTested() {
			// A note, not "ok": aibox does not recommend what this desktop allows.
			return finding{levelNote, "Desktop: Wayland session found (" + app.Host.Desktop + ").", warning}
		}
		return finding{levelNote, "Desktop: Wayland session found (" + app.Host.Desktop + "), untested with aibox.",
			warning + "\n" + untestedAdvice}
	case app.Host.HasWayland() && app.Host.WaylandProtection() == host.WaylandTrustsProgramFiles:
		// A note, not "ok": aibox does not recommend what this desktop allows.
		return finding{levelNote, "Desktop: Wayland session found (" + app.Host.Desktop + ").",
			"This desktop does not keep a box apart from your other programs: a box that may\n" +
				"open windows can read and replace the clipboard at any time and send keystrokes\n" +
				"to other programs, without KDE asking you. It may be able to capture your screen.\n" +
				"aibox therefore does not recommend letting boxes open windows here."}
	case app.Host.HasWayland():
		return finding{level: levelGood, summary: "Desktop: Wayland session found (" + app.Host.Desktop + "). " +
			"Boxes that may open windows cannot see other windows or keystrokes."}
	case app.Host.HasX11():
		return finding{levelNote, "Desktop: X11 session found, untested with aibox.",
			"On X11, a program that may open windows can also read the keystrokes and windows of all\n" +
				"other programs. Boxes that open windows are therefore much less isolated here than on Wayland.\n" +
				untestedAdvice}
	}
	return finding{levelNote, "Desktop: no desktop session found.",
		"Boxes created here cannot open windows. If you have a desktop, run aibox from a terminal on it."}
}

// checkX11Key reports whether boxes that use X11 can get the key of the X server.
// It is left out of the report on a computer without an X server.
func (app *App) checkX11Key() finding {
	if !app.Host.HasX11() {
		return finding{}
	}
	if app.Host.XAuthorityFile == "" {
		return finding{levelNote, "X11: the key of the X server was not found.",
			"Neither the XAUTHORITY variable nor ~/.Xauthority names a key file. Boxes that may use\n" +
				"X11 can only open windows if the X server lets your user in without a key. Hyprland\n" +
				"does, and the user in a box counts as you; GNOME and KDE Plasma do not."}
	}
	return finding{level: levelGood, summary: "X11: the key of the X server was found. Boxes that may use X11 " +
		"get it every time they are started or entered."}
}

func (app *App) checkGraphicsCard() finding {
	switch {
	case app.Host.NvidiaDriverLoaded && !app.Host.NvidiaContainerToolkitReady:
		return finding{levelNote, "Graphics card: NVIDIA driver found, but podman cannot use it yet.",
			"Install the NVIDIA Container Toolkit (on Fedora):\n\n" +
				container.NvidiaToolkitSetupCommands +
				"\naibox never runs sudo itself."}
	case app.Host.NvidiaDriverLoaded && app.Host.GraphicsCardIsTested():
		return finding{level: levelGood, summary: "Graphics card: NVIDIA card found and ready for podman."}
	case app.Host.NvidiaDriverLoaded:
		return finding{levelGood, "Graphics card: NVIDIA card found and ready for podman, untested with aibox.",
			untestedAdvice}
	case app.Host.HasRenderDevices() && len(app.Host.GPUDrivers) > 0:
		found := finding{level: levelGood, summary: "Graphics card: found (driver: " + strings.Join(app.Host.GPUDrivers, ", ") + ")."}
		if !app.Host.GraphicsCardIsTested() {
			found.summary = strings.TrimSuffix(found.summary, ".") + ", untested with aibox."
			found.advice = untestedAdvice
		}
		return found
	case app.Host.HasRenderDevices():
		return finding{levelGood, "Graphics card: found, untested with aibox.", untestedAdvice}
	}
	return finding{level: levelNote, summary: "Graphics card: none found. Boxes work without one."}
}

func (app *App) checkSELinux() finding {
	if !app.Host.SELinuxEnforcing {
		return finding{level: levelNote, summary: "SELinux: not active. Boxes are protected by the other container protections."}
	}
	return finding{levelGood, "SELinux: active. It confines boxes as an extra layer of protection.",
		"Boxes that open windows or use an NVIDIA card run without SELinux confinement, because\n" +
			"SELinux does not allow a confined container to reach the desktop."}
}

func (app *App) checkDefaults() finding {
	_, defaultsChosen, err := app.Store.LoadDefaults(app.Host)
	if err != nil {
		return finding{levelProblem, "Defaults: cannot be read.", err.Error()}
	}
	if !defaultsChosen {
		return finding{level: levelNote, summary: "Defaults: not chosen yet. `aibox create` will ask you, or run `aibox setup`."}
	}
	return finding{level: levelGood, summary: "Defaults: saved in " + app.Store.DefaultsPath() + "."}
}

// reportText lays out one finding: the level in a column of its own, the summary
// and the advice wrapped to the output width behind it. Without wrapping, the
// terminal would break lines in the middle of a word or of a command. Lines of
// the advice that start with a space, such as commands to copy, stay as they are;
// the other lines are joined into paragraphs and wrapped anew.
func reportText(level, summary, advice string, width int) string {
	const margin = "         "
	textWidth := max(width-len(margin), 20)
	lines := wrapWords(summary, textWidth)
	lines[0] = fmt.Sprintf("%-8s %s", level, lines[0])
	for index := 1; index < len(lines); index++ {
		lines[index] = margin + lines[index]
	}
	var paragraph []string
	flush := func() {
		if len(paragraph) > 0 {
			for _, line := range wrapWords(strings.Join(paragraph, " "), textWidth) {
				lines = append(lines, margin+line)
			}
			paragraph = nil
		}
	}
	for _, line := range strings.Split(strings.TrimRight(advice, "\n"), "\n") {
		switch {
		case advice == "":
		case line == "":
			flush()
			lines = append(lines, "")
		case strings.HasPrefix(line, " "):
			flush()
			lines = append(lines, margin+line)
		default:
			paragraph = append(paragraph, line)
		}
	}
	flush()
	return strings.Join(lines, "\n")
}
