package cli

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/marwyg/aibox/internal/box"
)

// toolkitDescription is a short form of what the NVIDIA Container Toolkit prints
// for a computer with one NVIDIA card: the card's own devices, among them the
// one that controls its monitors (card1), and the devices all cards share,
// among them nvidia-modeset, which controls monitors too.
const toolkitDescription = `{"cdiVersion":"0.7.0","kind":"nvidia.com/gpu",
"devices":[{"name":"all","containerEdits":{"deviceNodes":[
	{"path":"/dev/nvidia0"},{"path":"/dev/dri/card1"},{"path":"/dev/dri/renderD129"}]}}],
"containerEdits":{"deviceNodes":[
	{"path":"/dev/nvidia-modeset"},{"path":"/dev/nvidia-uvm"},{"path":"/dev/nvidiactl"}]}}`

// newNvidiaTestApp is a test app on a host with an NVIDIA card and the toolkit,
// whose defaults switch the graphics card on, and windows too when withWindows
// is true. It counts how often aibox asks the toolkit.
func newNvidiaTestApp(t *testing.T, withWindows bool) (test *testApp, questionsToToolkit *int) {
	t.Helper()
	test = newTestApp(t)
	test.Host.NvidiaDriverLoaded = true
	test.Host.NvidiaContainerToolkitReady = true
	defaults := openDefaults(test.Host)
	if !withWindows {
		defaults.Display = box.DisplayOff
	}
	if err := test.Store.SaveDefaults(defaults); err != nil {
		t.Fatal(err)
	}

	questionsToToolkit = new(int)
	test.DescribeNvidiaCard = func() ([]byte, error) {
		*questionsToToolkit++
		return []byte(toolkitDescription), nil
	}
	return test, questionsToToolkit
}

// savedDeviceDescription returns a description of devices that aibox saved for podman.
func savedDeviceDescription(t *testing.T, test *testApp, fileName string) string {
	t.Helper()
	description, err := os.ReadFile(test.Store.DeviceDescriptionPath(fileName))
	if err != nil {
		t.Fatalf("aibox did not save %s: %v", fileName, err)
	}
	return string(description)
}

func TestABoxWithAnNvidiaCardAndNoWindowsGetsNoDevicesThatControlMonitors(t *testing.T) {
	test, _ := newNvidiaTestApp(t, false)

	test.mustRun(t, "create", "webshop", "--yes")

	saved := savedDeviceDescription(t, test, "nvidia.json")
	for _, kept := range []string{"/dev/nvidia0", "/dev/dri/renderD129", "/dev/nvidia-uvm", "/dev/nvidiactl"} {
		assertContains(t, saved, `"`+kept+`"`)
	}
	for _, leftOut := range []string{"/dev/dri/card1", "/dev/nvidia-modeset"} {
		if strings.Contains(saved, leftOut) {
			t.Errorf("a box without windows gets %s, which controls monitors:\n%s", leftOut, saved)
		}
	}
	// podman is asked for the card under the name of this description, and told
	// where it is.
	create := test.lastCall(t, "create")
	assertContains(t, create.String(), " --cdi-spec-dir="+test.Store.DeviceDescriptionDirectory()+" ")
	assertContains(t, saved, `"kind": "aibox.local/nvidia"`)
	assertContains(t, create.String(), " --device=aibox.local/nvidia=all ")
	assertContains(t, test.activity.String(),
		"devices of the NVIDIA card that boxes without windows do not get: /dev/dri/card1, /dev/nvidia-modeset")
}

func TestABoxWithAnNvidiaCardAndWindowsGetsTheDevicesThatWindowsNeed(t *testing.T) {
	test, _ := newNvidiaTestApp(t, true)

	test.mustRun(t, "create", "webshop", "--yes")

	saved := savedDeviceDescription(t, test, "nvidia-windows.json")
	for _, kept := range []string{"/dev/nvidia0", "/dev/dri/renderD129", "/dev/dri/card1", "/dev/nvidia-modeset"} {
		assertContains(t, saved, `"`+kept+`"`)
	}
	assertContains(t, saved, `"kind": "aibox.local/nvidia-windows"`)
	assertContains(t, test.lastCall(t, "create").String(), " --device=aibox.local/nvidia-windows=all ")
	assertContains(t, test.activity.String(), "devices of the NVIDIA card that boxes that may open windows do not get: \n")
	// The summary after the build says it too, wrapped to the terminal.
	summary := strings.Join(strings.Fields(test.output.String()), " ")
	assertContains(t, summary, "Because the box may open windows, it also gets the devices of the NVIDIA card that control your monitors.")
}

func TestStartingABoxWithAnNvidiaCardDescribesTheCardAnew(t *testing.T) {
	test, questionsToToolkit := newNvidiaTestApp(t, false)
	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "exited", 20000, 3), nil)
	// What an earlier driver left behind must not survive the start.
	for _, fileName := range []string{"nvidia.json", "nvidia-windows.json"} {
		if err := test.Store.SaveDeviceDescription(fileName, []byte("from an earlier driver")); err != nil {
			t.Fatal(err)
		}
	}
	questionsBefore := *questionsToToolkit

	test.mustRun(t, "start", "webshop")

	if *questionsToToolkit != questionsBefore+1 {
		t.Errorf("the toolkit was asked %d times for the start, want once", *questionsToToolkit-questionsBefore)
	}
	assertContains(t, savedDeviceDescription(t, test, "nvidia.json"), `"aibox.local/nvidia"`)
	assertContains(t, savedDeviceDescription(t, test, "nvidia-windows.json"), `"aibox.local/nvidia-windows"`)
	assertContains(t, test.lastCall(t, "start").String(), "start --cdi-spec-dir="+test.Store.DeviceDescriptionDirectory()+" aibox-webshop")
}

func TestABoxWhoseNvidiaCardCannotBePreparedDoesNotStart(t *testing.T) {
	test, _ := newNvidiaTestApp(t, false)
	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "exited", 20000, 3), nil)
	test.DescribeNvidiaCard = func() ([]byte, error) {
		return nil, errors.New("`nvidia-ctk cdi generate --format=json` failed: exit status 1: failed to initialize NVML")
	}
	callsBefore := len(test.podman.Calls)

	err := test.run("start", "webshop")

	if err == nil {
		t.Fatal("the start succeeded without a description of the NVIDIA card")
	}
	for _, want := range []string{`preparing the NVIDIA graphics card for box "webshop"`, "failed to initialize NVML", "`aibox edit webshop`"} {
		assertContains(t, err.Error(), want)
	}
	if slices.Contains(test.podmanCommands()[callsBefore:], "start") {
		t.Error("podman start was run although the NVIDIA card could not be prepared")
	}
}

func TestABoxWhoseNvidiaCardCannotBePreparedIsNotBuilt(t *testing.T) {
	test, _ := newNvidiaTestApp(t, false)
	test.DescribeNvidiaCard = func() ([]byte, error) { return []byte("not a description"), nil }

	err := test.run("create", "webshop", "--yes")

	if err == nil || !strings.Contains(err.Error(), "preparing the NVIDIA graphics card") {
		t.Fatalf("got %v, want an error about the NVIDIA card", err)
	}
	// The build takes minutes; the error must come before it.
	for _, command := range test.podmanCommands() {
		if command == "build" || command == "create" {
			t.Errorf("podman %s was run although the NVIDIA card could not be prepared", command)
		}
	}
}

func TestABoxWithoutTheGraphicsCardDoesNotAskTheNvidiaToolkit(t *testing.T) {
	test, questionsToToolkit := newNvidiaTestApp(t, false)
	defaults := openDefaults(test.Host)
	defaults.GPU = false
	if err := test.Store.SaveDefaults(defaults); err != nil {
		t.Fatal(err)
	}

	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "exited", 20000, 3), nil)
	test.mustRun(t, "start", "webshop")

	if *questionsToToolkit != 0 {
		t.Errorf("the toolkit was asked %d times for a box without the graphics card", *questionsToToolkit)
	}
	// Also a box without the card may only use aibox's descriptions of devices.
	assertContains(t, test.lastCall(t, "start").String(), "--cdi-spec-dir=")
	if strings.Contains(test.lastCall(t, "create").String(), "nvidia") {
		t.Errorf("a box without the graphics card is created with the NVIDIA card: %s", test.lastCall(t, "create"))
	}
}

// stoppedBoxWithNvidiaCard is what `podman ps` says about a stopped box that was
// created with the NVIDIA card.
const stoppedBoxWithNvidiaCard = `[{"Names":["aibox-webshop"],"State":"exited",` +
	`"Labels":{"aibox":"true","aibox.nvidia-card":"true"},"Ports":[{"host_port":20000,"range":3}]}]`

func TestABoxBuiltWithTheNvidiaCardSaysWhyItCannotStartWithoutIt(t *testing.T) {
	cases := []struct {
		name          string
		driverLoaded  bool
		toolkitReady  bool
		wantInMessage []string
	}{
		{"the external card is not connected", false, true,
			[]string{"no NVIDIA driver is loaded now", "connect the card", "`aibox rebuild webshop`"}},
		{"the toolkit was removed", true, false,
			[]string{"the NVIDIA Container Toolkit is not installed now", "`aibox doctor`", "`aibox rebuild webshop`"}},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			test, questionsToToolkit := newNvidiaTestApp(t, false)
			test.mustRun(t, "create", "webshop", "--yes")
			test.Host.NvidiaDriverLoaded = testCase.driverLoaded
			test.Host.NvidiaContainerToolkitReady = testCase.toolkitReady
			test.podman.Respond([]string{"ps"}, stoppedBoxWithNvidiaCard, nil)
			questionsBefore, callsBefore := *questionsToToolkit, len(test.podman.Calls)

			err := test.run("start", "webshop")

			if err == nil {
				t.Fatal("the box started without its NVIDIA card")
			}
			for _, want := range append(testCase.wantInMessage, `starting box "webshop"`) {
				assertContains(t, err.Error(), want)
			}
			// The message comes before podman tries and fails in its own words.
			if slices.Contains(test.podmanCommands()[callsBefore:], "start") {
				t.Error("podman start was run although the NVIDIA card is missing")
			}
			if *questionsToToolkit != questionsBefore {
				t.Error("the toolkit was asked although the card is missing")
			}
		})
	}
}

// Switching the graphics card off saves the new settings before the build. When
// that build fails, the box keeps the container it had, which still has the card.
func TestABoxThatStillHasTheNvidiaCardStartsAfterTheCardWasSwitchedOffInItsSettings(t *testing.T) {
	test, questionsToToolkit := newNvidiaTestApp(t, false)
	test.mustRun(t, "create", "webshop", "--yes")
	savedBox, err := test.Store.LoadBox("webshop")
	if err != nil {
		t.Fatal(err)
	}
	savedBox.GPU = false
	if err := test.Store.SaveBox(savedBox); err != nil {
		t.Fatal(err)
	}
	test.podman.Respond([]string{"ps"}, stoppedBoxWithNvidiaCard, nil)
	questionsBefore := *questionsToToolkit

	test.mustRun(t, "start", "webshop")

	assertContains(t, test.lastCall(t, "start").String(), "aibox-webshop")
	// The container needs a description that fits the driver installed now.
	if *questionsToToolkit != questionsBefore+1 {
		t.Errorf("the toolkit was asked %d times for the start, want once", *questionsToToolkit-questionsBefore)
	}
}
