// Package podman is the only place in aibox that runs podman.
//
// Callers use a Client, which has one method per thing aibox asks podman to do:
// build an image, create a container, find out whether a container is running, and
// so on. The methods know the podman arguments and how to read podman's output;
// callers never see either. The one exception is CreateContainer, whose flags are
// decided in package container.
//
// A Client runs podman through a Runner. The program uses RealRunner; tests use
// FakeRunner, which only records what would have been run.
package podman

import (
	"fmt"
	"io"
	"strings"
)

// Runner runs the podman program with the given arguments. There are four ways
// to run it because podman is used for four kinds of work.
type Runner interface {
	// RunCaptured runs podman quietly and returns what it printed. It is for
	// commands whose output aibox reads itself.
	RunCaptured(arguments ...string) (output string, err error)

	// RunWithInput runs podman quietly like RunCaptured and gives it input to read.
	// It is for passing data into a box that must not appear on a command line,
	// where every user of the computer could read it.
	RunWithInput(input []byte, arguments ...string) (output string, err error)

	// RunStreamed runs podman and writes everything it prints to output while it
	// works. It is for slow commands whose progress the user wants to follow, such
	// as building an image. Podman cannot read the keyboard.
	RunStreamed(output io.Writer, arguments ...string) error

	// RunInteractive hands the terminal, keyboard included, to podman until it
	// ends. It is for a shell inside a box.
	RunInteractive(arguments ...string) error
}

// CommandError says that podman ran and ended with a failure.
type CommandError struct {
	// Arguments are the arguments podman was run with.
	Arguments []string

	// ExitCode is podman's exit status. Some commands use it to answer a question:
	// `podman image exists` ends with 1 to say "no".
	ExitCode int

	// Message is what podman wrote to its error output. It is empty when podman
	// was not run with RunCaptured, because the message then went straight to the
	// user's terminal.
	Message string
}

// Error describes the failure with the command line that failed and podman's own message.
func (commandError *CommandError) Error() string {
	commandLine := "podman " + strings.Join(commandError.Arguments, " ")
	if commandError.Message == "" {
		return fmt.Sprintf("`%s` failed with exit status %d; podman's own message is shown above",
			commandLine, commandError.ExitCode)
	}
	return fmt.Sprintf("`%s` failed with exit status %d: %s", commandLine, commandError.ExitCode, commandError.Message)
}
