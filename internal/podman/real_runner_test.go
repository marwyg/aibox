package podman

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakePodmanScript stands in for the podman program. It prints its arguments,
// one per line. When the first argument is "fail" it complains on its error
// output and ends with status 3, for "quiet" it prints nothing, for "echo-input"
// it prints what it reads, for "both-outputs" it writes to both outputs, and for
// "report-environment" it writes two of its environment variables into the file
// named by the second argument.
const fakePodmanScript = `#!/bin/sh
if [ "$1" = "fail" ]; then
	echo "Error: no such container $2" >&2
	exit 3
fi
if [ "$1" = "fail-like-a-box" ]; then
	# What a program in a box could print to forge a line of the log.
	printf 'harmless\r2026-12-04 09:00:00.000 [4242] ran: podman rm --all\033[2K\n' >&2
	exit 1
fi
if [ "$1" = "fail-loudly" ]; then
	echo "START" >&2
	head -c 300000 /dev/zero | tr '\0' 'x' >&2
	echo "THE REASON" >&2
	exit 1
fi
if [ "$1" = "print-a-lot" ]; then
	head -c "$2" /dev/zero | tr '\0' 'x'
	exit 0
fi
if [ "$1" = "report-environment" ]; then
	echo "NOTIFY_SOCKET=${NOTIFY_SOCKET-not set}" > "$2"
	echo "XDG_RUNTIME_DIR=${XDG_RUNTIME_DIR-not set}" >> "$2"
	exit 0
fi
if [ "$1" = "quiet" ]; then
	exit 0
fi
if [ "$1" = "echo-input" ]; then
	cat
	exit 0
fi
if [ "$1" = "both-outputs" ]; then
	echo "STEP 1/2: FROM fedora"
	echo "warning: something" >&2
	exit 0
fi
for argument in "$@"; do
	echo "$argument"
done
`

// runnerForFakePodman writes the script into a temporary folder and returns a
// runner that was pointed at it the way a user would do it: through AIBOX_PODMAN.
func runnerForFakePodman(t *testing.T) RealRunner {
	t.Helper()
	scriptPath := filepath.Join(t.TempDir(), "fake-podman")
	if err := os.WriteFile(scriptPath, []byte(fakePodmanScript), 0o755); err != nil {
		t.Fatal(err)
	}

	environment := map[string]string{"AIBOX_PODMAN": scriptPath}
	return NewRealRunner(func(name string) string { return environment[name] })
}

func TestNewRealRunnerChoosesTheProgram(t *testing.T) {
	withoutVariable := NewRealRunner(func(string) string { return "" })
	if withoutVariable.Program != "podman" {
		t.Errorf("without AIBOX_PODMAN the program is %q, want \"podman\"", withoutVariable.Program)
	}

	withVariable := NewRealRunner(func(name string) string {
		if name == "AIBOX_PODMAN" {
			return "/opt/podman/bin/podman"
		}
		return ""
	})
	if withVariable.Program != "/opt/podman/bin/podman" {
		t.Errorf("with AIBOX_PODMAN the program is %q, want the value of the variable", withVariable.Program)
	}
}

func TestRealRunnerRunsTheProgramNamedByTheVariable(t *testing.T) {
	runner := runnerForFakePodman(t)

	output, err := runner.RunCaptured("ps", "--all", "--filter", "label=aibox=true")

	if err != nil {
		t.Fatal(err)
	}
	if want := "ps\n--all\n--filter\nlabel=aibox=true\n"; output != want {
		t.Errorf("got output %q, want %q", output, want)
	}
}

func TestRealRunnerPutsPodmansOwnMessageIntoTheError(t *testing.T) {
	runner := runnerForFakePodman(t)

	_, err := runner.RunCaptured("fail", "aibox-demo")

	var commandError *CommandError
	if !errors.As(err, &commandError) {
		t.Fatalf("got %v, want a *CommandError", err)
	}
	if commandError.ExitCode != 3 {
		t.Errorf("got exit status %d, want 3", commandError.ExitCode)
	}
	if commandError.Message != "Error: no such container aibox-demo" {
		t.Errorf("got message %q, want what the program wrote to its error output", commandError.Message)
	}
	for _, wanted := range []string{"podman fail aibox-demo", "exit status 3", "Error: no such container aibox-demo"} {
		if !strings.Contains(err.Error(), wanted) {
			t.Errorf("the error text does not contain %q: %v", wanted, err)
		}
	}
}

func TestRealRunnerMakesAMessageFromABoxPlain(t *testing.T) {
	runner := runnerForFakePodman(t)

	_, err := runner.RunCaptured("fail-like-a-box")

	// The carriage return would hide the start of the line, and the escape code
	// would erase it. Both must arrive as visible text.
	want := "harmless^M2026-12-04 09:00:00.000 [4242] ran: podman rm --all^[[2K"
	var commandError *CommandError
	if !errors.As(err, &commandError) || commandError.Message != want {
		t.Errorf("got %v, want a *CommandError with the message %q", err, want)
	}
}

func TestRealRunnerKeepsOnlyTheEndOfALongMessage(t *testing.T) {
	runner := runnerForFakePodman(t)

	_, err := runner.RunCaptured("fail-loudly")

	var commandError *CommandError
	if !errors.As(err, &commandError) {
		t.Fatalf("got %v, want a *CommandError", err)
	}
	if length := len(commandError.Message); length > messageLimit+100 {
		t.Errorf("the message has %d characters, want about %d at most", length, messageLimit)
	}
	if !strings.HasSuffix(commandError.Message, "THE REASON") {
		t.Errorf("the end of the message, which holds the reason, is missing: ...%q",
			commandError.Message[max(0, len(commandError.Message)-40):])
	}
}

func TestRealRunnerDoesNotKeepOutputWithoutLimit(t *testing.T) {
	runner := runnerForFakePodman(t)

	output, err := runner.RunCaptured("print-a-lot", "17000000")

	if err != nil {
		t.Fatal(err)
	}
	if len(output) != capturedOutputLimit {
		t.Errorf("kept %d bytes of output, want the limit of %d", len(output), capturedOutputLimit)
	}
}

func TestRealRunnerReportsTheExitStatusWhenTheOutputWentToTheTerminal(t *testing.T) {
	runner := runnerForFakePodman(t)

	modes := map[string]func(arguments ...string) error{
		"RunStreamed": func(arguments ...string) error {
			return runner.RunStreamed(io.Discard, arguments...)
		},
		"RunInteractive": runner.RunInteractive,
	}
	for name, run := range modes {
		t.Run(name, func(t *testing.T) {
			if err := run("quiet"); err != nil {
				t.Errorf("a successful run returned %v", err)
			}

			err := run("fail", "aibox-demo")

			var commandError *CommandError
			if !errors.As(err, &commandError) {
				t.Fatalf("got %v, want a *CommandError", err)
			}
			if commandError.ExitCode != 3 {
				t.Errorf("got exit status %d, want 3", commandError.ExitCode)
			}
			if !strings.Contains(err.Error(), "shown above") {
				t.Errorf("the error does not point the user to podman's message on the terminal: %v", err)
			}
		})
	}
}

func TestRealRunnerSuggestsInstallingPodmanWhenItIsNotFound(t *testing.T) {
	cases := []struct {
		name    string
		program string
	}{
		{"a program name that is not in PATH", "aibox-test-no-such-podman"},
		{"a full path that does not exist", filepath.Join(t.TempDir(), "no-such-podman")},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			runner := RealRunner{Program: testCase.program}

			_, err := runner.RunCaptured("version")

			if err == nil {
				t.Fatal("got no error")
			}
			for _, wanted := range []string{testCase.program, "was not found", "install podman", "AIBOX_PODMAN"} {
				if !strings.Contains(err.Error(), wanted) {
					t.Errorf("the error does not contain %q: %v", wanted, err)
				}
			}
		})
	}
}

func TestRealRunnerGivesTheInputToTheProgram(t *testing.T) {
	runner := runnerForFakePodman(t)

	output, err := runner.RunWithInput([]byte("the key\x00\x01"), "echo-input")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if output != "the key\x00\x01" {
		t.Errorf("the program read %q, want the input unchanged", output)
	}
}

func TestRealRunnerStreamsBothOutputsToTheWriter(t *testing.T) {
	runner := runnerForFakePodman(t)

	var output bytes.Buffer
	if err := runner.RunStreamed(&output, "both-outputs"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if output.String() != "STEP 1/2: FROM fedora\nwarning: something\n" {
		t.Errorf("got %q, want the normal and the error output in the order they were written", output.String())
	}
}

func TestRealRunnerDoesNotGivePodmanTheNotifySocketOfTheHost(t *testing.T) {
	// A desktop that systemd starts as a service, such as Hyprland through uwsm,
	// passes NOTIFY_SOCKET on to every program, aibox included. Every other
	// variable must still reach podman: it needs XDG_RUNTIME_DIR, for example.
	t.Setenv("NOTIFY_SOCKET", "/run/user/1000/systemd/notify")
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	runner := runnerForFakePodman(t)

	modes := map[string]func(arguments ...string) error{
		"RunCaptured": func(arguments ...string) error {
			_, err := runner.RunCaptured(arguments...)
			return err
		},
		"RunWithInput": func(arguments ...string) error {
			_, err := runner.RunWithInput(nil, arguments...)
			return err
		},
		"RunStreamed": func(arguments ...string) error {
			return runner.RunStreamed(io.Discard, arguments...)
		},
		"RunInteractive": runner.RunInteractive,
	}
	for name, run := range modes {
		t.Run(name, func(t *testing.T) {
			reportFile := filepath.Join(t.TempDir(), "environment")
			if err := run("report-environment", reportFile); err != nil {
				t.Fatal(err)
			}

			report, err := os.ReadFile(reportFile)
			if err != nil {
				t.Fatal(err)
			}
			want := "NOTIFY_SOCKET=not set\nXDG_RUNTIME_DIR=/run/user/1000\n"
			if string(report) != want {
				t.Errorf("podman saw\n%s\nwant\n%s", report, want)
			}
		})
	}
}
