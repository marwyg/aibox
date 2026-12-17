// Package wizard shows the interactive menu in which the user chooses the settings
// of a box. It looks like the Arch Linux installer: one main menu lists every
// setting with its current value, some of them grouped in submenus, and the user
// opens a setting to change it. Every
// setting already has a value, so the user can also confirm right away.
//
// The package has one entry point, Run. Inside, the files are:
//
//	settings.go  every setting, declared once as data: its texts, how its value
//	             is shown and how it is edited
//	check.go     what is wrong with a draft, using the rules of package box
//	model.go     the main menu: which row is highlighted, which keys do what
//	view.go      how the main menu is drawn
//	editor*.go   the screens that change one setting, and the submenu
//	layout.go    colours and text wrapping shared by all screens
package wizard

import (
	"errors"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"

	"github.com/marwyg/aibox/internal/agents"
	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/container"
	"github.com/marwyg/aibox/internal/host"
)

// Mode says what the wizard is used for. It decides which settings are shown and
// how the confirm action is labelled.
type Mode int

const (
	// ModeCreate creates a new box. The confirm action is "Create box".
	ModeCreate Mode = iota
	// ModeEdit changes an existing box. The confirm action is "Save and rebuild".
	// The name and the user are shown but cannot be changed.
	ModeEdit
	// ModeSetup edits the user's defaults for new boxes. The confirm action is
	// "Save defaults". There is no name setting.
	ModeSetup
)

// String says what the menu is used for, for the activity log.
func (mode Mode) String() string {
	switch mode {
	case ModeCreate:
		return "create a box"
	case ModeEdit:
		return "change a box"
	case ModeSetup:
		return "choose the defaults"
	}
	return fmt.Sprintf("mode %d", int(mode))
}

// Options is what Run needs to know.
type Options struct {
	// Mode says what the wizard is used for.
	Mode Mode
	// Draft holds the values the menu starts with. It is a draft as package box
	// defines it: the name and the user may be empty, and the shared folder may
	// contain "~" and "{name}". A saved box (ModeEdit) is passed here as well; it
	// is a draft in which nothing is unfinished.
	Draft box.Box
	// Host decides which choices are available and which host notes are shown.
	Host host.Host
	// ExistingNames are the names already used by other boxes. ModeCreate
	// refuses them.
	ExistingNames []string
	// OtherBoxes are the saved boxes. In ModeCreate and ModeEdit, a shared folder
	// that overlaps with the folder of one of them is refused as soon as it is
	// typed, not only after the menu has closed.
	OtherBoxes []box.Box
	// Agents are the AI agents the user can choose from.
	Agents agents.Catalog
	// BoxIsRunning says, in ModeEdit, that the box runs right now. Confirming
	// replaces its container, which ends every program in it, so the confirm
	// action says so.
	BoxIsRunning bool
}

// ErrNoTerminal says that the menu cannot be shown because aibox does not run in
// a terminal, for example in a script or with its output sent to a file.
var ErrNoTerminal = errors.New("the settings menu needs a terminal, and aibox is not running in one")

// Run shows the wizard and returns the edited draft. The result is still a draft:
// the caller turns it into a real box with box.Resolve. confirmed is false when
// the user cancelled; the result should then be ignored.
func Run(options Options) (changedDraft box.Box, confirmed bool, err error) {
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		return options.Draft, false, ErrNoTerminal
	}
	finalModel, err := tea.NewProgram(newModel(options)).Run()
	if errors.Is(err, tea.ErrInterrupted) {
		// The program was stopped from outside (SIGINT). That is a cancel, not a failure.
		return options.Draft, false, nil
	}
	if err != nil {
		return options.Draft, false, fmt.Errorf("drawing the menu in the terminal: %w", err)
	}
	finalMenu := finalModel.(model)
	return finalMenu.draft, finalMenu.confirmed, nil
}

// modeTexts holds the texts of the main menu that differ between the modes.
type modeTexts struct {
	title              string
	introduction       string // shown below the title; may be empty
	confirmLabel       string
	confirmDescription string
	cancelDescription  string
}

// texts returns the main menu texts for a mode.
func (mode Mode) texts() modeTexts {
	switch mode {
	case ModeEdit:
		return modeTexts{
			title:        "Change the settings of a box",
			confirmLabel: "Save and rebuild",
			confirmDescription: "Saves the settings and builds the box again with them. " +
				WhatBuildingAgainKeeps + " " + container.NetworkReminder,
			cancelDescription: "Leaves without changing the box.",
		}
	case ModeSetup:
		return modeTexts{
			title:        "Default settings for new boxes",
			introduction: "Choose once how new boxes start. Each box can still be set up differently.",
			confirmLabel: "Save defaults",
			confirmDescription: "Saves these values as the starting point for every new box. To change " +
				"them later, run `aibox setup` again. Whatever you choose here, every box can reach " +
				"the internet and your local network; aibox cannot restrict that yet.",
			cancelDescription: "Leaves without saving.",
		}
	default:
		return modeTexts{
			title:              "Create a new box",
			confirmLabel:       "Create box",
			confirmDescription: "Creates the box with the settings shown above. " + container.NetworkReminder,
			cancelDescription:  "Leaves without creating a box.",
		}
	}
}
