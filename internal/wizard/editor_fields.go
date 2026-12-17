package wizard

import (
	"errors"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/marwyg/aibox/internal/box"
)

// fieldsEditor lets the user type the values of a setting that consists of
// several short texts, such as the two names of the shared folder. One field at a
// time is highlighted and receives what the user types.
type fieldsEditor struct {
	setting     setting
	options     Options
	inputs      []textinput.Model // one for each field of the setting
	highlighted int               // index into inputs

	// refusals says why the texts were not accepted when the user last pressed
	// enter, one problem per entry. It is empty until that happens.
	refusals []string
}

func newFieldsEditor(opened setting, draft box.Box, options Options, window screen) (fieldsEditor, tea.Cmd) {
	opening := fieldsEditor{setting: opened, options: options}
	for _, field := range opened.fields {
		input := newTextInput(field.editableText(draft))
		// The row has the mark that every menu has, so the field needs none.
		input.Prompt = ""
		opening.inputs = append(opening.inputs, input)
	}
	opening.setWidth(window)
	return opening, opening.inputs[0].Focus()
}

// labelWidth is the width of the column in which the labels of the fields stand.
func (shownEditor fieldsEditor) labelWidth() int {
	width := 0
	for _, field := range shownEditor.setting.fields {
		width = max(width, lipgloss.Width(field.label))
	}
	return width + columnGap
}

func (shownEditor fieldsEditor) setWidth(window screen) {
	const cursorWidth = 1
	width := window.textWidth() - lipgloss.Width(plainMark) - shownEditor.labelWidth() - cursorWidth
	for index := range shownEditor.inputs {
		setInputWidth(&shownEditor.inputs[index], width)
	}
}

func (shownEditor fieldsEditor) update(message tea.Msg, draft *box.Box) (editor, tea.Cmd) {
	switch message := message.(type) {
	case tea.WindowSizeMsg:
		shownEditor.setWidth(screen{width: message.Width, height: message.Height})
		return shownEditor, nil
	case tea.KeyPressMsg:
		fieldCount := len(shownEditor.inputs)
		switch message.String() {
		case "esc":
			return nil, nil
		case "enter":
			changedDraft, problems := changeDraft(*draft, shownEditor.options, shownEditor.storeTexts)
			if len(problems) > 0 {
				shownEditor.refusals = problems
				return shownEditor, nil
			}
			*draft = changedDraft
			return nil, nil
		case "up", "shift+tab":
			return shownEditor.moveTo((shownEditor.highlighted + fieldCount - 1) % fieldCount)
		case "down", "tab":
			return shownEditor.moveTo((shownEditor.highlighted + 1) % fieldCount)
		}
		// The refusals were about the texts as they were. Now the user is changing them.
		shownEditor.refusals = nil
	}

	// Everything else is typing, moving the cursor or pasting, which the
	// highlighted field handles itself.
	var command tea.Cmd
	input := &shownEditor.inputs[shownEditor.highlighted]
	*input, command = input.Update(message)
	return shownEditor, command
}

// moveTo highlights another field, which from then on receives the keys.
func (shownEditor fieldsEditor) moveTo(index int) (editor, tea.Cmd) {
	shownEditor.inputs[shownEditor.highlighted].Blur()
	shownEditor.highlighted = index
	return shownEditor, shownEditor.inputs[index].Focus()
}

// storeTexts stores the text of every field in the draft. All of them are stored
// together, so that the user can change two that only fit each other.
func (shownEditor fieldsEditor) storeTexts(draft *box.Box) error {
	var unreadable []error
	for index, field := range shownEditor.setting.fields {
		typedText := strings.TrimSpace(shownEditor.inputs[index].Value())
		unreadable = append(unreadable, field.storeText(draft, typedText))
	}
	return errors.Join(unreadable...)
}

func (shownEditor fieldsEditor) view(window screen) string {
	width := window.textWidth()
	labelColumn := lipgloss.NewStyle().Width(shownEditor.labelWidth())

	var rows, everyDescription []string
	for index, field := range shownEditor.setting.fields {
		isHighlighted := index == shownEditor.highlighted
		rows = append(rows, menuRow(isHighlighted, labelColumn.Render(field.label))+shownEditor.inputs[index].View())
		everyDescription = append(everyDescription, wrap(field.description, width))
	}

	sections := []string{
		titleStyle.Render(shownEditor.setting.title),
		shownEditor.setting.explanation(shownEditor.options.Host).render(width),
		strings.Join(rows, "\n"),
		// One height for every field keeps what follows below in place.
		withHeightOfTallest(everyDescription[shownEditor.highlighted], everyDescription),
	}
	if len(shownEditor.refusals) > 0 {
		sections = append(sections, renderProblems("These values cannot be used:", shownEditor.refusals, width))
	}
	sections = append(sections, keyHints(width, "↑/↓ switch", "enter accept", "esc back without change"))
	return window.page(sections...)
}
