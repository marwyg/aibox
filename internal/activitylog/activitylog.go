// Package activitylog keeps a record of what aibox did: which command was run,
// what the computer looked like, which settings were chosen or changed, which
// questions were answered how, every podman command with its result, and how the
// command ended.
//
// The record helps to find out afterwards what led to a problem, and it lets a
// person (or an AI) check that aibox did what the settings say: almost all of the
// isolation of a box is decided by the podman commands, and all of them are here.
//
// The log never holds secrets or file contents. Data that aibox passes into a box
// through podman's input, such as the key of the X server, is only counted.
package activitylog

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/marwyg/aibox/internal/plaintext"
)

// MaximumSize is the size in bytes from which the log is started afresh. The
// previous log is kept next to it with ".1" added, so the log never takes more
// than about twice this size.
const MaximumSize = 1 << 20

// MaximumRecordSize is the most one record holds, in characters. A longer record
// keeps its start and its end. The longest record aibox writes itself, the
// settings of a box with its packages, is a few thousand characters.
const MaximumRecordSize = 16 * 1024

// Log writes records to the log file. The zero value and a nil *Log record nothing,
// so code that records something never needs to check whether there is a log.
type Log struct {
	output  io.Writer
	process int
	now     func() time.Time
}

// New returns a log that writes to output. process is the number that tells the
// records of aibox commands apart that run at the same time, normally os.Getpid();
// now is normally time.Now.
func New(output io.Writer, process int, now func() time.Time) *Log {
	return &Log{output: output, process: process, now: now}
}

// Open opens the log file at path for adding records, and creates it when it does
// not exist. Only the user can read it, because it names folders and boxes. A log
// that has grown beyond MaximumSize is moved aside first. The caller closes the
// returned file when aibox ends.
func Open(path string) (*Log, io.Closer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, nil, err
	}
	if info, err := os.Stat(path); err == nil && info.Size() >= MaximumSize {
		if err := os.Rename(path, path+".1"); err != nil {
			return nil, nil, err
		}
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return nil, nil, err
	}
	// A file that existed before may have been readable by others.
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return nil, nil, err
	}
	return New(file, os.Getpid(), time.Now), file, nil
}

// looksLikeARecord matches a line that starts the way Record starts every line:
// with a time and a process number.
var looksLikeARecord = regexp.MustCompile(`^\s*\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}(\.\d+)? \[\d+\]`)

// Record adds one record. Every line of it starts with the time and the process
// number, so that each line can be found and read on its own. A record that cannot
// be written is lost silently: the log must never stop aibox from working.
func (log *Log) Record(format string, values ...any) {
	if log == nil || log.output == nil {
		return
	}
	prefix := fmt.Sprintf("%s [%d] ", log.now().Format("2006-01-02 15:04:05.000"), log.process)
	text := strings.TrimRight(fmt.Sprintf(format, values...), "\n")
	// Records hold text that aibox did not write: what podman and programs in a
	// box printed, and what the user typed. Whatever the source, a record must not
	// be able to change how the log looks in a terminal, or to crowd out the
	// records before it.
	text = plaintext.Shortened(plaintext.Clean(text), MaximumRecordSize)

	var record strings.Builder
	for index, line := range strings.Split(text, "\n") {
		record.WriteString(prefix)
		if index > 0 {
			// Lines after the first are indented, so that a record of several
			// lines reads as one.
			record.WriteString("    ")
			if looksLikeARecord.MatchString(line) {
				// Text from a box inside a record, for example in podman's
				// message for a failed command, must not read like a record
				// of its own to someone who looks through the log.
				record.WriteString("| ")
			}
		}
		record.WriteString(line)
		record.WriteString("\n")
	}
	// One write per record, so that records of commands running at the same
	// time do not get mixed up line by line.
	_, _ = io.WriteString(log.output, record.String())
}
