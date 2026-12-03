package wizard

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"aibox/internal/box"
	"aibox/internal/host"
)

// toggleEditor lets the user tick any number of the items of a setting, such as
// the AI agents. Below the list it explains the highlighted item.
type toggleEditor struct {
	setting     setting
	hostFacts   host.Host
	toggles     []toggle
	highlighted int // index into toggles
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
		}
		shownEditor.toggles = toggles
	}
	return shownEditor, nil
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
		withHeightOfTallest(everyPanel[shownEditor.highlighted], everyPanel),
		keyHints(width, "↑/↓ move", "space tick or untick", "enter accept", "esc back without change"),
	)
}
