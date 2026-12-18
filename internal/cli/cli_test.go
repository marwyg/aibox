package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marwyg/aibox/internal/activitylog"
	"github.com/marwyg/aibox/internal/agents"
	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/host"
	"github.com/marwyg/aibox/internal/picker"
	"github.com/marwyg/aibox/internal/podman"
	"github.com/marwyg/aibox/internal/wizard"
	"github.com/marwyg/aibox/internal/xauthority"
)

// testApp is an App that works in a temporary folder with a fake podman, plus
// what the tests look at afterwards.
type testApp struct {
	*App
	podman *podman.FakeRunner
	output *bytes.Buffer

	// activity holds the activity log, errorOutput what --verbose shows.
	activity    *bytes.Buffer
	errorOutput *bytes.Buffer

	// wizardModes lists the modes in which the menu was shown, in order.
	wizardModes []wizard.Mode
}

// newTestApp returns an app for a user "anna" on a GNOME desktop whose home
// directory is a temporary folder. The menu confirms whatever it is given, until
// a test replaces RunWizard.
func newTestApp(t *testing.T) *testApp {
	t.Helper()
	homeDirectory := t.TempDir()

	test := &testApp{podman: &podman.FakeRunner{}, output: &bytes.Buffer{}, activity: &bytes.Buffer{}, errorOutput: &bytes.Buffer{}}
	test.App = &App{
		Store: box.StoreFor(homeDirectory, func(string) string { return "" }),
		Host: host.Host{
			Username:      "anna",
			UserID:        1000,
			HomeDirectory: homeDirectory,
			Desktop:       "GNOME",
			WaylandSocket: "/run/user/1000/wayland-0",
			RenderDevices: []string{"/dev/dri/renderD128"},
		},
		Output: test.output,
		Input:  strings.NewReader(""),
		RunWizard: func(options wizard.Options) (box.Box, bool, error) {
			test.wizardModes = append(test.wizardModes, options.Mode)
			return options.Draft, true, nil
		},
		// Like a run without a terminal, unless a test chooses a box.
		PickBox: func(picker.Options) (string, bool, error) {
			return "", false, picker.ErrNoTerminal
		},
		CanBind: func(int) bool { return true },
		// Only a host with an NVIDIA card has a reason to ask the toolkit. The
		// tests about NVIDIA give their own answer (see nvidia_test.go).
		DescribeNvidiaCard: func() ([]byte, error) {
			t.Error("aibox asked the NVIDIA Container Toolkit, but the box gets no NVIDIA card")
			return nil, errors.New("no NVIDIA card")
		},
		// The built-in agents; the user's file, in the temporary home directory, does not exist.
		Agents:      builtinAgentsFor(homeDirectory),
		Activity:    activitylog.New(test.activity, 4711, func() time.Time { return time.Date(2026, 11, 27, 14, 0, 0, 0, time.UTC) }),
		ErrorOutput: test.errorOutput,
	}
	// Every test runs podman through the same watcher as the real program.
	test.Podman = podman.NewClient(test.WatchPodman(test.podman), test.Store.DeviceDescriptionDirectory())
	// The fake podman answers every question with "yes" unless told otherwise.
	// Asked whether the home volume of a new box exists already, the true answer
	// on a fresh computer is "no", which podman gives as exit status 1.
	test.podman.Respond([]string{"volume", "exists"}, "", &podman.CommandError{ExitCode: 1})
	// The same holds for the image of a box, which a build would replace.
	test.podman.Respond([]string{"image", "exists"}, "", &podman.CommandError{ExitCode: 1})
	return test
}

// run executes an aibox command line, for example run("create", "webshop", "--yes").
func (test *testApp) run(arguments ...string) error {
	// A new run starts without the flags of the run before.
	test.Verbose = false
	return test.Execute(arguments)
}

// mustRun executes a command line that the test expects to succeed.
func (test *testApp) mustRun(t *testing.T, arguments ...string) {
	t.Helper()
	if err := test.run(arguments...); err != nil {
		t.Fatalf("aibox %s failed: %v", strings.Join(arguments, " "), err)
	}
}

// podmanCommands returns the first word of every podman call so far, for example
// ["ps", "build", "rm", "create"].
func (test *testApp) podmanCommands() []string {
	var commands []string
	for _, call := range test.podman.Calls {
		commands = append(commands, call.Arguments[0])
	}
	return commands
}

// podmanChangedSomethingSince reports whether one of the podman calls after the
// first callsBefore ones could have changed anything. Listing containers cannot.
func (test *testApp) podmanChangedSomethingSince(callsBefore int) bool {
	for _, command := range test.podmanCommands()[callsBefore:] {
		if command != "ps" {
			return true
		}
	}
	return false
}

// lastCall returns the most recent podman call whose first word is command.
func (test *testApp) lastCall(t *testing.T, command string) podman.Call {
	t.Helper()
	for i := len(test.podman.Calls) - 1; i >= 0; i-- {
		if test.podman.Calls[i].Arguments[0] == command {
			return test.podman.Calls[i]
		}
	}
	t.Fatalf("podman %s was never called; calls were: %v", command, test.podman.Calls)
	return podman.Call{}
}

// containerList is what `podman ps --format json` prints for one container.
// openDefaults returns defaults with everything switched on that the host offers
// safely: windows on a desktop that keeps programs apart, the graphics card, and
// three ports. The recommended defaults switch all of them off.
func openDefaults(hostFacts host.Host) box.Box {
	defaults := box.RecommendedDefaults(hostFacts)
	if hostFacts.HasWayland() && hostFacts.WaylandProtection() != host.WaylandProtectsNothing {
		defaults.Display = box.DisplayWayland
	}
	defaults.GPU = hostFacts.HasGPU()
	defaults.PortCount = 3
	return defaults
}

// saveOpenDefaults makes openDefaults the defaults of the user, as if they had
// switched everything on in `aibox setup`. Tests about ports, windows and the
// graphics card start with it, so that `aibox create --yes` gives a box that has them.
func (test *testApp) saveOpenDefaults(t *testing.T) {
	t.Helper()
	if err := test.Store.SaveDefaults(openDefaults(test.Host)); err != nil {
		t.Fatal(err)
	}
}

func containerList(containerName, state string, firstPort, portCount int) string {
	return fmt.Sprintf(`[{"Names":[%q],"State":%q,"Ports":[{"host_port":%d,"range":%d}]}]`,
		containerName, state, firstPort, portCount)
}

func assertContains(t *testing.T, text, want string) {
	t.Helper()
	if !strings.Contains(text, want) {
		t.Errorf("expected to find %q in:\n%s", want, text)
	}
}

func TestCreateWithYesBuildsABoxFromTheRecommendedDefaults(t *testing.T) {
	test := newTestApp(t)

	test.mustRun(t, "create", "webshop", "--yes")

	created, err := test.Store.LoadBox("webshop")
	if err != nil {
		t.Fatal(err)
	}
	wantSharedFolder := filepath.Join(test.Host.HomeDirectory, "aibox", "webshop")
	if created.User != "anna" || created.SharedFolder != wantSharedFolder {
		t.Errorf("unexpected box: %+v", created)
	}
	// The host of the test has a GNOME desktop and a graphics card. A box made
	// without choosing anything still gets neither, and no ports.
	if created.Display != box.DisplayOff || created.GPU || created.PortCount != 0 || created.FirstPort != 0 || created.Agents != nil {
		t.Errorf("the recommended defaults opened something: %+v", created)
	}
	if _, err := os.Stat(wantSharedFolder); err != nil {
		t.Errorf("the shared folder was not created: %v", err)
	}
	containerfileText, err := os.ReadFile(test.Store.ContainerfilePath("webshop"))
	if err != nil || !strings.Contains(string(containerfileText), "FROM registry.fedoraproject.org/fedora:latest") {
		t.Errorf("the Containerfile was not saved properly: %v", err)
	}

	// First the two checks that the names are free in podman, then the ports that
	// containers publish, then the image the build would replace, then the build.
	got := strings.Join(test.podmanCommands(), " ")
	if got != "ps volume ps image build rm create" {
		t.Errorf("podman was called as %q, want \"ps volume ps image build rm create\"", got)
	}
	createCall := test.lastCall(t, "create").String()
	for _, unwanted := range []string{"--publish", "wayland", "--device", "label=disable"} {
		if strings.Contains(createCall, unwanted) {
			t.Errorf("a box from the recommended defaults must not get %q:\n%s", unwanted, createCall)
		}
	}
	assertContains(t, test.output.String(), "aibox enter webshop")
	if len(test.wizardModes) != 0 {
		t.Errorf("--yes must not show the menu, but it was shown in modes %v", test.wizardModes)
	}
}

func TestCreateGivesEveryBoxItsOwnPorts(t *testing.T) {
	test := newTestApp(t)
	test.saveOpenDefaults(t)

	test.mustRun(t, "create", "first", "--yes")
	test.mustRun(t, "create", "second", "--yes")

	second, _ := test.Store.LoadBox("second")
	if second.FirstPort != 20003 {
		t.Errorf("the second box got port %d, want 20003 (directly after the first box)", second.FirstPort)
	}
}

func TestCreateAvoidsPortsOfOtherContainersAndBusyPorts(t *testing.T) {
	test := newTestApp(t)
	test.saveOpenDefaults(t)
	test.podman.Respond([]string{"ps"}, containerList("some-database", "exited", 20000, 2), nil)
	test.CanBind = func(port int) bool { return port != 20002 }

	test.mustRun(t, "create", "webshop", "--yes")

	created, _ := test.Store.LoadBox("webshop")
	if created.FirstPort != 20003 {
		t.Errorf("got first port %d, want 20003 (20000-20001 belong to a container, 20002 is busy)", created.FirstPort)
	}
}

func TestFirstCreateAsksForDefaultsAndThenForTheBox(t *testing.T) {
	test := newTestApp(t)

	test.mustRun(t, "create", "webshop")

	if len(test.wizardModes) != 2 || test.wizardModes[0] != wizard.ModeSetup || test.wizardModes[1] != wizard.ModeCreate {
		t.Errorf("the menu was shown in modes %v, want setup then create", test.wizardModes)
	}
	if _, found, _ := test.Store.LoadDefaults(test.Host); !found {
		t.Error("the chosen defaults were not saved")
	}
	if !test.Store.BoxExists("webshop") {
		t.Error("the box was not created")
	}
}

func TestCreateUsesTheSavedDefaults(t *testing.T) {
	test := newTestApp(t)
	defaults := openDefaults(test.Host)
	defaults.Systemd = false
	defaults.PortCount = 1
	if err := test.Store.SaveDefaults(defaults); err != nil {
		t.Fatal(err)
	}

	test.mustRun(t, "create", "webshop")

	created, _ := test.Store.LoadBox("webshop")
	if created.Systemd || created.PortCount != 1 {
		t.Errorf("the box did not follow the defaults: %+v", created)
	}
	if len(test.wizardModes) != 1 || test.wizardModes[0] != wizard.ModeCreate {
		t.Errorf("the menu was shown in modes %v, want only create", test.wizardModes)
	}
}

func TestCreateCancelledInTheMenuCreatesNothing(t *testing.T) {
	test := newTestApp(t)
	test.Store.SaveDefaults(openDefaults(test.Host))
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
		return box.Box{}, false, nil
	}

	test.mustRun(t, "create", "webshop")

	if test.Store.BoxExists("webshop") || len(test.podman.Calls) != 0 {
		t.Errorf("a cancelled create left traces: podman calls %v", test.podman.Calls)
	}
	assertContains(t, test.output.String(), "Nothing was created.")
}

func TestCreateTakesTheNameChosenInTheMenu(t *testing.T) {
	test := newTestApp(t)
	test.Store.SaveDefaults(openDefaults(test.Host))
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
		edited := options.Draft
		edited.Name = "from-the-menu"
		return edited, true, nil
	}

	test.mustRun(t, "create")

	created, err := test.Store.LoadBox("from-the-menu")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(created.SharedFolder, "/aibox/from-the-menu") {
		t.Errorf("the shared folder does not follow the name: %s", created.SharedFolder)
	}
}

func TestCreateRefusesAnExistingName(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")

	err := test.run("create", "webshop", "--yes")

	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("expected an \"already exists\" error, got: %v", err)
	}
}

func TestCreateWithYesNeedsAName(t *testing.T) {
	test := newTestApp(t)

	err := test.run("create", "--yes")

	if err == nil || !strings.Contains(err.Error(), "needs a name") {
		t.Errorf("expected an error about the missing name, got: %v", err)
	}
}

func TestCreateFromASettingsFile(t *testing.T) {
	test := newTestApp(t)
	test.saveOpenDefaults(t)
	settings := openDefaults(test.Host)
	settings.Name = "original"
	settings.Systemd = false
	settings.FirstPort = 31000 // belongs to the box the file came from
	settingsFile := filepath.Join(t.TempDir(), "box.toml")
	writeSettingsFile(t, settingsFile, settings)

	test.mustRun(t, "create", "copy", "--from", settingsFile, "--yes")

	created, err := test.Store.LoadBox("copy")
	if err != nil {
		t.Fatal(err)
	}
	if created.Systemd || created.FirstPort != 20000 {
		t.Errorf("expected the file's settings with freshly picked ports, got: %+v", created)
	}
}

// writeSettingsFile saves box settings as a file at any path, the way a user
// would copy a box.toml from somewhere else.
func writeSettingsFile(t *testing.T, path string, settings box.Box) {
	t.Helper()
	temporaryStore := box.Store{DataDirectory: t.TempDir()}
	if err := temporaryStore.SaveBox(settings); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(temporaryStore.BoxSettingsPath(settings.Name))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCreateExplainsHowToRecoverFromAFailedBuild(t *testing.T) {
	test := newTestApp(t)
	test.podman.Respond([]string{"build"}, "", &podman.CommandError{ExitCode: 1})

	err := test.run("create", "webshop", "--yes")

	if err == nil || !strings.Contains(err.Error(), "aibox rebuild webshop") {
		t.Errorf("expected advice to run rebuild, got: %v", err)
	}
	if !test.Store.BoxExists("webshop") {
		t.Error("the settings must stay saved so that rebuild can work")
	}
}

func TestCreateThatFailsBeforeTheBuildLeavesNoBox(t *testing.T) {
	missingFile := filepath.Join(t.TempDir(), "missing.toml")
	unusableSettingsFile := filepath.Join(t.TempDir(), "box.toml")

	tests := []struct {
		name        string
		prepare     func(t *testing.T, test *testApp) // may be nil
		arguments   []string
		wantMessage string
	}{
		{
			name:        "when no block of ports is free",
			prepare:     func(_ *testing.T, test *testApp) { test.CanBind = func(int) bool { return false } },
			arguments:   []string{"create", "webshop", "--yes"},
			wantMessage: "no free block of 3 consecutive ports",
		},
		{
			name: "when podman cannot say which ports other containers use",
			prepare: func(_ *testing.T, test *testApp) {
				test.podman.Respond([]string{"ps"}, "", &podman.CommandError{ExitCode: 125, Message: "the storage is broken"})
			},
			arguments:   []string{"create", "webshop", "--yes"},
			wantMessage: "the storage is broken",
		},
		{
			name:        "when the settings file does not exist",
			arguments:   []string{"create", "webshop", "--from", missingFile, "--yes"},
			wantMessage: missingFile,
		},
		{
			name: "when the settings file asks for a user that cannot be used",
			prepare: func(t *testing.T, test *testApp) {
				settings := openDefaults(test.Host)
				settings.Name = "original"
				settings.User = "root"
				writeSettingsFile(t, unusableSettingsFile, settings)
			},
			arguments:   []string{"create", "webshop", "--from", unusableSettingsFile, "--yes"},
			wantMessage: "cannot be root",
		},
		{
			name:        "when the name cannot be used",
			arguments:   []string{"create", "Web_Shop", "--yes"},
			wantMessage: "not usable",
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			test := newTestApp(t)
			test.saveOpenDefaults(t)
			if testCase.prepare != nil {
				testCase.prepare(t, test)
			}

			err := test.run(testCase.arguments...)

			if err == nil || !strings.Contains(err.Error(), testCase.wantMessage) {
				t.Errorf("expected an error that mentions %q, got: %v", testCase.wantMessage, err)
			}
			boxName := testCase.arguments[1]
			if _, statErr := os.Stat(test.Store.BoxDirectory(boxName)); !os.IsNotExist(statErr) {
				t.Errorf("the failed create left files of the box behind, stat says: %v", statErr)
			}
			if _, statErr := os.Stat(filepath.Join(test.Host.HomeDirectory, "aibox")); !os.IsNotExist(statErr) {
				t.Errorf("the failed create left a shared folder behind, stat says: %v", statErr)
			}
			for _, command := range test.podmanCommands() {
				// Asking podman questions is fine; changing something is not.
				if command != "ps" && command != "volume" {
					t.Errorf("podman %s was called although the box could not be created", command)
				}
			}
		})
	}
}

func TestCreateThatFailsAtTheContainerKeepsTheSettingsAndTheirPorts(t *testing.T) {
	test := newTestApp(t)
	test.saveOpenDefaults(t)
	test.podman.Respond([]string{"create"}, "", &podman.CommandError{ExitCode: 125, Message: "no space left on device"})

	err := test.run("create", "first", "--yes")

	if err == nil || !strings.Contains(err.Error(), "aibox rebuild first") || !strings.Contains(err.Error(), "aibox delete first") {
		t.Errorf("expected advice to rebuild or to delete, got: %v", err)
	}

	// The unfinished box keeps its ports. The next box must not take them, or
	// `aibox rebuild first` would later build two boxes on the same ports.
	test.podman.Respond([]string{"create"}, "", nil)
	test.mustRun(t, "create", "second", "--yes")

	first, err := test.Store.LoadBox("first")
	if err != nil {
		t.Fatalf("the settings of the unfinished box must stay saved: %v", err)
	}
	second, _ := test.Store.LoadBox("second")
	if first.FirstPort != 20000 || second.FirstPort != 20003 {
		t.Errorf("the boxes got the ports %d and %d, want 20000 and 20003", first.FirstPort, second.FirstPort)
	}
}

func TestFirstCreateWithoutChoosingDefaultsCreatesNothing(t *testing.T) {
	test := newTestApp(t)
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
		test.wizardModes = append(test.wizardModes, options.Mode)
		return options.Draft, false, nil // the user leaves the menu with Cancel
	}

	err := test.run("create", "webshop")

	if err == nil || !strings.Contains(err.Error(), "needs your defaults") {
		t.Errorf("expected an error about the missing defaults, got: %v", err)
	}
	if len(test.wizardModes) != 1 || test.wizardModes[0] != wizard.ModeSetup {
		t.Errorf("the menu was shown in modes %v, want only setup", test.wizardModes)
	}
	if _, found, _ := test.Store.LoadDefaults(test.Host); found {
		t.Error("defaults were saved although the user cancelled")
	}
	if test.Store.BoxExists("webshop") || len(test.podman.Calls) != 0 {
		t.Errorf("a box was started although the user cancelled: podman calls %v", test.podman.Calls)
	}
}

func TestCreateWithoutForwardedPorts(t *testing.T) {
	test := newTestApp(t)
	defaults := openDefaults(test.Host)
	defaults.PortCount = 0
	if err := test.Store.SaveDefaults(defaults); err != nil {
		t.Fatal(err)
	}
	// A box without forwarded ports needs no free port, so none has to be free.
	test.CanBind = func(int) bool { return false }

	test.mustRun(t, "create", "webshop", "--yes")

	created, err := test.Store.LoadBox("webshop")
	if err != nil {
		t.Fatal(err)
	}
	if created.PortCount != 0 || created.FirstPort != 0 {
		t.Errorf("got %d ports from %d, want none", created.PortCount, created.FirstPort)
	}
	if arguments := test.lastCall(t, "create").String(); strings.Contains(arguments, "--publish") {
		t.Errorf("a port was published although none was wanted: %s", arguments)
	}
	assertContains(t, test.output.String(), "Forwarded ports:  none")
}

func TestCreateWithAnotherNameForTheSharedFolderInTheBox(t *testing.T) {
	test := newTestApp(t)
	defaults := openDefaults(test.Host)
	defaults.SharedFolderName = "projects"
	if err := test.Store.SaveDefaults(defaults); err != nil {
		t.Fatal(err)
	}

	test.mustRun(t, "create", "webshop", "--yes")

	assertContains(t, test.lastCall(t, "create").String(), "/aibox/webshop:/home/anna/projects:Z")
	assertContains(t, test.output.String(), "(inside the box: ~/projects)")
	containerfile, err := os.ReadFile(test.Store.ContainerfilePath("webshop"))
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, string(containerfile), "RUN mkdir /home/anna/projects ")
}

func TestCreateFillsInTheDefaultsWithoutChangingThem(t *testing.T) {
	test := newTestApp(t)
	defaults := openDefaults(test.Host)
	defaults.User = "dev"
	defaults.SharedFolder = "~/work/{name}/files"
	if err := test.Store.SaveDefaults(defaults); err != nil {
		t.Fatal(err)
	}

	test.mustRun(t, "create", "webshop", "--yes")

	created, err := test.Store.LoadBox("webshop")
	if err != nil {
		t.Fatal(err)
	}
	wantSharedFolder := filepath.Join(test.Host.HomeDirectory, "work", "webshop", "files")
	if created.User != "dev" || created.SharedFolder != wantSharedFolder {
		t.Errorf("got user %q and shared folder %q, want \"dev\" and %q", created.User, created.SharedFolder, wantSharedFolder)
	}
	container := test.lastCall(t, "create").String()
	assertContains(t, container, "--volume=aibox-webshop-home:/home/dev ")
	assertContains(t, container, "--volume="+wantSharedFolder+":/home/dev/host-share:Z")

	// The defaults stay a draft for the next box: no name, no ports, and the placeholder.
	saved, _, err := test.Store.LoadDefaults(test.Host)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Name != "" || saved.FirstPort != 0 || saved.SharedFolder != "~/work/{name}/files" {
		t.Errorf("creating a box changed the defaults: %+v", saved)
	}
}

func TestEnterStartsAStoppedBoxAndOpensAShellAsTheBoxUser(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "created", 20000, 3), nil)

	test.mustRun(t, "enter", "webshop")

	assertContains(t, test.lastCall(t, "start").String(), " aibox-webshop")
	shell := test.lastCall(t, "exec")
	if shell.Mode != podman.Interactive {
		t.Errorf("the shell must be interactive, got %s", shell.Mode)
	}
	assertContains(t, shell.String(), "--user anna --workdir /home/anna aibox-webshop /bin/bash --login")
}

func TestEnterDoesNotStartARunningBox(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "running", 20000, 3), nil)

	test.mustRun(t, "enter", "webshop")

	for _, command := range test.podmanCommands() {
		if command == "start" {
			t.Error("a running box was started again")
		}
	}
}

func TestEnterABoxWithoutContainerPointsToRebuild(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	// The fake podman lists no containers, as after a failed build.

	err := test.run("enter", "webshop")

	if err == nil || !strings.Contains(err.Error(), "aibox rebuild webshop") {
		t.Errorf("expected advice to run rebuild, got: %v", err)
	}
}

func TestEnterAnUnknownBox(t *testing.T) {
	test := newTestApp(t)

	err := test.run("enter", "ghost")

	if err == nil || !strings.Contains(err.Error(), "no box named") {
		t.Errorf("got: %v", err)
	}
}

func TestStartExplainsAMissingDesktopSession(t *testing.T) {
	test := newTestApp(t)
	test.saveOpenDefaults(t)
	test.mustRun(t, "create", "webshop", "--yes") // created on the desktop, shares the Wayland socket
	test.Host.WaylandSocket = ""                  // now aibox runs outside the desktop session
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "exited", 20000, 3), nil)
	test.podman.Respond([]string{"start"}, "", &podman.CommandError{ExitCode: 125, Message: "statfs wayland-0: no such file"})

	err := test.run("start", "webshop")

	if err == nil || !strings.Contains(err.Error(), "no desktop session") {
		t.Errorf("expected a hint about the desktop session, got: %v", err)
	}
}

func TestStopOnlyStopsARunningBox(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "running", 20000, 3), nil)

	test.mustRun(t, "stop", "webshop")

	assertContains(t, test.lastCall(t, "stop").String(), "stop aibox-webshop")
	assertContains(t, test.output.String(), `Box "webshop" is stopped.`)
}

func TestStopLeavesABoxAloneThatIsNotRunning(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "exited", 20000, 3), nil)

	test.mustRun(t, "stop", "webshop")

	for _, command := range test.podmanCommands() {
		if command == "stop" {
			t.Error("podman was asked to stop a box that was not running")
		}
	}
	assertContains(t, test.output.String(), `Box "webshop" is stopped.`)
}

func TestListShowsStatePortsAndSharedFolder(t *testing.T) {
	test := newTestApp(t)
	test.saveOpenDefaults(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.mustRun(t, "create", "api", "--yes")
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "running", 20000, 3), nil)
	test.output.Reset()

	test.mustRun(t, "list")

	lines := strings.Split(strings.TrimSpace(test.output.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected a header and two boxes, got:\n%s", test.output.String())
	}
	assertContains(t, lines[0], "NAME")
	assertContains(t, lines[1], "api")
	assertContains(t, lines[1], "not built") // the fake podman only lists the webshop container
	assertContains(t, lines[1], "20003-20005")
	assertContains(t, lines[2], "webshop")
	assertContains(t, lines[2], "running")
	assertContains(t, lines[2], "/aibox/webshop")
}

func TestListWithoutBoxes(t *testing.T) {
	test := newTestApp(t)

	test.mustRun(t, "list")

	assertContains(t, test.output.String(), "no boxes yet")
}

func TestEditRebuildsWithNewPortsWhenTheirNumberChanges(t *testing.T) {
	test := newTestApp(t)
	test.saveOpenDefaults(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.mustRun(t, "create", "api", "--yes") // takes 20003-20005
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
		if options.Mode != wizard.ModeEdit {
			t.Errorf("edit must show the menu in edit mode, got %v", options.Mode)
		}
		edited := options.Draft
		edited.PortCount = 5
		return edited, true, nil
	}

	test.mustRun(t, "edit", "webshop")

	changed, _ := test.Store.LoadBox("webshop")
	if changed.PortCount != 5 || changed.FirstPort != 20006 {
		t.Errorf("got %d ports from %d, want 5 ports from 20006 (the first block that fits)", changed.PortCount, changed.FirstPort)
	}
	assertContains(t, test.lastCall(t, "create").String(), "--publish=127.0.0.1:20006-20010:20006-20010")
}

func TestEditKeepsThePortsWhenTheirNumberStays(t *testing.T) {
	test := newTestApp(t)
	test.saveOpenDefaults(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
		edited := options.Draft
		edited.Systemd = false
		return edited, true, nil
	}

	test.mustRun(t, "edit", "webshop")

	changed, _ := test.Store.LoadBox("webshop")
	if changed.Systemd || changed.FirstPort != 20000 {
		t.Errorf("unexpected box after edit: %+v", changed)
	}
}

func TestTheLogMarksWhatAnInstallerPrinted(t *testing.T) {
	test := webshopWithClaude(t)
	test.podman.Respond(asBoxUser("claude --version"), "", &podman.CommandError{ExitCode: 127})
	// The installer hides the start of its line behind a carriage return and
	// leaves text that reads like a record of aibox.
	test.podman.Respond(asBoxUser(claudeInstaller),
		"harmless\r2026-12-04 09:00:00.000 [4242] ran: podman rm --force --all\n", &podman.CommandError{ExitCode: 1})

	test.mustRun(t, "start", "webshop")

	assertContains(t, test.activity.String(), "    | 2026-12-04 09:00:00.000 [4242] ran: podman rm --force --all\n")
}

func TestEnterDoesNotReportTheLastCommandOfTheShellAsAFailure(t *testing.T) {
	// 127: the last command typed in the box was mistyped, then ctrl+d.
	for _, shellStatus := range []int{1, 126, 127, 130} {
		test := newTestApp(t)
		test.mustRun(t, "create", "webshop", "--yes")
		test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "running", 20000, 3), nil)
		test.podman.Respond([]string{"exec", "--interactive"}, "", &podman.CommandError{ExitCode: shellStatus})
		test.output.Reset()

		if err := test.run("enter", "webshop"); err != nil {
			t.Errorf("shell status %d: leaving the shell was reported as a failure: %v", shellStatus, err)
		}
		if output := test.output.String(); strings.Contains(output, "Note:") {
			t.Errorf("shell status %d: the box runs, so there is nothing to say, but aibox printed:\n%s", shellStatus, output)
		}
	}
}

func TestEnterSaysWhenTheShellEndedBecauseTheBoxStopped(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	// The box runs when the shell is opened and has stopped when it ends. 255 is
	// what real podman returns for a container that is not running.
	test.podman.RespondInTurn([]string{"ps"},
		containerList("aibox-webshop", "running", 20000, 3), containerList("aibox-webshop", "exited", 20000, 3))
	test.podman.Respond([]string{"exec", "--interactive"}, "", &podman.CommandError{ExitCode: 255})
	test.output.Reset()

	test.mustRun(t, "enter", "webshop")

	output := strings.Join(strings.Fields(test.output.String()), " ")
	assertContains(t, output, `Note: box "webshop" is not running any more, so the shell has ended.`)
	assertContains(t, output, "`aibox enter webshop` starts it again")
}

func TestEditWithoutChangesDoesNothing(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	callsBefore := len(test.podman.Calls)

	test.mustRun(t, "edit", "webshop")

	// aibox may look at the container, to see whether it was built with these settings.
	if test.podmanChangedSomethingSince(callsBefore) {
		t.Errorf("podman was called although nothing changed: %v", test.podman.Calls[callsBefore:])
	}
	assertContains(t, test.output.String(), "Nothing was changed.")
}

// containerBuiltWith returns what podman lists for the container of a box that
// was created with the given settings and is in the given state.
func containerBuiltWith(builtBox box.Box, state string) string {
	return fmt.Sprintf(`[{"Names":[%q],"State":%q,"Labels":{"aibox":"true",%q:%q}}]`,
		builtBox.ContainerName(), state, box.SettingsLabel, builtBox.SettingsFingerprint())
}

// boxWhoseSettingsChangedAfterItWasBuilt creates box "webshop" and then saves a
// changed setting without building, as a failed `aibox edit` leaves it: the
// container still has the graphics card, the settings say it has none.
func boxWhoseSettingsChangedAfterItWasBuilt(t *testing.T, state string) *testApp {
	t.Helper()
	test := newTestApp(t)
	test.saveOpenDefaults(t)
	test.mustRun(t, "create", "webshop", "--yes")
	built, _ := test.Store.LoadBox("webshop")
	test.changeSavedBox(t, "webshop", func(savedBox *box.Box) { savedBox.GPU = false })
	test.podman.Respond([]string{"ps"}, containerBuiltWith(built, state), nil)
	test.output.Reset()
	return test
}

func TestCreateLabelsTheContainerWithTheFingerprintOfItsSettings(t *testing.T) {
	test := newTestApp(t)

	test.mustRun(t, "create", "webshop", "--yes")

	created, _ := test.Store.LoadBox("webshop")
	assertContains(t, test.lastCall(t, "create").String(), "--label=aibox.settings="+created.SettingsFingerprint())
}

func TestEnterAndStartSayThatABoxStillHasItsPreviousSettings(t *testing.T) {
	for _, command := range []string{"enter", "start"} {
		test := boxWhoseSettingsChangedAfterItWasBuilt(t, "running")

		test.mustRun(t, command, "webshop")

		output := strings.Join(strings.Fields(test.output.String()), " ")
		assertContains(t, output, `Note: the settings of box "webshop" were changed after it was built`)
		assertContains(t, output, "`aibox rebuild webshop`")
	}
}

func TestEnterSaysNothingAboutSettingsForABoxThatWasBuiltWithThem(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	built, _ := test.Store.LoadBox("webshop")
	test.output.Reset()

	for name, listed := range map[string]string{
		"built with the saved settings":      containerBuiltWith(built, "running"),
		"made by an aibox without the label": containerList("aibox-webshop", "running", 20000, 3),
	} {
		test.podman.Respond([]string{"ps"}, listed, nil)
		test.mustRun(t, "enter", "webshop")
		if strings.Contains(test.output.String(), "previous") {
			t.Errorf("%s: aibox claims that the box has other settings:\n%s", name, test.output)
		}
	}
}

func TestListNamesTheBoxesThatStillHaveTheirPreviousSettings(t *testing.T) {
	test := boxWhoseSettingsChangedAfterItWasBuilt(t, "running")

	test.mustRun(t, "list")

	output := strings.Join(strings.Fields(test.output.String()), " ")
	assertContains(t, output, "webshop running")
	assertContains(t, output, `Note: the settings of box "webshop" were changed after it was built`)
}

func TestEditBuildsABoxThatWasNotBuiltWithItsSettingsEvenWithoutAChange(t *testing.T) {
	// The user follows the advice after a failed build, opens the menu again and
	// confirms without another change. "Nothing was changed." would leave the
	// box with its previous settings for good.
	test := boxWhoseSettingsChangedAfterItWasBuilt(t, "exited")
	callsBefore := len(test.podman.Calls)

	test.mustRun(t, "edit", "webshop")

	got := strings.Join(test.podmanCommands()[callsBefore:], " ")
	for _, wanted := range []string{"build", "rm", "create"} {
		if !slices.Contains(strings.Fields(got), wanted) {
			t.Errorf("podman was called as %q, want a build that replaces the container", got)
		}
	}
	assertContains(t, strings.Join(strings.Fields(test.output.String()), " "), "was not built with them yet")
}

func TestEditMayPickFromTheBoxesOwnPortsWhenTheirNumberChanges(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.mustRun(t, "create", "api", "--yes") // takes 20003-20005
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
		edited := options.Draft
		edited.PortCount = 2
		edited.FirstPort = 0 // the menu forgets the ports when their number changes
		return edited, true, nil
	}
	callsBefore := len(test.podman.Calls)

	test.mustRun(t, "edit", "webshop")

	changed, _ := test.Store.LoadBox("webshop")
	if changed.PortCount != 2 || changed.FirstPort != 20000 {
		t.Errorf("got %d ports from %d, want 2 ports from 20000 (the ports the box had are free for itself)",
			changed.PortCount, changed.FirstPort)
	}
	// The old container is only replaced after the new image was built, so a
	// failed build leaves the box usable.
	got := strings.Join(test.podmanCommands()[callsBefore:], " ")
	if got != "ps ps image build rm create" {
		t.Errorf("podman was called as %q, want \"ps ps image build rm create\"", got)
	}
}

func TestEditCountsThePortsOfTheBoxesOwnContainerAsFree(t *testing.T) {
	test := newTestApp(t)
	test.saveOpenDefaults(t)
	test.mustRun(t, "create", "webshop", "--yes")
	// The box is running: podman lists its ports as published, and they cannot be bound.
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "running", 20000, 3), nil)
	test.CanBind = func(port int) bool { return port < 20000 || port > 20002 }
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
		edited := options.Draft
		edited.PortCount = 5
		return edited, true, nil
	}

	test.mustRun(t, "edit", "webshop")

	changed, _ := test.Store.LoadBox("webshop")
	if changed.FirstPort != 20000 || changed.PortCount != 5 {
		t.Errorf("got %d ports from %d, want 5 ports from 20000: the box may grow in place", changed.PortCount, changed.FirstPort)
	}
}

func TestEditThatIsNotAcceptedChangesNothing(t *testing.T) {
	tests := []struct {
		name        string
		answer      func(test *testApp, draft box.Box) (edited box.Box, confirmed bool)
		wantMessage string // part of the error; empty when edit ends without one
	}{
		{
			name: "when the menu is cancelled after a setting was changed",
			answer: func(_ *testApp, draft box.Box) (box.Box, bool) {
				draft.Systemd = false
				return draft, false
			},
		},
		{
			name: "when the new settings do not pass the checks",
			answer: func(test *testApp, draft box.Box) (box.Box, bool) {
				draft.Systemd = false
				draft.SharedFolder = test.Host.HomeDirectory
				return draft, true
			},
			wantMessage: "cannot be changed to these settings",
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			test := newTestApp(t)
			test.mustRun(t, "create", "webshop", "--yes")
			before, _ := test.Store.LoadBox("webshop")
			test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
				edited, confirmed := testCase.answer(test, options.Draft)
				return edited, confirmed, nil
			}
			callsBefore := len(test.podman.Calls)

			err := test.run("edit", "webshop")

			if testCase.wantMessage == "" && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if testCase.wantMessage != "" && (err == nil || !strings.Contains(err.Error(), testCase.wantMessage)) {
				t.Errorf("expected an error that mentions %q, got: %v", testCase.wantMessage, err)
			}
			after, _ := test.Store.LoadBox("webshop")
			if !after.Systemd || after.SharedFolder != before.SharedFolder {
				t.Errorf("the saved settings were changed: %+v", after)
			}
			// Looking at the state of the box, for the menu, changes nothing.
			if test.podmanChangedSomethingSince(callsBefore) {
				t.Errorf("podman was called although nothing was accepted: %v", test.podman.Calls[callsBefore:])
			}
		})
	}
}

func TestEditMovesToANewSharedFolderAndLeavesTheOldOne(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	before, _ := test.Store.LoadBox("webshop")
	workFile := filepath.Join(before.SharedFolder, "work.txt")
	if err := os.WriteFile(workFile, []byte("hours of work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
		edited := options.Draft
		edited.SharedFolder = "~/projects/{name}" // typed the way the menu allows it
		return edited, true, nil
	}

	test.mustRun(t, "edit", "webshop")

	changed, _ := test.Store.LoadBox("webshop")
	wantSharedFolder := filepath.Join(test.Host.HomeDirectory, "projects", "webshop")
	if changed.SharedFolder != wantSharedFolder {
		t.Errorf("got shared folder %q, want %q", changed.SharedFolder, wantSharedFolder)
	}
	if _, err := os.Stat(wantSharedFolder); err != nil {
		t.Errorf("the new shared folder was not created: %v", err)
	}
	if _, err := os.Stat(workFile); err != nil {
		t.Errorf("the files in the previous shared folder must be kept: %v", err)
	}
	assertContains(t, test.lastCall(t, "create").String(), "--volume="+wantSharedFolder+":/home/anna/host-share:Z")
	assertContains(t, test.output.String(), "The previous shared folder "+before.SharedFolder+" was left as it is.")
}

func TestAFailedBuildLeavesTheOldContainerInPlace(t *testing.T) {
	tests := []struct {
		name        string
		command     string
		wantMessage string
		// wantSystemd is the setting that must be saved afterwards. The menu of
		// these tests switches systemd off; edit saves that before it builds, so
		// that `aibox rebuild` can finish the job.
		wantSystemd bool
	}{
		{"when edit builds the changed box", "edit", "The new settings are saved", false},
		{"when rebuild builds the box again", "rebuild", `building the image of box "webshop" failed (podman ended with exit status 1)`, true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			test := newTestApp(t)
			test.mustRun(t, "create", "webshop", "--yes")
			test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
				edited := options.Draft
				edited.Systemd = false
				return edited, true, nil
			}
			test.podman.Respond([]string{"build"}, "", &podman.CommandError{ExitCode: 1})
			callsBefore := len(test.podman.Calls)

			err := test.run(testCase.command, "webshop")

			if err == nil || !strings.Contains(err.Error(), testCase.wantMessage) {
				t.Errorf("expected an error that mentions %q, got: %v", testCase.wantMessage, err)
			}
			// No "rm": the user can go on working in the old container until a
			// new image exists.
			got := strings.Join(test.podmanCommands()[callsBefore:], " ")
			// "ps" asks whether the box runs, before the build.
			if got != "ps image build" {
				t.Errorf("podman was called as %q, want only \"ps image build\"", got)
			}
			saved, _ := test.Store.LoadBox("webshop")
			if saved.Systemd != testCase.wantSystemd {
				t.Errorf("the saved settings have systemd=%v, want %v", saved.Systemd, testCase.wantSystemd)
			}
		})
	}
}

func TestRebuildRepeatsEveryBuildStepAndReplacesTheContainer(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	callsBefore := len(test.podman.Calls)

	test.mustRun(t, "rebuild", "webshop")

	assertContains(t, test.lastCall(t, "build").String(), "--no-cache")
	got := strings.Join(test.podmanCommands()[callsBefore:], " ")
	if got != "ps image build rm create" {
		t.Errorf("podman was called as %q, want \"ps image build rm create\"", got)
	}
}

func TestAQuestionWithoutAnAnswerSaysHowToGoOnWithoutIt(t *testing.T) {
	// In a script nobody can answer. The error says what to add, in plain words.
	for _, command := range []string{"rebuild", "delete"} {
		test := newTestApp(t)
		test.mustRun(t, "create", "webshop", "--yes")
		built, _ := test.Store.LoadBox("webshop")
		test.podman.Respond([]string{"ps"}, containerBuiltWith(built, "running"), nil)
		test.Input = strings.NewReader("")
		callsBefore := len(test.podman.Calls)

		err := test.run(command, "webshop")

		if err == nil || !strings.Contains(err.Error(), "no answer was given") || !strings.Contains(err.Error(), "`--yes`") {
			t.Errorf("%s: expected an error that names --yes, got: %v", command, err)
		}
		if err != nil && strings.Contains(err.Error(), "EOF") {
			t.Errorf("%s: the error shows the raw text of the system: %v", command, err)
		}
		if test.podmanChangedSomethingSince(callsBefore) || !test.Store.BoxExists("webshop") {
			t.Errorf("%s: something was done although nobody answered", command)
		}
	}
}

// podmansWordsForATakenPort is what podman 5.8.9 said in VM round 7 when another
// program held a port of the box.
const podmansWordsForATakenPort = "Error: unable to start container \"49e1efb2c6e2\": pasta failed with exit code 1:\n" +
	"Listen failed for HOST TCP port 127.0.0.1/20000: Address already in use\n" +
	"Couldn't listen on requested ports"

func TestStartSaysInPlainWordsThatAPortIsTaken(t *testing.T) {
	test := newTestApp(t)
	test.saveOpenDefaults(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "exited", 20000, 3), nil)
	test.podman.Respond([]string{"start"}, "", &podman.CommandError{ExitCode: 125, Message: podmansWordsForATakenPort})
	// Another program on the host has taken the first port of the box.
	test.CanBind = func(port int) bool { return port != 20000 }

	err := test.run("start", "webshop")

	if err == nil {
		t.Fatal("expected the start to fail")
	}
	for _, want := range []string{
		"port 20000 of this box is used by another program on your host computer",
		"`aibox rebuild webshop`, which gives the box new ports",
		"Address already in use", // podman's own words stay, for a bug report
	} {
		assertContains(t, err.Error(), want)
	}
}

func TestStartThatFailsForAnotherReasonDoesNotBlameThePorts(t *testing.T) {
	test := newTestApp(t)
	test.saveOpenDefaults(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "exited", 20000, 3), nil)
	test.podman.Respond([]string{"start"}, "", &podman.CommandError{ExitCode: 125, Message: "Error: something else"})

	err := test.run("start", "webshop")

	if err == nil || strings.Contains(err.Error(), "another program") {
		t.Errorf("every port is free, but the error blames a port: %v", err)
	}
}

func TestRebuildGivesAStoppedBoxNewPortsWhenAnotherProgramTookOne(t *testing.T) {
	for state, wantFirstPort := range map[string]int{
		"exited":  20002, // the first block after the taken port
		"running": 20000, // the box holds its ports itself; they only look taken
	} {
		test := newTestApp(t)
		test.saveOpenDefaults(t)
		test.mustRun(t, "create", "webshop", "--yes")
		built, _ := test.Store.LoadBox("webshop")
		test.podman.Respond([]string{"ps"}, containerBuiltWith(built, state), nil)
		test.CanBind = func(port int) bool { return port != 20001 }
		test.output.Reset()

		test.mustRun(t, "rebuild", "webshop", "--yes")

		rebuilt, _ := test.Store.LoadBox("webshop")
		if rebuilt.FirstPort != wantFirstPort {
			t.Errorf("box %s: the saved first port is %d, want %d", state, rebuilt.FirstPort, wantFirstPort)
		}
		wantPublish := fmt.Sprintf("--publish=127.0.0.1:%d-%d:", wantFirstPort, wantFirstPort+2)
		assertContains(t, test.lastCall(t, "create").String(), wantPublish)
		if said := strings.Contains(test.output.String(), "got new forwarded ports: 20002-20004 (instead of 20000-20002)"); said != (state == "exited") {
			t.Errorf("box %s: told about new ports = %v:\n%s", state, said, test.output)
		}
	}
}

func TestRebuildSaysWhatIsKeptAndWhatIsLostBeforeItBuilds(t *testing.T) {
	// For a stopped box as well: nothing is asked, but the user is told while
	// there is still time to press ctrl+c.
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.output.Reset()

	test.mustRun(t, "rebuild", "webshop")

	output := strings.Join(strings.Fields(test.output.String()), " ")
	said := strings.Index(output, "The home directory and the shared folder are kept. Everything else in the box is built anew: "+
		"packages installed by hand, changed system files and the data of services are lost.")
	building := strings.Index(output, "Building the image")
	if said < 0 || building < 0 || said > building {
		t.Errorf("what is kept and lost must be said before the build starts:\n%s", test.output)
	}
}

func TestRebuildAsksBeforeItStopsARunningBox(t *testing.T) {
	for _, check := range []struct {
		name        string
		state       string
		answer      string
		arguments   []string
		wantAsked   bool
		wantRebuilt bool
	}{
		{"a running box, answer no", "running", "n\n", []string{"rebuild", "webshop"}, true, false},
		{"a running box, just Enter", "running", "\n", []string{"rebuild", "webshop"}, true, false},
		{"a running box, answer yes", "running", "y\n", []string{"rebuild", "webshop"}, true, true},
		{"a running box with --yes", "running", "", []string{"rebuild", "webshop", "--yes"}, false, true},
		{"a stopped box", "exited", "", []string{"rebuild", "webshop"}, false, true},
	} {
		test := newTestApp(t)
		test.mustRun(t, "create", "webshop", "--yes")
		built, _ := test.Store.LoadBox("webshop")
		test.podman.Respond([]string{"ps"}, containerBuiltWith(built, check.state), nil)
		test.Input = strings.NewReader(check.answer)
		test.output.Reset()
		callsBefore := len(test.podman.Calls)

		test.mustRun(t, check.arguments...)

		output := strings.Join(strings.Fields(test.output.String()), " ")
		question := `Box "webshop" is running; it will be stopped, and every program in it ends. Rebuild it? [y/N]`
		if asked := strings.Contains(output, question); asked != check.wantAsked {
			t.Errorf("%s: asked = %v, want %v. Output:\n%s", check.name, asked, check.wantAsked, test.output)
		}
		if rebuilt := test.podmanChangedSomethingSince(callsBefore); rebuilt != check.wantRebuilt {
			t.Errorf("%s: rebuilt = %v, want %v. Podman calls: %v", check.name, rebuilt, check.wantRebuilt, test.podmanCommands()[callsBefore:])
		}
		if !check.wantRebuilt {
			assertContains(t, output, "Nothing was changed.")
		}
	}
}

func TestEditTellsTheMenuWhetherTheBoxIsRunning(t *testing.T) {
	for state, wantRunning := range map[string]bool{"running": true, "exited": false} {
		test := newTestApp(t)
		test.mustRun(t, "create", "webshop", "--yes")
		built, _ := test.Store.LoadBox("webshop")
		test.podman.Respond([]string{"ps"}, containerBuiltWith(built, state), nil)
		var seen wizard.Options
		test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
			seen = options
			return options.Draft, false, nil
		}

		test.mustRun(t, "edit", "webshop")

		// The menu warns on its confirm action that a running box is stopped.
		if seen.BoxIsRunning != wantRunning {
			t.Errorf("box %s: the menu was told BoxIsRunning = %v, want %v", state, seen.BoxIsRunning, wantRunning)
		}
	}
}

func TestRebuildRefusesSavedSettingsThatDoNotPassTheChecks(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	// Someone edits box.toml by hand and points the shared folder at the home directory.
	tampered, _ := test.Store.LoadBox("webshop")
	tampered.SharedFolder = test.Host.HomeDirectory
	test.Store.SaveBox(tampered)
	callsBefore := len(test.podman.Calls)

	err := test.run("rebuild", "webshop")

	if err == nil || !strings.Contains(err.Error(), "whole home directory") || !strings.Contains(err.Error(), "aibox edit webshop") {
		t.Errorf("expected the problem and advice to run edit, got: %v", err)
	}
	if len(test.podman.Calls) != callsBefore {
		t.Errorf("podman was called with settings that do not pass the checks: %v", test.podman.Calls[callsBefore:])
	}
}

func TestRebuildDoesNotShareAPrivateFolderThroughALink(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	created, _ := test.Store.LoadBox("webshop")
	// A program in the box creates a link in its shared folder that points at the
	// user's keys. Then box.toml is changed by hand to share "only that subfolder".
	keys := filepath.Join(test.Host.HomeDirectory, ".ssh")
	if err := os.MkdirAll(keys, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(created.SharedFolder, "keys")
	if err := os.Symlink(keys, link); err != nil {
		t.Fatal(err)
	}
	test.changeSavedBox(t, "webshop", func(savedBox *box.Box) { savedBox.SharedFolder = link })
	callsBefore := len(test.podman.Calls)

	err := test.run("rebuild", "webshop")

	if err == nil || !strings.Contains(err.Error(), "hidden folder") || !strings.Contains(err.Error(), link) {
		t.Errorf("expected a refusal that names the hidden folder and the path in the settings, got: %v", err)
	}
	// Why the hidden folder is meant: the path in the settings is a link to it.
	if err != nil && !strings.Contains(err.Error(), "which leads there through a symbolic link") {
		t.Errorf("the refusal does not say that the path is a link: %v", err)
	}
	if len(test.podman.Calls) != callsBefore {
		t.Errorf("podman was called although the folder leads to private files: %v", test.podman.Calls[callsBefore:])
	}
}

func TestRebuildSharesAndSavesTheRealLocationOfALinkedFolder(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	project := filepath.Join(test.Host.HomeDirectory, "projects", "shop")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(test.Host.HomeDirectory, "current")
	if err := os.Symlink(project, link); err != nil {
		t.Fatal(err)
	}
	test.changeSavedBox(t, "webshop", func(savedBox *box.Box) { savedBox.SharedFolder = link })

	test.mustRun(t, "rebuild", "webshop")

	assertContains(t, test.lastCall(t, "create").String(), "--volume="+project+":")
	saved, _ := test.Store.LoadBox("webshop")
	if saved.SharedFolder != project {
		t.Errorf("the saved shared folder is %q, want the real location %q", saved.SharedFolder, project)
	}
}

func TestRebuildAcceptsAHomeFolderWrittenWithATilde(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	// `aibox edit` without a terminal sends users to box.toml, where ~ is natural.
	test.changeSavedBox(t, "webshop", func(savedBox *box.Box) { savedBox.SharedFolder = "~/aibox/new" })

	test.mustRun(t, "rebuild", "webshop")

	want := filepath.Join(test.Host.HomeDirectory, "aibox", "new")
	assertContains(t, test.lastCall(t, "create").String(), "--volume="+want+":")
}

func TestDeleteDoesNotRemoveAPrivateFolderThroughALink(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	home := test.Host.HomeDirectory
	// ~/aibox/settings is a link to ~/.config, and box.toml was changed by hand to
	// a folder below that link.
	important := filepath.Join(home, ".config", "important")
	if err := os.MkdirAll(important, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".config"), filepath.Join(home, "aibox", "settings")); err != nil {
		t.Fatal(err)
	}
	test.changeSavedBox(t, "webshop", func(savedBox *box.Box) {
		savedBox.SharedFolder = filepath.Join(home, "aibox", "settings", "important")
	})

	err := test.run("delete", "webshop", "--yes", "--delete-shared-folder")

	if err == nil || !strings.Contains(err.Error(), "was not deleted") || !strings.Contains(err.Error(), important) {
		t.Errorf("expected a refusal that names the real folder, got: %v", err)
	}
	if _, statErr := os.Stat(important); statErr != nil {
		t.Errorf("the folder behind the link was deleted: %v", statErr)
	}
}

func TestRebuildOutsideTheDesktopSessionLeavesTheDisplayOut(t *testing.T) {
	test := newTestApp(t)
	test.saveOpenDefaults(t)
	test.mustRun(t, "create", "webshop", "--yes") // created on the desktop, shares the Wayland socket
	test.Host.WaylandSocket = ""                  // now aibox runs outside the desktop session
	test.output.Reset()

	test.mustRun(t, "rebuild", "webshop")

	container := test.lastCall(t, "create").String()
	for _, unwanted := range []string{"/run/aibox/wayland-0", "--env=WAYLAND_DISPLAY", "--security-opt"} {
		if strings.Contains(container, unwanted) {
			t.Errorf("the container was created with %q although there is no desktop session: %s", unwanted, container)
		}
	}
	assertContains(t, strings.Join(strings.Fields(test.output.String()), " "),
		"Note: This box is set to show windows through Wayland, but no Wayland socket was found")

	// The setting itself stays, so that a rebuild on the desktop brings the windows back.
	rebuilt, _ := test.Store.LoadBox("webshop")
	if rebuilt.Display != box.DisplayWayland {
		t.Errorf("the saved display setting changed to %q", rebuilt.Display)
	}
}

func TestDeleteAsksFirstAndKeepsTheSharedFolder(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	created, _ := test.Store.LoadBox("webshop")
	test.Input = strings.NewReader("y\n")
	callsBefore := len(test.podman.Calls)

	test.mustRun(t, "delete", "webshop")

	// First the question whether the box is running, for the confirmation question.
	got := strings.Join(test.podmanCommands()[callsBefore:], " ")
	if got != "ps rm volume rmi" {
		t.Errorf("podman was called as %q, want \"ps rm volume rmi\"", got)
	}
	if test.Store.BoxExists("webshop") {
		t.Error("the box settings still exist")
	}
	if _, err := os.Stat(created.SharedFolder); err != nil {
		t.Errorf("the shared folder must be kept: %v", err)
	}
}

func TestDeleteSaysThatARunningBoxWillBeStopped(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "running", 20000, 3), nil)
	test.Input = strings.NewReader("n\n")

	test.mustRun(t, "delete", "webshop")

	assertContains(t, test.output.String(), `Box "webshop" is running; it will be stopped`)
}

func TestDeleteAnsweredWithNoDeletesNothing(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.Input = strings.NewReader("\n") // just pressing Enter
	callsBefore := len(test.podman.Calls)

	test.mustRun(t, "delete", "webshop")

	if !test.Store.BoxExists("webshop") || test.podmanChangedSomethingSince(callsBefore) {
		t.Error("the box was deleted without a yes")
	}
	assertContains(t, test.output.String(), "Nothing was deleted.")
}

func TestDeleteCanRemoveTheSharedFolder(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	created, _ := test.Store.LoadBox("webshop")

	test.mustRun(t, "delete", "webshop", "--yes", "--delete-shared-folder")

	if _, err := os.Stat(created.SharedFolder); !os.IsNotExist(err) {
		t.Errorf("the shared folder should be gone, stat says: %v", err)
	}
}

func TestDeleteFinishesWhenOnlyTheImageCannotBeRemoved(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	created, _ := test.Store.LoadBox("webshop")
	// What podman said in the test VM after a build had been stopped with ctrl+c.
	test.podman.Respond([]string{"rmi"}, "", &podman.CommandError{
		Arguments: []string{"rmi", "--ignore", "localhost/aibox-webshop"}, ExitCode: 2,
		Message: "Error: image used by b28e5add39a9: image is in use by a container: " +
			"consider listing external containers and force-removing image",
	})
	test.output.Reset()

	// Not an error: container, home directory, settings and folder are gone as asked.
	test.mustRun(t, "delete", "webshop", "--yes", "--delete-shared-folder")

	if test.Store.BoxExists("webshop") {
		t.Error("the settings of the box are still there, so `aibox list` would show it as \"not built\"")
	}
	if _, err := os.Stat(created.SharedFolder); !os.IsNotExist(err) {
		t.Errorf("the shared folder should be gone, stat says: %v", err)
	}
	output := strings.Join(strings.Fields(test.output.String()), " ")
	for _, want := range []string{
		`Note: the image of box "webshop" could not be removed yet`,
		"image is in use by a container", // podman's reason
		"podman rmi localhost/aibox-webshop",
		// podman rmi alone fails as long as the container is there: say how to find it.
		"`podman ps --all --external` shows the container that still uses it",
		`Box "webshop" was deleted.`,
	} {
		assertContains(t, output, want)
	}
	// The command line that aibox ran belongs in the log, not on the screen.
	if strings.Contains(output, "rmi --ignore") {
		t.Errorf("the note shows aibox's own podman command:\n%s", test.output)
	}
}

func TestDeleteStillStopsWhenTheHomeVolumeCannotBeRemoved(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"volume", "rm"}, "", &podman.CommandError{ExitCode: 2, Message: "Error: volume is being used"})

	err := test.run("delete", "webshop", "--yes")

	// The home directory holds the user's work. If it is still there, the box
	// must not vanish from `aibox list`, or nothing would point to it any more.
	if err == nil || !test.Store.BoxExists("webshop") {
		t.Errorf("expected an error and the settings to stay, got: %v", err)
	}
}

func TestDeleteQuotesTheFolderInTheCommandItSuggests(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can delete every file, so the suggestion never appears")
	}
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	sharedFolder := filepath.Join(test.Host.HomeDirectory, "work stuff", "webshop")
	test.changeSavedBox(t, "webshop", func(savedBox *box.Box) { savedBox.SharedFolder = sharedFolder })
	// A folder that cannot be written to stands in for files that root created in
	// the box: the user cannot delete what is inside it.
	lockedFolder := filepath.Join(sharedFolder, "made-by-root")
	if err := os.MkdirAll(filepath.Join(lockedFolder, "inside"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(lockedFolder, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(lockedFolder, 0o700) })

	err := test.run("delete", "webshop", "--yes", "--delete-shared-folder")

	if err == nil {
		t.Fatal("expected an error, because the folder cannot be deleted completely")
	}
	// Unquoted, the command would delete "<home>/work" and "stuff/webshop".
	assertContains(t, err.Error(), "podman unshare rm -rf '"+sharedFolder+"'")
	// The reason is said in plain words, not with the text of the system call.
	assertContains(t, err.Error(), "some files in it were created as root inside the box")
	if strings.Contains(err.Error(), "unlinkat") || strings.Contains(err.Error(), "permission denied") {
		t.Errorf("the error shows the raw text of the system:\n%v", err)
	}
}

func TestDeleteNeverRemovesADangerousSharedFolder(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	// Someone edits box.toml by hand and points the shared folder at the home directory.
	tampered, _ := test.Store.LoadBox("webshop")
	tampered.SharedFolder = test.Host.HomeDirectory
	test.Store.SaveBox(tampered)

	err := test.run("delete", "webshop", "--yes", "--delete-shared-folder")

	if err == nil || !strings.Contains(err.Error(), "was not deleted") {
		t.Errorf("expected a refusal to delete the folder, got: %v", err)
	}
	if _, statErr := os.Stat(test.Host.HomeDirectory); statErr != nil {
		t.Fatalf("the home directory was deleted: %v", statErr)
	}
}

func TestDeleteRemovesTheContainerVolumeAndImageOfThatBoxOnly(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "web", "--yes")
	test.mustRun(t, "create", "web-2", "--yes")
	other, _ := test.Store.LoadBox("web-2")
	callsBefore := len(test.podman.Calls)

	test.mustRun(t, "delete", "web", "--yes")

	// The last argument of each call is the podman object that is removed.
	var removed []string
	for _, call := range test.podman.Calls[callsBefore:] {
		removed = append(removed, call.Arguments[len(call.Arguments)-1])
	}
	got := strings.Join(removed, " ")
	if want := "aibox-web aibox-web-home localhost/aibox-web"; got != want {
		t.Errorf("podman removed %q, want %q", got, want)
	}
	if _, err := os.Stat(test.Store.BoxDirectory("web")); !os.IsNotExist(err) {
		t.Errorf("the files of the deleted box should be gone, stat says: %v", err)
	}
	if _, err := test.Store.LoadBox("web-2"); err != nil {
		t.Errorf("the settings of the other box were damaged: %v", err)
	}
	if _, err := os.Stat(other.SharedFolder); err != nil {
		t.Errorf("the shared folder of the other box was removed: %v", err)
	}
}

func TestDeleteOnlyGoesOnAfterAClearYes(t *testing.T) {
	tests := []struct {
		name        string
		answer      string
		wantDeleted bool
		wantError   bool
	}{
		{name: "deletes after the whole word yes", answer: "yes\n", wantDeleted: true},
		{name: "deletes after a capital Y", answer: "Y\n", wantDeleted: true},
		{name: "deletes after a y that no line break follows", answer: "y", wantDeleted: true},
		{name: "keeps everything after n", answer: "n\n"},
		{name: "keeps everything after a word that only starts with y", answer: "yesterday\n"},
		{name: "keeps everything when the y comes on the second line", answer: "\ny\n"},
		{name: "keeps everything and fails when no answer can be read", answer: "", wantError: true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			test := newTestApp(t)
			test.mustRun(t, "create", "webshop", "--yes")
			created, _ := test.Store.LoadBox("webshop")
			test.Input = strings.NewReader(testCase.answer)
			callsBefore := len(test.podman.Calls)

			err := test.run("delete", "webshop", "--delete-shared-folder")

			if gotError := err != nil; gotError != testCase.wantError {
				t.Errorf("got error %v, want an error: %v", err, testCase.wantError)
			}
			// The question is wrapped to the width of the terminal.
			assertContains(t, strings.Join(strings.Fields(test.output.String()), " "), "The shared folder "+created.SharedFolder+" will be deleted too.")

			_, statErr := os.Stat(created.SharedFolder)
			sharedFolderDeleted := os.IsNotExist(statErr)
			settingsDeleted := !test.Store.BoxExists("webshop")
			podmanChangedSomething := test.podmanChangedSomethingSince(callsBefore)
			if settingsDeleted != testCase.wantDeleted || sharedFolderDeleted != testCase.wantDeleted || podmanChangedSomething != testCase.wantDeleted {
				t.Errorf("settings deleted: %v, shared folder deleted: %v, podman changed something: %v; want all three to be %v",
					settingsDeleted, sharedFolderDeleted, podmanChangedSomething, testCase.wantDeleted)
			}
		})
	}
}

func TestDeleteThatFailsAtPodmanKeepsTheSettingsAndTheSharedFolder(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	created, _ := test.Store.LoadBox("webshop")
	test.podman.Respond([]string{"volume", "rm"}, "", &podman.CommandError{ExitCode: 2, Message: "volume is being used"})

	err := test.run("delete", "webshop", "--yes", "--delete-shared-folder")

	if err == nil || !strings.Contains(err.Error(), "volume is being used") {
		t.Errorf("expected podman's message, got: %v", err)
	}
	// With the settings still there, the same command can be run again.
	if !test.Store.BoxExists("webshop") {
		t.Error("the settings were deleted although podman still has parts of the box")
	}
	if _, statErr := os.Stat(created.SharedFolder); statErr != nil {
		t.Errorf("the shared folder must stay while the box is not fully deleted: %v", statErr)
	}
}

func TestDeleteNeverRemovesASharedFolderThatFailsTheChecks(t *testing.T) {
	tests := []struct {
		name string
		// folder returns what a hand-edited box.toml names as shared folder.
		folder func(homeDirectory string) string
		// survivor is a file below the home directory that must still exist afterwards.
		survivor string
	}{
		{
			name:     "a hidden folder in the home directory",
			folder:   func(homeDirectory string) string { return filepath.Join(homeDirectory, ".ssh") },
			survivor: ".ssh/id_ed25519",
		},
		{
			name:     "a path that climbs back to the home directory",
			folder:   func(homeDirectory string) string { return homeDirectory + "/aibox/.." },
			survivor: "notes.txt",
		},
		{
			name:     "the folder above the home directory",
			folder:   func(homeDirectory string) string { return filepath.Dir(homeDirectory) },
			survivor: "notes.txt",
		},
		{
			name:     "a path that is not a full path",
			folder:   func(string) string { return "Documents" },
			survivor: "Documents/letter.txt",
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			test := newTestApp(t)
			homeDirectory := test.Host.HomeDirectory
			test.mustRun(t, "create", "webshop", "--yes")
			survivor := filepath.Join(homeDirectory, testCase.survivor)
			if err := os.MkdirAll(filepath.Dir(survivor), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(survivor, []byte("private\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			// A path that is not a full path counts from the current directory.
			t.Chdir(homeDirectory)
			tampered, _ := test.Store.LoadBox("webshop")
			tampered.SharedFolder = testCase.folder(homeDirectory)
			test.Store.SaveBox(tampered)

			err := test.run("delete", "webshop", "--yes", "--delete-shared-folder")

			if err == nil || !strings.Contains(err.Error(), "was not deleted") {
				t.Errorf("expected a refusal to delete the folder, got: %v", err)
			}
			if _, statErr := os.Stat(survivor); statErr != nil {
				t.Fatalf("%s was deleted: %v", testCase.survivor, statErr)
			}
		})
	}
}

func TestDeleteRemovesASharedFolderThatIsALinkWithoutEmptyingItsTarget(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	created, _ := test.Store.LoadBox("webshop")
	// The shared folder is replaced by a link to a folder with private files.
	documents := filepath.Join(test.Host.HomeDirectory, "Documents")
	letter := filepath.Join(documents, "letter.txt")
	if err := os.MkdirAll(documents, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(letter, []byte("private\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(created.SharedFolder); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(documents, created.SharedFolder); err != nil {
		t.Fatal(err)
	}

	test.mustRun(t, "delete", "webshop", "--yes", "--delete-shared-folder")

	if _, err := os.Lstat(created.SharedFolder); !os.IsNotExist(err) {
		t.Errorf("the link should be gone, lstat says: %v", err)
	}
	if _, err := os.Stat(letter); err != nil {
		t.Errorf("the folder behind the link was emptied: %v", err)
	}
}

func TestSetupSavesTheChosenDefaults(t *testing.T) {
	test := newTestApp(t)
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
		chosen := options.Draft
		chosen.PortCount = 1
		return chosen, true, nil
	}

	test.mustRun(t, "setup")

	defaults, found, _ := test.Store.LoadDefaults(test.Host)
	if !found || defaults.PortCount != 1 {
		t.Errorf("found=%v, defaults=%+v", found, defaults)
	}
}

func TestSetupStartsFromTheSavedDefaults(t *testing.T) {
	test := newTestApp(t)
	saved := openDefaults(test.Host)
	saved.PortCount = 7
	test.Store.SaveDefaults(saved)
	var shownPortCount int
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
		shownPortCount = options.Draft.PortCount
		return box.Box{}, false, nil
	}

	test.mustRun(t, "setup")

	if shownPortCount != 7 {
		t.Errorf("the menu started with %d ports, want the saved 7", shownPortCount)
	}
	assertContains(t, test.output.String(), "not changed")
}

func TestDoctorOnAHealthyComputer(t *testing.T) {
	test := newTestApp(t)
	test.podman.Respond([]string{"version"}, "5.8.9\n", nil)

	test.mustRun(t, "doctor")

	report := test.output.String()
	assertContains(t, report, "Podman: version 5.8.9 works")
	assertContains(t, report, "Wayland session found")
	assertContains(t, report, "Graphics card: found")
}

func TestDoctorMarksWhatAiboxWasNeverTriedWith(t *testing.T) {
	for _, check := range []struct {
		name     string
		change   func(hostFacts *host.Host)
		wanted   []string
		unwanted []string
	}{
		{"the tested computer with GNOME", func(hostFacts *host.Host) { hostFacts.GPUDrivers = []string{"virtio_gpu"} },
			[]string{"ok       Desktop: Wayland session found (GNOME).", "ok       Graphics card: found (driver: virtio_gpu)."},
			[]string{"untested", "Untested"}},
		{"the tested computer with Hyprland, an AMD and an NVIDIA card", func(hostFacts *host.Host) {
			hostFacts.Desktop = "Hyprland"
			hostFacts.RenderDevices = []string{"/dev/dri/renderD128", "/dev/dri/renderD129"}
			hostFacts.GPUDrivers = []string{"amdgpu", "nvidia"}
			hostFacts.NvidiaDriverLoaded, hostFacts.NvidiaContainerToolkitReady = true, true
		}, []string{
			"note     Desktop: Wayland session found (Hyprland).", "capture your screen, read the clipboard",
			"ok       Graphics card: NVIDIA card found and ready for podman.",
		}, []string{"untested", "Untested"}},
		{"KDE Plasma", func(hostFacts *host.Host) { hostFacts.Desktop = "KDE" },
			[]string{"note     Desktop: Wayland session found (KDE).", "send keystrokes to other programs, without KDE asking you", "does not recommend"},
			[]string{"ok       Desktop", "(KDE), untested", "cannot see other"}},
		{"Sway", func(hostFacts *host.Host) { hostFacts.Desktop = "sway" },
			[]string{"note     Desktop: Wayland session found (sway), untested with aibox.", "capture your screen"}, nil},
		{"an X11 desktop", func(hostFacts *host.Host) {
			hostFacts.WaylandSocket, hostFacts.X11Socket, hostFacts.X11Display = "", "/tmp/.X11-unix/X0", ":0"
		}, []string{"note     Desktop: X11 session found, untested with aibox."}, nil},
		{"an AMD card", func(hostFacts *host.Host) { hostFacts.GPUDrivers = []string{"amdgpu"} },
			[]string{"ok       Graphics card: found (driver: amdgpu)."}, []string{"untested"}},
		{"an Intel card", func(hostFacts *host.Host) { hostFacts.GPUDrivers = []string{"i915"} },
			[]string{"ok       Graphics card: found (driver: i915)."}, []string{"untested"}},
		{"an Intel card on the newer driver", func(hostFacts *host.Host) { hostFacts.GPUDrivers = []string{"xe"} },
			[]string{"ok       Graphics card: found (driver: xe), untested with aibox."}, nil},
		{"an NVIDIA card on the community driver", func(hostFacts *host.Host) { hostFacts.GPUDrivers = []string{"nouveau"} },
			[]string{"ok       Graphics card: found (driver: nouveau), untested with aibox."}, nil},
	} {
		test := newTestApp(t)
		test.podman.Respond([]string{"version"}, "5.8.9\n", nil)
		check.change(&test.Host)

		test.mustRun(t, "doctor")

		report := test.output.String()
		// The report is wrapped, so compare with every run of spaces and line
		// breaks counted as one space.
		flat := func(text string) string { return strings.Join(strings.Fields(text), " ") }
		for _, want := range check.wanted {
			if !strings.Contains(flat(report), flat(want)) {
				t.Errorf("%s: the report should contain %q:\n%s", check.name, want, report)
			}
		}
		for _, unwanted := range check.unwanted {
			if strings.Contains(report, unwanted) {
				t.Errorf("%s: the report must not contain %q:\n%s", check.name, unwanted, report)
			}
		}
	}
}

func TestDoctorWrapsItsReportAndKeepsCommandsWhole(t *testing.T) {
	test := newTestApp(t)
	test.podman.Respond([]string{"version"}, "5.8.9\n", nil)
	test.Host.NvidiaDriverLoaded = true

	test.mustRun(t, "doctor")

	report := test.output.String()
	for _, line := range strings.Split(report, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "sudo ") {
			continue // a command to copy stays in one piece, however long
		}
		if width := len([]rune(line)); width > 80 {
			t.Errorf("a line of the report is %d characters wide, more than the 80 of the output:\n%s", width, line)
		}
	}
	assertContains(t, report, "             sudo dnf install nvidia-container-toolkit\n")
	assertContains(t, report, "\n         `aibox setup`.")
}

func TestDoctorNamesTheDriverOfTheGraphicsCard(t *testing.T) {
	test := newTestApp(t)
	test.Host.GPUDrivers = []string{"virtio_gpu"}

	test.mustRun(t, "doctor")

	assertContains(t, test.output.String(), "Graphics card: found (driver: virtio_gpu).")
}

func TestDoctorChecksTheKeyOfTheXServer(t *testing.T) {
	cases := []struct {
		name           string
		x11Socket      string
		xAuthorityFile string
		want           string // "" when the report must not mention X11 at all
	}{
		{"finds it", "/tmp/.X11-unix/X0", "/run/user/1000/.mutter-Xwaylandauth.ABC123", "X11: the key of the X server was found."},
		{"misses it", "/tmp/.X11-unix/X0", "", "X11: the key of the X server was not found."},
		{"leaves it out without an X server", "", "", ""},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			test := newTestApp(t)
			test.Host.X11Socket = testCase.x11Socket
			test.Host.X11Display = ":0"
			test.Host.XAuthorityFile = testCase.xAuthorityFile

			test.mustRun(t, "doctor")

			report := test.output.String()
			if testCase.want == "" {
				if strings.Contains(report, "X11:") {
					t.Errorf("the report mentions X11 on a computer without an X server:\n%s", report)
				}
				return
			}
			assertContains(t, report, testCase.want)
		})
	}
}

func TestDoctorReportsABrokenPodmanAsAProblem(t *testing.T) {
	test := newTestApp(t)
	test.podman.Respond([]string{"version"}, "", &podman.CommandError{ExitCode: 125, Message: "newuidmap: Operation not permitted"})

	err := test.run("doctor")

	if err == nil {
		t.Error("doctor must fail when podman does not work")
	}
	assertContains(t, test.output.String(), "problem")
	assertContains(t, test.output.String(), "newuidmap: Operation not permitted")
}

func TestDoctorReportsAPodmanThatIsTooOldAsAProblem(t *testing.T) {
	for version, wantProblem := range map[string]bool{
		"3.4.4": true, "4.9.3": true, // Ubuntu 22.04 and 24.04
		"5.0.0": false, "5.8.9": false, "6.0.0": false, "10.1.0": false,
		"5.0.0-rc1": false, "something else": false, // not turned away for a number aibox cannot read
	} {
		test := newTestApp(t)
		test.podman.Respond([]string{"version"}, version+"\n", nil)

		err := test.run("doctor")

		output := test.output.String()
		if wantProblem {
			if err == nil {
				t.Errorf("podman %s: doctor should end with an error, so that scripts notice", version)
			}
			assertContains(t, output, "problem  Podman: version "+version+" is too old. aibox needs podman 5 or newer.")
			assertContains(t, output, "Update podman")
		} else {
			if err != nil {
				t.Errorf("podman %s: doctor failed: %v", version, err)
			}
			assertContains(t, output, "ok       Podman: version "+version+" works for your user.")
		}
	}
}

func TestDoctorExplainsTheNvidiaSetup(t *testing.T) {
	test := newTestApp(t)
	test.Host.NvidiaDriverLoaded = true
	test.Host.NvidiaContainerToolkitReady = false

	test.mustRun(t, "doctor")

	assertContains(t, test.output.String(), "Install the NVIDIA Container Toolkit")
	assertContains(t, test.output.String(), "sudo dnf install nvidia-container-toolkit")
}

func TestCreateRefusesASettingsFileWithAMisspelledSetting(t *testing.T) {
	test := newTestApp(t)
	settingsFile := filepath.Join(t.TempDir(), "no-desktop.toml")
	// The user wants a box without windows and mistypes the setting.
	if err := os.WriteFile(settingsFile, []byte("dispaly = \"off\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := test.run("create", "worker", "--yes", "--from", settingsFile)

	if err == nil || !strings.Contains(err.Error(), `"dispaly"`) {
		t.Errorf("expected an error that names the misspelled setting, got: %v", err)
	}
	if test.Store.BoxExists("worker") || len(test.podman.Calls) > 0 {
		t.Errorf("the box was created with the default display although the file asked for something else")
	}
	// Nothing is said about defaults for a box that is not made.
	if strings.Contains(test.output.String(), "defaults") {
		t.Errorf("the refusal comes after a remark about defaults:\n%s", test.output)
	}
}

func TestRebuildAndEditSayWhichSettingsOfABoxTheyIgnore(t *testing.T) {
	for _, command := range []string{"rebuild", "edit"} {
		test := newTestApp(t)
		test.mustRun(t, "create", "webshop", "--yes")
		path := test.Store.BoxSettingsPath("webshop")
		content, _ := os.ReadFile(path)
		if err := os.WriteFile(path, append(content, []byte("portcount = 0\n")...), 0o644); err != nil {
			t.Fatal(err)
		}
		test.output.Reset()

		// The box stays usable: a note, not an error.
		test.mustRun(t, command, "webshop")

		output := strings.Join(strings.Fields(test.output.String()), " ")
		assertContains(t, output, `Note: the settings of box "webshop"`)
		assertContains(t, output, `contain "portcount", which aibox does not know and ignores`)
	}
}

func TestCreateSaysWhichOfTheDefaultsItIgnores(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "setup")
	path := test.Store.DefaultsPath()
	content, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append(content, []byte("sysmd = false\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	test.output.Reset()

	test.mustRun(t, "create", "webshop", "--yes")

	output := strings.Join(strings.Fields(test.output.String()), " ")
	assertContains(t, output, `Note: the settings of your defaults`)
	assertContains(t, output, `"sysmd"`)
}

func TestCreateFromTheSettingsOfAnotherBoxGetsItsOwnSharedFolder(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "original", "--yes")
	original, _ := test.Store.LoadBox("original")
	workFile := filepath.Join(original.SharedFolder, "work.txt")
	if err := os.WriteFile(workFile, []byte("hours of work\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// The help of --from names a box.toml as the file to pass.
	test.mustRun(t, "create", "copy", "--from", test.Store.BoxSettingsPath("original"), "--yes")

	copied, _ := test.Store.LoadBox("copy")
	if copied.SharedFolder == original.SharedFolder {
		t.Errorf("both boxes share the folder %s", copied.SharedFolder)
	}

	test.mustRun(t, "delete", "copy", "--yes", "--delete-shared-folder")
	if _, err := os.Stat(workFile); err != nil {
		t.Errorf("deleting the copy removed the files of the original box: %v", err)
	}
}

func TestListAndCreateSurviveANegativePortCountInABoxFile(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	content, err := os.ReadFile(test.Store.BoxSettingsPath("webshop"))
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(content), "port_count = 3", "port_count = -1", 1)
	if err := os.WriteFile(test.Store.BoxSettingsPath("webshop"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, arguments := range [][]string{{"list"}, {"create", "api", "--yes"}} {
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Errorf("aibox %s crashed: %v", strings.Join(arguments, " "), recovered)
				}
			}()
			test.run(arguments...)
		}()
	}
}

func TestOneUnreadableBoxDoesNotBlockTheOtherBoxes(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "healthy", "--yes")
	test.mustRun(t, "create", "broken", "--yes")
	if err := os.WriteFile(test.Store.BoxSettingsPath("broken"), []byte("name = \"broken\"\nport_count = \"three\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	test.output.Reset()

	if err := test.run("list"); err != nil {
		t.Errorf("list shows no box at all: %v", err)
	}
	if err := test.run("create", "new", "--yes"); err != nil {
		t.Errorf("no new box can be created: %v", err)
	}
	if err := test.run("delete", "broken", "--yes"); err != nil {
		t.Errorf("the broken box cannot be deleted with aibox: %v", err)
	}
}

func TestAStrayFolderBetweenTheBoxesDoesNotBlockThem(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	// The user keeps a copy of a box folder next to the original.
	content, _ := os.ReadFile(test.Store.BoxSettingsPath("webshop"))
	backup := test.Store.BoxDirectory("webshop.backup")
	if err := os.MkdirAll(backup, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backup, "box.toml"), content, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := test.run("list"); err != nil {
		t.Errorf("list failed: %v", err)
	}
	if err := test.run("create", "api", "--yes"); err != nil {
		t.Errorf("create failed: %v", err)
	}
}

func TestABuildStoppedWithCtrlCSaysWhatIsSavedAndWhatToRunNext(t *testing.T) {
	for command, wanted := range map[string][]string{
		"create":  {"The settings of the box are saved, but the box is not built", "`aibox rebuild webshop`", "`aibox delete webshop`"},
		"edit":    {"The new settings are saved, but the box itself was not changed", "`aibox rebuild webshop`", "`aibox edit webshop`"},
		"rebuild": {"The box itself was not changed", "`aibox rebuild webshop`"},
	} {
		test := newTestApp(t)
		if command != "create" {
			test.mustRun(t, "create", "webshop", "--yes")
		}
		test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
			edited := options.Draft
			edited.Systemd = !edited.Systemd
			return edited, true, nil
		}
		// ctrl+c reaches podman as well: the build ends with an error, and aibox
		// knows that the user asked for it.
		test.podman.Respond([]string{"build"}, "", &podman.CommandError{ExitCode: 130})
		test.WatchInterrupt = func() (func() bool, func()) { return func() bool { return true }, func() {} }
		test.output.Reset()
		callsBefore := len(test.podman.Calls)

		arguments := []string{command, "webshop"}
		if command == "create" {
			arguments = append(arguments, "--yes")
		}
		err := test.run(arguments...)

		if err == nil {
			t.Fatalf("%s: expected an error for the stopped build", command)
		}
		assertContains(t, err.Error(), `the build of box "webshop" was stopped with ctrl+c`)
		for _, want := range wanted {
			assertContains(t, err.Error(), want)
		}
		// The user stopped it; the last lines of the build explain nothing.
		if strings.Contains(test.output.String(), "The last lines of the build") {
			t.Errorf("%s: a stopped build is shown like a failed one:\n%s", command, test.output)
		}
		for _, call := range test.podmanCommands()[callsBefore:] {
			if call == "rm" || call == "create" {
				t.Errorf("%s: the container was touched after the build was stopped: %v", command, test.podmanCommands()[callsBefore:])
			}
		}
	}
}

func TestEditOfABoxWithoutPortsKeepsTheOldContainerWhenTheBuildFails(t *testing.T) {
	test := newTestApp(t)
	defaults := openDefaults(test.Host)
	defaults.PortCount = 0
	if err := test.Store.SaveDefaults(defaults); err != nil {
		t.Fatal(err)
	}
	test.mustRun(t, "create", "webshop", "--yes")
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
		edited := options.Draft
		edited.Systemd = false
		return edited, true, nil
	}
	test.podman.Respond([]string{"build"}, "", &podman.CommandError{ExitCode: 1})
	callsBefore := len(test.podman.Calls)

	if err := test.run("edit", "webshop"); err == nil {
		t.Fatal("expected the build to fail")
	}

	got := strings.Join(test.podmanCommands()[callsBefore:], " ")
	if got != "ps image build" {
		t.Errorf("podman was called as %q, want only \"ps image build\": the old container must stay until a new image exists", got)
	}
}

func TestEditThatFindsNoFreePortsKeepsTheContainer(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
		edited := options.Draft
		edited.PortCount = 5
		edited.FirstPort = 0
		return edited, true, nil
	}
	test.CanBind = func(int) bool { return false }
	callsBefore := len(test.podman.Calls)

	err := test.run("edit", "webshop")

	if err == nil {
		t.Fatal("expected an error about the ports")
	}
	for _, command := range test.podmanCommands()[callsBefore:] {
		if command == "rm" && !strings.Contains(err.Error(), "aibox rebuild webshop") {
			t.Errorf("the container was removed, the settings were not changed, and the error does not say how to get the box back: %v", err)
		}
	}
}

func TestRebuildNeverPublishesThePortsOfAnotherBox(t *testing.T) {
	test := newTestApp(t)
	test.saveOpenDefaults(t)
	test.mustRun(t, "create", "first", "--yes")  // 20000-20002
	test.mustRun(t, "create", "second", "--yes") // 20003-20005
	// The user raises the number of ports in box.toml by hand.
	first, _ := test.Store.LoadBox("first")
	first.PortCount = 5
	test.Store.SaveBox(first)

	err := test.run("rebuild", "first")

	if err == nil && strings.Contains(test.lastCall(t, "create").String(), "--publish=127.0.0.1:20000-20004") {
		t.Error("box \"first\" was rebuilt on 20000-20004, which overlaps 20003-20005 of box \"second\"")
	}
}

func TestRebuildPicksPortsForABoxThatWantsPortsAndHasNone(t *testing.T) {
	test := newTestApp(t)
	test.saveOpenDefaults(t)
	test.mustRun(t, "create", "webshop", "--yes")
	edited, _ := test.Store.LoadBox("webshop")
	edited.FirstPort = 0 // as after removing the line from box.toml
	test.Store.SaveBox(edited)

	test.mustRun(t, "rebuild", "webshop")

	if !strings.Contains(test.lastCall(t, "create").String(), "--publish=") {
		t.Error("the box wants 3 forwarded ports and was rebuilt without any, and without a word about it")
	}
}

func TestCreateIgnoresPickedPortsInTheDefaults(t *testing.T) {
	test := newTestApp(t)
	defaults := openDefaults(test.Host)
	defaults.FirstPort = 80 // a first_port line in defaults.toml, which `aibox setup` accepts
	if err := test.Store.SaveDefaults(defaults); err != nil {
		t.Fatal(err)
	}

	if err := test.run("create", "webshop", "--yes"); err != nil {
		t.Errorf("the ports of a new box are always picked fresh, so this should not matter: %v", err)
	}
}

func TestEditNeverSavesABoxUnderAnotherName(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
		edited := options.Draft
		edited.Name = "other"
		return edited, true, nil
	}

	err := test.run("edit", "webshop")

	if err == nil && test.Store.BoxExists("other") {
		t.Error("edit created a second box \"other\" with the same ports and shared folder, and left \"webshop\" as it was")
	}
}

func TestCreateDoesNotShareTheHomeDirectoryThroughALink(t *testing.T) {
	test := newTestApp(t)
	home := test.Host.HomeDirectory
	if err := os.MkdirAll(filepath.Join(home, "aibox"), 0o755); err != nil {
		t.Fatal(err)
	}
	// ~/aibox/webshop already exists and is a link to the home directory.
	if err := os.Symlink(home, filepath.Join(home, "aibox", "webshop")); err != nil {
		t.Fatal(err)
	}

	err := test.run("create", "webshop", "--yes")

	if err == nil {
		t.Errorf("the box was created; podman follows the link, so the whole home directory is shared and relabelled:\n%s",
			test.lastCall(t, "create"))
	}
}

func TestDeleteWithSharedFolderKeepsAFolderThatAnotherBoxStillUses(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "first", "--yes")
	test.mustRun(t, "create", "second", "--yes")
	first, _ := test.Store.LoadBox("first")
	// Someone points box "second" at the folder of box "first" by editing box.toml.
	second, _ := test.Store.LoadBox("second")
	second.SharedFolder = first.SharedFolder
	test.Store.SaveBox(second)
	workFile := filepath.Join(first.SharedFolder, "work.txt")
	if err := os.WriteFile(workFile, []byte("hours of work\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := test.run("delete", "first", "--yes", "--delete-shared-folder")

	if err == nil || !strings.Contains(err.Error(), "another box still uses it") {
		t.Errorf("expected a refusal to delete the folder, got: %v", err)
	}
	if _, statErr := os.Stat(workFile); statErr != nil {
		t.Errorf("the folder that box \"second\" still uses was deleted: %v", statErr)
	}
}

func TestCreateRefusesASharedFolderThatOverlapsWithAnotherBox(t *testing.T) {
	test := newTestApp(t)
	test.Store.SaveDefaults(openDefaults(test.Host))
	test.mustRun(t, "create", "first", "--yes")
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
		edited := options.Draft
		edited.SharedFolder = "~/aibox" // contains the folder of box "first"
		return edited, true, nil
	}

	err := test.run("create", "second")

	if err == nil || !strings.Contains(err.Error(), "overlaps") {
		t.Errorf("expected an error about overlapping folders, got: %v", err)
	}
	if test.Store.BoxExists("second") {
		t.Error("the box was saved although it cannot be created")
	}
}

func TestCreateRefusesNamesThatPodmanAlreadyUsesForSomethingElse(t *testing.T) {
	t.Run("a container that is not a box", func(t *testing.T) {
		test := newTestApp(t)
		test.podman.Respond([]string{"ps"}, containerList("aibox-db", "running", 5432, 1), nil)

		err := test.run("create", "db", "--yes")

		if err == nil || !strings.Contains(err.Error(), `already has a container named "aibox-db"`) {
			t.Errorf("expected a refusal, got: %v", err)
		}
		for _, command := range test.podmanCommands() {
			if command == "rm" || command == "build" || command == "create" {
				t.Errorf("podman %s was called; the container of someone else must be left alone", command)
			}
		}
	})

	t.Run("a volume that is not a box's home directory", func(t *testing.T) {
		test := newTestApp(t)
		test.podman.Respond([]string{"volume", "exists"}, "", nil)

		err := test.run("create", "db", "--yes")

		if err == nil || !strings.Contains(err.Error(), `already has a volume named "aibox-db-home"`) {
			t.Errorf("expected a refusal, got: %v", err)
		}
		if test.Store.BoxExists("db") {
			t.Error("the box was saved although it cannot be created")
		}
	})
}

func TestCreateFromAFileNeverTakesItsSharedFolder(t *testing.T) {
	test := newTestApp(t)
	settings := openDefaults(test.Host)
	settings.SharedFolder = "~/Documents" // a file from somewhere else must not pick what a box sees
	settingsFile := filepath.Join(t.TempDir(), "box.toml")
	settings.Name = "elsewhere"
	writeSettingsFile(t, settingsFile, settings)

	test.mustRun(t, "create", "webshop", "--from", settingsFile, "--yes")

	created, _ := test.Store.LoadBox("webshop")
	want := filepath.Join(test.Host.HomeDirectory, "aibox", "webshop")
	if created.SharedFolder != want {
		t.Errorf("got shared folder %s, want the one from the defaults, %s", created.SharedFolder, want)
	}
}

func TestCreateSaysWhatTheBoxCanReach(t *testing.T) {
	test := newTestApp(t)
	test.saveOpenDefaults(t)

	test.mustRun(t, "create", "webshop", "--yes")

	output := test.output.String()
	for _, want := range []string{"What programs in box \"webshop\" can reach:", "Shared folder", "Network:", "Windows on your desktop:", "Graphics card:"} {
		assertContains(t, output, want)
	}
}

func TestCreateSaysThatTheSELinuxLabelOfTheSharedFolderChanges(t *testing.T) {
	test := newTestApp(t)
	test.Host.SELinuxEnforcing = true
	test.mustRun(t, "create", "webshop", "--yes")
	created, _ := test.Store.LoadBox("webshop")

	// The label stays for good, so the user is told, with the way back.
	// The output is wrapped, so the line breaks are taken out before comparing.
	output := strings.Join(strings.Fields(test.output.String()), " ")
	assertContains(t, output, "changes its SELinux label for good")
	assertContains(t, output, "`restorecon -R "+created.SharedFolder+"`")
}

func TestCreateDoesNotMentionSELinuxLabelsWithoutSELinux(t *testing.T) {
	test := newTestApp(t)

	test.mustRun(t, "create", "webshop", "--yes")

	if strings.Contains(test.output.String(), "restorecon") {
		t.Errorf("the host has no SELinux, but the output speaks of its labels:\n%s", test.output)
	}
}

func TestDeleteRemovesABoxWhoseSettingsCannotBeRead(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "broken", "--yes")
	created, _ := test.Store.LoadBox("broken")
	if err := os.WriteFile(test.Store.BoxSettingsPath("broken"), []byte("port_count = \"three\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	callsBefore := len(test.podman.Calls)

	test.mustRun(t, "delete", "broken", "--yes", "--delete-shared-folder")

	got := strings.Join(test.podmanCommands()[callsBefore:], " ")
	if got != "rm volume rmi" {
		t.Errorf("podman was called as %q, want \"rm volume rmi\"", got)
	}
	if test.Store.BoxExists("broken") {
		t.Error("the damaged box is still there")
	}
	// Where the shared folder is was only written in the unreadable file.
	if _, err := os.Stat(created.SharedFolder); err != nil {
		t.Errorf("the shared folder must be left alone: %v", err)
	}
}

// changeSavedBox changes the saved settings of a box the way editing box.toml by hand would.
func (test *testApp) changeSavedBox(t *testing.T, name string, change func(savedBox *box.Box)) {
	t.Helper()
	savedBox, err := test.Store.LoadBox(name)
	if err != nil {
		t.Fatal(err)
	}
	change(&savedBox)
	if err := test.Store.SaveBox(savedBox); err != nil {
		t.Fatal(err)
	}
}

// callsInMode returns the podman calls made in one mode, oldest first.
func (test *testApp) callsInMode(mode podman.Mode) []podman.Call {
	var calls []podman.Call
	for _, call := range test.podman.Calls {
		if call.Mode == mode {
			calls = append(calls, call)
		}
	}
	return calls
}

func TestStartWaitsUntilSystemdHasStartedTheSessionOfTheBoxUser(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes") // systemd is on by default
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "exited", 20000, 3), nil)
	callsBefore := len(test.podman.Calls)

	test.mustRun(t, "start", "webshop")

	got := strings.Join(test.podmanCommands()[callsBefore:], " ")
	if got != "ps start exec" {
		t.Errorf("podman was called as %q, want \"ps start exec\"", got)
	}
	assertContains(t, test.lastCall(t, "exec").String(), "/run/user/")
}

func TestStartOfABoxWithoutSystemdDoesNotWait(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.changeSavedBox(t, "webshop", func(savedBox *box.Box) { savedBox.Systemd = false })
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "exited", 20000, 3), nil)
	callsBefore := len(test.podmanCommands())

	test.mustRun(t, "start", "webshop")

	if got := strings.Join(test.podmanCommands()[callsBefore:], " "); got != "ps start" {
		t.Errorf("podman was called as %q, want \"ps start\"", got)
	}
}

func TestStartGoesOnWhenSystemdIsSlow(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "exited", 20000, 3), nil)
	test.podman.Respond([]string{"exec"}, "", &podman.CommandError{ExitCode: 1})

	test.mustRun(t, "start", "webshop")

	assertContains(t, test.output.String(), "has not finished starting")
}

// desktopXAuthorityFile writes an Xauthority file like the one GNOME writes for
// display :0 of the computer "laptop", and returns its path.
func desktopXAuthorityFile(t *testing.T) string {
	t.Helper()
	var file bytes.Buffer
	file.Write([]byte{0x01, 0x00}) // family 256: connections through a local socket
	for _, field := range []string{"laptop", "0", "MIT-MAGIC-COOKIE-1", "secret"} {
		file.Write([]byte{0, byte(len(field))})
		file.WriteString(field)
	}
	path := filepath.Join(t.TempDir(), ".mutter-Xwaylandauth.ABC123")
	if err := os.WriteFile(path, file.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// newX11TestApp returns a test app whose desktop has an X server with a key file,
// and a box "webshop" that may open windows through X11.
func newX11TestApp(t *testing.T) *testApp {
	t.Helper()
	test := newTestApp(t)
	test.Host.X11Socket = "/tmp/.X11-unix/X0"
	test.Host.X11Display = ":0"
	test.Host.XAuthorityFile = desktopXAuthorityFile(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.changeSavedBox(t, "webshop", func(savedBox *box.Box) { savedBox.Display = box.DisplayWaylandAndX11 })
	return test
}

func TestEnterGivesAnX11BoxTheCurrentKeyOfTheXServer(t *testing.T) {
	for _, state := range []string{"exited", "running"} {
		t.Run("when the box was "+state, func(t *testing.T) {
			test := newX11TestApp(t)
			test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", state, 20000, 3), nil)

			test.mustRun(t, "enter", "webshop")

			copies := test.callsInMode(podman.WithInput)
			if len(copies) != 1 {
				t.Fatalf("the key was copied %d times, want once", len(copies))
			}
			assertContains(t, copies[0].String(), "aibox-webshop sh -c")
			assertContains(t, copies[0].String(), "anna /run/aibox/Xauthority")
			desktopKeys, _ := os.ReadFile(test.Host.XAuthorityFile)
			wantKeys, _ := xauthority.ForBox(desktopKeys, "0")
			if !bytes.Equal(copies[0].Input, wantKeys) {
				t.Errorf("the box got the keys %q, want %q", copies[0].Input, wantKeys)
			}
			if test.lastCall(t, "exec").Mode != podman.Interactive {
				t.Error("the shell must open after the key was copied")
			}
		})
	}
}

func TestEnterCopiesNoKeyIntoABoxWithoutX11(t *testing.T) {
	test := newX11TestApp(t)
	test.changeSavedBox(t, "webshop", func(savedBox *box.Box) { savedBox.Display = box.DisplayWayland })
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "running", 20000, 3), nil)

	test.mustRun(t, "enter", "webshop")

	if copies := test.callsInMode(podman.WithInput); len(copies) != 0 {
		t.Errorf("a box without X11 got the key of the X server: %v", copies)
	}
}

func TestEnterOpensTheShellEvenWhenTheKeyCannotBeCopied(t *testing.T) {
	test := newX11TestApp(t)
	if err := os.WriteFile(test.Host.XAuthorityFile, []byte{0x01}, 0o600); err != nil {
		t.Fatal(err)
	}
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "running", 20000, 3), nil)

	test.mustRun(t, "enter", "webshop")

	assertContains(t, test.output.String(), "cannot open X11 windows")
	if test.lastCall(t, "exec").Mode != podman.Interactive {
		t.Error("the shell did not open")
	}
}

func TestRebuildRemovesTheImageThatItReplaced(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"image", "exists"}, "", nil)
	test.podman.RespondInTurn([]string{"image", "inspect"}, "sha256:old\n", "sha256:new\n")

	test.mustRun(t, "rebuild", "webshop")

	assertContains(t, test.lastCall(t, "rmi").String(), "rmi --ignore sha256:old")
	if !strings.Contains(strings.Join(test.podmanCommands(), " "), "create image image rmi") {
		t.Errorf("the old image must only be removed after the new container exists; calls: %v", test.podmanCommands())
	}
}

func TestABuildThatChangedNothingKeepsTheImage(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"image", "exists"}, "", nil)
	test.podman.Respond([]string{"image", "inspect"}, "sha256:same\n", nil)

	test.mustRun(t, "rebuild", "webshop")

	for _, command := range test.podmanCommands() {
		if command == "rmi" {
			t.Error("the image of the box was removed although the build kept it")
		}
	}
}

func TestBuildShowsOnlyTheStepsAndKeepsTheWholeOutputInTheLog(t *testing.T) {
	test := newTestApp(t)
	podmanOutput := "STEP 1/2: FROM registry.fedoraproject.org/fedora:latest\n" +
		"Installing: bash-completion\n" +
		// Podman prints each step on one line, with the line breaks of the
		// Containerfile turned into runs of spaces.
		"STEP 2/2: RUN dnf install -y         git         vim     && dnf clean all\n" +
		"COMMIT localhost/aibox-webshop\n"
	test.podman.Respond([]string{"build"}, podmanOutput, nil)

	test.mustRun(t, "create", "webshop", "--yes")

	shown := test.output.String()
	assertContains(t, shown, "  STEP 1/2: FROM registry.fedoraproject.org/fedora:latest\n")
	assertContains(t, shown, "  STEP 2/2: RUN dnf install -y git vim && dnf clean all\n")
	assertContains(t, shown, test.Store.BuildLogPath("webshop"))
	for _, hidden := range []string{"Installing: bash-completion", "COMMIT"} {
		if strings.Contains(shown, hidden) {
			t.Errorf("the line %q of the build was shown to the user", hidden)
		}
	}
	logged, err := os.ReadFile(test.Store.BuildLogPath("webshop"))
	if err != nil || string(logged) != podmanOutput {
		t.Errorf("the build log holds %q (%v), want all of podman's output", logged, err)
	}
}

func TestAFailedBuildShowsTheLastLinesOfItsOutput(t *testing.T) {
	test := newTestApp(t)
	var podmanOutput strings.Builder
	for line := 1; line <= 40; line++ {
		fmt.Fprintf(&podmanOutput, "line %d\n", line)
	}
	podmanOutput.WriteString("Error: No match for argument: no-such-package")
	test.podman.Respond([]string{"build"}, podmanOutput.String(), &podman.CommandError{ExitCode: 1})

	err := test.run("create", "webshop", "--yes")

	if err == nil {
		t.Fatal("expected the build to fail")
	}
	assertContains(t, err.Error(), test.Store.BuildLogPath("webshop"))
	shown := test.output.String()
	assertContains(t, shown, "    Error: No match for argument: no-such-package")
	assertContains(t, shown, "    line 40\n")
	if strings.Contains(shown, "line 10\n") {
		t.Error("an early line of the build was shown; only the last lines belong on the screen")
	}
}

func TestABuildOfAReleaseThatDoesNotExistSaysHowToChangeIt(t *testing.T) {
	test := newTestApp(t)
	test.podman.Respond([]string{"build"},
		"STEP 1/12: FROM registry.fedoraproject.org/fedora:abc\n"+
			"Error: creating build container: reading manifest abc in registry.fedoraproject.org/fedora: manifest unknown",
		&podman.CommandError{ExitCode: 125})

	settings := openDefaults(test.Host)
	settings.Release = "abc"
	settings.Name = "webshop"
	settingsFile := filepath.Join(t.TempDir(), "box.toml")
	writeSettingsFile(t, settingsFile, settings)

	err := test.run("create", "webshop", "--yes", "--from", settingsFile)

	if err == nil {
		t.Fatal("expected the build to fail")
	}
	assertContains(t, err.Error(), "There is no release \"abc\" of fedora. Choose another release with `aibox edit webshop`.")
	if strings.Contains(err.Error(), "aibox rebuild") {
		t.Errorf("building again with a release that does not exist cannot help, but it was suggested:\n%v", err)
	}
}

func TestAFailedBuildKeepsTheCommandLineOfPodmanForTheLog(t *testing.T) {
	test := newTestApp(t)
	test.podman.Respond([]string{"build"}, "Error: something broke", &podman.CommandError{Arguments: []string{"build", "--tag", "x"}, ExitCode: 1})

	err := test.run("create", "webshop", "--yes")

	if err == nil || strings.Contains(err.Error(), "podman build") {
		t.Errorf("the error should be short, without podman's command line, got: %v", err)
	}
	logged, readErr := os.ReadFile(test.Store.BuildLogPath("webshop"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	assertContains(t, string(logged), "`podman build --tag x` failed with exit status 1")
}

func TestABuildWithAPackageThatDoesNotExistNamesIt(t *testing.T) {
	test := newTestApp(t)
	// What dnf printed for a user who added "claude" to the package list. The
	// message comes well before the end, followed by lines about other packages.
	var podmanOutput strings.Builder
	podmanOutput.WriteString("STEP 5/12: RUN dnf install -y         bash-completion         claude         curl     && dnf clean all\n")
	podmanOutput.WriteString("Failed to resolve the transaction:\n")
	podmanOutput.WriteString("No match for argument: claude\n")
	for line := 1; line <= 30; line++ {
		fmt.Fprintf(&podmanOutput, "Package \"curl-8.21.0-%d.fc45.x86_64\" is already installed.\n", line)
	}
	podmanOutput.WriteString("Error: building at STEP \"RUN dnf install -y " + strings.Repeat("         package", 40) + "\": while running runtime: exit status 1\n")
	test.podman.Respond([]string{"build"}, podmanOutput.String(), &podman.CommandError{ExitCode: 1})

	err := test.run("create", "webshop", "--yes")

	if err == nil {
		t.Fatal("expected the build to fail")
	}
	assertContains(t, err.Error(), "The package \"claude\" does not exist in fedora. Correct or remove it in the package list with `aibox edit webshop`.")
	if strings.Contains(err.Error(), "aibox rebuild") {
		t.Errorf("building again with the same packages cannot help, but it was suggested:\n%v", err)
	}
	for _, line := range strings.Split(test.output.String(), "\n") {
		// A path is one word, which is kept whole even when it is longer.
		if len([]rune(line)) > 80 && strings.Contains(line, " ") {
			t.Errorf("a line of the failed build is wider than the screen: %q", line)
		}
		if strings.Contains(line, "  package") {
			t.Errorf("the runs of spaces in podman's line should be gone: %q", line)
		}
	}
}

func TestAFailedBuildSuggestsEditAndRebuild(t *testing.T) {
	test := newTestApp(t)
	test.podman.Respond([]string{"build"}, "Error: No match for argument: no-such-package", &podman.CommandError{ExitCode: 1})

	err := test.run("create", "webshop", "--yes")

	if err == nil {
		t.Fatal("expected the build to fail")
	}
	assertContains(t, err.Error(), "`aibox edit webshop`")
	assertContains(t, err.Error(), "`aibox rebuild webshop`")
	if strings.Contains(err.Error(), "There is no release") {
		t.Error("a build that failed for another reason blamed the release")
	}
}

func TestTheBuildSaysHowLongItTakes(t *testing.T) {
	test := newTestApp(t)

	test.mustRun(t, "create", "webshop", "--yes")
	assertContains(t, strings.Join(strings.Fields(test.output.String()), " "),
		"The first build downloads packages and takes a few minutes. Later boxes are built faster")

	test.output.Reset()
	test.mustRun(t, "rebuild", "webshop")
	assertContains(t, strings.Join(strings.Fields(test.output.String()), " "),
		"A rebuild downloads every package again, so it takes a few minutes.")
}

func TestWrapWordsKeepsEveryWordInOnePiece(t *testing.T) {
	cases := []struct {
		text  string
		width int
		want  []string
	}{
		{"short text", 20, []string{"short text"}},
		{"the quick brown fox jumps", 10, []string{"the quick", "brown fox", "jumps"}},
		{"see /home/anna/a-very-long-folder-name/inside for details", 20,
			[]string{"see", "/home/anna/a-very-long-folder-name/inside", "for details"}},
		{"", 10, []string{""}},
	}
	for _, testCase := range cases {
		if got := wrapWords(testCase.text, testCase.width); !slices.Equal(got, testCase.want) {
			t.Errorf("wrapWords(%q, %d) = %q, want %q", testCase.text, testCase.width, got, testCase.want)
		}
	}
}

func TestWhatToDoNextIsTheLastThingOnTheScreen(t *testing.T) {
	// The recommended box on the usual Fedora desktop has the longest output:
	// windows, graphics card, ports, and the notes about SELinux.
	test := newTestApp(t)
	test.Host.SELinuxEnforcing = true
	test.podman.Respond([]string{"build"}, strings.Repeat("STEP 1/12: RUN true\n", 12), nil)

	test.mustRun(t, "create", "webshop", "--yes")

	lines := strings.Split(strings.TrimRight(test.output.String(), "\n"), "\n")
	ready := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, `Box "webshop" is ready.`) })
	summary := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, "can reach:") })
	if ready < 0 || summary < 0 || ready < summary {
		t.Fatalf("the summary (line %d) must come before \"is ready\" (line %d):\n%s", summary, ready, test.output)
	}
	// Everything from "is ready" on is what the user needs next. On a terminal
	// of 24 lines it must still be there when the prompt returns.
	if after := len(lines) - ready; after > 6 {
		t.Errorf("%d lines follow \"is ready\"; the block should be the end of the output:\n%s", after, test.output)
	}
	assertContains(t, strings.Join(lines[ready:], "\n"), "Enter it with:    aibox enter webshop")
}

func TestRebuildAndEditEndWithHowToStartTheBox(t *testing.T) {
	for _, command := range []string{"rebuild", "edit"} {
		test := newTestApp(t)
		test.mustRun(t, "create", "webshop", "--yes")
		test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
			edited := options.Draft
			edited.Systemd = !edited.Systemd
			return edited, true, nil
		}
		test.output.Reset()

		test.mustRun(t, command, "webshop")

		output := test.output.String()
		summary := strings.Index(output, "can reach:")
		rebuilt := strings.Index(output, `Box "webshop" was rebuilt`)
		if summary < 0 || rebuilt < summary {
			t.Errorf("%s: \"was rebuilt\" must come after the summary:\n%s", command, output)
		}
		// A blank line sets the result apart from what came before.
		assertContains(t, output, "\n\nBox \"webshop\" was rebuilt")
		assertContains(t, output[rebuilt:], "`aibox enter webshop`")
	}
}

func TestOnlyTheFirstBoxIsToldThatTheBuildTakesMinutes(t *testing.T) {
	test := newTestApp(t)

	test.mustRun(t, "create", "first", "--yes")
	assertContains(t, strings.Join(strings.Fields(test.output.String()), " "), "The first build downloads packages and takes a few minutes.")

	test.output.Reset()
	test.mustRun(t, "create", "second", "--yes")
	output := strings.Join(strings.Fields(test.output.String()), " ")
	if strings.Contains(output, "first build downloads") {
		t.Errorf("the second box is announced like the first build:\n%s", test.output)
	}
	assertContains(t, output, `Building the image of box "second". Podman reuses what earlier builds downloaded`)
}

func TestTheSummaryOfWhatABoxCanReachIsWrapped(t *testing.T) {
	test := newTestApp(t)

	test.mustRun(t, "create", "webshop", "--yes")

	_, summary, found := strings.Cut(test.output.String(), `What programs in box "webshop" can reach:`)
	if !found {
		t.Fatal("the summary is missing")
	}
	// The list ends where the pointer to the full explanations begins.
	summary, _, found = strings.Cut(summary, "Each point is explained")
	if !found {
		t.Fatal("the summary does not say where each point is explained")
	}
	lines := strings.Split(strings.Trim(summary, "\n"), "\n")
	if len(lines) < 4 {
		t.Fatalf("the summary has only %d lines:\n%s", len(lines), summary)
	}
	for _, line := range lines {
		// A word longer than a line, such as a long folder path, stays in one piece.
		isOneWord := len(strings.Fields(strings.TrimPrefix(line, "  - "))) == 1
		if len([]rune(line)) > 80 && !isOneWord {
			t.Errorf("this line is longer than 80 characters:\n%s", line)
		}
		if !strings.HasPrefix(line, "  - ") && !strings.HasPrefix(line, "    ") {
			t.Errorf("this line is neither an entry nor its continuation:\n%s", line)
		}
	}
}

// builtinAgentsFor returns the built-in agents, with the user's agents file in
// the given home directory.
func builtinAgentsFor(homeDirectory string) agents.Catalog {
	catalog, _ := agents.Load(box.StoreFor(homeDirectory, func(string) string { return "" }).AgentsPath())
	return catalog
}

// asBoxUser returns the arguments with which aibox runs a shell command as the
// user of the box "webshop".
func asBoxUser(command string) []string {
	return []string{"exec", "--user", "anna", "--workdir", "/home/anna", "aibox-webshop", "/bin/bash", "--login", "-c", command}
}

// claudeInstaller is how aibox runs the installer of Claude Code.
const claudeInstaller = "set -o pipefail; curl -fsSL https://claude.ai/install.sh | bash"

// webshopWithClaude creates the box "webshop" with Claude Code as its agent, and
// lets the fake podman report it as running.
func webshopWithClaude(t *testing.T) *testApp {
	t.Helper()
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.changeSavedBox(t, "webshop", func(savedBox *box.Box) { savedBox.Agents = []string{"claude-code"} })
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "running", 20000, 3), nil)
	return test
}

func TestEnterLeavesAnInstalledAgentAlone(t *testing.T) {
	test := webshopWithClaude(t)

	test.mustRun(t, "enter", "webshop")

	if checks := test.callsTo(asBoxUser("claude --version")); len(checks) != 1 {
		t.Errorf("aibox should ask once whether Claude Code is installed, got %v", checks)
	}
	if installs := test.callsTo(asBoxUser(claudeInstaller)); len(installs) != 0 {
		t.Errorf("an installed agent must not be installed again, got %v", installs)
	}
	if strings.Contains(test.output.String(), "Installing") {
		t.Errorf("nothing should be said about installing:\n%s", test.output)
	}
}

func TestEnterInstallsAMissingAgentOnce(t *testing.T) {
	test := webshopWithClaude(t)
	test.podman.RespondOnce(asBoxUser("claude --version"), "", &podman.CommandError{ExitCode: 127})
	test.podman.Respond(asBoxUser(claudeInstaller), "Claude Code installed\n", nil)

	test.mustRun(t, "enter", "webshop")

	installs := test.callsTo(asBoxUser(claudeInstaller))
	if len(installs) != 1 || installs[0].Mode != podman.Streamed {
		t.Fatalf("the installer should run once, with its output shown, got %v", installs)
	}
	assertContains(t, strings.Join(strings.Fields(test.output.String()), " "),
		`Installing Claude Code in box "webshop". This is needed only once; it then updates itself.`)
	assertContains(t, test.output.String(), "Claude Code installed\nClaude Code is installed.")
	// The shell opens after the installation.
	if last := test.podman.Calls[len(test.podman.Calls)-1]; last.Mode != podman.Interactive {
		t.Errorf("the last call should open the shell, got %v", last)
	}
	assertContains(t, test.activity.String(), "claude.ai/install.sh")
}

func TestAFailingInstallerIsANoteAndTheBoxStillOpens(t *testing.T) {
	test := webshopWithClaude(t)
	test.podman.Respond(asBoxUser("claude --version"), "", &podman.CommandError{ExitCode: 127})
	test.podman.Respond(asBoxUser(claudeInstaller), "",
		&podman.CommandError{ExitCode: 22, Message: "curl: (22) The requested URL returned error: 404"})

	test.mustRun(t, "enter", "webshop")

	output := strings.Join(strings.Fields(test.output.String()), " ")
	for _, want := range []string{
		`Note: Claude Code could not be installed in box "webshop": its installer failed with exit status 22 ` +
			`(see its messages above). Its installation may have changed; see https://code.claude.com.`,
		"You can give aibox a corrected install command in " + test.Store.AgentsPath(),
		"aibox tries again the next time the box starts. To install it by hand, run this in the box:",
	} {
		assertContains(t, output, want)
	}
	// The command stands on a line of its own, whole, so that it can be copied.
	assertContains(t, test.output.String(), "\n    curl -fsSL https://claude.ai/install.sh | bash\n")
	if strings.Contains(output, "podman exec") || strings.Contains(output, "pipefail") {
		t.Errorf("the note should not show how aibox runs the installer:\n%s", test.output)
	}
	if last := test.podman.Calls[len(test.podman.Calls)-1]; last.Mode != podman.Interactive {
		t.Errorf("the shell should open anyway, got %v", last)
	}
	assertContains(t, test.activity.String(), "note: Claude Code could not be installed")
}

func TestTheLogKeepsTheLastLinesOfAFailedInstaller(t *testing.T) {
	test := webshopWithClaude(t)
	test.podman.Respond(asBoxUser("claude --version"), "", &podman.CommandError{ExitCode: 127})
	test.podman.Respond(asBoxUser(claudeInstaller),
		"Installing\r\n\x1b[32mDownloading  50%\x1b[0m\rDownloading 100%\nunzip: command not found\n",
		&podman.CommandError{ExitCode: 1})

	test.mustRun(t, "enter", "webshop")

	logged := test.activity.String()
	start := strings.Index(logged, "last lines of the installer of Claude Code:")
	if start < 0 {
		t.Fatalf("the installer's output is not in the log:\n%s", logged)
	}
	var lines []string
	for _, line := range strings.Split(logged[start:], "\n")[1:4] {
		_, text, _ := strings.Cut(line, "]     ")
		lines = append(lines, text)
	}
	// Colours and the earlier states of the progress bar are left out. Every line
	// is marked as text that aibox did not write.
	if want := []string{"| Installing", "| Downloading 100%", "| unzip: command not found"}; !slices.Equal(lines, want) {
		t.Errorf("got the lines %q, want %q", lines, want)
	}
}

func TestAFailingInstallerFromTheUsersFileIsBlamedOnThatFile(t *testing.T) {
	test := newTestApp(t)
	if err := os.MkdirAll(filepath.Dir(test.Store.AgentsPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(test.Store.AgentsPath(), []byte("[claude-code]\ninstall = \"curl -fsSL https://example.org/x | bash\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var err error
	if test.Agents, err = agents.Load(test.Store.AgentsPath()); err != nil {
		t.Fatal(err)
	}
	test.mustRun(t, "create", "webshop", "--yes")
	test.changeSavedBox(t, "webshop", func(savedBox *box.Box) { savedBox.Agents = []string{"claude-code"} })
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "running", 20000, 3), nil)
	test.podman.Respond(asBoxUser("claude --version"), "", &podman.CommandError{ExitCode: 127})

	test.mustRun(t, "start", "webshop")

	assertContains(t, strings.Join(strings.Fields(test.output.String()), " "),
		"Your file "+test.Store.AgentsPath()+" changes how Claude Code is installed. Check that entry, "+
			"or remove it to use the installer that comes with aibox.")
}

func TestStartingABoxWithAnUnknownAgentSaysSo(t *testing.T) {
	test := webshopWithClaude(t)
	test.changeSavedBox(t, "webshop", func(savedBox *box.Box) { savedBox.Agents = []string{"claude-code", "gemini"} })

	test.mustRun(t, "start", "webshop")

	assertContains(t, strings.Join(strings.Fields(test.output.String()), " "),
		"Note: The AI agent \"gemini\" is unknown to aibox; remove it with `aibox edit webshop`, or describe it in "+
			test.Store.AgentsPath()+". Until then, it is not installed.")
	assertContains(t, test.activity.String(), `note: The AI agent "gemini" is unknown`)
}

func TestAnInstallerThatLeavesNoAgentBehindIsANote(t *testing.T) {
	test := webshopWithClaude(t)
	test.podman.Respond(asBoxUser("claude --version"), "", &podman.CommandError{ExitCode: 127})

	test.mustRun(t, "enter", "webshop")

	assertContains(t, strings.Join(strings.Fields(test.output.String()), " "),
		"its installer finished, but `claude --version` still fails")
}

func TestABoxWithAnUnknownAgentIsNotBuilt(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.changeSavedBox(t, "webshop", func(savedBox *box.Box) { savedBox.Agents = []string{"gemini"} })
	callsBefore := len(test.podman.Calls)

	err := test.run("rebuild", "webshop")

	if err == nil || !strings.Contains(err.Error(), "the AI agent \"gemini\" is unknown to aibox; remove it with `aibox edit webshop`") ||
		!strings.Contains(err.Error(), test.Store.AgentsPath()) {
		t.Errorf("got %v", err)
	}
	if test.podmanChangedSomethingSince(callsBefore) {
		t.Errorf("nothing may be built for a box with an unknown agent: %v", test.podman.Calls[callsBefore:])
	}
}

func TestTheMenuOffersTheAgents(t *testing.T) {
	test := newTestApp(t)
	var offered []string
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
		for _, agent := range options.Agents.All() {
			offered = append(offered, agent.ID)
		}
		return options.Draft, true, nil
	}

	test.mustRun(t, "setup")

	if want := []string{"antigravity", "claude-code", "opencode"}; !slices.Equal(offered, want) {
		t.Errorf("the menu offered %v, want %v", offered, want)
	}
}

// callsTo returns the podman calls made with exactly these arguments.
func (test *testApp) callsTo(arguments []string) []podman.Call {
	var calls []podman.Call
	for _, call := range test.podman.Calls {
		if slices.Equal(call.Arguments, arguments) {
			calls = append(calls, call)
		}
	}
	return calls
}

func TestCreateSaysWhenTheAgentsAreInstalled(t *testing.T) {
	test := newTestApp(t)
	defaults := openDefaults(test.Host)
	defaults.Agents = []string{"claude-code", "opencode"}
	if err := test.Store.SaveDefaults(defaults); err != nil {
		t.Fatal(err)
	}

	test.mustRun(t, "create", "webshop", "--yes")

	assertContains(t, test.output.String(), "AI agents:        Claude Code, OpenCode (installed when the box first starts)")
}

// pickBoxAnswering makes the list of boxes choose the named box, or nothing when
// name is "". It returns the options the list was shown with.
func (test *testApp) pickBoxAnswering(name string) *picker.Options {
	shown := &picker.Options{}
	test.PickBox = func(options picker.Options) (string, bool, error) {
		*shown = options
		return name, name != "", nil
	}
	return shown
}

func TestEnterWithoutANameLetsTheUserChooseABox(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.mustRun(t, "create", "notes", "--yes")
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "running", 20000, 3), nil)
	shown := test.pickBoxAnswering("webshop")

	test.mustRun(t, "enter")

	if shown.Question != "Which box do you want to enter?" {
		t.Errorf("got the question %q", shown.Question)
	}
	want := []picker.Entry{{Name: "notes", State: "not built"}, {Name: "webshop", State: "running"}}
	if !slices.Equal(shown.Entries, want) {
		t.Errorf("the list showed %v, want %v", shown.Entries, want)
	}
	assertContains(t, test.lastCall(t, "exec").String(), "aibox-webshop /bin/bash --login")
	assertContains(t, test.activity.String(), `chose box "webshop" from the list`)
}

func TestEveryCommandForOneBoxOffersTheList(t *testing.T) {
	for command, question := range map[string]string{
		"enter": "enter", "start": "start", "stop": "stop", "edit": "change", "rebuild": "rebuild", "delete": "delete",
	} {
		t.Run(command, func(t *testing.T) {
			test := newTestApp(t)
			test.mustRun(t, "create", "webshop", "--yes")
			test.mustRun(t, "create", "notes", "--yes")
			// One box is running and one is stopped, so every command has something to do.
			test.podman.Respond([]string{"ps"},
				`[{"Names":["aibox-webshop"],"State":"running"},{"Names":["aibox-notes"],"State":"exited"}]`, nil)
			shown := test.pickBoxAnswering("")

			test.mustRun(t, command)

			if want := "Which box do you want to " + question + "?"; shown.Question != want {
				t.Errorf("got the question %q, want %q", shown.Question, want)
			}
		})
	}
}

func TestLeavingTheListDoesNothing(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.pickBoxAnswering("")
	callsBefore := len(test.podman.Calls)

	test.mustRun(t, "delete")

	if test.podmanChangedSomethingSince(callsBefore) || !test.Store.BoxExists("webshop") {
		t.Error("leaving the list must not change anything")
	}
	assertContains(t, test.activity.String(), "left the list of boxes without choosing")
}

func TestABoxChosenForDeletingIsStillConfirmed(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.pickBoxAnswering("webshop")
	test.Input = strings.NewReader("n\n")

	test.mustRun(t, "delete")

	if !test.Store.BoxExists("webshop") {
		t.Error("the box was deleted although the user answered no")
	}
}

func TestWithoutATerminalTheNameIsNeeded(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")

	err := test.run("enter")

	if err == nil || !strings.Contains(err.Error(), "`aibox enter` needs the name of a box, for example `aibox enter webshop`") {
		t.Errorf("got %v", err)
	}
}

func TestWithoutBoxesThereIsNothingToChoose(t *testing.T) {
	test := newTestApp(t)
	test.PickBox = func(picker.Options) (string, bool, error) {
		t.Error("the list must not be shown without boxes")
		return "", false, nil
	}

	err := test.run("enter")

	if err == nil || err.Error() != "you have no boxes yet; create one with `aibox create`" {
		t.Errorf("got %v", err)
	}
}

func TestTwoNamesAreRefused(t *testing.T) {
	test := newTestApp(t)

	err := test.run("stop", "webshop", "notes")

	if err == nil || !strings.Contains(err.Error(), `works on one box at a time, but got 2 names: "webshop", "notes"`) {
		t.Errorf("got %v", err)
	}
}

func TestTabCompletesBoxNamesWithoutTouchingTheLog(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.mustRun(t, "create", "notes", "--yes")
	test.mustRun(t, "create", "wiki", "--yes")
	test.activity.Reset()
	test.output.Reset()
	callsBefore := len(test.podman.Calls)

	test.mustRun(t, "__complete", "enter", "w")

	if want := "webshop\nwiki\n:4\n"; !strings.HasPrefix(test.output.String(), want) {
		t.Errorf("got the completion\n%s\nwant it to start with\n%s", test.output, want)
	}
	if test.activity.Len() != 0 {
		t.Errorf("completing must not be recorded:\n%s", test.activity)
	}
	if len(test.podman.Calls) != callsBefore {
		t.Errorf("completing must not ask podman: %v", test.podman.Calls[callsBefore:])
	}

	// After the name, there is nothing more to complete.
	test.output.Reset()
	test.mustRun(t, "__complete", "enter", "webshop", "")
	if !strings.HasPrefix(test.output.String(), ":4\n") {
		t.Errorf("got %q", test.output)
	}
}

func TestTheListStartsOnABoxThatTheCommandMakesSenseFor(t *testing.T) {
	// alpha has no container, beta is running, gamma is stopped.
	for command, wantHighlighted := range map[string]int{"start": 2, "stop": 1, "enter": 0} {
		t.Run(command, func(t *testing.T) {
			test := newTestApp(t)
			for _, name := range []string{"alpha", "beta", "gamma"} {
				test.mustRun(t, "create", name, "--yes")
			}
			test.podman.Respond([]string{"ps"},
				`[{"Names":["aibox-beta"],"State":"running"},{"Names":["aibox-gamma"],"State":"exited"}]`, nil)
			shown := test.pickBoxAnswering("")

			test.mustRun(t, command)

			if shown.Highlighted != wantHighlighted {
				t.Errorf("the list starts on entry %d of %v, want %d", shown.Highlighted, shown.Entries, wantHighlighted)
			}
		})
	}
}

func TestARebuildSaysThatTheBoxIsStopped(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.output.Reset()

	test.mustRun(t, "rebuild", "webshop")

	assertContains(t, test.output.String(), "Box \"webshop\" was rebuilt. It is stopped now; `aibox enter webshop` starts it.")
}

func TestStopAllStopsEveryRunningBoxAndNothingElse(t *testing.T) {
	test := newTestApp(t)
	for _, name := range []string{"alpha", "beta", "gamma"} {
		test.mustRun(t, "create", name, "--yes")
	}
	test.podman.Respond([]string{"ps"},
		`[{"Names":["aibox-alpha"],"State":"running"},{"Names":["aibox-beta"],"State":"exited"},`+
			`{"Names":["aibox-gamma"],"State":"running"}]`, nil)
	test.output.Reset()

	test.mustRun(t, "stop", "--all")

	var stopped []string
	for _, call := range test.podman.Calls {
		if call.Arguments[0] == "stop" {
			stopped = append(stopped, strings.Join(call.Arguments[1:], " "))
		}
	}
	if want := []string{"aibox-alpha", "aibox-gamma"}; !slices.Equal(stopped, want) {
		t.Errorf("stopped %v, want %v", stopped, want)
	}
	if want := "Box \"alpha\" is stopped.\nBox \"gamma\" is stopped.\n"; test.output.String() != want {
		t.Errorf("got\n%s\nwant\n%s", test.output, want)
	}
}

func TestStopAllWithoutARunningBox(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.output.Reset()

	test.mustRun(t, "stop", "--all")

	if test.output.String() != "No box is running.\n" {
		t.Errorf("got %q", test.output)
	}
}

func TestStopAllGoesOnWhenOneBoxCannotBeStopped(t *testing.T) {
	test := newTestApp(t)
	for _, name := range []string{"alpha", "beta"} {
		test.mustRun(t, "create", name, "--yes")
	}
	test.podman.Respond([]string{"ps"},
		`[{"Names":["aibox-alpha"],"State":"running"},{"Names":["aibox-beta"],"State":"running"}]`, nil)
	test.podman.Respond([]string{"stop", "aibox-alpha"}, "", &podman.CommandError{ExitCode: 125, Message: "timed out"})

	err := test.run("stop", "--all")

	assertContains(t, test.output.String(), `Box "beta" is stopped.`)
	if err == nil || !strings.Contains(err.Error(), "not every box could be stopped") || !strings.Contains(err.Error(), `box "alpha"`) {
		t.Errorf("got %v", err)
	}
}

func TestStopAllTakesNoName(t *testing.T) {
	test := newTestApp(t)

	err := test.run("stop", "--all", "webshop")

	if err == nil || err.Error() != "give either the name of a box or --all, not both" {
		t.Errorf("got %v", err)
	}
}

func TestStopWithoutANameSaysWhenNoBoxIsRunning(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "exited", 20000, 3), nil)
	test.PickBox = func(picker.Options) (string, bool, error) {
		t.Error("the list must not be shown when choosing would do nothing")
		return "", false, nil
	}
	test.output.Reset()

	test.mustRun(t, "stop")

	if test.output.String() != "No box is running.\n" {
		t.Errorf("got %q", test.output)
	}
	assertContains(t, test.activity.String(), "list of boxes not shown: No box is running.")
}

func TestStartWithoutANameSaysWhenEveryBoxIsRunning(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "running", 20000, 3), nil)
	test.PickBox = func(picker.Options) (string, bool, error) {
		t.Error("the list must not be shown when choosing would do nothing")
		return "", false, nil
	}
	test.output.Reset()

	test.mustRun(t, "start")

	if test.output.String() != "Every box is running already.\n" {
		t.Errorf("got %q", test.output)
	}
}

func TestStartStillOffersABoxThatIsNotBuilt(t *testing.T) {
	// Starting it fails with advice to rebuild it, which is worth seeing.
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	shown := test.pickBoxAnswering("")

	test.mustRun(t, "start")

	if len(shown.Entries) != 1 {
		t.Errorf("the list should offer the box that is not built, got %v", shown.Entries)
	}
}

func TestStopAllWritesASummaryToTheLog(t *testing.T) {
	test := newTestApp(t)
	for _, name := range []string{"alpha", "beta", "gamma"} {
		test.mustRun(t, "create", name, "--yes")
	}
	test.podman.Respond([]string{"ps"},
		`[{"Names":["aibox-alpha"],"State":"running"},{"Names":["aibox-beta"],"State":"running"},`+
			`{"Names":["aibox-gamma"],"State":"running"}]`, nil)
	test.podman.Respond([]string{"stop", "aibox-beta"}, "", &podman.CommandError{ExitCode: 125})

	_ = test.run("stop", "--all")
	assertContains(t, test.activity.String(), "stopped: alpha, gamma; could not stop: beta")

	test.podman.Respond([]string{"stop", "aibox-beta"}, "", nil)
	test.mustRun(t, "stop", "--all")
	assertContains(t, test.activity.String(), "stopped every running box: alpha, beta, gamma")

	test.podman.Respond([]string{"ps"}, "[]", nil)
	test.mustRun(t, "stop", "--all")
	assertContains(t, test.activity.String(), "no box was running")
}
