package wizard

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// The styles use the terminal's own basic colours, so they fit light and dark
// colour schemes alike. Nothing relies on colour alone: the highlighted row also
// has a ">" in front, and notes start with a word such as "Security:".
var (
	titleStyle       = lipgloss.NewStyle().Bold(true)
	highlightedStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Cyan)
	subduedStyle     = lipgloss.NewStyle().Faint(true)
	hostNoteStyle    = lipgloss.NewStyle().Bold(true)
	securityStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Yellow)
	problemStyle     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Red)
)

const (
	// highlightMark stands in front of the highlighted row, plainMark in front of
	// the others so that all rows line up.
	highlightMark = "> "
	plainMark     = "  "

	// marginWidth is the empty space left and right of everything.
	marginWidth = 2

	// Lines much longer than this are tiring to read, so text does not use the
	// full width of a very wide terminal.
	maximumTextWidth = 96

	// minimumTextWidth keeps wrapping sensible in a terminal that is narrower
	// than any text could reasonably fit in.
	minimumTextWidth = 20
)

// screen is the size of the terminal window.
type screen struct {
	width  int
	height int
}

// textWidth is how many columns a line of text may use.
func (window screen) textWidth() int {
	width := window.width - 2*marginWidth
	return max(minimumTextWidth, min(width, maximumTextWidth))
}

// page lays out a whole screen from its sections, top to bottom. The sections are
// separated by blank lines when the window is tall enough for that; in a shorter
// window some or all of the blank lines are left out. When even that does not fit, the screen
// says so instead of silently cutting off its last lines, which hold the actions
// and the key hints.
func (window screen) page(sections ...string) string {
	contentHeight := 0
	for _, section := range sections {
		contentHeight += lipgloss.Height(section)
	}
	heightWithBlankLines := contentHeight + len(sections) - 1

	var content string
	switch {
	case heightWithBlankLines <= window.height:
		content = strings.Join(sections, "\n\n")
	case contentHeight <= window.height:
		// Blank lines are left out from the top down, as many as needed. The
		// lower ones are kept as long as possible: they set the explanation and
		// the actions apart from the list.
		blankLines := window.height - contentHeight
		content = sections[0]
		for gap, section := range sections[1:] {
			if gap >= len(sections)-1-blankLines {
				content += "\n"
			}
			content += "\n" + section
		}
	default:
		content = wrap(fmt.Sprintf("This window is too small to show the settings. Please make it at "+
			"least %d lines high, or press ctrl+c to cancel.", contentHeight), window.textWidth())
	}
	return lipgloss.NewStyle().PaddingLeft(marginWidth).Render(content)
}

// wrap breaks text into lines of at most the given width.
func wrap(text string, width int) string {
	return lipgloss.Wrap(text, width, "")
}

// wrapValue breaks the value of a setting into lines of at most the given width.
// A value that lists several things, such as "54 packages, user anna", is broken
// after a comma, so that each of them stays in one piece. What is too long for a
// line of its own is broken anywhere, also after a slash, because a long folder
// path has no spaces.
func wrapValue(value string, width int) string {
	const separator = ", "
	var lines []string
	line := ""
	for _, entry := range strings.SplitAfter(value, separator) {
		// The space behind the comma may stand beyond the edge: it is cut off.
		if line != "" && lipgloss.Width(strings.TrimRight(line+entry, " ")) > width {
			lines = append(lines, strings.TrimRight(line, " "))
			line = ""
		}
		line += entry
	}
	lines = append(lines, line)
	return lipgloss.Wrap(strings.Join(lines, "\n"), width, "/")
}

// An explanation is what a screen tells the user about a setting or about one
// choice: what it does, what is special on this computer, and what it means for
// the isolation of the box.
type explanation struct {
	description  string
	hostNotes    []string // shown as "Note:"; empty strings are skipped
	securityNote string   // shown as "Security:"; may be empty
}

// render returns the explanation as wrapped text.
func (explained explanation) render(width int) string {
	paragraphs := []string{wrap(explained.description, width)}
	for _, hostNote := range explained.hostNotes {
		if hostNote != "" {
			paragraphs = append(paragraphs, wrap(hostNoteStyle.Render("Note:")+" "+hostNote, width))
		}
	}
	if explained.securityNote != "" {
		paragraphs = append(paragraphs, wrap(securityStyle.Render("Security:")+" "+explained.securityNote, width))
	}
	return strings.Join(paragraphs, "\n")
}

// withHeightOfTallest returns the shown text with empty lines added below it,
// until it is as tall as the tallest of the alternatives. Screens use it for text
// that changes as the user moves, so that what follows below stays in place.
func withHeightOfTallest(shown string, alternatives []string) string {
	height := 0
	for _, alternative := range alternatives {
		height = max(height, lipgloss.Height(alternative))
	}
	return shown + strings.Repeat("\n", height-lipgloss.Height(shown))
}

// keyHints returns the line at the bottom of a screen that says which keys do what.
func keyHints(width int, hints ...string) string {
	return subduedStyle.Render(wrap(strings.Join(hints, " · "), width))
}

// renderProblems returns a heading and the problems below it, one per line.
func renderProblems(heading string, problems []string, width int) string {
	lines := []string{problemStyle.Render(heading)}
	for _, problem := range problems {
		// The lines of a long problem continue below its text, not below the dash.
		wrapped := wrap(capitalized(problem), width-2)
		lines = append(lines, "- "+strings.ReplaceAll(wrapped, "\n", "\n  "))
	}
	return strings.Join(lines, "\n")
}

// capitalized returns the text with its first letter in upper case. The problems
// that package box reports are worded like Go errors and start in lower case, so
// that they also read well after "aibox: ..." on the command line; on screen they
// stand alone as sentences.
func capitalized(text string) string {
	if text == "" || text[0] < 'a' || text[0] > 'z' {
		return text
	}
	return strings.ToUpper(text[:1]) + text[1:]
}
