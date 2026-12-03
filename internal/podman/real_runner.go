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

// RunCaptured runs podman and returns its standard output. Podman's error output
// is kept too, so that it can become part of the error when podman fails.
func (runner RealRunner) RunCaptured(arguments ...string) (string, error) {
	var output, errorOutput bytes.Buffer
	command := exec.Command(runner.Program, arguments...)
	command.Stdout = &output
	command.Stderr = &errorOutput

	err := command.Run()
	return output.String(), runner.explain(err, arguments, errorOutput.String())
}

// RunWithInput runs podman like RunCaptured, with input as its standard input.
func (runner RealRunner) RunWithInput(input []byte, arguments ...string) (string, error) {
	var output, errorOutput bytes.Buffer
	command := exec.Command(runner.Program, arguments...)
	command.Stdin = bytes.NewReader(input)
	command.Stdout = &output
	command.Stderr = &errorOutput

	err := command.Run()
	return output.String(), runner.explain(err, arguments, errorOutput.String())
}

// RunStreamed runs podman with its normal and its error output both going to
// output, in the order podman writes them. The input is left unconnected, so
// podman can never wait for the keyboard.
func (runner RealRunner) RunStreamed(output io.Writer, arguments ...string) error {
	command := exec.Command(runner.Program, arguments...)
	command.Stdout = output
	command.Stderr = output

	return runner.explain(command.Run(), arguments, "")
}

// RunInteractive runs podman connected to the user's terminal in both directions.
func (runner RealRunner) RunInteractive(arguments ...string) error {
	command := exec.Command(runner.Program, arguments...)
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr

	return runner.explain(command.Run(), arguments, "")
}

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
			Message:   strings.TrimSpace(errorOutput),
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
