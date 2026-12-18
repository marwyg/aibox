package wizard

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/marwyg/aibox/internal/box"
)

// textEditor lets the user type one line of text, such as a name or a number.
type textEditor struct {
	setting setting
	options Options
	input   textinput.Model

	// refusals says why the text was not accepted when the user last pressed
	// enter, one problem per entry. It is empty until that happens.
	refusals []string
}

func newTextEditor(opened setting, draft box.Box, options Options, window screen) (textEditor, tea.Cmd) {
	input := newTextInput(opened.editableText(draft))
	setInputWidth(&input, textInputWidth(window))
	startBlinking := input.Focus()

	return textEditor{setting: opened, options: options, input: input}, startBlinking
}

// newTextInput returns a field for one line of text that holds the given text.
func newTextInput(text string) textinput.Model {
	input := textinput.New()
	// The default styles assume a dark terminal. Without colours of its own, the
	// field uses the colours of the terminal and is readable everywhere.
	input.SetStyles(textinput.Styles{Cursor: textinput.CursorStyle{Blink: true}})
	input.SetValue(text)
	return input
}

// setInputWidth changes how many columns the text of a field may use.
func setInputWidth(input *textinput.Model, width int) {
	input.SetWidth(width)
	// The field works out which part of a long text fits into its width only
	// when the cursor is set, so the cursor is set to where it already is.
	input.SetCursor(input.Position())
}

// textInputWidth leaves room for the prompt in front of the text and for the
// cursor behind it.
func textInputWidth(window screen) int {
	return window.textWidth() - 3
}

func (shownEditor textEditor) update(message tea.Msg, draft *box.Box) (editor, tea.Cmd) {
	switch message := message.(type) {
	case tea.WindowSizeMsg:
		setInputWidth(&shownEditor.input, textInputWidth(screen{width: message.Width, height: message.Height}))
		return shownEditor, nil
	case tea.KeyPressMsg:
		switch message.String() {
		case "esc":
			return nil, nil
		case "enter":
			typedText := strings.TrimSpace(shownEditor.input.Value())
			changedDraft, problems := changeText(shownEditor.setting, *draft, typedText, shownEditor.options)
			if len(problems) > 0 {
				shownEditor.refusals = problems
				return shownEditor, nil
			}
			*draft = changedDraft
			return nil, nil
		}
		// The refusals were about the text as it was. Now the user is changing it.
		shownEditor.refusals = nil
	}

	// Everything else is typing, moving the cursor or pasting, which the text
	// field handles itself.
	var command tea.Cmd
	shownEditor.input, command = shownEditor.input.Update(message)
	return shownEditor, command
}

func (shownEditor textEditor) view(window screen) string {
	width := window.textWidth()
	sections := []string{
		titleStyle.Render(shownEditor.setting.title),
		shownEditor.setting.explanation(shownEditor.options.Host).render(width),
		shownEditor.input.View(),
	}
	if len(shownEditor.refusals) > 0 {
		sections = append(sections, renderProblems("This value cannot be used:", shownEditor.refusals, width))
	}
	sections = append(sections, keyHints(width, "enter accept", "esc back without change"))
	return window.page(sections...)
}
