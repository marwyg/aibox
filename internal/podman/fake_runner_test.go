package podman

import (
	"errors"
	"io"
	"reflect"
	"testing"
)

func TestFakeRunnerRecordsEveryCallInOrder(t *testing.T) {
	fake := &FakeRunner{}

	fake.RunCaptured("ps", "--all")
	fake.RunWithInput([]byte("key"), "exec", "--interactive", "aibox-demo", "cat")
	fake.RunStreamed(io.Discard, "build", ".")
	fake.RunInteractive("exec", "aibox-demo", "/bin/bash")

	want := []Call{
		{Mode: Captured, Arguments: []string{"ps", "--all"}},
		{Mode: WithInput, Arguments: []string{"exec", "--interactive", "aibox-demo", "cat"}, Input: []byte("key")},
		{Mode: Streamed, Arguments: []string{"build", "."}},
		{Mode: Interactive, Arguments: []string{"exec", "aibox-demo", "/bin/bash"}},
	}
	if !reflect.DeepEqual(fake.Calls, want) {
		t.Errorf("got %v, want %v", fake.Calls, want)
	}
	if text := fake.Calls[0].String(); text != "captured: ps --all" {
		t.Errorf("a call prints as %q, want \"captured: ps --all\"", text)
	}
}

func TestFakeRunnerAnswersAsScripted(t *testing.T) {
	failure := errors.New("no such container")

	cases := []struct {
		name       string
		arguments  []string
		wantOutput string
		wantErr    error
	}{
		{"succeeds with empty output when nothing was scripted for the call", []string{"start", "aibox-demo"}, "", nil},
		{"answers a call that starts with a scripted prefix", []string{"ps", "--all", "--format", "json"}, "[]", nil},
		{"lets the prefix given last win", []string{"volume", "exists", "aibox-demo-home"}, "", failure},
		{"keeps an earlier answer for calls the later prefix does not match", []string{"volume", "ls"}, "aibox-demo-home", nil},
		{"does not match a call that is shorter than the prefix", []string{"ps"}, "", nil},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fake := &FakeRunner{}
			fake.Respond([]string{"ps", "--all"}, "[]", nil)
			fake.Respond([]string{"volume"}, "aibox-demo-home", nil)
			fake.Respond([]string{"volume", "exists"}, "", failure)

			output, err := fake.RunCaptured(testCase.arguments...)

			if output != testCase.wantOutput || err != testCase.wantErr {
				t.Errorf("got output %q and error %v, want %q and %v", output, err, testCase.wantOutput, testCase.wantErr)
			}
		})
	}
}

func TestFakeRunnerReturnsTheScriptedErrorInEveryMode(t *testing.T) {
	failure := errors.New("the build failed")
	fake := &FakeRunner{}
	fake.Respond(nil, "", failure)

	if _, err := fake.RunCaptured("ps"); err != failure {
		t.Errorf("RunCaptured: got %v", err)
	}
	if _, err := fake.RunWithInput(nil, "exec"); err != failure {
		t.Errorf("RunWithInput: got %v", err)
	}
	if err := fake.RunStreamed(io.Discard, "build"); err != failure {
		t.Errorf("RunStreamed: got %v", err)
	}
	if err := fake.RunInteractive("exec"); err != failure {
		t.Errorf("RunInteractive: got %v", err)
	}
}

func TestFakeRunnerCanAnswerEachCallInTurn(t *testing.T) {
	fake := &FakeRunner{}
	fake.RespondInTurn([]string{"image", "inspect"}, "old", "new")

	var got []string
	for range 3 {
		output, _ := fake.RunCaptured("image", "inspect", "demo")
		got = append(got, output)
	}
	if want := []string{"old", "new", "new"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v: each call takes the next answer, and the last one stays", got, want)
	}
}

func TestFakeRunnerCanAnswerTheNextCallDifferently(t *testing.T) {
	fake := &FakeRunner{}
	fake.Respond([]string{"exec"}, "installed\n", nil)
	fake.RespondOnce([]string{"exec"}, "", &CommandError{ExitCode: 127})

	if _, err := fake.RunCaptured("exec", "claude"); err == nil {
		t.Error("the first call should get the one-time answer")
	}
	for range 2 {
		if output, err := fake.RunCaptured("exec", "claude"); output != "installed\n" || err != nil {
			t.Errorf("later calls should get the lasting answer, got %q, %v", output, err)
		}
	}
}
