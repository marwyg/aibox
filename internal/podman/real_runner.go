package podman

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"strings"

	"github.com/marwyg/aibox/internal/plaintext"
)

// ProgramVariable is the environment variable that names the podman program to
// run instead of "podman". Tests point it at a fake program, and users with an
// unusual installation point it at theirs.
const ProgramVariable = "AIBOX_PODMAN"

// RealRunner runs the podman program on this machine.
type RealRunner struct {
	// Program is the podman program: a name that is looked up in PATH, or a full path.
	Program string
}

// NewRealRunner returns the runner for "podman", or for the program that the
// environment variable AIBOX_PODMAN names. getenv is normally os.Getenv; tests
// pass their own.
func NewRealRunner(getenv func(string) string) RealRunner {
	program := getenv(ProgramVariable)
	if program == "" {
		program = "podman"
	}
	return RealRunner{Program: program}
}

// notifySocketVariable names the address at which systemd waits for a message
// from a program it started as a service. A desktop that systemd starts as a
// service, such as Hyprland through uwsm, passes the variable on to every program
// started from it, aibox included. Podman acts on it as if it had been started as
// a service itself: `podman build` leaves the folder of that address in the
// image, owned by root, where it keeps the service manager of the box user from
// starting, and `podman create` writes the variable into the box. aibox never
// wants podman to report to systemd, so podman does not get the variable.
const notifySocketVariable = "NOTIFY_SOCKET"

// command prepares podman with the given arguments and with the environment of
// aibox, without the variable named by notifySocketVariable.
func (runner RealRunner) command(arguments []string) *exec.Cmd {
	// Starts empty rather than nil: a nil environment would give podman all of
	// aibox's variables, the one to leave out included.
	environment := []string{}
	for _, variable := range os.Environ() {
		if !strings.HasPrefix(variable, notifySocketVariable+"=") {
			environment = append(environment, variable)
		}
	}

	command := exec.Command(runner.Program, arguments...)
	command.Env = environment
	return command
}

// RunCaptured runs podman and returns its standard output. Podman's error output
// is kept too, so that it can become part of the error when podman fails.
func (runner RealRunner) RunCaptured(arguments ...string) (string, error) {
	return runner.runQuietly(nil, arguments)
}

// RunWithInput runs podman like RunCaptured, with input as its standard input.
func (runner RealRunner) RunWithInput(input []byte, arguments ...string) (string, error) {
	return runner.runQuietly(bytes.NewReader(input), arguments)
}

// The most that aibox keeps of what a quiet podman command prints. Some of these
// commands run a program inside a box, and that program decides how much it
// prints: without a limit it could fill the memory of the host computer.
const (
	// Far more than podman prints about the containers of one computer.
	capturedOutputLimit = 16 * 1024 * 1024
	// Podman's own messages are a few lines.
	capturedErrorOutputLimit = 64 * 1024
)

func (runner RealRunner) runQuietly(input io.Reader, arguments []string) (string, error) {
	output := firstBytes{limit: capturedOutputLimit}
	errorOutput := lastBytes{limit: capturedErrorOutputLimit}
	command := runner.command(arguments)
	command.Stdin = input
	command.Stdout = &output
	command.Stderr = &errorOutput

	err := command.Run()
	return string(output.kept), runner.explain(err, arguments, string(errorOutput.kept))
}

// firstBytes keeps the first bytes written to it, up to its limit, and accepts
// the rest without keeping it.
type firstBytes struct {
	limit int
	kept  []byte
}

func (buffer *firstBytes) Write(data []byte) (int, error) {
	if room := buffer.limit - len(buffer.kept); room > 0 {
		buffer.kept = append(buffer.kept, data[:min(room, len(data))]...)
	}
	return len(data), nil
}

// lastBytes keeps the last bytes written to it, up to its limit. The reason for
// a failure is at the end of what a command prints.
type lastBytes struct {
	limit int
	kept  []byte
}

func (buffer *lastBytes) Write(data []byte) (int, error) {
	buffer.kept = append(buffer.kept, data...)
	if excess := len(buffer.kept) - buffer.limit; excess > 0 {
		buffer.kept = append(buffer.kept[:0], buffer.kept[excess:]...)
	}
	return len(data), nil
}

// RunStreamed runs podman with its normal and its error output both going to
// output, in the order podman writes them. The input is left unconnected, so
// podman can never wait for the keyboard.
func (runner RealRunner) RunStreamed(output io.Writer, arguments ...string) error {
	command := runner.command(arguments)
	command.Stdout = output
	command.Stderr = output

	return runner.explain(command.Run(), arguments, "")
}

// RunInteractive runs podman connected to the user's terminal in both directions.
func (runner RealRunner) RunInteractive(arguments ...string) error {
	command := runner.command(arguments)
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr

	return runner.explain(command.Run(), arguments, "")
}

// messageLimit is the most that aibox keeps of podman's message for a failed
// command, in characters. Podman's own messages are far shorter.
const messageLimit = 4000

// explain turns the error of a finished command into one that helps the user:
// a CommandError that carries podman's own message when podman ran and failed, or
// a hint to install podman when it could not be run at all.
func (runner RealRunner) explain(err error, arguments []string, errorOutput string) error {
	if err == nil {
		return nil
	}

	var exitError *exec.ExitError
	if errors.As(err, &exitError) {
		return &CommandError{
			Arguments: arguments,
			ExitCode:  exitError.ExitCode(),
			// The message can come from a program in a box (`podman exec`). It is
			// shown on the terminal and recorded in the log, so it is made plain
			// and short first.
			Message: plaintext.Shortened(plaintext.Clean(strings.TrimSpace(errorOutput)), messageLimit),
		}
	}

	// exec.ErrNotFound: a name that is not in PATH. fs.ErrNotExist: a full path to nothing.
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the podman program %q was not found; install podman "+
			"(on Fedora: `sudo dnf install podman`), or set the %s variable to the full path of your podman program",
			runner.Program, ProgramVariable)
	}

	return fmt.Errorf("running the podman program %q: %w", runner.Program, err)
}
