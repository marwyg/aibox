package cli

import (
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"aibox/internal/box"
)

func newRebuildCommand(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "rebuild [name]",
		Short: "Build a box again from its settings",
		Long: "Build a box again from its settings, with the current versions of all packages. The home\n" +
			"directory and shared folder are kept, packages that were installed by hand inside the box\n" +
			"are lost.",
		Args:              atMostOneBoxName,
		ValidArgsFunction: app.completeBoxNames,
		RunE: app.withBoxName("Which box do you want to rebuild?", func(name string) error {
			return app.rebuild(name)
		}),
	}
}

func (app *App) rebuild(name string) error {
	savedBox, err := app.Store.LoadBox(name)
	if err != nil {
		return err
	}
	if err := box.Validate(savedBox, app.Host); err != nil {
		return fmt.Errorf("the saved settings of box %q cannot be used; correct them with `aibox edit %s`:\n%w", name, name, err)
	}
	if err := box.SharedFolderConflict(savedBox, app.loadBoxes()); err != nil {
		return err
	}

	if app.needsNewPorts(savedBox) {
		savedBox, err = app.pickPorts(savedBox, nil)
		if err != nil {
			return err
		}
		if err := app.saveBox(savedBox); err != nil {
			return err
		}
		app.say("Box %q got new forwarded ports: %s", name, describePorts(savedBox))
	}

	if err := app.buildBox(savedBox, buildFromScratch); err != nil {
		return err
	}
	// Building replaces the container, so the box is stopped now, even if it was running.
	app.sayWrapped("\nBox %q was rebuilt. It is stopped now; `aibox enter %s` starts it.", name, name)
	app.sayWhatTheBoxCanReach(savedBox)
	return nil
}

// needsNewPorts reports whether the saved ports of a box cannot be used as they
// are. That happens when box.toml was changed by hand: the box wants ports but has
// none picked, or its ports overlap with those of another box.
func (app *App) needsNewPorts(savedBox box.Box) bool {
	if savedBox.PortCount > 0 && savedBox.FirstPort == 0 {
		return true
	}
	portsOfOthers := app.portsOfOtherBoxes(savedBox.Name)
	for _, port := range savedBox.ForwardedPorts() {
		if slices.Contains(portsOfOthers, port) {
			return true
		}
	}
	return false
}
