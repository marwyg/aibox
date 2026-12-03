package cli

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func TestFormatErrorWrapsLinesAtWordsAndKeepsIndentedLines(t *testing.T) {
	message := "aibox: the settings of the box are saved. To change them and build again, run `aibox edit webshop`.\n" +
		"\n" +
		"    podman unshare rm -rf /home/anna/aibox/webshop/a/very/long/path/that/must/stay/in/one/piece/when/printed"

	// Output that is not a terminal is wrapped at 80 characters.
	got := FormatError(message, &bytes.Buffer{})

	want := "aibox: the settings of the box are saved. To change them and build again, run\n" +
		"`aibox edit webshop`.\n" +
		"\n" +
		"    podman unshare rm -rf /home/anna/aibox/webshop/a/very/long/path/that/must/stay/in/one/piece/when/printed"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	for _, line := range strings.Split(got, "\n") {
		if len(line) > 80 && !strings.HasPrefix(line, " ") {
			t.Errorf("line longer than 80 characters: %q", line)
		}
	}
}

func TestWrappingNeverSplitsACommand(t *testing.T) {
	lines := wrapWords("The AI agent is unknown to aibox; remove it with `aibox edit r5-beta`, or describe it.", 50)

	for _, line := range lines {
		if strings.Count(line, "`")%2 == 1 {
			t.Errorf("a command was split over two lines: %q", lines)
		}
	}
	if !slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, "`aibox edit r5-beta`,") }) {
		t.Errorf("got %q", lines)
	}
}

func TestALoneBacktickDoesNotStopTheWrapping(t *testing.T) {
	lines := wrapWords("podman said: unexpected ` in the middle of a long message that has to wrap somewhere", 30)

	if len(lines) < 3 {
		t.Errorf("the text after the lone backtick should still wrap, got %q", lines)
	}
}
