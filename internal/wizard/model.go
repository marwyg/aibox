package wizard

import (
	"reflect"

	tea "charm.land/bubbletea/v2"

	"github.com/marwyg/aibox/internal/box"
)

// model is the state of the settings menu. It is a Bubble Tea model: Update
// receives every key press and returns the next state, View draws the state.
// Update does no input or output of its own, which is why tests can drive it
// directly. Its methods call it "menu".
type model struct {
	options  Options
	settings []setting // the settings shown in this mode, in menu order
	draft    box.Box   // the values as the user has changed them so far

	// highlighted is the row of the main menu the user is on. The rows are the
	// settings, followed by the confirm action and the cancel action.
	highlighted int

	// editor is the screen that changes one setting. It is nil while the main
	// menu is shown.
	editor editor

	screen screen

	// askingToDiscard is true while the main menu asks whether the changes made
	// so far may be thrown away (see updateMenu).
	askingToDiscard bool

	// confirmed says how the wizard ended: true when the user confirmed a draft
	// without problems, false when they cancelled. Run returns it.
	confirmed bool

	// finished becomes true when the wizard ends. The program itself ends through
	// the tea.Quit command and never reads this field; it is here for the tests,
	// which drive Update without a program and have no other way to see that the
	// wizard asked to end.
	finished bool
}

// newModel returns the wizard in its starting state: the main menu with the first
// setting highlighted.
func newModel(options Options) model {
	return model{
		options:  options,
		settings: settingsFor(options),
		draft:    options.Draft,
		// The terminal reports its real size right after the start. Until then
		// the classic terminal size is assumed.
		screen: screen{width: 80, height: 24},
	}
}

// Init is called by Bubble Tea at the start. The wizard has nothing to prepare.
func (menu model) Init() tea.Cmd {
	return nil
}

// Update is called by Bubble Tea for every key press and every other event.
func (menu model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {
	case tea.WindowSizeMsg:
		menu.screen = screen{width: message.Width, height: message.Height}
	case tea.KeyPressMsg:
		if message.String() == "ctrl+c" {
			return menu.cancel()
		}
		if menu.editor == nil {
			return menu.updateMenu(message)
		}
	}

	if menu.editor == nil {
		return menu, nil
	}
	// An open editor receives everything else: keys, pasted text, and the new
	// window size, to which its text field adapts.
	var command tea.Cmd
	menu.editor, command = menu.editor.update(message, &menu.draft)
	return menu, command
}

// updateMenu handles a key press on the main menu.
func (menu model) updateMenu(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if menu.askingToDiscard {
		menu.askingToDiscard = false
		if key.String() == "y" {
			return menu.cancel()
		}
		// Every other key means "no": the user gets back to where they were.
		return menu, nil
	}

	rowCount := len(menu.settings) + 2
	switch key.String() {
	case "up", "k":
		// Moving up from the first row continues at the last one, and the other
		// way round. This makes the actions one key press away from the top.
		menu.highlighted = (menu.highlighted + rowCount - 1) % rowCount
	case "down", "j":
		menu.highlighted = (menu.highlighted + 1) % rowCount
	case "enter":
		return menu.activateHighlightedRow()
	case "esc", "q":
		// In every editor esc means "one step back, nothing lost". Here a step
		// back leaves the menu, so esc is easily pressed once too often. What
		// the user changed is not thrown away without a question.
		if menu.hasChanges() {
			menu.askingToDiscard = true
			return menu, nil
		}
		return menu.cancel()
	}
	return menu, nil
}

// hasChanges reports whether the user changed anything since the menu opened.
func (menu model) hasChanges() bool {
	return !reflect.DeepEqual(menu.draft, menu.options.Draft)
}

// confirmRow and cancelRow are the rows of the two actions below the settings.
func (menu model) confirmRow() int { return len(menu.settings) }
func (menu model) cancelRow() int  { return len(menu.settings) + 1 }

func (menu model) activateHighlightedRow() (tea.Model, tea.Cmd) {
	switch menu.highlighted {
	case menu.confirmRow():
		return menu.confirm()
	case menu.cancelRow():
		return menu.cancel()
	}

	highlightedSetting := menu.settings[menu.highlighted]
	if highlightedSetting.lockedIn(menu.options.Mode) {
		return menu, nil
	}
	var command tea.Cmd
	menu.editor, command = openEditor(highlightedSetting, menu.draft, menu.options, menu.screen)
	return menu, command
}

// confirm ends the wizard when the draft has no problems. Otherwise the wizard
// stays open: while the confirm action is highlighted, the panel above it lists
// the problems (see actionPanel).
func (menu model) confirm() (tea.Model, tea.Cmd) {
	if len(problemsOf(menu.options, menu.draft)) > 0 {
		return menu, nil
	}
	menu.confirmed, menu.finished = true, true
	return menu, tea.Quit
}

func (menu model) cancel() (tea.Model, tea.Cmd) {
	menu.confirmed, menu.finished = false, true
	return menu, tea.Quit
}
