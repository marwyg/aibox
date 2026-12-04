package activitylog

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixedTime() time.Time {
	return time.Date(2026, 11, 27, 14, 3, 12, 345_000_000, time.Local)
}

func TestRecordStartsEveryLineWithTimeAndProcess(t *testing.T) {
	var output bytes.Buffer
	log := New(&output, 4711, fixedTime)

	log.Record("aibox %s", "create webshop")
	log.Record("settings:\nrelease = %q\nsystemd = true\n", "latest")

	want := "" +
		"2026-11-27 14:03:12.345 [4711] aibox create webshop\n" +
		"2026-11-27 14:03:12.345 [4711] settings:\n" +
		"2026-11-27 14:03:12.345 [4711]     release = \"latest\"\n" +
		"2026-11-27 14:03:12.345 [4711]     systemd = true\n"
	if output.String() != want {
		t.Errorf("got\n%s\nwant\n%s", output.String(), want)
	}
}

func TestRecordCannotBeMadeToLookLikeAnotherRecord(t *testing.T) {
	var output bytes.Buffer
	log := New(&output, 4711, fixedTime)

	// A program in a box prints this, and it becomes part of a record.
	log.Record("ran: podman exec\n→ exit status 1: %s", "harmless\r2026-12-04 09:00:00.000 [4242] ran: podman rm --all\x1b[2K\x1b[1A")

	want := "" +
		"2026-11-27 14:03:12.345 [4711] ran: podman exec\n" +
		"2026-11-27 14:03:12.345 [4711]     → exit status 1: harmless^M2026-12-04 09:00:00.000 [4242] ran: podman rm --all^[[2K^[[1A\n"
	if output.String() != want {
		t.Errorf("got\n%q\nwant\n%q", output.String(), want)
	}
}

func TestRecordMarksALineInsideARecordThatLooksLikeARecord(t *testing.T) {
	var output bytes.Buffer
	log := New(&output, 4711, fixedTime)

	// The second line is what a program in a box printed, inside an error text.
	log.Record("failed: starting the container: Error:\n2026-12-04 09:00:00.000 [4242] ran: podman rm --force --all\nsee the log")

	want := "" +
		"2026-11-27 14:03:12.345 [4711] failed: starting the container: Error:\n" +
		"2026-11-27 14:03:12.345 [4711]     | 2026-12-04 09:00:00.000 [4242] ran: podman rm --force --all\n" +
		"2026-11-27 14:03:12.345 [4711]     see the log\n"
	if output.String() != want {
		t.Errorf("got\n%s\nwant\n%s", output.String(), want)
	}
}

func TestRecordShortensAVeryLongRecord(t *testing.T) {
	var output bytes.Buffer
	log := New(&output, 4711, fixedTime)

	log.Record("ran: podman exec\n→ %s\nthe end", strings.Repeat("x", 2*MaximumRecordSize))

	written := output.String()
	if len(written) > MaximumRecordSize+1000 {
		t.Errorf("the record has %d characters, want about %d at most", len(written), MaximumRecordSize)
	}
	// The command at the start and the result at the end are what a reader needs.
	for _, wanted := range []string{"ran: podman exec", "characters left out", "the end"} {
		if !strings.Contains(written, wanted) {
			t.Errorf("the record does not contain %q", wanted)
		}
	}
}

func TestANilLogRecordsNothing(t *testing.T) {
	var log *Log
	log.Record("nothing %d", 1) // must not panic
	(&Log{}).Record("nothing either")
}

func TestOpenCreatesAFileOnlyTheUserCanRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "aibox.log")

	log, file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	log.Record("hello")
	file.Close()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("the log has mode %v, want 0600", info.Mode().Perm())
	}
	content, _ := os.ReadFile(path)
	if !strings.HasSuffix(string(content), "] hello\n") {
		t.Errorf("got %q", content)
	}
}

func TestOpenAddsToTheLogAndMakesAnOpenFilePrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "aibox.log")
	if err := os.WriteFile(path, []byte("earlier\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	log, file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	log.Record("later")
	file.Close()

	content, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(content), "earlier\n") || !strings.Contains(string(content), "] later\n") {
		t.Errorf("the earlier records must be kept: %q", content)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("the log has mode %v, want 0600", info.Mode().Perm())
	}
}

func TestOpenMovesAFullLogAside(t *testing.T) {
	path := filepath.Join(t.TempDir(), "aibox.log")
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), MaximumSize), 0o600); err != nil {
		t.Fatal(err)
	}

	log, file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	log.Record("fresh")
	file.Close()

	if info, err := os.Stat(path + ".1"); err != nil || info.Size() != MaximumSize {
		t.Errorf("the full log should be kept as aibox.log.1: %v", err)
	}
	content, _ := os.ReadFile(path)
	if !strings.HasSuffix(string(content), "] fresh\n") || len(content) > 100 {
		t.Errorf("the new log should start afresh, got %d bytes", len(content))
	}
}
