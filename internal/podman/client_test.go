package podman

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// testDeviceDirectory stands for aibox's folder of device descriptions.
const testDeviceDirectory = "/home/anna/.local/share/aibox/devices"

// readSample returns a file from testdata/. The samples have the shape of what
// podman 5 prints.
func readSample(t *testing.T, fileName string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", fileName))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// podmanFailure imitates podman ending with this exit status and this message.
func podmanFailure(exitCode int, message string) error {
	return &CommandError{ExitCode: exitCode, Message: message}
}

func TestEachOperationRunsTheRightPodmanCommand(t *testing.T) {
	cases := []struct {
		name    string
		operate func(client Client) error
		want    Call
	}{
		{
			name:    "Version asks for the version of the installed podman only",
			operate: func(client Client) error { _, err := client.Version(); return err },
			want:    Call{Mode: Captured, Arguments: []string{"version", "--format", "{{.Client.Version}}"}},
		},
		{
			name: "BuildImage shows the build to the user",
			operate: func(client Client) error {
				return client.BuildImage("localhost/aibox-demo", "/data/boxes/demo/Containerfile", "/data/boxes/demo", io.Discard)
			},
			want: Call{Mode: Streamed, Arguments: []string{"build", "--tag", "localhost/aibox-demo", "--file", "/data/boxes/demo/Containerfile", "/data/boxes/demo"}},
		},
		{
			name: "CreateContainer puts create and aibox's device folder in front of the flags and the image, which it passes on unchanged",
			operate: func(client Client) error {
				return client.CreateContainer([]string{"--name=aibox-demo", "localhost/aibox-demo"})
			},
			want: Call{Mode: Captured, Arguments: []string{"create", "--cdi-spec-dir=" + testDeviceDirectory, "--name=aibox-demo", "localhost/aibox-demo"}},
		},
		{
			// The devices of a box are read at every start; see deviceDescriptionFlag.
			name:    "StartContainer gives podman aibox's device folder",
			operate: func(client Client) error { return client.StartContainer("aibox-demo") },
			want:    Call{Mode: Captured, Arguments: []string{"start", "--cdi-spec-dir=" + testDeviceDirectory, "aibox-demo"}},
		},
		{
			name:    "StopContainer",
			operate: func(client Client) error { return client.StopContainer("aibox-demo") },
			want:    Call{Mode: Captured, Arguments: []string{"stop", "aibox-demo"}},
		},
		{
			name: "EnterContainer opens a login shell on the user's terminal",
			operate: func(client Client) error {
				_, err := client.EnterContainer("aibox-demo", "anna", "/home/anna/host-share")
				return err
			},
			want: Call{Mode: Interactive, Arguments: []string{"exec", "--interactive", "--tty", "--user", "anna", "--workdir", "/home/anna/host-share", "aibox-demo", "/bin/bash", "--login"}},
		},
		{
			name:    "ContainerState asks for exactly this name among all containers",
			operate: func(client Client) error { _, err := client.ContainerState("aibox-demo"); return err },
			want:    Call{Mode: Captured, Arguments: []string{"ps", "--all", "--format", "json", "--filter", "name=^aibox-demo$"}},
		},
		{
			name:    "ContainerStates asks for the containers of aibox only",
			operate: func(client Client) error { _, err := client.ContainerStates(); return err },
			want:    Call{Mode: Captured, Arguments: []string{"ps", "--all", "--format", "json", "--filter", "label=aibox=true"}},
		},
		{
			name:    "PublishedHostPorts asks for every container, running or not",
			operate: func(client Client) error { _, err := client.PublishedHostPorts(); return err },
			want:    Call{Mode: Captured, Arguments: []string{"ps", "--all", "--format", "json"}},
		},
		{
			name:    "RemoveContainer stops a running container and accepts a missing one",
			operate: func(client Client) error { return client.RemoveContainer("aibox-demo") },
			want:    Call{Mode: Captured, Arguments: []string{"rm", "--force", "--ignore", "aibox-demo"}},
		},
		{
			name:    "RemoveImage accepts a missing image",
			operate: func(client Client) error { return client.RemoveImage("localhost/aibox-demo") },
			want:    Call{Mode: Captured, Arguments: []string{"rmi", "--ignore", "localhost/aibox-demo"}},
		},
		{
			name:    "RemoveVolume",
			operate: func(client Client) error { return client.RemoveVolume("aibox-demo-home") },
			want:    Call{Mode: Captured, Arguments: []string{"volume", "rm", "aibox-demo-home"}},
		},
		{
			name:    "ImageExists",
			operate: func(client Client) error { _, err := client.ImageExists("localhost/aibox-demo"); return err },
			want:    Call{Mode: Captured, Arguments: []string{"image", "exists", "localhost/aibox-demo"}},
		},
		{
			name:    "VolumeExists",
			operate: func(client Client) error { _, err := client.VolumeExists("aibox-demo-home"); return err },
			want:    Call{Mode: Captured, Arguments: []string{"volume", "exists", "aibox-demo-home"}},
		},
		{
			name:    "WaitForUserSession runs its waiting script as root inside the box, with the user as argument",
			operate: func(client Client) error { return client.WaitForUserSession("aibox-demo", "anna") },
			want:    Call{Mode: Captured, Arguments: []string{"exec", "aibox-demo", "sh", "-c", waitForUserSessionScript, "sh", "anna"}},
		},
		{
			name: "CopyXAuthority passes the key as input, never as an argument",
			operate: func(client Client) error {
				return client.CopyXAuthority("aibox-demo", "anna", "/run/aibox/Xauthority", []byte("secret"))
			},
			want: Call{
				Mode:      WithInput,
				Arguments: []string{"exec", "--interactive", "--user=root", "aibox-demo", "sh", "-c", copyXAuthorityScript, "sh", "anna", "/run/aibox/Xauthority"},
				Input:     []byte("secret"),
			},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fake := &FakeRunner{}

			if err := testCase.operate(NewClient(fake, testDeviceDirectory)); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(fake.Calls) != 1 {
				t.Fatalf("podman was called %d times, want once: %v", len(fake.Calls), fake.Calls)
			}
			if got := fake.Calls[0]; !reflect.DeepEqual(got, testCase.want) {
				t.Errorf("podman was called with\n  %v\nwant\n  %v", got, testCase.want)
			}
		})
	}
}

func TestEachOperationExplainsAFailureOfPodman(t *testing.T) {
	cases := []struct {
		name        string
		operate     func(client Client) error
		wantContext string
	}{
		{"Version", func(client Client) error { _, err := client.Version(); return err }, "asking podman for its version"},
		{"BuildImage", func(client Client) error {
			return client.BuildImage("localhost/aibox-demo", "Containerfile", ".", io.Discard)
		}, `building the image "localhost/aibox-demo"`},
		{"CreateContainer", func(client Client) error { return client.CreateContainer([]string{"localhost/aibox-demo"}) }, "creating the container"},
		{"StartContainer", func(client Client) error { return client.StartContainer("aibox-demo") }, `starting the container "aibox-demo"`},
		{"StopContainer", func(client Client) error { return client.StopContainer("aibox-demo") }, `stopping the container "aibox-demo"`},
		{"EnterContainer", func(client Client) error {
			_, err := client.EnterContainer("aibox-demo", "anna", "/home/anna")
			return err
		}, `opening a shell in the container "aibox-demo"`},
		{"ContainerState", func(client Client) error { _, err := client.ContainerState("aibox-demo"); return err }, `looking up the container "aibox-demo"`},
		{"ContainerStates", func(client Client) error { _, err := client.ContainerStates(); return err }, "listing the containers of aibox"},
		{"PublishedHostPorts", func(client Client) error { _, err := client.PublishedHostPorts(); return err }, "listing the ports that containers publish"},
		{"RemoveContainer", func(client Client) error { return client.RemoveContainer("aibox-demo") }, `removing the container "aibox-demo"`},
		{"RemoveImage", func(client Client) error { return client.RemoveImage("localhost/aibox-demo") }, `removing the image "localhost/aibox-demo"`},
		{"RemoveVolume", func(client Client) error { return client.RemoveVolume("aibox-demo-home") }, `removing the volume "aibox-demo-home"`},
		{"ImageExists", func(client Client) error { _, err := client.ImageExists("localhost/aibox-demo"); return err }, `checking for the image "localhost/aibox-demo"`},
		{"VolumeExists", func(client Client) error { _, err := client.VolumeExists("aibox-demo-home"); return err }, `checking for the volume "aibox-demo-home"`},
		{"ImageID", func(client Client) error { _, err := client.ImageID("localhost/aibox-demo"); return err }, `checking for the image "localhost/aibox-demo"`},
		{"WaitForUserSession", func(client Client) error { return client.WaitForUserSession("aibox-demo", "anna") }, `waiting for the session of user "anna"`},
		{"CopyXAuthority", func(client Client) error {
			return client.CopyXAuthority("aibox-demo", "anna", "/run/aibox/Xauthority", nil)
		}, `copying the key of the X server into the container "aibox-demo"`},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fake := &FakeRunner{}
			// An empty prefix matches every call. 125 is podman's status for its own failures.
			fake.Respond(nil, "", podmanFailure(125, "Error: the storage is broken"))

			err := testCase.operate(NewClient(fake, testDeviceDirectory))

			if err == nil {
				t.Fatal("got no error although podman failed")
			}
			if !strings.Contains(err.Error(), testCase.wantContext) {
				t.Errorf("the error does not say what aibox was doing (%q): %v", testCase.wantContext, err)
			}
			if !strings.Contains(err.Error(), "Error: the storage is broken") {
				t.Errorf("the error does not contain podman's own message: %v", err)
			}
		})
	}
}

func TestVersionRemovesTheLineEnd(t *testing.T) {
	fake := &FakeRunner{}
	fake.Respond([]string{"version"}, "5.8.9\n", nil)

	version, err := NewClient(fake, testDeviceDirectory).Version()

	if err != nil || version != "5.8.9" {
		t.Errorf("got %q and error %v, want \"5.8.9\"", version, err)
	}
}

func TestEnterContainerTreatsTheExitStatusOfTheShellAsNormal(t *testing.T) {
	// The statuses in the second half were tried on real podman 5.8.9.
	cases := []struct {
		name      string
		exitCode  int
		wantError bool
	}{
		{"the last command the user typed failed", 1, false},
		{"the user pressed Ctrl-C and then left the shell", 130, false},
		{"the user typed `exit 3`", 3, false},
		{"the last command the user typed was mistyped (command not found)", 127, false},
		{"the last command the user typed could not be run (no permission)", 126, false},
		{"the container was not running: the caller finds that out", 255, false},
		{"podman itself failed before it ran anything", 125, true},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fake := &FakeRunner{}
			fake.Respond([]string{"exec"}, "", podmanFailure(testCase.exitCode, ""))

			shellStatus, err := NewClient(fake, testDeviceDirectory).EnterContainer("aibox-demo", "anna", "/home/anna")

			if gotError := err != nil; gotError != testCase.wantError {
				t.Errorf("exit status %d: got error %v, want an error: %v", testCase.exitCode, err, testCase.wantError)
			}
			if !testCase.wantError && shellStatus != testCase.exitCode {
				t.Errorf("got the shell status %d, want %d", shellStatus, testCase.exitCode)
			}
		})
	}
}

func TestEnterContainerReportsThatPodmanCouldNotBeStarted(t *testing.T) {
	fake := &FakeRunner{}
	fake.Respond([]string{"exec"}, "", errors.New("the podman program was not found"))

	_, err := NewClient(fake, testDeviceDirectory).EnterContainer("aibox-demo", "anna", "/home/anna")

	if err == nil || !strings.Contains(err.Error(), "was not found") {
		t.Errorf("got %v, want the error of the runner", err)
	}
}

func TestContainerStatesReadsTheListFromPodman(t *testing.T) {
	fake := &FakeRunner{}
	fake.Respond([]string{"ps"}, readSample(t, "ps-aibox.json"), nil)

	states, err := NewClient(fake, testDeviceDirectory).ContainerStates()
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]ContainerState{
		"aibox-demo":   ContainerRunning,
		"aibox-web":    ContainerStopped, // created, never started
		"aibox-old":    ContainerStopped, // exited
		"aibox-frozen": ContainerStopped, // paused: it exists and cannot be entered
	}
	if !reflect.DeepEqual(states, want) {
		t.Errorf("got %v, want %v", states, want)
	}
	if state := states["aibox-unknown"]; state != ContainerMissing {
		t.Errorf("a name that is not in the map gives %v, want %v", state, ContainerMissing)
	}
}

func TestContainersReadsTheFingerprintOfTheSettings(t *testing.T) {
	fake := &FakeRunner{}
	fake.Respond([]string{"ps"}, readSample(t, "ps-aibox.json"), nil)

	containers, err := NewClient(fake, testDeviceDirectory).Containers()
	if err != nil {
		t.Fatal(err)
	}

	if got := containers["aibox-demo"]; got != (Container{State: ContainerRunning, SettingsFingerprint: "fa47929de41aea8a"}) {
		t.Errorf("got %+v for the container with the label", got)
	}
	// A container that an older aibox created has no such label.
	if got := containers["aibox-web"]; got != (Container{State: ContainerStopped}) {
		t.Errorf("got %+v for the container without the label", got)
	}
	if got := containers["aibox-unknown"]; got != (Container{}) {
		t.Errorf("a name that is not in the map gives %+v, want a missing container", got)
	}
}

func TestContainersReadWhetherTheBoxWasCreatedWithTheNvidiaCard(t *testing.T) {
	fake := &FakeRunner{}
	fake.Respond([]string{"ps"}, `[
		{"Names":["aibox-ai"],"State":"exited","Labels":{"aibox":"true","aibox.nvidia-card":"true"}},
		{"Names":["aibox-web"],"State":"exited","Labels":{"aibox":"true"}}]`, nil)

	containers, err := NewClient(fake, testDeviceDirectory).Containers()
	if err != nil {
		t.Fatal(err)
	}

	if !containers["aibox-ai"].HasNvidiaCard {
		t.Error("the container with the label was not read as having the NVIDIA card")
	}
	if containers["aibox-web"].HasNvidiaCard {
		t.Error("the container without the label was read as having the NVIDIA card")
	}
}

func TestContainerState(t *testing.T) {
	cases := []struct {
		name          string
		containerName string
		podmanOutput  string
		want          ContainerState
	}{
		{"finds a running container", "aibox-demo", readSample(t, "ps-aibox.json"), ContainerRunning},
		{"calls a container that was never started stopped", "aibox-web", readSample(t, "ps-aibox.json"), ContainerStopped},
		{"calls an exited container stopped", "aibox-old", readSample(t, "ps-aibox.json"), ContainerStopped},
		{"does not mistake a longer name for the one asked for", "aibox-dem", readSample(t, "ps-aibox.json"), ContainerMissing},
		{"reads an empty list as missing", "aibox-demo", "[]\n", ContainerMissing},
		{"reads no output at all as missing", "aibox-demo", "", ContainerMissing},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fake := &FakeRunner{}
			fake.Respond([]string{"ps"}, testCase.podmanOutput, nil)

			state, err := NewClient(fake, testDeviceDirectory).ContainerState(testCase.containerName)

			if err != nil {
				t.Fatal(err)
			}
			if state != testCase.want {
				t.Errorf("got %v, want %v", state, testCase.want)
			}
		})
	}
}

func TestContainerStateQuotesTheNameForTheFilter(t *testing.T) {
	fake := &FakeRunner{}

	if _, err := NewClient(fake, testDeviceDirectory).ContainerState("my.box"); err != nil {
		t.Fatal(err)
	}

	// Without quoting, the "." would match any character.
	want := []string{"ps", "--all", "--format", "json", "--filter", `name=^my\.box$`}
	if got := fake.Calls[0].Arguments; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestContainerListThatIsNotJSONIsAnError(t *testing.T) {
	fake := &FakeRunner{}
	fake.Respond([]string{"ps"}, "CONTAINER ID  IMAGE  COMMAND\n", nil)

	_, err := NewClient(fake, testDeviceDirectory).ContainerStates()

	if err == nil || !strings.Contains(err.Error(), "reading the container list that podman printed") {
		t.Errorf("got %v, want an error about the unreadable list", err)
	}
}

func TestPublishedHostPorts(t *testing.T) {
	fake := &FakeRunner{}
	fake.Respond([]string{"ps"}, readSample(t, "ps-all.json"), nil)

	ports, err := NewClient(fake, testDeviceDirectory).PublishedHostPorts()
	if err != nil {
		t.Fatal(err)
	}

	want := []int{
		5000,                // a stopped container of another program
		5353,                // a UDP port of a pod, reported by both of its containers
		8080,                // a TCP port of the same pod
		20000, 20001, 20002, // a running box with a range of three ports
		20003,        // a box that was created and never started
		20010, 20011, // a paused box
	}
	if !reflect.DeepEqual(ports, want) {
		t.Errorf("got %v, want %v", ports, want)
	}
}

func TestPublishedHostPortsWithoutContainers(t *testing.T) {
	fake := &FakeRunner{}
	fake.Respond([]string{"ps"}, "[]\n", nil)

	ports, err := NewClient(fake, testDeviceDirectory).PublishedHostPorts()

	if err != nil || len(ports) != 0 {
		t.Errorf("got %v and error %v, want no ports", ports, err)
	}
}

func TestRemoveVolumeAcceptsAMissingVolume(t *testing.T) {
	fake := &FakeRunner{}
	fake.Respond([]string{"volume", "rm"}, "", podmanFailure(1, "Error: no volume with name \"aibox-demo-home\" found: no such volume"))

	if err := NewClient(fake, testDeviceDirectory).RemoveVolume("aibox-demo-home"); err != nil {
		t.Errorf("removing a missing volume failed: %v", err)
	}
}

func TestRemoveVolumeRefusesAVolumeInUse(t *testing.T) {
	fake := &FakeRunner{}
	fake.Respond([]string{"volume", "rm"}, "", podmanFailure(2, "Error: volume aibox-demo-home is being used by the following container(s): 9f2c4b7d1e3a: volume is being used"))

	err := NewClient(fake, testDeviceDirectory).RemoveVolume("aibox-demo-home")

	if err == nil || !strings.Contains(err.Error(), "is being used") {
		t.Errorf("got %v, want podman's message that the volume is in use", err)
	}
}

func TestExistsReadsTheExitStatus(t *testing.T) {
	cases := []struct {
		name       string
		podmanErr  error
		wantExists bool
		wantError  bool
	}{
		{"exit status 0 means yes", nil, true, false},
		{"exit status 1 means no", podmanFailure(1, ""), false, false},
		{"any other exit status is a failure", podmanFailure(125, "Error: the storage is broken"), false, true},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fake := &FakeRunner{}
			fake.Respond([]string{"image", "exists"}, "", testCase.podmanErr)
			fake.Respond([]string{"volume", "exists"}, "", testCase.podmanErr)
			client := NewClient(fake, testDeviceDirectory)

			imageExists, imageErr := client.ImageExists("localhost/aibox-demo")
			volumeExists, volumeErr := client.VolumeExists("aibox-demo-home")

			if imageExists != testCase.wantExists || (imageErr != nil) != testCase.wantError {
				t.Errorf("ImageExists: got %v and error %v", imageExists, imageErr)
			}
			if volumeExists != testCase.wantExists || (volumeErr != nil) != testCase.wantError {
				t.Errorf("VolumeExists: got %v and error %v", volumeExists, volumeErr)
			}
		})
	}
}

func TestBuildFreshImageIgnoresEarlierBuilds(t *testing.T) {
	fake := &FakeRunner{}
	client := NewClient(fake, testDeviceDirectory)

	if err := client.BuildFreshImage("localhost/aibox-demo", "/boxes/demo/Containerfile", "/boxes/demo", io.Discard); err != nil {
		t.Fatal(err)
	}

	got := fake.Calls[0].String()
	want := "streamed: build --no-cache --pull=newer --tag localhost/aibox-demo --file /boxes/demo/Containerfile /boxes/demo"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestImageIDReturnsTheIdOfTheImageWithThisName(t *testing.T) {
	fake := &FakeRunner{}
	fake.Respond([]string{"image", "inspect"}, "sha256:abc123\n", nil)

	got, err := NewClient(fake, testDeviceDirectory).ImageID("localhost/aibox-demo")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "sha256:abc123" {
		t.Errorf("got %q, want the id without the line end", got)
	}
	want := []Call{
		{Mode: Captured, Arguments: []string{"image", "exists", "localhost/aibox-demo"}},
		{Mode: Captured, Arguments: []string{"image", "inspect", "--format", "{{.Id}}", "localhost/aibox-demo"}},
	}
	if !reflect.DeepEqual(fake.Calls, want) {
		t.Errorf("podman was called as\n  %v\nwant\n  %v", fake.Calls, want)
	}
}

func TestImageIDIsEmptyWhenThereIsNoImage(t *testing.T) {
	fake := &FakeRunner{}
	fake.Respond([]string{"image", "exists"}, "", podmanFailure(1, ""))

	got, err := NewClient(fake, testDeviceDirectory).ImageID("localhost/aibox-demo")

	if err != nil || got != "" {
		t.Errorf("got %q and %v, want no id and no error", got, err)
	}
	if len(fake.Calls) != 1 {
		t.Errorf("podman was called %d times, want once: an image that does not exist cannot be inspected", len(fake.Calls))
	}
}
