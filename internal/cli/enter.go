package cli

import (
	"github.com/spf13/cobra"

	"github.com/marwyg/aibox/internal/podman"
)

func newEnterCommand(app *App) *cobra.Command {
	return &cobra.Command{
		Use:     "enter [name]",
		Aliases: []string{"open"},
		Short:   "Open a shell in a box, starting the box if needed",
		Long: "Open a shell in a box as the box user, in the home directory of the box. A stopped box\n" +
			"is started first. Leaving the shell (exit or ctrl+d) leaves the box running; stop it with\n" +
			"`aibox stop`. Several shells can be open in one box at the same time.",
		Args:              atMostOneBoxName,
		ValidArgsFunction: app.completeBoxNames,
		RunE: app.withBoxName("Which box do you want to enter?", func(name string) error {
			return app.enter(name)
		}),
	}
}

func (app *App) enter(name string) error {
	savedBox, err := app.Store.LoadBox(name)
	if err != nil {
		return err
	}
	if err := app.ensureRunning(savedBox); err != nil {
		return err
	}
	shellStatus, err := app.Podman.EnterContainer(savedBox.ContainerName(), savedBox.User, savedBox.HomeInBox())
	if err != nil || shellStatus == 0 {
		return err
	}

	// The shell ended with the status of the last command typed in it, which is
	// the user's business and nothing to report. One case is worth a word: the
	// box stopped, so the session ended without the user leaving it, or never
	// began. Podman has printed its own message then, which does not say what to do.
	state, err := app.Podman.ContainerState(savedBox.ContainerName())
	if err != nil {
		return err
	}
	if state != podman.ContainerRunning {
		app.note("box %q is not running any more, so the shell has ended. `aibox enter %s` starts it again.",
			savedBox.Name, savedBox.Name)
	}
	return nil
}
