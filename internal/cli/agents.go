package cli

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/marwyg/aibox/internal/agents"
	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/podman"
)

// installAgents installs the AI agents of a running box that are not installed
// yet. They go into the home directory of the box, which is a volume: there they
// survive rebuilds, and they keep themselves up to date. So this does real work
// only the first time a box runs after an agent was chosen; later it only asks
// each agent whether it is there, which takes a moment.
//
// A failed installation is a note, not an error: the box works without the agent,
// and an installer can fail for reasons outside aibox, such as a changed download
// address. The note says how to install it by hand.
func (app *App) installAgents(savedBox box.Box) {
	chosen, unknown := app.Agents.Chosen(savedBox.Agents)
	for _, id := range unknown {
		// The box was built before the agent became unknown, for example because
		// the user removed it from their agents file. Building refuses such a box;
		// starting it should still work.
		app.note("%s. Until then, it is not installed.", capitalized(app.unknownAgentError(id, savedBox).Error()))
	}
	for _, agent := range chosen {
		if app.agentIsInstalled(savedBox, agent) {
			continue
		}
		app.say("")
		app.sayWrapped("Installing %s in box %q. This is needed only once; it then updates itself.",
			agent.Title, savedBox.Name)

		installerOutput := &lastLines{limit: 15}
		// Most installers are "curl ... | bash". Without pipefail a failed download
		// would count as success: bash runs the empty script and ends with 0.
		err := app.Podman.RunAsUser(savedBox.ContainerName(), savedBox.User, savedBox.HomeInBox(),
			"set -o pipefail; "+agent.Install, io.MultiWriter(app.Output, installerOutput))
		if err == nil && app.agentIsInstalled(savedBox, agent) {
			app.say("%s is installed.\n", agent.Title)
			continue
		}
		// The installer's messages are on the screen, but gone once the terminal
		// is closed. The log keeps the last of them, which usually hold the reason.
		app.Activity.Record("last lines of the installer of %s:\n%s", agent.Title, quotedForLog(installerOutput.String()))
		app.note("%s", agentFailureNote(agent, savedBox, err, app.Agents.UserFile()))
	}
}

// agentIsInstalled runs the check command of an agent in the box.
func (app *App) agentIsInstalled(savedBox box.Box, agent agents.Agent) bool {
	return app.Podman.SucceedsAsUser(savedBox.ContainerName(), savedBox.User, savedBox.HomeInBox(), agent.Check)
}

// agentFailureNote explains that an agent could not be installed and what the
// user can do. The command for installing it by hand stands on a line of its own,
// so that wrapping never splits it and it can be copied as it is.
func agentFailureNote(agent agents.Agent, savedBox box.Box, installError error, userFile string) string {
	reason := "its installer finished, but `" + agent.Check + "` still fails"
	if installError != nil {
		// The error names the podman command line, which means nothing to most
		// users; the installer's own messages are on the screen above.
		reason = "its installer failed (see its messages above)"
		var commandError *podman.CommandError
		if errors.As(installError, &commandError) {
			reason = fmt.Sprintf("its installer failed with exit status %d (see its messages above)", commandError.ExitCode)
		}
	}

	var help string
	if agent.ChangedByUser {
		help = fmt.Sprintf("Your file %s changes how %s is installed. Check that entry, or remove it to use "+
			"the installer that comes with aibox.", userFile, agent.Title)
	} else {
		help = fmt.Sprintf("Its installation may have changed; see %s. You can give aibox a corrected "+
			"install command in %s.", agent.Website, userFile)
	}

	return fmt.Sprintf("%s could not be installed in box %q: %s. %s aibox tries again the next time the box "+
		"starts. To install it by hand, run this in the box:\n    %s",
		agent.Title, savedBox.Name, reason, help, agent.Install)
}

// unknownAgentsError refuses a box that names agents aibox does not know, for
// example after a hand-written entry was removed from the user's agents file.
func (app *App) unknownAgentsError(checkedBox box.Box) error {
	_, unknown := app.Agents.Chosen(checkedBox.Agents)
	var problems []error
	for _, id := range unknown {
		problems = append(problems, app.unknownAgentError(id, checkedBox))
	}
	return errors.Join(problems...)
}

func (app *App) unknownAgentError(id string, checkedBox box.Box) error {
	return app.Agents.UnknownError(id, fmt.Sprintf("remove it with `aibox edit %s`", checkedBox.Name))
}

// agentTitles returns the names of the agents of a box, such as "Claude Code,
// OpenCode", or "" when it has none.
func (app *App) agentTitles(savedBox box.Box) string {
	chosen, _ := app.Agents.Chosen(savedBox.Agents)
	titles := make([]string, len(chosen))
	for index, agent := range chosen {
		titles[index] = agent.Title
	}
	return strings.Join(titles, ", ")
}

// capitalized returns the text with its first letter in upper case, for an error
// message that is shown as a sentence of its own.
func capitalized(text string) string {
	if text == "" || text[0] < 'a' || text[0] > 'z' {
		return text
	}
	return strings.ToUpper(text[:1]) + text[1:]
}

// lastLines is a writer that keeps the last lines written to it, as a terminal
// would show them: without colours, and without the earlier states of a progress bar.
type lastLines struct {
	limit   int
	lines   []string
	partial string // the start of a line whose end has not been written yet
}

// terminalCodes matches the codes that colour text or move the cursor.
var terminalCodes = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

func (tail *lastLines) Write(written []byte) (int, error) {
	parts := strings.Split(tail.partial+string(written), "\n")
	tail.partial = parts[len(parts)-1]
	for _, line := range parts[:len(parts)-1] {
		line = shownOnScreen(line)
		if line == "" {
			continue
		}
		tail.lines = append(tail.lines, line)
		if len(tail.lines) > tail.limit {
			tail.lines = tail.lines[1:]
		}
	}
	return len(written), nil
}

// shownOnScreen returns what a terminal finally shows of a line: a progress bar
// or a spinner rewrites its line after a carriage return, so only the text after
// the last one is left.
func shownOnScreen(line string) string {
	line = strings.TrimSuffix(line, "\r")
	if lastReturn := strings.LastIndex(line, "\r"); lastReturn >= 0 {
		line = line[lastReturn+1:]
	}
	return strings.TrimSpace(terminalCodes.ReplaceAllString(line, ""))
}

func (tail *lastLines) String() string {
	lines := tail.lines
	if last := shownOnScreen(tail.partial); last != "" {
		lines = append(lines, last)
	}
	if len(lines) == 0 {
		return "(no output)"
	}
	return strings.Join(lines, "\n")
}
