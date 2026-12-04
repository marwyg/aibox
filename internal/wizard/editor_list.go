package wizard

import (
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/marwyg/aibox/internal/box"
)

// listEditor lets the user edit a list with one item per line, such as the
// packages of a box. Enter starts a new line here, so accepting has its own key.
type listEditor struct {
	setting setting
	options Options
	area    textarea.Model
	screen  screen // needed to size the text area, see fit

	// refusals says why the list was not accepted when the user last tried to
	// accept it, one problem per entry. It is empty until that happens.
	refusals []string
}

// maximumListLines is how many lines the list may have. The text area needs a
// limit; this one is far above any real package list.
const maximumListLines = 5000

func newListEditor(opened setting, draft box.Box, options Options, window screen) (listEditor, tea.Cmd) {
	area := textarea.New()
	// The default styles assume a dark terminal. Without colours of its own, the
	// text area uses the colours of the terminal and is readable everywhere.
	area.SetStyles(textarea.Styles{
		Focused: textarea.StyleState{LineNumber: subduedStyle, CursorLineNumber: subduedStyle},
		Cursor:  textarea.CursorStyle{Blink: true},
	})
	// Without this the text area stops accepting new lines at its default
	// maximum height of 99 lines.
	area.MaxContentHeight = maximumListLines
	area.SetValue(opened.editableText(draft))
	// SetValue leaves the cursor at the end. The user starts reading at the top.
	area.MoveToBegin()
	startBlinking := area.Focus()

	opening := listEditor{setting: opened, options: options, area: area, screen: window}
	opening.fit()
	return opening, startBlinking
}

// minimumListHeight is how many lines of the list are shown even in a window that
// is too short for the whole editor.
const minimumListHeight = 3

// fit sizes the text area so that the whole editor fills the window: the text
// area gets the lines that the other sections and the blank lines between the
// sections leave free. It has to be called whenever the window or the other
// sections change.
func (shownEditor *listEditor) fit() {
	shownEditor.area.SetWidth(shownEditor.screen.textWidth())

	sections := shownEditor.sections()
	heightOfTheRest := len(sections) - 1 - shownEditor.area.Height()
	for _, section := range sections {
		heightOfTheRest += lipgloss.Height(section)
	}
	shownEditor.area.SetHeight(max(minimumListHeight, shownEditor.screen.height-heightOfTheRest))
}

func (shownEditor listEditor) update(message tea.Msg, draft *box.Box) (editor, tea.Cmd) {
	switch message := message.(type) {
	case tea.WindowSizeMsg:
		shownEditor.screen = screen{width: message.Width, height: message.Height}
		shownEditor.fit()
		return shownEditor, nil
	case tea.KeyPressMsg:
		switch message.String() {
		case "esc":
			return nil, nil
		case "ctrl+s":
			typedList := shownEditor.area.Value()
			changedDraft, problems := changeText(shownEditor.setting, *draft, typedList, shownEditor.options)
			if len(problems) > 0 {
				shownEditor.refusals = problems
				shownEditor.fit()
				return shownEditor, nil
			}
			*draft = changedDraft
			return nil, nil
		case "ctrl+r":
			shownEditor.area.SetValue(shownEditor.setting.defaultText(*draft))
			shownEditor.area.MoveToBegin()
		}
		if len(shownEditor.refusals) > 0 {
			// The refusals were about the list as it was. Now the user is changing it.
			shownEditor.refusals = nil
			shownEditor.fit()
		}
	}

	// Everything else is typing, moving the cursor or pasting, which the text
	// area handles itself.
	var command tea.Cmd
	shownEditor.area, command = shownEditor.area.Update(message)
	return shownEditor, command
}

func (shownEditor listEditor) view(window screen) string {
	return window.page(shownEditor.sections()...)
}

// sections returns the parts of the editor from top to bottom.
func (shownEditor listEditor) sections() []string {
	width := shownEditor.screen.textWidth()
	sections := []string{
		titleStyle.Render(shownEditor.setting.title),
		shownEditor.setting.explanation(shownEditor.options.Host).render(width),
		shownEditor.area.View(),
	}
	if len(shownEditor.refusals) > 0 {
		sections = append(sections, renderProblems("This list cannot be used:", shownEditor.refusals, width))
	}
	return append(sections, keyHints(width, "ctrl+s accept", "ctrl+r reset to the default list", "esc back without change"))
}
