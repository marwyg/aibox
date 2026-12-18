package cli

import (
	"fmt"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/marwyg/aibox/internal/podman"
)

func newListCommand(app *App) *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "Show all boxes",
		Long: "Show all boxes with their state, forwarded ports and shared folder.\n\n" +
			"STATE is \"running\", \"stopped\", or \"not built\" for a box whose build failed\n" +
			"(`aibox rebuild` builds it again). PORTS are the ports on your host computer that lead to\n" +
			"the same ports in the box. SHARED FOLDER is the folder on your host computer\n" +
			"that the box can use as well.",
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return app.list()
		},
	}
}

func (app *App) list() error {
	boxes := app.loadBoxes()
	if len(boxes) == 0 {
		app.say("You have no boxes yet. Create one with `aibox create`.")
		return nil
	}

	containers, err := app.Podman.Containers()
	if err != nil {
		return err
	}

	// A tabwriter lines the columns up, whatever the length of the names.
	table := tabwriter.NewWriter(app.Output, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "NAME\tSTATE\tPORTS\tSHARED FOLDER")
	for _, savedBox := range boxes {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\n",
			savedBox.Name, describeState(containers[savedBox.ContainerName()].State), describePorts(savedBox), savedBox.SharedFolder)
	}
	if err := table.Flush(); err != nil {
		return err
	}

	// The table shows the saved settings. For a box that was not built with
	// them, the ports and the folder above are not what the box has.
	for _, savedBox := range boxes {
		if builtWithOtherSettings(savedBox, containers[savedBox.ContainerName()]) {
			app.say("")
			app.note("%s", previousSettingsNote(savedBox.Name))
		}
	}
	return nil
}

// describeState names the state of a box for the user. A box without a container
// has saved settings only, which happens when its build failed.
func describeState(state podman.ContainerState) string {
	if state == podman.ContainerMissing {
		return "not built"
	}
	return state.String()
}
