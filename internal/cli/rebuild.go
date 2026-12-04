package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/podman"
	"github.com/marwyg/aibox/internal/wizard"
)

func newRebuildCommand(app *App) *cobra.Command {
	var skipConfirmation bool
	command := &cobra.Command{
		Use:   "rebuild [name]",
		Short: "Build a box again from its settings",
		Long: "Build a box again from its settings, with the current versions of all packages. The home\n" +
			"directory and the shared folder are kept. Everything else in the box is built anew:\n" +
			"packages installed by hand, changed system files and the data of services are lost.\n" +
			"A running box is stopped, which ends every program in it; aibox asks first.",
		Args:              atMostOneBoxName,
		ValidArgsFunction: app.completeBoxNames,
		RunE: app.withBoxName("Which box do you want to rebuild?", func(name string) error {
			return app.rebuild(name, skipConfirmation)
		}),
	}
	command.Flags().BoolVarP(&skipConfirmation, "yes", "y", false,
		"rebuild a running box without asking")
	return command
}

func (app *App) rebuild(name string, skipConfirmation bool) error {
	savedBox, err := app.Store.LoadBox(name)
	if err != nil {
		return err
	}

	// Rebuilding is what a user does after changing box.toml by hand.
	app.noteUnknownSettings(app.Store.BoxSettingsPath(name), fmt.Sprintf("box %q", name))
	savedBox, err = app.withRealSharedFolder(savedBox)
	if err != nil {
		return err
	}
	if err := box.SharedFolderConflict(savedBox, app.loadBoxes()); err != nil {
		return err
	}

	// Said before the question and the build, for every box, running or not: this
	// is the last moment to move something into the home directory or the package list.
	app.sayWrapped("%s", wizard.WhatBuildingAgainKeeps)

	// Building replaces the container, and with it everything that runs in the
	// box: a shell, a server, an AI agent in the middle of its work. Like delete,
	// rebuild therefore asks before it does that to a running box.
	state, err := app.Podman.ContainerState(savedBox.ContainerName())
	if err != nil {
		return err
	}
	if !skipConfirmation {
		if state == podman.ContainerRunning {
			confirmed, err := app.confirm(fmt.Sprintf(
				"Box %q is running; it will be stopped, and every program in it ends. Rebuild it?", name))
			if err != nil {
				return err
			}
			if !confirmed {
				app.say("Nothing was changed.")
				return nil
			}
		}
	}

	if app.needsNewPorts(savedBox, state) {
		previousPorts := savedBox.PortRange()
		savedBox, err = app.pickPorts(savedBox, nil)
		if err != nil {
			return err
		}
		if err := app.saveBox(savedBox); err != nil {
			return err
		}
		if previousPorts == "" {
			app.say("Box %q got new forwarded ports: %s", name, describePorts(savedBox))
		} else {
			// Whatever the user opened at the old ports is at the new ones now.
			app.say("Box %q got new forwarded ports: %s (instead of %s)", name, describePorts(savedBox), previousPorts)
		}
	}

	if err := app.buildBox(savedBox, buildFromScratch); err != nil {
		if stoppedByTheUser(err) {
			return fmt.Errorf("%w\n\nThe box itself was not changed. To build it, run `aibox rebuild %s` again", err, name)
		}
		return err
	}
	app.sayWhatTheBoxCanReach(savedBox)
	// Building replaces the container, so the box is stopped now, even if it was running.
	app.say("")
	app.sayWrapped("Box %q was rebuilt. It is stopped now; `aibox enter %s` starts it.", name, name)
	return nil
}

// withRealSharedFolder checks the saved settings of a box, with its shared folder
// at its real location.
//
// box.toml can be changed by hand, and the folder written there may lead through
// a symbolic link, also one that a program in the box created inside its shared
// folder. Podman follows links, so the checks have to look at the place the link
// leads to, as they do when a box is created. The real location is saved, so that
// every later command means the same folder.
func (app *App) withRealSharedFolder(savedBox box.Box) (box.Box, error) {
	writtenFolder := savedBox.SharedFolder
	// Only the folder is resolved: a box keeps the user it was created with.
	savedBox.SharedFolder = box.Resolve(savedBox, app.Host).SharedFolder

	if err := box.Validate(savedBox, app.Host); err != nil {
		if savedBox.SharedFolder != writtenFolder {
			err = fmt.Errorf("%w\n(its settings say %q, %s)", err, writtenFolder, howItIsTheSamePlace(writtenFolder))
		}
		return box.Box{}, fmt.Errorf("the saved settings of box %q cannot be used; correct them with `aibox edit %s`:\n%w",
			savedBox.Name, savedBox.Name, err)
	}
	if savedBox.SharedFolder == writtenFolder {
		return savedBox, nil
	}
	if err := app.saveBox(savedBox); err != nil {
		return box.Box{}, err
	}
	app.sayWrapped("The shared folder of box %q is %s; its settings said %s, %s.",
		savedBox.Name, savedBox.SharedFolder, writtenFolder, howItIsTheSamePlace(writtenFolder))
	return savedBox, nil
}

// howItIsTheSamePlace says why a folder as it is written in the settings and its
// real location are one folder: "~" stands for the home directory, and everything
// else that Resolve changes is a symbolic link on the way.
func howItIsTheSamePlace(writtenFolder string) string {
	if strings.HasPrefix(writtenFolder, "~") {
		return "which is the same place"
	}
	return "which leads there through a symbolic link"
}

// needsNewPorts reports whether the saved ports of a box cannot be used as they
// are. That happens when box.toml was changed by hand: the box wants ports but has
// none picked, or its ports overlap with those of another box. It also happens
// when another program on the host has taken one of the ports since: the box
// then cannot start, and building it again is the way to give it ports that work.
func (app *App) needsNewPorts(savedBox box.Box, state podman.ContainerState) bool {
	if savedBox.PortCount > 0 && savedBox.FirstPort == 0 {
		return true
	}
	// A running box holds its ports itself, so they only look taken.
	if state != podman.ContainerRunning && len(app.portsHeldByOtherPrograms(savedBox)) > 0 {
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
