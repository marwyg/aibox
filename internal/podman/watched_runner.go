package podman

import (
	"io"
	"strings"
	"time"
)

// Invocation describes one run of podman, for the activity log and for --verbose.
type Invocation struct {
	// Arguments are the arguments podman is run with.
	Arguments []string

	// InputSize is the number of bytes given to podman's input. The input itself
	// is never shown: aibox uses it for data that must stay secret, such as the
	// key of the X server.
	InputSize int

	// Duration and Err are known once podman has ended.
	Duration time.Duration
	Err      error
}

// CommandLine returns the podman command as it could be typed into a shell.
func (invocation Invocation) CommandLine() string {
	words := []string{"podman"}
	for _, argument := range invocation.Arguments {
		words = append(words, ShellQuoted(argument))
	}
	return strings.Join(words, " ")
}

// WatchedRunner runs podman through another Runner and tells Starting and
// Finished about every run. Either may be nil.
type WatchedRunner struct {
	Runner   Runner
	Starting func(Invocation)
	Finished func(Invocation)
}

func (watched WatchedRunner) watch(invocation Invocation, run func() error) {
	if watched.Starting != nil {
		watched.Starting(invocation)
	}
	started := time.Now()
	invocation.Err = run()
	invocation.Duration = time.Since(started)
	if watched.Finished != nil {
		watched.Finished(invocation)
	}
}

// RunCaptured runs podman like the watched Runner does.
func (watched WatchedRunner) RunCaptured(arguments ...string) (output string, err error) {
	watched.watch(Invocation{Arguments: arguments}, func() error {
		output, err = watched.Runner.RunCaptured(arguments...)
		return err
	})
	return output, err
}

// RunWithInput runs podman like the watched Runner does.
func (watched WatchedRunner) RunWithInput(input []byte, arguments ...string) (output string, err error) {
	watched.watch(Invocation{Arguments: arguments, InputSize: len(input)}, func() error {
		output, err = watched.Runner.RunWithInput(input, arguments...)
		return err
	})
	return output, err
}

// RunStreamed runs podman like the watched Runner does.
func (watched WatchedRunner) RunStreamed(output io.Writer, arguments ...string) (err error) {
	watched.watch(Invocation{Arguments: arguments}, func() error {
		err = watched.Runner.RunStreamed(output, arguments...)
		return err
	})
	return err
}

// RunInteractive runs podman like the watched Runner does.
func (watched WatchedRunner) RunInteractive(arguments ...string) (err error) {
	watched.watch(Invocation{Arguments: arguments}, func() error {
		err = watched.Runner.RunInteractive(arguments...)
		return err
	})
	return err
}

// ShellQuoted returns an argument so that a shell reads it as one word: as it is
// when that is safe, and in single quotes otherwise. Every command that aibox
// shows for copying goes through it, so that a path with a space stays one path.
func ShellQuoted(argument string) string {
	if argument == "" {
		return "''"
	}
	safe := true
	for _, character := range argument {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-./:=,+@%", character) {
			safe = false
			break
		}
	}
	if safe {
		return argument
	}
	return "'" + strings.ReplaceAll(argument, "'", `'\''`) + "'"
}
