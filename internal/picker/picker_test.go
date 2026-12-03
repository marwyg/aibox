package picker

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

var styleCodes = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

// session drives the list the way Bubble Tea would, without a terminal.
type session struct {
	t      *testing.T
	picker model
}

func start(t *testing.T, height int, names ...string) *session {
	options := Options{Question: "Which box do you want to enter?"}
	for index, name := range names {
		state := "stopped"
		if index == 0 {
			state = "running"
		}
		options.Entries = append(options.Entries, Entry{Name: name, State: state})
	}
	started := &session{t: t, picker: newModel(options)}
	started.send(tea.WindowSizeMsg{Width: 80, Height: height})
	return started
}

func (current *session) send(message tea.Msg) {
	next, _ := current.picker.Update(message)
	current.picker = next.(model)
}

func (current *session) press(keys ...tea.KeyPressMsg) {
	for _, key := range keys {
		current.send(key)
	}
}

var (
	up    = tea.KeyPressMsg{Code: tea.KeyUp}
	down  = tea.KeyPressMsg{Code: tea.KeyDown}
	enter = tea.KeyPressMsg{Code: tea.KeyEnter}
	esc   = tea.KeyPressMsg{Code: tea.KeyEscape}
)

// lines returns the screen without colours, line by line.
func (current *session) lines() []string {
	return strings.Split(styleCodes.ReplaceAllString(current.picker.View().Content, ""), "\n")
}

func (current *session) chosenName() string {
	if !current.picker.finished || !current.picker.chosen {
		return ""
	}
	return current.picker.options.Entries[current.picker.highlighted].Name
}

func TestTheListShowsEveryBoxWithItsState(t *testing.T) {
	current := start(t, 24, "webshop", "notes")

	want := []string{
		"Which box do you want to enter?",
		"> webshop  running",
		"  notes    stopped",
		"↑/↓ move · enter choose · esc cancel",
	}
	if got := current.lines(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestEnterChoosesTheHighlightedBox(t *testing.T) {
	current := start(t, 24, "webshop", "notes", "blog")

	current.press(down, down, enter)

	if got := current.chosenName(); got != "blog" {
		t.Errorf("chose %q, want blog", got)
	}
	if content := current.picker.View().Content; content != "" {
		t.Errorf("the list should disappear after choosing, but shows:\n%s", content)
	}
}

func TestMovingUpFromTheTopContinuesAtTheBottom(t *testing.T) {
	current := start(t, 24, "webshop", "notes", "blog")

	current.press(up, enter)

	if got := current.chosenName(); got != "blog" {
		t.Errorf("chose %q, want blog", got)
	}
}

func TestEscChoosesNothing(t *testing.T) {
	current := start(t, 24, "webshop")

	current.press(esc)

	if !current.picker.finished || current.picker.chosen {
		t.Errorf("esc should end the list without a choice: %+v", current.picker)
	}
}

func TestALongListScrollsWithinTheWindow(t *testing.T) {
	var names []string
	for number := range 30 {
		names = append(names, fmt.Sprintf("box-%02d", number))
	}
	current := start(t, 10, names...)

	if height := len(current.lines()); height > 10 {
		t.Fatalf("the list is %d lines high in a window of 10", height)
	}
	if hints := current.lines()[len(current.lines())-1]; !strings.HasPrefix(hints, "7 of 30 boxes shown") {
		t.Errorf("the hints should say that not every box is shown, got %q", hints)
	}

	for range 12 {
		current.press(down)
	}
	if !strings.Contains(strings.Join(current.lines(), "\n"), "> box-12") {
		t.Errorf("the highlighted box should stay visible:\n%s", strings.Join(current.lines(), "\n"))
	}
	current.press(up, up, up, up, up, up, up, up, up, up, up, up, up) // past the top, to the last box
	if !strings.Contains(strings.Join(current.lines(), "\n"), "> box-29") {
		t.Errorf("the last box should be visible:\n%s", strings.Join(current.lines(), "\n"))
	}
	if height := len(current.lines()); height > 10 {
		t.Errorf("the list is %d lines high in a window of 10", height)
	}
}

func TestTheListCanStartOnAnotherBox(t *testing.T) {
	options := Options{Question: "Which box do you want to start?", Highlighted: 2}
	for _, name := range []string{"webshop", "notes", "blog"} {
		options.Entries = append(options.Entries, Entry{Name: name, State: "stopped"})
	}
	current := &session{t: t, picker: newModel(options)}
	current.send(tea.WindowSizeMsg{Width: 80, Height: 24})

	current.press(enter)

	if got := current.chosenName(); got != "blog" {
		t.Errorf("chose %q, want blog", got)
	}
}
