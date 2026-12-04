package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"aibox/internal/container"
	"aibox/internal/host"
	"aibox/internal/podman"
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
		app.say("%-8s %s", reportLine.level, reportLine.summary)
		if reportLine.advice != "" {
			app.say("%s", indent(reportLine.advice))
		}
		if reportLine.level == levelProblem {
			hasProblem = true
		}
	}

	if hasProblem {
		return errors.New("aibox cannot work until the problem above is solved")
	}
	return nil
}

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
		return finding{levelNote, "Desktop: Wayland session found (" + app.Host.Desktop + ").",
			"This desktop does not keep programs apart the way GNOME and KDE Plasma do: a box that may\n" +
				"open windows can capture your screen and send keystrokes to other programs. aibox\n" +
				"therefore does not recommend letting boxes open windows here."}
	case app.Host.HasWayland() && app.Host.WaylandProtection() == host.WaylandSharesClipboard:
		return finding{levelGood, "Desktop: Wayland session found (" + app.Host.Desktop + ").",
			"Boxes that may open windows cannot see other windows or keystrokes, but they can read\n" +
				"and replace the clipboard at any time."}
	case app.Host.HasWayland():
		return finding{level: levelGood, summary: "Desktop: Wayland session found (" + app.Host.Desktop + "). " +
			"Boxes that may open windows cannot see other windows or keystrokes."}
	case app.Host.HasX11():
		return finding{levelNote, "Desktop: X11 session found.",
			"On X11, a program that may open windows can also read the keystrokes and windows of all\n" +
				"other programs. Boxes that open windows are therefore much less isolated here than on Wayland."}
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
				"X11 can only open windows if the X server lets your user in without a key. GNOME and\n" +
				"KDE Plasma do not."}
	}
	return finding{level: levelGood, summary: "X11: the key of the X server was found. Boxes that may use X11 " +
		"get it every time they are started or entered."}
}

func (app *App) checkGraphicsCard() finding {
	switch {
	case app.Host.NvidiaDriverLoaded && !app.Host.NvidiaContainerToolkitReady:
		return finding{levelNote, "Graphics card: NVIDIA driver found, but podman cannot use it yet.",
			"Set up the NVIDIA Container Toolkit (on Fedora):\n\n" +
				container.NvidiaToolkitSetupCommands +
				"\naibox never runs sudo itself."}
	case app.Host.NvidiaDriverLoaded:
		return finding{level: levelGood, summary: "Graphics card: NVIDIA card found and ready for podman."}
	case app.Host.HasRenderDevices() && len(app.Host.GPUDrivers) > 0:
		return finding{level: levelGood, summary: "Graphics card: found (driver: " + strings.Join(app.Host.GPUDrivers, ", ") + ")."}
	case app.Host.HasRenderDevices():
		return finding{level: levelGood, summary: "Graphics card: found."}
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
	_, defaultsChosen, err := app.Store.LoadDefaults()
	if err != nil {
		return finding{levelProblem, "Defaults: cannot be read.", err.Error()}
	}
	if !defaultsChosen {
		return finding{level: levelNote, summary: "Defaults: not chosen yet. `aibox create` will ask you, or run `aibox setup`."}
	}
	return finding{level: levelGood, summary: "Defaults: saved in " + app.Store.DefaultsPath() + "."}
}

// indent puts every line of a text under the summary column of the report.
func indent(text string) string {
	const margin = "         "
	return margin + strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\n"+margin)
}
