package wizard

import (
	tea "charm.land/bubbletea/v2"

	"github.com/marwyg/aibox/internal/box"
)

// submenu is the screen of a setting that groups others. It works like the main
// menu: it lists its settings with their values, explains the highlighted one,
// and opens an editor for it. It is an editor itself, so the main menu needs to
// know nothing about it.
type submenu struct {
	setting     setting
	options     Options
	highlighted int // index into setting.parts

	// draft is a copy of the draft that the main menu holds, for drawing the
	// values. Every update brings it up to date.
	draft box.Box

	// editor is the screen that changes one setting of the group. It is nil while
	// the submenu itself is shown.
	editor editor

	screen screen // needed to open an editor
}

func newSubmenu(opened setting, draft box.Box, options Options, window screen) submenu {
	return submenu{setting: opened, options: options, draft: draft, screen: window}
}

func (shownMenu submenu) update(message tea.Msg, draft *box.Box) (editor, tea.Cmd) {
	if size, isSize := message.(tea.WindowSizeMsg); isSize {
		shownMenu.screen = screen{width: size.Width, height: size.Height}
	}
	if shownMenu.editor != nil {
		var command tea.Cmd
		shownMenu.editor, command = shownMenu.editor.update(message, draft)
		shownMenu.draft = *draft
		return shownMenu, command
	}

	key, isKey := message.(tea.KeyPressMsg)
	if !isKey {
		return shownMenu, nil
	}
	rowCount := len(shownMenu.setting.parts)
	switch key.String() {
	case "up", "k":
		shownMenu.highlighted = (shownMenu.highlighted + rowCount - 1) % rowCount
	case "down", "j":
		shownMenu.highlighted = (shownMenu.highlighted + 1) % rowCount
	case "enter":
		var command tea.Cmd
		highlightedSetting := shownMenu.setting.parts[shownMenu.highlighted]
		shownMenu.editor, command = openEditor(highlightedSetting, *draft, shownMenu.options, shownMenu.screen)
		return shownMenu, command
	case "esc", "q":
		// Nothing is lost here: each editor has already stored what was accepted.
		return nil, nil
	}
	return shownMenu, nil
}

func (shownMenu submenu) view(window screen) string {
	if shownMenu.editor != nil {
		return shownMenu.editor.view(window)
	}
	width := window.textWidth()

	var everyPanel []string
	for _, part := range shownMenu.setting.parts {
		everyPanel = append(everyPanel, settingPanel(part, shownMenu.draft, shownMenu.options, width))
	}
	return window.page(
		titleStyle.Render(shownMenu.setting.title),
		settingRows(shownMenu.setting.parts, shownMenu.highlighted, shownMenu.draft, shownMenu.options, width),
		withHeightOfTallest(everyPanel[shownMenu.highlighted], everyPanel),
		keyHints(width, "↑/↓ move", "enter open", "esc back to the menu"),
	)
}
