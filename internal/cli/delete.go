package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/spf13/cobra"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/podman"
)

// deleteOptions are the flags of `aibox delete`.
type deleteOptions struct {
	skipConfirmation   bool // --yes
	deleteSharedFolder bool // --delete-shared-folder
}

func newDeleteCommand(app *App) *cobra.Command {
	var options deleteOptions

	command := &cobra.Command{
		Use:     "delete [name]",
		Aliases: []string{"rm"},
		Short:   "Delete a box and its home directory",
		Long: "Delete a box: its container, its image and the home directory inside it. The shared\n" +
			"folder on your host computer is kept unless you ask for its deletion.",
		Args:              atMostOneBoxName,
		ValidArgsFunction: app.completeBoxNames,
		RunE: app.withBoxName("Which box do you want to delete?", func(name string) error {
			return app.delete(name, options)
		}),
	}
	command.Flags().BoolVarP(&options.skipConfirmation, "yes", "y", false,
		"delete without asking")
	command.Flags().BoolVar(&options.deleteSharedFolder, "delete-shared-folder", false,
		"also delete the shared folder on your host computer")
	return command
}

func (app *App) delete(name string, options deleteOptions) error {
	savedBox, err := app.Store.LoadBox(name)
	if err != nil {
		return app.deleteDamagedBox(name, options, err)
	}
	// From here on the shared folder is named by where it really is, so that the
	// question, the checks and the deletion all mean the same place.
	savedBox.SharedFolder = box.SharedFolderOnDisk(savedBox, app.Host)

	if !options.skipConfirmation {
		state, err := app.Podman.ContainerState(savedBox.ContainerName())
		if err != nil {
			return err
		}
		confirmed, err := app.confirm(deletionQuestion(savedBox, state, options))
		if err != nil {
			return err
		}
		if !confirmed {
			app.say("Nothing was deleted.")
			return nil
		}
	}

	if err := app.deleteEverythingButTheSharedFolder(savedBox); err != nil {
		return err
	}
	app.say("Box %q was deleted.", name)

	if !options.deleteSharedFolder {
		app.say("Its shared folder was kept: %s", savedBox.SharedFolder)
		return nil
	}
	return app.deleteSharedFolder(savedBox)
}

// deleteEverythingButTheSharedFolder removes the podman objects and the saved
// settings of a box. Only the name of the box is used, so this also works for a
// box whose other settings could not be read.
func (app *App) deleteEverythingButTheSharedFolder(boxToDelete box.Box) error {
	// The container goes first, because podman refuses to remove a volume or an
	// image that a container still uses.
	if err := app.Podman.RemoveContainer(boxToDelete.ContainerName()); err != nil {
		return err
	}
	if err := app.Podman.RemoveVolume(boxToDelete.HomeVolumeName()); err != nil {
		return err
	}
	if err := app.Podman.RemoveImage(boxToDelete.ImageName()); err != nil {
		// Podman keeps an image that something else still uses: another image
		// built on top of it, or what a build that was stopped with ctrl+c left
		// behind. Stopping here would leave a box without container and without
		// home directory, shown as "not built", and its shared folder undeleted.
		// The image only takes disk space, so the box is deleted all the same.
		app.note("the image of box %q could not be removed yet, because podman still uses it (%s). It takes disk "+
			"space but does nothing. `podman ps --all --external` shows the container that still uses it, "+
			"for example one that a build stopped with ctrl+c left behind; `podman rm --force <container id>` "+
			"removes it. Then this removes the image:\n\n    podman rmi %s",
			boxToDelete.Name, podmansOwnMessage(err), boxToDelete.ImageName())
	}
	return app.Store.DeleteBox(boxToDelete.Name)
}

// podmansOwnMessage returns what podman said about a failed command, without the
// command line that aibox ran, or the whole error when podman said nothing.
func podmansOwnMessage(err error) string {
	var commandError *podman.CommandError
	if errors.As(err, &commandError) && commandError.Message != "" {
		return commandError.Message
	}
	return err.Error()
}

// deleteDamagedBox deletes a box whose settings cannot be read, so that a damaged
// box.toml does not leave a box behind that aibox can neither use nor remove. The
// podman objects are found by the name of the box alone. The shared folder is only
// written in the unreadable settings, so it is left alone.
//
// loadError is the reason why the settings could not be read. It is returned as
// it is when there is no such box at all.
func (app *App) deleteDamagedBox(name string, options deleteOptions, loadError error) error {
	if box.ValidateName(name) != nil || !app.Store.BoxExists(name) {
		return loadError
	}
	app.say("The settings of box %q cannot be read: %v", name, loadError)

	if !options.skipConfirmation {
		confirmed, err := app.confirm(fmt.Sprintf(
			"Delete what is left of box %q? Its home directory inside the box will be lost.", name))
		if err != nil {
			return err
		}
		if !confirmed {
			app.say("Nothing was deleted.")
			return nil
		}
	}

	if err := app.deleteEverythingButTheSharedFolder(box.Box{Name: name}); err != nil {
		return err
	}
	app.say("Box %q was deleted. Its shared folder, wherever it is, was not touched.", name)
	return nil
}

func deletionQuestion(savedBox box.Box, state podman.ContainerState, options deleteOptions) string {
	question := fmt.Sprintf("Delete box %q? Its home directory inside the box will be lost.", savedBox.Name)
	if state == podman.ContainerRunning {
		question = fmt.Sprintf("Box %q is running; it will be stopped, and every program in it ends. ", savedBox.Name) +
			"Delete it? Its home directory inside the box will be lost."
	}
	if options.deleteSharedFolder {
		return question + fmt.Sprintf(" The shared folder %s will be deleted too.", savedBox.SharedFolder)
	}
	return question + fmt.Sprintf(" The shared folder %s is kept.", savedBox.SharedFolder)
}

// deleteSharedFolder removes the shared folder of a deleted box from the host.
func (app *App) deleteSharedFolder(deletedBox box.Box) error {
	sharedFolder := deletedBox.SharedFolder

	// box.toml can be edited by hand. Checking the folder again makes sure that a
	// wrong path in that file can never delete a home directory or a system folder.
	// The path was resolved in delete, so a link on the way cannot hide such a folder.
	if err := box.Validate(deletedBox, app.Host); err != nil {
		return fmt.Errorf("the shared folder %q was not deleted, because the saved settings of the box "+
			"do not pass aibox's checks; delete the folder yourself if you no longer need it:\n%w", sharedFolder, err)
	}
	// Another box may use the same folder, or one inside it, when its box.toml was
	// changed by hand. Its files must survive.
	if err := box.SharedFolderConflict(deletedBox, app.loadBoxes()); err != nil {
		return fmt.Errorf("the shared folder %q was not deleted, because another box still uses it:\n%w", sharedFolder, err)
	}

	// When the folder is a symbolic link, RemoveAll removes the link and leaves
	// the folder it points to untouched.
	if err := os.RemoveAll(sharedFolder); err != nil {
		// Files that root created inside the box belong to an id that only exists
		// in podman's user namespace. `podman unshare` runs a command inside it.
		// The user copies this command, so the folder is quoted: without quotes a
		// path with a space would name two other folders.
		if !errors.Is(err, fs.ErrPermission) {
			return fmt.Errorf("deleting the shared folder: %w", err)
		}
		// The path is named in the command only. In the sentence it would be
		// wrapped at a space in it and read like two paths.
		return fmt.Errorf("the shared folder could not be deleted completely: some files in it were created "+
			"as root inside the box, and your user cannot delete those directly. This removes them:\n\n"+
			"    podman unshare rm -rf %s", podman.ShellQuoted(sharedFolder))
	}
	app.say("Its shared folder was deleted: %s", sharedFolder)
	return nil
}
