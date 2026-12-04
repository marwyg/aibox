package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/marwyg/aibox/internal/podman"
)

func newStopCommand(app *App) *cobra.Command {
	var stopAll bool
	isRunning := func(state podman.ContainerState) bool { return state == podman.ContainerRunning }
	stopOne := app.withBoxNamePreferring("Which box do you want to stop?",
		listPreference{
			prefer:       isRunning,
			needsNothing: func(state podman.ContainerState) bool { return !isRunning(state) },
			nothingToDo:  "No box is running.",
		},
		func(name string) error {
			return app.stop(name)
		})

	command := &cobra.Command{
		Use:   "stop [name]",
		Short: "Stop a box, or with --all every running box",
		Long: "Stop a box. Every program in it ends. The home directory, the shared folder and\n" +
			"installed packages are kept. With --all, every box that is running is stopped.",
		Args:              atMostOneBoxName,
		ValidArgsFunction: app.completeBoxNames,
		RunE: func(command *cobra.Command, arguments []string) error {
			if !stopAll {
				return stopOne(command, arguments)
			}
			if len(arguments) > 0 {
				return fmt.Errorf("give either the name of a box or --all, not both")
			}
			return app.stopAll()
		},
	}
	command.Flags().BoolVar(&stopAll, "all", false, "stop every box that is running")
	return command
}

// stopAll stops every box that is running. A box that cannot be stopped does not
// keep the others running: they are stopped first, and the problems are reported
// together at the end.
func (app *App) stopAll() error {
	boxes := app.loadBoxes()
	states, err := app.Podman.ContainerStates()
	if err != nil {
		return err
	}

	var stopped, notStopped []string
	var problems []error
	for _, savedBox := range boxes {
		if states[savedBox.ContainerName()] != podman.ContainerRunning {
			continue
		}
		if err := app.Podman.StopContainer(savedBox.ContainerName()); err != nil {
			notStopped = append(notStopped, savedBox.Name)
			problems = append(problems, fmt.Errorf("box %q: %w", savedBox.Name, err))
			continue
		}
		stopped = append(stopped, savedBox.Name)
		app.say("Box %q is stopped.", savedBox.Name)
	}

	// A summary in plain words, so that the log can be read without knowing podman.
	switch {
	case len(stopped)+len(notStopped) == 0:
		app.Activity.Record("no box was running")
		app.say("No box is running.")
	case len(notStopped) == 0:
		app.Activity.Record("stopped every running box: %s", strings.Join(stopped, ", "))
	case len(stopped) == 0:
		app.Activity.Record("could not stop: %s", strings.Join(notStopped, ", "))
	default:
		app.Activity.Record("stopped: %s; could not stop: %s", strings.Join(stopped, ", "), strings.Join(notStopped, ", "))
	}
	if len(problems) > 0 {
		return fmt.Errorf("not every box could be stopped:\n%w", errors.Join(problems...))
	}
	return nil
}

func (app *App) stop(name string) error {
	savedBox, err := app.Store.LoadBox(name)
	if err != nil {
		return err
	}

	state, err := app.Podman.ContainerState(savedBox.ContainerName())
	if err != nil {
		return err
	}
	if state == podman.ContainerRunning {
		if err := app.Podman.StopContainer(savedBox.ContainerName()); err != nil {
			return err
		}
	}
	app.say("Box %q is stopped.", name)
	return nil
}
