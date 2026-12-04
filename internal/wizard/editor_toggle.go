package wizard

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/host"
)

// toggleEditor lets the user tick any number of the items of a setting, such as
// the AI agents. Below the list it explains the highlighted item.
type toggleEditor struct {
	setting     setting
	hostFacts   host.Host
	toggles     []toggle
	highlighted int // index into toggles

	// changed says that the user ticked or unticked something since the list opened.
	changed bool
	// hintShown says that the list has just told the user that enter ticks
	// nothing (see update). The next enter accepts the list as it is.
	hintShown bool
}

func newToggleEditor(opened setting, draft box.Box, hostFacts host.Host) toggleEditor {
	return toggleEditor{setting: opened, hostFacts: hostFacts, toggles: opened.toggles(draft)}
}

func (shownEditor toggleEditor) update(message tea.Msg, draft *box.Box) (editor, tea.Cmd) {
	key, isKey := message.(tea.KeyPressMsg)
	if !isKey {
		return shownEditor, nil
	}
	toggleCount := len(shownEditor.toggles)
	switch key.String() {
	case "esc":
		return nil, nil
	case "enter":
		// In every other list of the menu, enter takes the highlighted entry.
		// Here it accepts the ticks, so "move to an agent, press enter" leaves
		// the box without that agent, and the user finds out inside the box.
		// aibox does not tick the entry itself: accepting a list one only looked
		// at must not install a program. It says once what enter does.
		if shownEditor.nothingTickedYet() && !shownEditor.hintShown {
			shownEditor.hintShown = true
			return shownEditor, nil
		}
		var ticked []string
		for _, item := range shownEditor.toggles {
			if item.ticked {
				ticked = append(ticked, item.id)
			}
		}
		shownEditor.setting.storeTicked(draft, ticked)
		return nil, nil
	}
	if toggleCount == 0 {
		return shownEditor, nil
	}
	shownEditor.hintShown = false
	switch key.String() {
	case "up", "k":
		shownEditor.highlighted = (shownEditor.highlighted + toggleCount - 1) % toggleCount
	case "down", "j":
		shownEditor.highlighted = (shownEditor.highlighted + 1) % toggleCount
	case "space", "x":
		// The list is copied before it is changed: the editor is a value, and
		// esc must leave the toggles of the previous state untouched.
		toggles := append([]toggle(nil), shownEditor.toggles...)
		highlighted := &toggles[shownEditor.highlighted]
		// An item that cannot be used can only be unticked.
		if highlighted.ticked || highlighted.note == "" {
			highlighted.ticked = !highlighted.ticked
			shownEditor.changed = true
		}
		shownEditor.toggles = toggles
	}
	return shownEditor, nil
}

// nothingTickedYet reports whether the list is as empty as it was opened: no
// item is ticked and the user has not touched a tick. A user who unticked the
// last item meant to, and needs no hint.
func (shownEditor toggleEditor) nothingTickedYet() bool {
	if shownEditor.changed || len(shownEditor.toggles) == 0 {
		return false
	}
	for _, item := range shownEditor.toggles {
		if item.ticked {
			return false
		}
	}
	return true
}

func (shownEditor toggleEditor) view(window screen) string {
	width := window.textWidth()

	if len(shownEditor.toggles) == 0 {
		return window.page(
			titleStyle.Render(shownEditor.setting.title),
			shownEditor.setting.explanation(shownEditor.hostFacts).render(width),
			"There is nothing to choose from.",
			keyHints(width, "esc back"),
		)
	}

	var rows, everyPanel []string
	for index, item := range shownEditor.toggles {
		mark := "[ ] "
		if item.ticked {
			mark = "[x] "
		}
		row := menuRow(index == shownEditor.highlighted, mark+item.label)
		if item.note != "" {
			row += subduedStyle.Render(" (not available)")
		}
		rows = append(rows, row)

		explained := explanation{description: item.description, hostNotes: []string{item.note}}
		everyPanel = append(everyPanel, explained.render(width))
	}

	return window.page(
		titleStyle.Render(shownEditor.setting.title),
		shownEditor.setting.explanation(shownEditor.hostFacts).render(width),
		strings.Join(rows, "\n"),
		// The hint counts as a panel too, in case it is the tallest.
		withHeightOfTallest(shownEditor.shownPanel(everyPanel, width), append(everyPanel, shownEditor.shownPanel(everyPanel, width))),
		keyHints(width, "↑/↓ move", "space tick or untick", "enter accept", "esc back without change"),
	)
}

// shownPanel returns the explanation of the highlighted item, or in its place the
// hint that enter ticks nothing.
func (shownEditor toggleEditor) shownPanel(everyPanel []string, width int) string {
	if !shownEditor.hintShown {
		return everyPanel[shownEditor.highlighted]
	}
	highlighted := shownEditor.toggles[shownEditor.highlighted]
	return renderProblems("Nothing is ticked.", []string{
		"press space to tick " + highlighted.label,
		"press enter again to go on with nothing ticked",
	}, width)
}
