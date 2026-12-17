package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/podman"
	"github.com/marwyg/aibox/internal/wizard"
)

// createOptions are the arguments and flags of `aibox create`.
type createOptions struct {
	name         string // may be empty; the settings menu then asks for it
	skipWizard   bool   // --yes
	settingsFile string // --from
}

func newCreateCommand(app *App) *cobra.Command {
	var options createOptions

	command := &cobra.Command{
		Use:   "create [name]",
		Short: "Create a new box",
		Long: "Create a new box. A menu shows every setting with its current value; change what you\n" +
			"want and confirm. The first time, aibox asks you to choose your defaults.\n\n" +
			"With --yes the box is created with your defaults, without the menu. To change some of\n" +
			"them for this box, add --from with a file in the format of box.toml, for example one\n" +
			"that only contains the line\n\n" +
			"    display = \"off\"\n\n" +
			"Settings that the file leaves out come from your defaults. The box.toml of a box is in\n" +
			"~/.local/share/aibox/boxes/<name>/; docs/MANUAL.md lists every setting.",
		Args: atMostOneBoxName,
		RunE: func(_ *cobra.Command, arguments []string) error {
			if len(arguments) == 1 {
				options.name = arguments[0]
			}
			return app.create(options)
		},
	}
	command.Flags().BoolVarP(&options.skipWizard, "yes", "y", false,
		"create the box without showing the menu")
	command.Flags().StringVar(&options.settingsFile, "from", "",
		"take the settings from this file, for example the box.toml of another box; "+
			"the new box still gets its own shared folder and ports")
	return command
}

func (app *App) create(options createOptions) error {
	draft, err := app.draftForNewBox(options)
	if err != nil {
		return err
	}

	if !options.skipWizard {
		var confirmed bool
		draft, confirmed, err = app.askForBoxSettings(draft)
		if err != nil {
			return err
		}
		if !confirmed {
			app.say("Nothing was created.")
			return nil
		}
	}

	// From draft to box: resolve, check, and pick the ports last (see package box).
	newBox := box.Resolve(draft, app.Host)
	if err := app.checkNewBox(newBox); err != nil {
		return err
	}
	newBox, err = app.pickPorts(newBox, nil)
	if err != nil {
		return err
	}

	// The settings are saved before the build, so that a failed build can be
	// repeated with `aibox rebuild` instead of going through the menu again.
	if err := app.saveBox(newBox); err != nil {
		return err
	}
	if err := app.buildBox(newBox, buildWithCache); err != nil {
		if stoppedByTheUser(err) {
			return fmt.Errorf("%w\n\nThe settings of the box are saved, but the box is not built. To build it, "+
				"run `aibox rebuild %s`. To remove it, run `aibox delete %s`", err, newBox.Name, newBox.Name)
		}
		if failedBecauseOfASetting(err) {
			return fmt.Errorf("%w\n\nThe settings of the box are saved. To remove the box instead, run `aibox delete %s`",
				err, newBox.Name)
		}
		return fmt.Errorf("%w\n\nThe settings of the box are saved. To change them and build again, run `aibox edit %s`. "+
			"To build again with the same settings, run `aibox rebuild %s`. To remove the box, run `aibox delete %s`",
			err, newBox.Name, newBox.Name, newBox.Name)
	}

	// What the user needs next comes last, where it stays on the screen.
	app.sayWhatTheBoxCanReach(newBox)
	app.say("\nBox %q is ready.", newBox.Name)
	app.say("  Enter it with:    aibox enter %s", newBox.Name)
	app.say("  Shared folder:    %s  (inside the box: %s)", newBox.SharedFolder, newBox.SharedFolderInBoxForUser())
	app.say("  Forwarded ports:  %s", describePorts(newBox))
	if titles := app.agentTitles(newBox); titles != "" {
		app.say("  AI agents:        %s (installed when the box first starts)", titles)
	}
	return nil
}

// checkNewBox makes sure that a new box can be created: its settings are valid,
// and it does not collide with another box or with anything else in podman.
func (app *App) checkNewBox(newBox box.Box) error {
	if err := box.Validate(newBox, app.Host); err != nil {
		return fmt.Errorf("the box cannot be created with these settings:\n%w", err)
	}
	if app.Store.BoxExists(newBox.Name) {
		return box.NameTakenError(newBox.Name)
	}
	if err := box.SharedFolderConflict(newBox, app.loadBoxes()); err != nil {
		return err
	}
	return app.checkPodmanNamesAreFree(newBox)
}

// checkPodmanNamesAreFree refuses to create a box when podman already has a
// container or a volume under the names the box would use. They cannot belong to a
// box, because no box of this name is saved. Building the box would replace that
// container and would use that volume, with whatever is in it, as home directory.
func (app *App) checkPodmanNamesAreFree(newBox box.Box) error {
	state, err := app.Podman.ContainerState(newBox.ContainerName())
	if err != nil {
		return err
	}
	if state != podman.ContainerMissing {
		return fmt.Errorf("podman already has a container named %q that does not belong to a box; "+
			"choose another name for the box, or remove that container with `podman rm %s`",
			newBox.ContainerName(), newBox.ContainerName())
	}

	volumeExists, err := app.Podman.VolumeExists(newBox.HomeVolumeName())
	if err != nil {
		return err
	}
	if volumeExists {
		return fmt.Errorf("podman already has a volume named %q that does not belong to a box; "+
			"choose another name for the box, or remove that volume with `podman volume rm %s`",
			newBox.HomeVolumeName(), newBox.HomeVolumeName())
	}
	return nil
}

// draftForNewBox returns the draft a new box starts from: the user's defaults,
// changed by the settings file given with --from, if there is one.
func (app *App) draftForNewBox(options createOptions) (box.Box, error) {
	if options.settingsFile != "" {
		// A file that cannot be used is refused before anything else happens:
		// before the user is told about defaults, or asked to choose them, for a
		// box that will not be made.
		if _, err := box.ReadSettingsFile(options.settingsFile, box.Box{}); err != nil {
			return box.Box{}, err
		}
	}
	draft, err := app.loadOrChooseDefaults(options.skipWizard)
	if err != nil {
		return box.Box{}, err
	}
	// Defaults describe every new box, so a name in that file means nothing.
	draft.Name = ""

	if options.settingsFile != "" {
		sharedFolderOfDefaults := draft.SharedFolder
		draft, err = box.ReadSettingsFile(options.settingsFile, draft)
		if err != nil {
			return box.Box{}, err
		}
		// A settings file is usually the box.toml of another box. The shared folder
		// written there belongs to that box, so the new box gets its own from the
		// defaults. This also means that a file from somewhere else cannot decide
		// which folder of this computer a box may see.
		draft.SharedFolder = sharedFolderOfDefaults
	}
	if options.name != "" {
		draft.Name = options.name
	}

	// Ports written in either file belong to another box or to nobody. A new box
	// always gets ports that are free now.
	draft.FirstPort = 0
	return draft, nil
}

// loadOrChooseDefaults returns the user's defaults. A user who has none yet is
// asked to choose them first, in the settings menu, and they are saved: the
// defaults decide how isolated every later box is. With --yes nobody can be
// asked, so aibox's recommended defaults are used for this one box and nothing is
// saved.
func (app *App) loadOrChooseDefaults(skipWizard bool) (box.Box, error) {
	defaults, found, err := app.Store.LoadDefaults(app.Host)
	if err != nil {
		return box.Box{}, err
	}
	if found {
		// Every new box starts from this file, so a misspelled line in it matters.
		app.noteUnknownSettings(app.Store.DefaultsPath(), "your defaults")
		return defaults, nil
	}

	if skipWizard {
		app.sayWrapped("You have not chosen your defaults yet, so this box uses the defaults aibox recommends " +
			"for your host computer. Run `aibox setup` to choose your own.")
		return box.RecommendedDefaults(app.Host), nil
	}

	defaults, confirmed, err := app.chooseAndSaveDefaults(box.RecommendedDefaults(app.Host))
	if err != nil {
		return box.Box{}, err
	}
	if !confirmed {
		return box.Box{}, errors.New("aibox needs your defaults before it can create your first box; " +
			"run `aibox create` again when you are ready")
	}
	return defaults, nil
}

// askForBoxSettings shows the menu for a new box and returns the draft as the
// user changed it.
func (app *App) askForBoxSettings(draft box.Box) (changedDraft box.Box, confirmed bool, err error) {
	changedDraft, confirmed, err = app.showMenu(wizard.Options{
		Mode:          wizard.ModeCreate,
		Draft:         draft,
		Host:          app.Host,
		ExistingNames: app.boxNames(),
		OtherBoxes:    app.loadBoxes(),
		Agents:        app.Agents,
	})
	if errors.Is(err, wizard.ErrNoTerminal) {
		return box.Box{}, false, fmt.Errorf("%w; to create a box without the menu, add --yes", err)
	}
	if err != nil {
		return box.Box{}, false, err
	}
	return changedDraft, confirmed, nil
}
