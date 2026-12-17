package wizard

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/marwyg/aibox/internal/box"
)

// columnGap is the empty space between the titles and the values of the settings.
const columnGap = 2

// View is called by Bubble Tea after every Update to draw the current state.
func (menu model) View() tea.View {
	content := menu.menuView()
	if menu.editor != nil {
		content = menu.editor.view(menu.screen)
	}
	view := tea.NewView(content)
	// The wizard uses the whole window, like an installer, and gives the terminal
	// back as it was when it ends.
	view.AltScreen = true
	return view
}

// menuView draws the main menu: the settings with their values, a panel that
// explains the highlighted row, the two actions, and the key hints.
func (menu model) menuView() string {
	texts := menu.options.Mode.texts()
	width := menu.screen.textWidth()

	header := titleStyle.Render(texts.title)
	if texts.introduction != "" {
		header += "\n" + wrap(texts.introduction, width)
	}
	actions := menuRow(menu.highlighted == menu.confirmRow(), texts.confirmLabel) + "\n" +
		menuRow(menu.highlighted == menu.cancelRow(), "Cancel")

	hints := keyHints(width, "↑/↓ move", "enter open", "esc cancel")
	if menu.askingToDiscard {
		hints = keyHints(width, "y leave without saving", "any other key go back")
	}
	return menu.screen.page(
		header,
		settingRows(menu.settings, menu.highlighted, menu.draft, menu.options, width),
		menu.panel(width),
		actions,
		hints,
	)
}

// settingRows draws one line per setting, the titles in a left column and the
// values in a right column. No row is highlighted when the index in highlighted
// is none of a setting.
func settingRows(settings []setting, highlighted int, draft box.Box, options Options, width int) string {
	titleWidth := 0
	for _, menuSetting := range settings {
		titleWidth = max(titleWidth, lipgloss.Width(menuSetting.title))
	}
	titleColumn := lipgloss.NewStyle().Width(titleWidth + columnGap)
	valueWidth := width - lipgloss.Width(plainMark) - titleWidth - columnGap

	var rows []string
	for row, menuSetting := range settings {
		title := titleColumn.Render(menuSetting.title)
		value := menuSetting.shownInMenu(draft, options.Host)
		valueStyle := lipgloss.NewStyle()
		if menuSetting.lockedIn(options.Mode) {
			value += " (cannot be changed)"
			valueStyle = subduedStyle
		}
		// A value that is too long for its column, such as a deep folder,
		// continues on the next line instead of being cut off.
		value = valueStyle.Render(wrapValue(value, valueWidth))
		rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, menuRow(row == highlighted, title), value))
	}
	return strings.Join(rows, "\n")
}

// menuRow draws the left part of a row that the user can move to.
func menuRow(isHighlighted bool, text string) string {
	if isHighlighted {
		return highlightedStyle.Render(highlightMark + text)
	}
	return plainMark + text
}

// panel draws the explanation of the highlighted row. It always has the height of
// the tallest explanation, so that the actions below it stay in place while the
// user moves through the menu.
func (menu model) panel(width int) string {
	var everyPanel []string
	for _, menuSetting := range menu.settings {
		everyPanel = append(everyPanel, settingPanel(menuSetting, menu.draft, menu.options, width))
	}
	everyPanel = append(everyPanel, menu.actionPanel(menu.confirmRow(), width), menu.actionPanel(menu.cancelRow(), width))

	shown := everyPanel[menu.highlighted]
	if menu.askingToDiscard {
		// The question takes the place of the explanation, so nothing moves.
		shown = renderProblems("Leave the menu?", []string{"the settings you changed here will be lost"}, width)
	}
	return withHeightOfTallest(shown, append(everyPanel, shown))
}

// settingPanel explains a setting: what it does and what its current value means
// for the isolation of the box.
func settingPanel(menuSetting setting, draft box.Box, options Options, width int) string {
	explained := menuSetting.explanation(options.Host)
	if menuSetting.choices != nil {
		current := menuSetting.currentChoice(draft, options.Host)
		explained.hostNotes = append(explained.hostNotes, current.hostNote)
		explained.securityNote = current.securityNote
	}
	if menuSetting.lockedIn(options.Mode) {
		// Not a fact about the host, but a remark of the same kind: it is shown
		// in the same place and in the same way.
		explained.hostNotes = append(explained.hostNotes, "This cannot be changed after the box has been created.")
	}
	return explained.render(width)
}

// actionPanel explains an action. For the confirm action it lists instead what
// has to be changed before the draft can be confirmed, if there is anything.
func (menu model) actionPanel(row int, width int) string {
	texts := menu.options.Mode.texts()
	if row == menu.cancelRow() {
		return wrap(texts.cancelDescription, width)
	}
	problems := problemsOf(menu.options, menu.draft)
	if len(problems) > 0 {
		return renderProblems("Please change these settings first:", problems, width)
	}
	description := texts.confirmDescription
	if menu.options.Mode == ModeEdit && menu.options.BoxIsRunning {
		// First, because it is what the user loses at once.
		description = RunningBoxWarning + " " + description
	}
	return wrap(description, width)
}

// WhatBuildingAgainKeeps says what is left of a box after it was built again. The
// menu shows it where `aibox edit` is confirmed, and `aibox rebuild` prints it
// before it starts: afterwards it is too late to save anything.
//
// Building again replaces the whole box with a new one. Only the home directory,
// which lives in its own volume, and the shared folder are carried over, so it is
// not only packages that go.
const WhatBuildingAgainKeeps = "The home directory and the shared folder are kept. Everything else in the box " +
	"is built anew: packages installed by hand, changed system files and the data of services are lost."

// RunningBoxWarning is what the user is told before a running box is built again.
const RunningBoxWarning = "The box is running: it will be stopped, and every program in it ends."
