package podman

import (
	"io"
	"strings"
)

// FakeRunner is a Runner for tests. It runs nothing: it records every call and
// answers with what the test told it to answer. A call that the test said nothing
// about succeeds with empty output.
//
// It lives in a normal file, not a _test file, so that the tests of other packages
// can use it too. The zero value is ready to use:
//
//	fake := &podman.FakeRunner{}
//	fake.Respond([]string{"version"}, "5.8.9\n", nil)
//	client := podman.NewClient(fake, "/home/anna/.local/share/aibox/devices")
type FakeRunner struct {
	// Calls lists every call made so far, oldest first.
	Calls []Call

	responses []fakeResponse
}

// Call is one recorded call of a FakeRunner.
type Call struct {
	Mode      Mode
	Arguments []string

	// Input is what the call gave podman to read. Only RunWithInput gives any.
	Input []byte
}

// String shows the call the way a test failure should print it, for example
// "captured: ps --all".
func (call Call) String() string {
	return string(call.Mode) + ": " + strings.Join(call.Arguments, " ")
}

// Mode says which of the four Runner methods a call used.
type Mode string

const (
	Captured    Mode = "captured"    // RunCaptured
	WithInput   Mode = "with input"  // RunWithInput
	Streamed    Mode = "streamed"    // RunStreamed
	Interactive Mode = "interactive" // RunInteractive
)

// fakeResponse is the scripted answer for every call whose arguments start with argumentPrefix.
type fakeResponse struct {
	argumentPrefix []string
	output         string
	err            error

	// laterOutputs are the outputs for the following calls, one per call, when the
	// answer changes from call to call (see RespondInTurn).
	laterOutputs []string

	// once marks an answer for the next matching call only (see RespondOnce).
	once bool
}

// Respond tells the fake how to answer every later call whose arguments start
// with argumentPrefix: with this output and this error. When several prefixes
// match a call, the one given last wins, so a test can change an answer halfway
// through. The output reaches the caller through RunCaptured and RunWithInput,
// and RunStreamed writes it to its output.
//
// To imitate a failing podman, pass a *CommandError with the exit code and
// message podman would give.
func (fake *FakeRunner) Respond(argumentPrefix []string, output string, err error) {
	fake.responses = append(fake.responses, fakeResponse{argumentPrefix: argumentPrefix, output: output, err: err})
}

// RespondInTurn is like Respond, but the matching calls get the outputs one
// after the other, and every call after them gets the last one. It imitates a
// podman whose answer changes in between, for example the id of an image before
// and after a build.
func (fake *FakeRunner) RespondInTurn(argumentPrefix []string, outputs ...string) {
	fake.responses = append(fake.responses, fakeResponse{argumentPrefix: argumentPrefix, output: outputs[0], laterOutputs: outputs[1:]})
}

// RespondOnce is like Respond, but only the next matching call gets this answer;
// the calls after it get the answer they would have got without it. It imitates
// a podman whose answer changes once, for example a program that is missing
// until it has been installed.
func (fake *FakeRunner) RespondOnce(argumentPrefix []string, output string, err error) {
	fake.responses = append(fake.responses, fakeResponse{argumentPrefix: argumentPrefix, output: output, err: err, once: true})
}

// RunCaptured records the call and returns the scripted output and error.
func (fake *FakeRunner) RunCaptured(arguments ...string) (string, error) {
	return fake.record(Captured, arguments)
}

// RunWithInput records the call with its input and returns the scripted output and error.
func (fake *FakeRunner) RunWithInput(input []byte, arguments ...string) (string, error) {
	output, err := fake.record(WithInput, arguments)
	fake.Calls[len(fake.Calls)-1].Input = input
	return output, err
}

// RunStreamed records the call, writes the scripted output to output and
// returns the scripted error.
func (fake *FakeRunner) RunStreamed(output io.Writer, arguments ...string) error {
	scriptedOutput, err := fake.record(Streamed, arguments)
	_, _ = io.WriteString(output, scriptedOutput)
	return err
}

// RunInteractive records the call and returns the scripted error.
func (fake *FakeRunner) RunInteractive(arguments ...string) error {
	_, err := fake.record(Interactive, arguments)
	return err
}

func (fake *FakeRunner) record(mode Mode, arguments []string) (string, error) {
	fake.Calls = append(fake.Calls, Call{Mode: mode, Arguments: arguments})

	for i := len(fake.responses) - 1; i >= 0; i-- {
		response := &fake.responses[i]
		if startsWith(arguments, response.argumentPrefix) {
			if response.once {
				output, err := response.output, response.err
				fake.responses = append(fake.responses[:i], fake.responses[i+1:]...)
				return output, err
			}
			output := response.output
			if len(response.laterOutputs) > 0 {
				response.output, response.laterOutputs = response.laterOutputs[0], response.laterOutputs[1:]
			}
			return output, response.err
		}
	}
	return "", nil
}

// startsWith reports whether the first arguments are exactly the ones in prefix.
func startsWith(arguments, prefix []string) bool {
	if len(arguments) < len(prefix) {
		return false
	}
	for i := range prefix {
		if arguments[i] != prefix[i] {
			return false
		}
	}
	return true
}
