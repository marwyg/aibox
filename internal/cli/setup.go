package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/wizard"
)

func newSetupCommand(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Choose your defaults for new boxes",
		Long: "Choose the settings that every new box starts with. Existing boxes are not changed;\n" +
			"use `aibox edit` for those.",
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return app.setup()
		},
	}
}

func (app *App) setup() error {
	defaults, found, err := app.Store.LoadDefaults(app.Host)
	if err != nil {
		return err
	}
	if !found {
		defaults = box.RecommendedDefaults(app.Host)
	} else {
		app.noteUnknownSettings(app.Store.DefaultsPath(), "your defaults")
	}

	_, confirmed, err := app.chooseAndSaveDefaults(defaults)
	if err != nil {
		return err
	}
	if !confirmed {
		app.say("Your defaults were not changed.")
	}
	return nil
}

// chooseAndSaveDefaults shows the menu for the user's defaults, starting from the
// given values, and saves the result when the user confirms. `aibox create` uses
// it too, for a user who has no defaults yet.
func (app *App) chooseAndSaveDefaults(startingValues box.Box) (defaults box.Box, confirmed bool, err error) {
	defaults, confirmed, err = app.showMenu(wizard.Options{
		Mode:   wizard.ModeSetup,
		Draft:  startingValues,
		Host:   app.Host,
		Agents: app.Agents,
	})
	if errors.Is(err, wizard.ErrNoTerminal) {
		return box.Box{}, false, fmt.Errorf("%w; run `aibox setup` in a terminal to choose your defaults, "+
			"or use `aibox create --yes`, which uses your saved defaults, or those aibox recommends when you have none", err)
	}
	if err != nil {
		return box.Box{}, false, err
	}
	if !confirmed {
		return box.Box{}, false, nil
	}

	if err := app.saveDefaults(defaults); err != nil {
		return box.Box{}, false, err
	}
	app.say("Your defaults are saved in %s.", app.Store.DefaultsPath())
	return defaults, true, nil
}
