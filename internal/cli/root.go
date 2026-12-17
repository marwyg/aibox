package cli

import (
	"cmp"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/picker"
	"github.com/marwyg/aibox/internal/podman"
)

// Version is the version of aibox, shown by `aibox --version`. It comes from the
// git tag of the release, which Go writes into the program when it builds it, so
// there is no number here to forget. A program built between two releases gets a
// longer version, which ends in the time and the commit it was built from.
var Version = cmp.Or(packagedVersion, versionOfBuild(debug.ReadBuildInfo()))

// packagedVersion is empty, except in a package that was built from source code
// without its git history. The build sets it (see .copr/aibox.spec).
var packagedVersion string

// versionOfBuild returns the version that Go wrote into the program, without the
// "v" of the git tag, or "development" when Go knew none, for example because the
// source code was downloaded without its git history.
func versionOfBuild(build *debug.BuildInfo, isKnown bool) string {
	if !isKnown || build.Main.Version == "" || build.Main.Version == "(devel)" {
		return "development"
	}
	return strings.TrimPrefix(build.Main.Version, "v")
}

// NewRootCommand returns the `aibox` command with all its subcommands.
func NewRootCommand(app *App) *cobra.Command {
	root := &cobra.Command{
		Use:   "aibox",
		Short: "Isolated development containers for AI coding agents",
		Long: "aibox creates isolated containers, called boxes, in which AI coding agents can work\n" +
			"freely without access to your private files. Each box is a rootless podman container\n" +
			"that feels like a normal Linux installation and shares exactly one folder with you.",
		Version: Version,

		// Errors are printed once, by main. Cobra's own copy and the usage text
		// after every failed command would only bury the actual message.
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.SetOut(app.Output)
	root.PersistentFlags().BoolVar(&app.Verbose, "verbose", false,
		"show every podman command before it runs (they are always recorded in the activity log)")

	root.AddCommand(
		newCreateCommand(app),
		newEnterCommand(app),
		newListCommand(app),
		newStartCommand(app),
		newStopCommand(app),
		newEditCommand(app),
		newRebuildCommand(app),
		newDeleteCommand(app),
		newSetupCommand(app),
		newDoctorCommand(app),
	)
	return root
}

// missingBoxNameError is the problem of a command that needs the name of a box,
// got none, and cannot show the list of boxes to choose from.
func missingBoxNameError(command *cobra.Command) error {
	return fmt.Errorf("`aibox %s` needs the name of a box, for example `aibox %s webshop`; "+
		"`aibox list` shows your boxes", command.Name(), command.Name())
}

// atMostOneBoxName accepts the name of a box or nothing. Commands that need a box
// ask the user to choose one when no name is given (see withBoxName).
func atMostOneBoxName(command *cobra.Command, arguments []string) error {
	if len(arguments) > 1 {
		quoted := make([]string, len(arguments))
		for index, name := range arguments {
			quoted[index] = strconv.Quote(name)
		}
		return fmt.Errorf("`aibox %s` works on one box at a time, but got %d names: %s",
			command.Name(), len(arguments), strings.Join(quoted, ", "))
	}
	return nil
}

// withBoxName returns the RunE of a command that works on one box. The box is the
// one named on the command line or, without a name, the one the user chooses from
// a list of their boxes. question is the line above that list.
func (app *App) withBoxName(question string, run func(name string) error) func(*cobra.Command, []string) error {
	return app.withBoxNamePreferring(question, listPreference{}, run)
}

// listPreference tunes the list of boxes for a command that makes sense for
// boxes in some states only, such as `start`.
type listPreference struct {
	// prefer marks the boxes the list should start on: the first of them is
	// highlighted, which saves the user a key press.
	prefer func(podman.ContainerState) bool

	// needsNothing marks the boxes for which the command has nothing to do, such
	// as a running box for `start`. When it is true for every box, the list is
	// not shown, and nothingToDo is said instead.
	needsNothing func(podman.ContainerState) bool
	nothingToDo  string
}

// withBoxNamePreferring is withBoxName for a command that makes sense for boxes
// in some states only (see listPreference).
func (app *App) withBoxNamePreferring(question string, preference listPreference,
	run func(name string) error) func(*cobra.Command, []string) error {
	return func(command *cobra.Command, arguments []string) error {
		if len(arguments) == 1 {
			return run(arguments[0])
		}
		name, chosen, err := app.chooseBox(command, question, preference)
		if err != nil || !chosen {
			return err
		}
		return run(name)
	}
}

// chooseBox shows the list of boxes, with their states, and returns the box the
// user chose. chosen is false when the user left the list without choosing.
func (app *App) chooseBox(command *cobra.Command, question string, preference listPreference) (name string, chosen bool, err error) {
	boxes := app.loadBoxes()
	if len(boxes) == 0 {
		return "", false, errors.New("you have no boxes yet; create one with `aibox create`")
	}
	states, err := app.Podman.ContainerStates()
	if err != nil {
		return "", false, err
	}
	if preference.needsNothing != nil && !slices.ContainsFunc(boxes, func(savedBox box.Box) bool {
		return !preference.needsNothing(states[savedBox.ContainerName()])
	}) {
		// Choosing a box would do nothing, whichever box it is.
		app.Activity.Record("list of boxes not shown: %s", preference.nothingToDo)
		app.say("%s", preference.nothingToDo)
		return "", false, nil
	}

	options := picker.Options{Question: question, Highlighted: -1}
	for index, savedBox := range boxes {
		state := states[savedBox.ContainerName()]
		options.Entries = append(options.Entries, picker.Entry{Name: savedBox.Name, State: describeState(state)})
		if preference.prefer != nil && options.Highlighted < 0 && preference.prefer(state) {
			options.Highlighted = index
		}
	}
	options.Highlighted = max(options.Highlighted, 0)

	name, chosen, err = app.PickBox(options)
	switch {
	case errors.Is(err, picker.ErrNoTerminal):
		return "", false, missingBoxNameError(command)
	case err != nil:
		return "", false, err
	case chosen:
		app.Activity.Record("chose box %q from the list", name)
	default:
		app.Activity.Record("left the list of boxes without choosing")
	}
	return name, chosen, err
}

// completeBoxNames suggests the names of the saved boxes when the user presses
// tab after a command that takes one (see `aibox completion --help`). It reads
// only aibox's own files, so that it answers at once, and prints nothing else.
func (app *App) completeBoxNames(_ *cobra.Command, arguments []string, typed string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(arguments) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	boxes, _ := app.Store.LoadAllBoxes()
	var names []cobra.Completion
	for _, savedBox := range boxes {
		if strings.HasPrefix(savedBox.Name, typed) {
			names = append(names, savedBox.Name)
		}
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}

// IsCompletion reports whether aibox was started by the shell to complete a
// command line, not by the user. Such a run is not recorded in the activity log,
// which would otherwise fill with every press of the tab key.
func IsCompletion(arguments []string) bool {
	return len(arguments) > 0 && (arguments[0] == cobra.ShellCompRequestCmd || arguments[0] == cobra.ShellCompNoDescRequestCmd)
}
