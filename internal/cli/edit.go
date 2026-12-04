package cli

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/spf13/cobra"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/podman"
	"github.com/marwyg/aibox/internal/wizard"
)

func newEditCommand(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "edit [name]",
		Short: "Change the settings of a box and rebuild it",
		Long: "Change the settings of a box in the menu. The box is then built again: its home directory\n" +
			"and shared folder are kept. Everything else in the box is built anew: packages installed\n" +
			"by hand, changed system files and the data of services are lost.\n" +
			"A running box is stopped by this, which ends every program in it; the menu says so.",
		Args:              atMostOneBoxName,
		ValidArgsFunction: app.completeBoxNames,
		RunE: app.withBoxName("Which box do you want to change?", func(name string) error {
			return app.edit(name)
		}),
	}
}

func (app *App) edit(name string) error {
	savedBox, err := app.Store.LoadBox(name)
	if err != nil {
		return err
	}
	// Saving the changed box writes the file anew, without what aibox ignored.
	app.noteUnknownSettings(app.Store.BoxSettingsPath(name), fmt.Sprintf("box %q", name))

	// Building replaces the container. For a running box the menu says so where
	// the user confirms, before anything is lost.
	state, err := app.Podman.ContainerState(savedBox.ContainerName())
	if err != nil {
		return err
	}

	changedDraft, confirmed, err := app.showMenu(wizard.Options{
		Mode:         wizard.ModeEdit,
		BoxIsRunning: state == podman.ContainerRunning,
		// The menu works on drafts (see package box). A saved box is a draft in
		// which nothing is unfinished, so it can be passed as it is. What comes
		// back is a draft again: the user may have typed "~" into the shared folder.
		Draft:      savedBox,
		Host:       app.Host,
		OtherBoxes: app.loadBoxes(),
		Agents:     app.Agents,
	})
	if errors.Is(err, wizard.ErrNoTerminal) {
		return fmt.Errorf("%w; to change a box without the menu, change its settings in %s and run `aibox rebuild %s`",
			err, app.Store.BoxSettingsPath(name), name)
	}
	if err != nil {
		return err
	}
	if !confirmed {
		app.say("Nothing was changed.")
		return nil
	}

	changedBox := box.Resolve(changedDraft, app.Host)
	if err := app.checkChangedBox(changedBox, savedBox); err != nil {
		return err
	}

	if changedBox.PortCount == savedBox.PortCount {
		// The same number of ports means the same ports, whatever happened in the menu.
		changedBox.FirstPort = savedBox.FirstPort
	} else {
		changedBox, err = app.pickPorts(changedBox, savedBox.ForwardedPorts())
		if err != nil {
			return err
		}
	}

	if reflect.DeepEqual(changedBox, savedBox) {
		found, err := app.Podman.Container(savedBox.ContainerName())
		if err != nil {
			return err
		}
		if !builtWithOtherSettings(savedBox, found) {
			app.say("Nothing was changed.")
			return nil
		}
		// An earlier build with these settings failed or was stopped. The user
		// confirmed them again, so this time they are built.
		app.sayWrapped("The settings were not changed, but box %q was not built with them yet. Building it now.", name)
	} else if err := app.saveBox(changedBox); err != nil {
		return err
	}
	if err := app.buildBox(changedBox, buildWithCache); err != nil {
		if stoppedByTheUser(err) {
			return fmt.Errorf("%w\n\nThe new settings are saved, but the box itself was not changed: it keeps its "+
				"previous settings, also for what it can reach, until a build finishes. To build it "+
				"with the new settings, run `aibox rebuild %s`. To change the settings back, run `aibox edit %s`",
				err, name, name)
		}
		if failedBecauseOfASetting(err) {
			return fmt.Errorf("%w\n\nThe new settings are saved, but the box itself was not changed: it keeps its "+
				"previous settings, also for what it can reach, until a build succeeds", err)
		}
		return fmt.Errorf("%w\n\nThe new settings are saved, but the box itself was not changed: it keeps its "+
			"previous settings, also for what it can reach, until a build succeeds. To change the settings and "+
			"build again, run `aibox edit %s`. To build again with the same settings, run `aibox rebuild %s`",
			err, name, name)
	}

	app.sayWhatTheBoxCanReach(changedBox)
	// Building replaces the container, so the box is stopped now, even if it was running.
	app.say("")
	app.sayWrapped("Box %q was rebuilt with the new settings. It is stopped now; `aibox enter %s` starts it.",
		name, name)
	app.say("Forwarded ports: %s", describePorts(changedBox))
	if changedBox.SharedFolder != savedBox.SharedFolder {
		app.say("The previous shared folder %s was left as it is.", savedBox.SharedFolder)
	}
	return nil
}

// checkChangedBox makes sure that the changed settings of a box can be used.
// savedBox is the box as it was before the change.
func (app *App) checkChangedBox(changedBox, savedBox box.Box) error {
	// The menu locks these two settings. They are checked here as well, because
	// saving a box under another name would leave two boxes with the same ports
	// and folder, and another user name would not find the files of the home directory.
	if changedBox.Name != savedBox.Name || changedBox.User != savedBox.User {
		return fmt.Errorf("the name and the user of a box cannot be changed after it was created; "+
			"create a new box instead (box %q, user %q)", savedBox.Name, savedBox.User)
	}
	if err := box.Validate(changedBox, app.Host); err != nil {
		return fmt.Errorf("the box cannot be changed to these settings:\n%w", err)
	}
	return box.SharedFolderConflict(changedBox, app.loadBoxes())
}
