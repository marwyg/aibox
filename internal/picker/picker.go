// Package picker shows a short list of boxes in the terminal and lets the user
// choose one with the arrow keys. Commands such as `aibox enter` use it when they
// are run without the name of a box.
//
// Unlike the settings menu, the list does not take over the whole window: it is
// drawn below the command line and disappears once the user has chosen, so that
// what the command does next follows right below the command line.
package picker

import (
	"errors"
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/term"
)

// An Entry is one box in the list.
type Entry struct {
	Name string
	// State says whether the box is running, for example "running" or "stopped".
	State string
}

// Options is what Run needs to know.
type Options struct {
	// Question is the line above the list, for example "Which box do you want to enter?".
	Question string
	Entries  []Entry

	// Highlighted is the entry that is highlighted at the start.
	Highlighted int
}

// ErrNoTerminal says that the list cannot be shown because aibox does not run in
// a terminal, for example in a script.
var ErrNoTerminal = errors.New("the list of boxes needs a terminal, and aibox is not running in one")

// Run shows the list and returns the name of the chosen box. chosen is false when
// the user left the list without choosing.
func Run(options Options) (name string, chosen bool, err error) {
	if len(options.Entries) == 0 {
		// Nothing to choose from; the caller says so in its own words.
		return "", false, nil
	}
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		return "", false, ErrNoTerminal
	}
	finalModel, err := tea.NewProgram(newModel(options)).Run()
	if errors.Is(err, tea.ErrInterrupted) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("drawing the list of boxes in the terminal: %w", err)
	}
	finalPicker := finalModel.(model)
	if !finalPicker.chosen {
		return "", false, nil
	}
	return options.Entries[finalPicker.highlighted].Name, true, nil
}

// The styles match those of the settings menu: the terminal's own colours, and a
// ">" in front of the highlighted row so that nothing relies on colour alone.
var (
	questionStyle    = lipgloss.NewStyle().Bold(true)
	highlightedStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Cyan)
	subduedStyle     = lipgloss.NewStyle().Faint(true)
)

// model is the state of the list as a Bubble Tea model.
type model struct {
	options     Options
	highlighted int // index into options.Entries

	// firstShown is the first entry on the screen. It moves when there are more
	// boxes than lines in the window.
	firstShown int
	height     int // of the terminal window

	// finished is true once the user chose or cancelled; chosen says which.
	finished bool
	chosen   bool
}

// linesAroundTheList are the lines of the question and of the key hints.
const linesAroundTheList = 2

func newModel(options Options) model {
	// Until the terminal reports its size, the classic 24 lines are assumed.
	started := model{options: options, height: 24}
	if options.Highlighted > 0 && options.Highlighted < len(options.Entries) {
		started.highlighted = options.Highlighted
		started.firstShown = started.scrolledTo(options.Highlighted)
	}
	return started
}

func (picker model) Init() tea.Cmd { return nil }

func (picker model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {
	case tea.WindowSizeMsg:
		picker.height = message.Height
	case tea.KeyPressMsg:
		count := len(picker.options.Entries)
		switch message.String() {
		case "up", "k":
			picker.highlighted = (picker.highlighted + count - 1) % count
		case "down", "j":
			picker.highlighted = (picker.highlighted + 1) % count
		case "home":
			picker.highlighted = 0
		case "end":
			picker.highlighted = count - 1
		case "enter":
			picker.finished, picker.chosen = true, true
			return picker, tea.Quit
		case "esc", "q", "ctrl+c":
			picker.finished = true
			return picker, tea.Quit
		}
	}
	picker.firstShown = picker.scrolledTo(picker.highlighted)
	return picker, nil
}

// visibleRows is how many entries fit into the window below the question.
func (picker model) visibleRows() int {
	return max(1, min(len(picker.options.Entries), picker.height-linesAroundTheList-1))
}

// scrolledTo returns the first entry to show so that the given entry is visible,
// moving the list as little as possible.
func (picker model) scrolledTo(entry int) int {
	first := picker.firstShown
	rows := picker.visibleRows()
	if entry < first {
		first = entry
	}
	if entry >= first+rows {
		first = entry - rows + 1
	}
	return min(first, len(picker.options.Entries)-rows)
}

func (picker model) View() tea.View {
	if picker.finished {
		// The list disappears; what the command does next takes its place.
		return tea.NewView("")
	}

	nameWidth := 0
	for _, entry := range picker.options.Entries {
		nameWidth = max(nameWidth, lipgloss.Width(entry.Name))
	}

	lines := []string{questionStyle.Render(picker.options.Question)}
	rows := picker.visibleRows()
	for index := picker.firstShown; index < picker.firstShown+rows; index++ {
		entry := picker.options.Entries[index]
		name := entry.Name + strings.Repeat(" ", nameWidth-lipgloss.Width(entry.Name))
		row := "  " + name + "  " + subduedStyle.Render(entry.State)
		if index == picker.highlighted {
			row = highlightedStyle.Render("> "+name) + "  " + entry.State
		}
		lines = append(lines, row)
	}

	hints := "↑/↓ move · enter choose · esc cancel"
	if rows < len(picker.options.Entries) {
		hints = fmt.Sprintf("%d of %d boxes shown · %s", rows, len(picker.options.Entries), hints)
	}
	lines = append(lines, subduedStyle.Render(hints))
	return tea.NewView(strings.Join(lines, "\n"))
}
