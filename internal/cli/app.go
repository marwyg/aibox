// Package cli holds the commands of aibox. Each command lives in the file named
// after it (create.go, enter.go, ...) and reads like a recipe: load the box,
// decide, tell podman. The decisions themselves are made by the other packages;
// this package connects them.
//
// What several commands share is in these files:
//
//	app.go    the App that every command works with, and how it talks to the user
//	build.go  the steps that build a box from its saved settings
//	ports.go  the steps that pick the forwarded ports of a box
//	root.go   the `aibox` command that holds all the others
//
// Three smaller steps live with the command they are named after: ensureRunning
// in start.go (also used by enter), saveNvidiaDescriptions in start.go (also used
// by build.go) and chooseAndSaveDefaults in setup.go (also used by create).
package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"

	"github.com/marwyg/aibox/internal/activitylog"
	"github.com/marwyg/aibox/internal/agents"
	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/host"
	"github.com/marwyg/aibox/internal/picker"
	"github.com/marwyg/aibox/internal/podman"
	"github.com/marwyg/aibox/internal/wizard"
)

// App holds what the commands work with. The real program fills it with the real
// host, files and podman; tests fill it with a temporary folder and a fake podman.
type App struct {
	// Store reads and writes the saved boxes and the user's defaults.
	Store box.Store

	// Host describes the computer aibox runs on.
	Host host.Host

	// Podman runs podman.
	Podman podman.Client

	// Output is where messages for the user are written.
	Output io.Writer

	// Input is where answers to yes-or-no questions are read from.
	Input io.Reader

	// RunWizard shows the settings menu. It is wizard.Run in the real program.
	RunWizard func(options wizard.Options) (changedDraft box.Box, confirmed bool, err error)

	// PickBox shows a list of boxes for the user to choose from. It is picker.Run
	// in the real program.
	PickBox func(options picker.Options) (name string, chosen bool, err error)

	// CanBind reports whether a port on the host is free right now. It is
	// ports.CanBind in the real program.
	CanBind func(port int) bool

	// DescribeNvidiaCard asks the NVIDIA Container Toolkit for the description of
	// the NVIDIA graphics card. It is host.DescribeNvidiaCard in the real program.
	DescribeNvidiaCard func() ([]byte, error)

	// WatchInterrupt starts catching ctrl+c, so that aibox outlives it and can
	// say what state it leaves behind. interrupted reports whether ctrl+c was
	// pressed since; stop makes ctrl+c end aibox at once again. It may be nil,
	// as in tests: then nothing is ever interrupted.
	//
	// Podman is not shielded by this. The terminal sends ctrl+c to podman as
	// well, podman ends, and aibox carries on from there.
	WatchInterrupt func() (interrupted func() bool, stop func())

	// Agents are the AI agents aibox can install: the built-in ones, changed by
	// the user's agents file (see package agents).
	Agents agents.Catalog

	// Activity records what aibox does (see activity.go). It may be nil.
	Activity *activitylog.Log

	// Verbose is set by --verbose: every podman command is shown before it runs.
	Verbose bool

	// ErrorOutput is where --verbose writes. When it is nil, Output is used.
	ErrorOutput io.Writer
}

// say writes one line for the user.
func (app *App) say(format string, values ...any) {
	fmt.Fprintf(app.Output, format+"\n", values...)
}

// sayWrapped writes one paragraph, wrapped to the output width.
func (app *App) sayWrapped(format string, values ...any) {
	app.say("%s", strings.Join(wrapWords(fmt.Sprintf(format, values...), app.outputWidth()), "\n"))
}

// outputWidth is the width in characters that messages are wrapped to: the width
// of the terminal, but at most 100 characters, which is easier to read. When the
// output does not go to a terminal, it is 80.
func (app *App) outputWidth() int {
	return widthOf(app.Output)
}

// FormatError returns the message of an error as aibox prints it, with every line
// wrapped at the width of the output. Without wrapping, the terminal would cut
// long lines anywhere, also in the middle of a command that the message suggests.
// Lines that start with a space, such as a command to copy, stay as they are.
func FormatError(message string, output io.Writer) string {
	width := widthOf(output)
	lines := strings.Split(message, "\n")
	var wrapped []string
	for _, line := range lines {
		if line == "" || strings.HasPrefix(line, " ") {
			wrapped = append(wrapped, line)
			continue
		}
		wrapped = append(wrapped, wrapWords(line, width)...)
	}
	return strings.Join(wrapped, "\n")
}

// widthOf is the width that text written to output is wrapped to; see outputWidth.
func widthOf(output io.Writer) int {
	const widest, withoutTerminal = 100, 80
	file, isFile := output.(*os.File)
	if !isFile {
		return withoutTerminal
	}
	width, _, err := term.GetSize(file.Fd())
	if err != nil || width <= 0 {
		return withoutTerminal
	}
	return min(width, widest)
}

// sayListItem writes one entry of a list, starting with "  - ", wrapped to the
// output width. The lines after the first are indented below the text.
func (app *App) sayListItem(text string) {
	const bullet, indentation = "  - ", "    "
	lines := wrapWords(text, app.outputWidth()-len(bullet))
	app.say("%s%s", bullet, lines[0])
	for _, line := range lines[1:] {
		app.say("%s%s", indentation, line)
	}
}

// wrapWords breaks text into lines of at most width characters, at spaces only.
// A word longer than a line gets a line of its own and stays in one piece: a
// folder path that is broken somewhere in the middle can no longer be copied.
func wrapWords(text string, width int) []string {
	lines := []string{""}
	for _, word := range unbreakableWords(text) {
		last := &lines[len(lines)-1]
		switch {
		case *last == "":
			*last = word
		case len([]rune(*last))+1+len([]rune(word)) <= width:
			*last += " " + word
		default:
			lines = append(lines, word)
		}
	}
	return lines
}

// unbreakableWords splits text at spaces, except inside `backticks`: a command
// such as `aibox edit webshop` stays in one piece, so that a wrapped message
// never splits a command that the user may copy.
func unbreakableWords(text string) []string {
	var words []string
	inCommand := false
	for _, word := range strings.Fields(text) {
		if inCommand {
			words[len(words)-1] += " " + word
		} else {
			words = append(words, word)
		}
		if strings.Count(word, "`")%2 == 1 {
			inCommand = !inCommand
		}
	}
	if inCommand {
		// A backtick without its partner, for example in a message from podman,
		// is not a command: the words after it break as usual.
		last := words[len(words)-1]
		words = append(words[:len(words)-1], strings.Fields(last)...)
	}
	return words
}

// confirm asks a yes-or-no question and reports whether the user answered yes.
// Anything other than "y" or "yes" counts as no, so that pressing Enter by
// accident never confirms a deletion.
func (app *App) confirm(question string) (bool, error) {
	fmt.Fprintf(app.Output, "%s [y/N] ", strings.Join(wrapWords(question, app.outputWidth()-len(" [y/N] ")), "\n"))

	answer, err := bufio.NewReader(app.Input).ReadString('\n')
	if err != nil && answer == "" {
		app.Activity.Record("asked: %s\nno answer could be read: %v", question, err)
		// The question was printed without a line break, and nothing was typed.
		app.say("")
		// This happens in a script and with input from a file, where nobody can
		// answer. Every command that asks takes --yes.
		return false, errors.New("no answer was given, so nothing was done; add `--yes` to go on without being asked")
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	confirmed := answer == "y" || answer == "yes"
	app.Activity.Record("asked: %s\nanswer: %q, taken as %s", question, answer, map[bool]string{true: "yes", false: "no"}[confirmed])
	return confirmed, nil
}

// noteUnknownSettings tells the user about names in a saved settings file that
// aibox does not know, which it ignores. owner says whose settings they are, for
// example `box "webshop"`.
func (app *App) noteUnknownSettings(path, owner string) {
	if unknown := box.UnknownSettings(path); unknown != "" {
		app.note("the settings of %s in %s contain %s, which aibox does not know and ignores; "+
			"check the spelling (docs/MANUAL.md lists every setting)", owner, path, unknown)
	}
}

// loadBoxes returns every saved box. A box whose settings cannot be read is left
// out and the user is told about it, so that one damaged file never stops the
// commands for all other boxes from working.
func (app *App) loadBoxes() []box.Box {
	boxes, loadErrors := app.Store.LoadAllBoxes()
	for _, loadError := range loadErrors {
		app.note("one box is left out here because its settings cannot be read: %v", loadError)
	}
	return boxes
}

// boxNames returns the names of all saved boxes.
func (app *App) boxNames() []string {
	var names []string
	for _, savedBox := range app.loadBoxes() {
		names = append(names, savedBox.Name)
	}
	return names
}
