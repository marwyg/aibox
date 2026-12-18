package wizard

import (
	tea "charm.land/bubbletea/v2"

	"github.com/marwyg/aibox/internal/box"
)

// An editor is the screen that changes one setting: one to choose from a list, one
// to tick items in a list, one to type a line of text, one to type several of them,
// and one to edit a list with one item per line. A submenu is one as well. The main
// menu opens an editor when the user presses enter on a setting and shows it until
// the editor closes itself.
type editor interface {
	// update handles a key press or another event. When the user accepts a new
	// value, update writes it into the draft. It returns the editor in its next
	// state, or nil when the user has left the editor.
	update(message tea.Msg, draft *box.Box) (editor, tea.Cmd)

	// view draws the editor in a terminal window of the given size.
	view(window screen) string
}

// openEditor returns the editor that fits the setting, or nil for a setting that
// cannot be changed in the mode of the menu.
func openEditor(opened setting, draft box.Box, options Options, window screen) (editor, tea.Cmd) {
	switch {
	case opened.lockedIn(options.Mode):
		return nil, nil
	case opened.parts != nil:
		return newSubmenu(opened, draft, options, window), nil
	case opened.choices != nil:
		return newChoiceEditor(opened, draft, options.Host), nil
	case opened.toggles != nil:
		return newToggleEditor(opened, draft, options.Host), nil
	case opened.fields != nil:
		return newFieldsEditor(opened, draft, options, window)
	case opened.multiline:
		return newListEditor(opened, draft, options, window)
	default:
		return newTextEditor(opened, draft, options, window)
	}
}
