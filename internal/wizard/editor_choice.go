package wizard

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/host"
)

// choiceEditor lets the user pick one of the choices of a setting. Below the list
// it explains the highlighted choice, so the user can read what each choice means
// before choosing it.
type choiceEditor struct {
	setting     setting
	hostFacts   host.Host
	choices     []choice
	highlighted int // index into choices
}

// newChoiceEditor opens the editor with the current choice highlighted.
func newChoiceEditor(opened setting, draft box.Box, hostFacts host.Host) choiceEditor {
	opening := choiceEditor{setting: opened, hostFacts: hostFacts, choices: opened.choices(draft, hostFacts)}
	for index, offered := range opening.choices {
		if offered.current {
			opening.highlighted = index
		}
	}
	return opening
}

func (shownEditor choiceEditor) update(message tea.Msg, draft *box.Box) (editor, tea.Cmd) {
	key, isKey := message.(tea.KeyPressMsg)
	if !isKey {
		return shownEditor, nil
	}
	choiceCount := len(shownEditor.choices)
	switch key.String() {
	case "up", "k":
		shownEditor.highlighted = (shownEditor.highlighted + choiceCount - 1) % choiceCount
	case "down", "j":
		shownEditor.highlighted = (shownEditor.highlighted + 1) % choiceCount
	case "enter":
		shownEditor.choices[shownEditor.highlighted].choose(draft)
		return nil, nil
	case "esc":
		return nil, nil
	}
	return shownEditor, nil
}

func (shownEditor choiceEditor) view(window screen) string {
	width := window.textWidth()

	var rows, everyPanel []string
	for index, offered := range shownEditor.choices {
		row := menuRow(index == shownEditor.highlighted, offered.label)
		if offered.current {
			row += subduedStyle.Render(" (current)")
		}
		if offered.hostNote != "" {
			row += subduedStyle.Render(" (not available right now)")
		}
		rows = append(rows, row)

		explained := explanation{
			description:  offered.description,
			hostNotes:    []string{offered.hostNote},
			securityNote: offered.securityNote,
		}
		everyPanel = append(everyPanel, explained.render(width))
	}

	return window.page(
		titleStyle.Render(shownEditor.setting.title),
		shownEditor.setting.explanation(shownEditor.hostFacts).render(width),
		strings.Join(rows, "\n"),
		// The panel keeps one height so that the key hints below it stay in
		// place while the user moves through the choices.
		withHeightOfTallest(everyPanel[shownEditor.highlighted], everyPanel),
		keyHints(width, "↑/↓ move", "enter choose", "esc back without change"),
	)
}
