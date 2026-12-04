package cli

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/host"
	"github.com/marwyg/aibox/internal/podman"
	"github.com/marwyg/aibox/internal/wizard"
)

// This file connects the commands to the activity log (see package activitylog)
// and to --verbose. What is recorded: the command line, the computer, the menu and
// its outcome, saved settings, questions and answers, notes, every podman command
// with its result, and how the command ended.

// Execute runs the aibox command line given by arguments (without the program
// name) and records it in the activity log.
func (app *App) Execute(arguments []string) error {
	if IsCompletion(arguments) {
		root := NewRootCommand(app)
		root.SetArgs(arguments)
		return root.Execute()
	}

	commandLine := podman.Invocation{Arguments: arguments}.CommandLine()
	app.Activity.Record("aibox%s (version %s)", strings.TrimPrefix(commandLine, "podman"), Version)
	app.Activity.Record("host computer: %s", describeHostForLog(app.Host))

	root := NewRootCommand(app)
	root.SetArgs(arguments)
	err := root.Execute()

	if err != nil {
		app.Activity.Record("failed: %s", failureForLog(err))
	} else {
		app.Activity.Record("finished")
	}
	return err
}

// failureForLog returns the text of an error for the "failed" record. What podman
// said is left out of it: it is in the record of the podman command, a few lines
// above, where every line of it is marked as not written by aibox. Repeating it
// here without the mark would blur what the mark means.
func failureForLog(err error) string {
	text := err.Error()
	var commandError *podman.CommandError
	if errors.As(err, &commandError) && commandError.Message != "" {
		text = strings.Replace(text, commandError.Message, "(podman's message is in the record of that command, above)", 1)
	}
	return text
}

// WatchPodman returns a runner that runs podman through runner, records every
// podman command in the activity log, and shows it before it runs when the user
// asked for --verbose.
func (app *App) WatchPodman(runner podman.Runner) podman.Runner {
	return podman.WatchedRunner{
		Runner: runner,
		Starting: func(invocation podman.Invocation) {
			if app.Verbose {
				fmt.Fprintf(app.errorOutput(), "+ %s\n", invocation.CommandLine())
			}
		},
		Finished: func(invocation podman.Invocation) {
			app.Activity.Record("ran: %s\n→ %s", invocation.CommandLine(), resultForLog(invocation))
		},
	}
}

// errorOutput is where --verbose writes, so that it does not mix with output that
// the user may pass on to another program.
func (app *App) errorOutput() io.Writer {
	if app.ErrorOutput != nil {
		return app.ErrorOutput
	}
	return app.Output
}

func resultForLog(invocation podman.Invocation) string {
	result := "ok"
	var commandError *podman.CommandError
	switch {
	case errors.As(invocation.Err, &commandError):
		result = fmt.Sprintf("exit status %d", commandError.ExitCode)
	case invocation.Err != nil:
		result = invocation.Err.Error()
	}
	result += fmt.Sprintf(", %.2f s", invocation.Duration.Round(10*time.Millisecond).Seconds())
	if invocation.InputSize > 0 {
		result += fmt.Sprintf(", %d bytes given on its input (not recorded)", invocation.InputSize)
	}
	if commandError != nil && commandError.Message != "" {
		result += "\n" + quotedForLog(commandError.Message)
	}
	return result
}

// quotedForLog marks every line of a text that aibox did not write, so that it
// can be told from aibox's own records at a glance.
//
// What podman prints for a failed command, and what an installer prints, can come
// from a program in a box. The log shows such text on lines of its own. Without a
// mark, a box could print a line that reads like a record of aibox ("ran: podman
// ..."), and someone who looks through the log would take it for one.
func quotedForLog(text string) string {
	return "| " + strings.ReplaceAll(text, "\n", "\n| ")
}

// describeHostForLog sums up what aibox found out about the computer. The key file
// of the X server is only said to exist; its name holds a random part.
func describeHostForLog(hostFacts host.Host) string {
	parts := []string{fmt.Sprintf("user %s (%d)", hostFacts.Username, hostFacts.UserID)}
	if hostFacts.Desktop != "" {
		parts = append(parts, "desktop "+hostFacts.Desktop)
	}
	if hostFacts.WaylandSocket != "" {
		parts = append(parts, "Wayland "+hostFacts.WaylandSocket)
	} else {
		parts = append(parts, "no Wayland")
	}
	if hostFacts.X11Display != "" {
		key := "no key file"
		if hostFacts.XAuthorityFile != "" {
			key = "key file found"
		}
		parts = append(parts, fmt.Sprintf("X11 %s (%s)", hostFacts.X11Display, key))
	} else {
		parts = append(parts, "no X11")
	}
	if len(hostFacts.RenderDevices) > 0 {
		gpu := "GPU " + strings.Join(hostFacts.RenderDevices, " ")
		if len(hostFacts.GPUDrivers) > 0 {
			gpu += " (driver " + strings.Join(hostFacts.GPUDrivers, " ") + ")"
		}
		parts = append(parts, gpu)
	} else {
		parts = append(parts, "no GPU")
	}
	if hostFacts.NvidiaDriverLoaded {
		parts = append(parts, fmt.Sprintf("NVIDIA driver (container toolkit ready: %v)", hostFacts.NvidiaContainerToolkitReady))
	}
	if hostFacts.SELinuxEnforcing {
		parts = append(parts, "SELinux enforcing")
	} else {
		parts = append(parts, "SELinux not enforcing")
	}
	return strings.Join(parts, ", ")
}

// note tells the user about something that did not stop the command, and records it.
func (app *App) note(format string, values ...any) {
	text := fmt.Sprintf(format, values...)
	app.Activity.Record("note: %s", text)
	// Wrapped like an error: a line that starts with spaces, such as a command
	// to copy, stays in one piece.
	app.say("%s", FormatError("Note: "+text, app.Output))
}

// showMenu opens the settings menu and records how it ended.
func (app *App) showMenu(options wizard.Options) (changedDraft box.Box, confirmed bool, err error) {
	app.Activity.Record("menu opened to %s", options.Mode)
	changedDraft, confirmed, err = app.RunWizard(options)
	switch {
	case err != nil:
		app.Activity.Record("menu failed: %v", err)
	case confirmed:
		app.Activity.Record("menu confirmed")
	default:
		app.Activity.Record("menu cancelled")
	}
	return changedDraft, confirmed, err
}

// saveBox saves the settings of a box and records them: all of them for a new
// box, only what changed for a box that existed before.
func (app *App) saveBox(settings box.Box) error {
	before, err := app.Store.LoadBox(settings.Name)
	existed := err == nil
	if err := app.Store.SaveBox(settings); err != nil {
		return err
	}
	if existed {
		app.Activity.Record("saved changed settings of box %q:\n%s", settings.Name,
			strings.Join(settingsChanges(before, settings), "\n"))
	} else {
		app.Activity.Record("saved the settings of new box %q:\n%s", settings.Name, settingsForLog(settings))
	}
	return nil
}

// saveDefaults saves the user's defaults and records them.
func (app *App) saveDefaults(defaults box.Box) error {
	if err := app.Store.SaveDefaults(defaults); err != nil {
		return err
	}
	app.Activity.Record("saved the defaults:\n%s", settingsForLog(defaults))
	return nil
}

// settingsForLog writes settings the way box.toml does, with the packages on one line.
func settingsForLog(settings box.Box) string {
	content, err := toml.Marshal(settings)
	if err != nil {
		return fmt.Sprintf("%+v", settings)
	}
	return string(content)
}

// settingsChanges lists each setting that differs between two versions of a box,
// one line each, named as in box.toml. For the packages it lists which were added
// and which removed.
func settingsChanges(before, after box.Box) []string {
	var changes []string
	beforeValue, afterValue := reflect.ValueOf(before), reflect.ValueOf(after)
	for index := range beforeValue.NumField() {
		field := beforeValue.Type().Field(index)
		name, _, _ := strings.Cut(field.Tag.Get("toml"), ",")
		old, new := beforeValue.Field(index).Interface(), afterValue.Field(index).Interface()
		if reflect.DeepEqual(old, new) {
			continue
		}
		if oldList, isList := old.([]string); isList {
			newList := new.([]string)
			changes = append(changes, fmt.Sprintf("%s: added %v, removed %v", name,
				missingFrom(oldList, newList), missingFrom(newList, oldList)))
			continue
		}
		changes = append(changes, fmt.Sprintf("%s: %#v → %#v", name, old, new))
	}
	if len(changes) == 0 {
		return []string{"(nothing)"}
	}
	return changes
}

// missingFrom returns the entries of list that are not in other.
func missingFrom(other, list []string) []string {
	missing := []string{}
	for _, entry := range list {
		if !slices.Contains(other, entry) {
			missing = append(missing, entry)
		}
	}
	return missing
}
