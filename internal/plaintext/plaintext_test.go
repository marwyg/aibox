package plaintext

import (
	"strings"
	"testing"
)

func TestCleanShowsControlCharactersInsteadOfSendingThem(t *testing.T) {
	for _, check := range []struct{ name, text, want string }{
		{"plain text stays", "Error: no such container\n\tat line 2", "Error: no such container\n\tat line 2"},
		{"other languages stay", "Größe: 3 Dateien, 日本語", "Größe: 3 Dateien, 日本語"},
		{"a carriage return cannot hide the start of a line", "harmless\r2026-12-04 09:00:00.000 [4242] ran: podman rm", "harmless^M2026-12-04 09:00:00.000 [4242] ran: podman rm"},
		{"escape codes cannot erase lines or set the title", "\x1b[2K\x1b[1A\x1b]0;owned\x07", "^[[2K^[[1A^[]0;owned^G"},
		{"backspace and delete", "ok\b\b\x7f", "ok^H^H^?"},
		{"the escape codes of 8-bit terminals", "a\u009b2Kb", "a�2Kb"},
		{"text direction cannot be turned around", "safe‮gnp.exe", "safe�gnp.exe"},
		{"a broken character", "a\xffb", "a�b"},
	} {
		if got := Clean(check.text); got != check.want {
			t.Errorf("%s: Clean(%q) = %q, want %q", check.name, check.text, got, check.want)
		}
	}
}

func TestShortenedKeepsTheStartAndTheEnd(t *testing.T) {
	if got := Shortened("short", 10); got != "short" {
		t.Errorf("a short text was changed to %q", got)
	}

	long := "START" + strings.Repeat("x", 1000) + "END"
	got := Shortened(long, 20)

	if !strings.HasPrefix(got, "STARTxxxxx\n") || !strings.HasSuffix(got, "\nxxxxxxxEND") {
		t.Errorf("start or end is missing: %q", got)
	}
	if !strings.Contains(got, "[... 988 characters left out ...]") {
		t.Errorf("the text should say how much was left out: %q", got)
	}
}
