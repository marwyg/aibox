// Package plaintext makes text that aibox did not write safe to show and to record.
//
// What a program in a box prints reaches aibox in two ways: as the message of a
// podman command that failed, and as the output of installers and builds. aibox
// shows such text on the user's terminal and records it in the activity log,
// outside the box. Left as it is, the text could move the cursor, erase lines
// that aibox wrote, or make a line of the log look like a record of its own. It
// could also be so long that it pushes older records out of the log.
package plaintext

import (
	"fmt"
	"strings"
	"unicode"
)

// Clean returns text with everything replaced that a terminal would act on
// instead of showing it. Line breaks and tabs stay. Control characters appear the
// way `cat -v` shows them (the escape character as ^[, a carriage return as ^M),
// so that a reader of the log sees that they were there.
func Clean(text string) string {
	// Bytes that are no valid character would otherwise reach the terminal as they are.
	text = strings.ToValidUTF8(text, string(unicode.ReplacementChar))
	if !strings.ContainsFunc(text, needsReplacing) {
		return text
	}
	var cleaned strings.Builder
	for _, character := range text {
		switch {
		case !needsReplacing(character):
			cleaned.WriteRune(character)
		case character < 0x20:
			cleaned.WriteByte('^')
			cleaned.WriteRune(character + 0x40)
		case character == 0x7f:
			cleaned.WriteString("^?")
		default:
			cleaned.WriteRune(unicode.ReplacementChar)
		}
	}
	return cleaned.String()
}

func needsReplacing(character rune) bool {
	if character == '\n' || character == '\t' {
		return false
	}
	// Control characters, among them escape, carriage return and backspace.
	if unicode.IsControl(character) {
		return true
	}
	// Characters that change the direction of the text around them. They can
	// make a line read differently from what it holds.
	return unicode.Is(unicode.Bidi_Control, character)
}

// Shortened returns text cut to at most limit characters, plus one line that
// says how much was left out. The start and the end are kept: a command line is
// at the start of a record, and the reason for a failure is at the end of a message.
func Shortened(text string, limit int) string {
	characters := []rune(text)
	if len(characters) <= limit {
		return text
	}
	kept := limit / 2
	return string(characters[:kept]) +
		fmt.Sprintf("\n[... %d characters left out ...]\n", len(characters)-2*kept) +
		string(characters[len(characters)-kept:])
}
