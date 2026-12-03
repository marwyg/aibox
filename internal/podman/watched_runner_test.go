package podman

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestWatchedRunnerTellsAboutEveryRun(t *testing.T) {
	fake := &FakeRunner{}
	fake.Respond([]string{"ps"}, "aibox-webshop running\n", nil)
	failure := &CommandError{ExitCode: 125}
	fake.Respond([]string{"start"}, "", failure)

	var started, finished []Invocation
	watched := WatchedRunner{
		Runner:   fake,
		Starting: func(invocation Invocation) { started = append(started, invocation) },
		Finished: func(invocation Invocation) { finished = append(finished, invocation) },
	}

	output, err := watched.RunCaptured("ps", "--all")
	if output != "aibox-webshop running\n" || err != nil {
		t.Errorf("RunCaptured returned %q, %v", output, err)
	}
	if _, err := watched.RunWithInput([]byte("secret key"), "exec", "--interactive", "aibox-webshop", "cat"); err != nil {
		t.Fatal(err)
	}
	if err := watched.RunStreamed(&bytes.Buffer{}, "build", "."); err != nil {
		t.Fatal(err)
	}
	if err := watched.RunInteractive("start", "aibox-webshop"); !errors.Is(err, failure) {
		t.Errorf("the error of podman must be passed on, got %v", err)
	}

	if len(started) != 4 || len(finished) != 4 {
		t.Fatalf("got %d starts and %d ends, want 4 each", len(started), len(finished))
	}
	if finished[1].InputSize != len("secret key") {
		t.Errorf("the size of the input was not counted: %+v", finished[1])
	}
	if !errors.Is(finished[3].Err, failure) || started[3].Err != nil {
		t.Errorf("the error belongs to the end of a run only: start %+v, end %+v", started[3], finished[3])
	}
	if len(fake.Calls) != 4 || string(fake.Calls[1].Input) != "secret key" {
		t.Errorf("the watched runner did not run podman as asked: %+v", fake.Calls)
	}
}

func TestWatchedRunnerWorksWithoutListeners(t *testing.T) {
	watched := WatchedRunner{Runner: &FakeRunner{}}
	if _, err := watched.RunCaptured("ps"); err != nil {
		t.Fatal(err)
	}
}

func TestCommandLineQuotesWhatAShellWouldSplit(t *testing.T) {
	invocation := Invocation{Arguments: []string{
		"exec", "--user=root", "aibox-webshop", "sh", "-c", `echo "it's here" > /tmp/x`, "",
	}}

	got := invocation.CommandLine()

	want := `podman exec --user=root aibox-webshop sh -c 'echo "it'\''s here" > /tmp/x' ''`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if strings.Contains(Invocation{Arguments: []string{"--publish=127.0.0.1:20000-20002:20000-20002"}}.CommandLine(), "'") {
		t.Error("an argument without special characters should not be quoted")
	}
}
