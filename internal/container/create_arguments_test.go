package container

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/host"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata/ with the current output")

// waylandHost is a typical Fedora desktop: a Wayland session with Xwayland next to
// it and an AMD or Intel GPU.
func waylandHost() host.Host {
	return host.Host{
		Username:         "anna",
		UserID:           1000,
		HomeDirectory:    "/home/anna",
		Desktop:          "GNOME",
		WaylandSocket:    "/run/user/1000/wayland-0",
		X11Socket:        "/tmp/.X11-unix/X0",
		X11Display:       ":0",
		RenderDevices:    []string{"/dev/dri/renderD128"},
		SELinuxEnforcing: true,

		MemoryGB:           31,
		LimitableResources: []string{"cpu", "memory", "pids"},
	}
}

// x11Host is a desktop that runs an X server and no Wayland compositor.
func x11Host() host.Host {
	return host.Host{
		Username:      "anna",
		UserID:        1000,
		HomeDirectory: "/home/anna",
		X11Socket:     "/tmp/.X11-unix/X1",
		X11Display:    ":1.0",
		RenderDevices: []string{"/dev/dri/renderD128"},
	}
}

// nvidiaHost is a Wayland desktop with NVIDIA's driver and a generated CDI specification.
func nvidiaHost() host.Host {
	hostFacts := waylandHost()
	hostFacts.NvidiaDriverLoaded = true
	hostFacts.NvidiaContainerToolkitReady = true
	return hostFacts
}

// hostWithoutDesktop is what aibox sees over SSH: no display sockets and no GPU.
func hostWithoutDesktop() host.Host {
	return host.Host{
		Username:      "anna",
		UserID:        1000,
		HomeDirectory: "/home/anna",
	}
}

// openDefaults returns defaults with everything switched on that the host offers
// safely: windows on a desktop that keeps programs apart, the graphics card, and
// three ports. The tests use it for a box that has every feature, because the
// recommended defaults switch all of them off.
func openDefaults(hostFacts host.Host) box.Box {
	defaults := box.RecommendedDefaults(hostFacts)
	if hostFacts.HasWayland() && hostFacts.WaylandProtection() != host.WaylandProtectsNothing {
		defaults.Display = box.DisplayWayland
	}
	defaults.GPU = hostFacts.HasGPU()
	defaults.PortCount = 3
	return defaults
}

// openBox is a box with every feature switched on that this host offers safely
// (see openDefaults), named "demo", after its ports have been picked.
func openBox(hostFacts host.Host) box.Box {
	draft := openDefaults(hostFacts)
	draft.Name = "demo"
	draft.FirstPort = 20000
	return box.Resolve(draft, hostFacts)
}

// minimalBox has every optional feature turned off.
func minimalBox(hostFacts host.Host) box.Box {
	resolvedBox := openBox(hostFacts)
	resolvedBox.Systemd = false
	resolvedBox.Display = box.DisplayOff
	resolvedBox.GPU = false
	resolvedBox.PortCount = 0
	resolvedBox.FirstPort = 0
	resolvedBox.MemoryLimitGB = 0
	return resolvedBox
}

func TestCreateArgumentsMatchGoldenFiles(t *testing.T) {
	x11Box := openBox(x11Host())
	x11Box.Display = box.DisplayX11

	cases := []struct {
		name       string
		goldenFile string
		box        box.Box
		host       host.Host
	}{
		{"the open box on a Wayland host", "open-box-on-wayland-host.txt", openBox(waylandHost()), waylandHost()},
		{"a box with display x11 on an X11 host", "x11-box-on-x11-host.txt", x11Box, x11Host()},
		{"a minimal box", "minimal-box.txt", minimalBox(waylandHost()), waylandHost()},
		{"the open box on an NVIDIA host", "open-box-on-nvidia-host.txt", openBox(nvidiaHost()), nvidiaHost()},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if err := box.Validate(testCase.box, testCase.host); err != nil {
				t.Fatalf("the test box is not valid: %v", err)
			}
			// One argument per line keeps the golden files easy to read and to diff.
			got := strings.Join(CreateArguments(testCase.box, testCase.host), "\n") + "\n"
			compareWithGoldenFile(t, testCase.goldenFile, got)
		})
	}
}

func TestProcessesAreLimitedOnlyWherePodmanCan(t *testing.T) {
	hostFacts := waylandHost()
	if !slices.Contains(CreateArguments(openBox(hostFacts), hostFacts), "--pids-limit=16384") {
		t.Error("the box keeps podman's own limit, which is too low for large builds")
	}

	// Podman refuses to start a container with a limit that it cannot set.
	hostFacts.LimitableResources = []string{"cpu", "memory"}
	for _, argument := range CreateArguments(openBox(hostFacts), hostFacts) {
		if strings.HasPrefix(argument, "--pids-limit") {
			t.Errorf("got %s on a host where podman cannot limit processes", argument)
		}
	}
}

func TestTheMemoryLimitIsGivenToPodman(t *testing.T) {
	hostFacts := waylandHost()
	limited := openBox(hostFacts)
	limited.MemoryLimitGB = 12
	unlimited := openBox(hostFacts)
	unlimited.MemoryLimitGB = 0
	hostThatCannotLimit := waylandHost()
	hostThatCannotLimit.LimitableResources = nil

	for _, check := range []struct {
		name string
		box  box.Box
		host host.Host
		want []string
	}{
		{"the limit counts for memory and swap together", limited, hostFacts, []string{"--memory=12g", "--memory-swap=12g"}},
		{"no limit is no flag", unlimited, hostFacts, nil},
		// Podman refuses to start a container with a limit that it cannot set.
		{"no flag where podman cannot limit memory", limited, hostThatCannotLimit, nil},
	} {
		var got []string
		for _, argument := range CreateArguments(check.box, check.host) {
			if strings.HasPrefix(argument, "--memory") {
				got = append(got, argument)
			}
		}
		if !slices.Equal(got, check.want) {
			t.Errorf("%s: got %q, want %q", check.name, got, check.want)
		}
	}
}

// anyNvidiaDevice is the beginning of the argument for both of aibox's
// descriptions of the NVIDIA card (see nvidiaAccess).
const anyNvidiaDevice = "--device=aibox.local/nvidia"

func compareWithGoldenFile(t *testing.T, fileName, got string) {
	t.Helper()
	path := filepath.Join("testdata", fileName)

	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the golden file (create it with `make update-golden`): %v", err)
	}
	if got != string(want) {
		t.Errorf("the arguments differ from %s.\n--- got ---\n%s--- want ---\n%s"+
			"If the change is intended, run `make update-golden` and review the diff.",
			path, got, want)
	}
}

func TestCreateArgumentsEdgeCases(t *testing.T) {
	singlePortBox := openBox(waylandHost())
	singlePortBox.PortCount = 1

	portsNotPickedBox := openBox(waylandHost())
	portsNotPickedBox.FirstPort = 0

	waylandAndX11Box := openBox(waylandHost())
	waylandAndX11Box.Display = box.DisplayWaylandAndX11

	x11OnlyBox := openBox(waylandHost())
	x11OnlyBox.Display = box.DisplayX11

	gpuOnlyBox := minimalBox(nvidiaHost())
	gpuOnlyBox.GPU = true

	hostWithoutToolkit := nvidiaHost()
	hostWithoutToolkit.NvidiaContainerToolkitReady = false

	hostWithToolkitButNoDriver := waylandHost()
	hostWithToolkitButNoDriver.NvidiaContainerToolkitReady = true

	renderGPUOnlyBox := minimalBox(waylandHost())
	renderGPUOnlyBox.GPU = true

	mostPortsBox := openBox(waylandHost())
	mostPortsBox.PortCount = box.MaximumPortCount

	spacesInFolderBox := minimalBox(waylandHost())
	spacesInFolderBox.SharedFolder = "/home/anna/my projects/web shop/"

	cases := []struct {
		name    string
		box     box.Box
		host    host.Host
		present []string // arguments that must appear exactly once
		absent  []string // no argument may start with any of these
	}{
		{
			name:    "publishes a single port without a range",
			box:     singlePortBox,
			host:    waylandHost(),
			present: []string{"--publish=127.0.0.1:20000:20000", "--env=AIBOX_PORTS=20000"},
		},
		{
			name:   "publishes nothing while no ports have been picked",
			box:    portsNotPickedBox,
			host:   waylandHost(),
			absent: []string{"--publish", "--env=AIBOX_PORTS"},
		},
		{
			name:   "shares no socket and keeps SELinux when the display is wanted but the host has none",
			box:    openBox(waylandHost()),
			host:   hostWithoutDesktop(),
			absent: []string{"--volume=/run/user", "--volume=/tmp", "--env=WAYLAND_DISPLAY", "--env=DISPLAY", "--env=XAUTHORITY", "--security-opt", "--shm-size", "--device"},
		},
		{
			name:    "publishes the ports on the IPv4 localhost only",
			box:     openBox(waylandHost()),
			host:    waylandHost(),
			present: []string{"--publish=127.0.0.1:20000-20002:20000-20002"},
			absent:  []string{"--publish=[::1]"},
		},
		{
			name: "shares both sockets for wayland+x11",
			box:  waylandAndX11Box,
			host: waylandHost(),
			present: []string{
				"--volume=/run/user/1000/wayland-0:/run/aibox/wayland-0",
				"--env=WAYLAND_DISPLAY=/run/aibox/wayland-0",
				"--volume=/tmp/.X11-unix/X0:/tmp/.X11-unix/X0",
				"--env=DISPLAY=:0",
				"--env=XAUTHORITY=/run/aibox/Xauthority",
				"--security-opt=label=disable",
				"--shm-size=2g",
			},
		},
		{
			name:    "leaves the Wayland socket of the host alone when only x11 is wanted",
			box:     x11OnlyBox,
			host:    waylandHost(),
			present: []string{"--volume=/tmp/.X11-unix/X0:/tmp/.X11-unix/X0"},
			absent:  []string{"--volume=/run/user", "--env=WAYLAND_DISPLAY"},
		},
		{
			name:    "turns the SELinux label off once when the display and NVIDIA both need it",
			box:     openBox(nvidiaHost()),
			host:    nvidiaHost(),
			present: []string{"--security-opt=label=disable", "--device=/dev/dri/renderD128", nvidiaForWindows.deviceArgument()},
		},
		{
			name:    "turns the SELinux label off for NVIDIA even when no display is shared",
			box:     gpuOnlyBox,
			host:    nvidiaHost(),
			present: []string{"--security-opt=label=disable", nvidiaForComputing.deviceArgument()},
			absent:  []string{"--shm-size"},
		},
		{
			name:    "gives the NVIDIA card with its monitor devices only to a box that may open windows",
			box:     openBox(nvidiaHost()),
			host:    nvidiaHost(),
			present: []string{nvidiaForWindows.deviceArgument()},
			absent:  []string{nvidiaForComputing.deviceArgument()},
		},
		{
			name:    "gives the NVIDIA card without its monitor devices to a box without windows",
			box:     gpuOnlyBox,
			host:    nvidiaHost(),
			present: []string{nvidiaForComputing.deviceArgument()},
			absent:  []string{nvidiaForWindows.deviceArgument()},
		},
		{
			name:    "marks a box that gets the NVIDIA card, so that aibox can say why it cannot start without it",
			box:     gpuOnlyBox,
			host:    nvidiaHost(),
			present: []string{"--label=" + box.NvidiaCardLabel + "=true"},
		},
		{
			name:   "does not mark a box that gets only the render devices",
			box:    renderGPUOnlyBox,
			host:   waylandHost(),
			absent: []string{"--label=" + box.NvidiaCardLabel},
		},
		{
			name:    "passes only the render devices when the NVIDIA Container Toolkit is not installed",
			box:     openBox(hostWithoutToolkit),
			host:    hostWithoutToolkit,
			present: []string{"--device=/dev/dri/renderD128"},
			absent:  []string{anyNvidiaDevice},
		},
		{
			name:   "passes no NVIDIA card when the toolkit is installed but the NVIDIA driver is not loaded",
			box:    openBox(hostWithToolkitButNoDriver),
			host:   hostWithToolkitButNoDriver,
			absent: []string{anyNvidiaDevice},
		},
		{
			name:   "passes no GPU when the box does not want one",
			box:    minimalBox(nvidiaHost()),
			host:   nvidiaHost(),
			absent: []string{"--device", "--security-opt"},
		},
		{
			name:    "leaves the X11 socket of a Wayland desktop alone when only wayland is wanted",
			box:     openBox(waylandHost()),
			host:    waylandHost(),
			present: []string{"--volume=/run/user/1000/wayland-0:/run/aibox/wayland-0"},
			absent:  []string{"--volume=/tmp", "--env=DISPLAY"},
		},
		{
			// On an X11 desktop the X server sees every keystroke, which is far more
			// than "older X11 programs on a Wayland desktop" promises.
			name:   "shares no display for wayland+x11 on an X11 desktop",
			box:    waylandAndX11Box,
			host:   x11Host(),
			absent: []string{"--volume=/tmp", "--env=DISPLAY", "--volume=/run/user", "--env=WAYLAND_DISPLAY", "--security-opt", "--shm-size"},
		},
		{
			name:    "keeps SELinux for a GPU that only needs its render devices",
			box:     renderGPUOnlyBox,
			host:    waylandHost(),
			present: []string{"--device=/dev/dri/renderD128"},
			absent:  []string{"--security-opt", "--shm-size", "--volume=/run/user", "--volume=/tmp"},
		},
		{
			name:    "keeps SELinux when the NVIDIA card cannot be passed and no display is shared",
			box:     renderGPUOnlyBox,
			host:    hostWithoutToolkit,
			present: []string{"--device=/dev/dri/renderD128"},
			absent:  []string{"--security-opt", anyNvidiaDevice},
		},
		{
			name:    "publishes the largest number of ports as one range on 127.0.0.1",
			box:     mostPortsBox,
			host:    waylandHost(),
			present: []string{"--publish=127.0.0.1:20000-20049:20000-20049", "--env=AIBOX_PORTS=20000-20049"},
		},
		{
			name:    "passes a shared folder with spaces as one argument",
			box:     spacesInFolderBox,
			host:    waylandHost(),
			present: []string{"--volume=/home/anna/my projects/web shop/:/home/anna/host-share:Z"},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			arguments := CreateArguments(testCase.box, testCase.host)

			for _, wanted := range testCase.present {
				if count := countEqual(arguments, wanted); count != 1 {
					t.Errorf("argument %q appears %d times, want once, in:\n%s", wanted, count, strings.Join(arguments, "\n"))
				}
			}
			for _, prefix := range testCase.absent {
				for _, argument := range arguments {
					if strings.HasPrefix(argument, prefix) {
						t.Errorf("unexpected argument %q (nothing may start with %q)", argument, prefix)
					}
				}
			}
		})
	}
}

func countEqual(arguments []string, wanted string) int {
	count := 0
	for _, argument := range arguments {
		if argument == wanted {
			count++
		}
	}
	return count
}

// This test is the list of everything a box may get from the host. Whoever adds a
// podman flag or shares one more thing has to add it here, and so decides it on purpose.
func TestCreateArgumentsShareNothingBeyondWhatTheBoxAsksFor(t *testing.T) {
	hostWithoutToolkit := nvidiaHost()
	hostWithoutToolkit.NvidiaContainerToolkitReady = false

	hosts := []struct {
		name string
		host host.Host
	}{
		{"a Wayland host", waylandHost()},
		{"an X11 host", x11Host()},
		{"an NVIDIA host", nvidiaHost()},
		{"an NVIDIA host without the toolkit", hostWithoutToolkit},
		{"a host without desktop", hostWithoutDesktop()},
	}
	displays := []box.Display{box.DisplayOff, box.DisplayWayland, box.DisplayWaylandAndX11, box.DisplayX11}

	for _, onHost := range hosts {
		for _, display := range displays {
			for _, gpu := range []bool{false, true} {
				hostFacts := onHost.host
				resolvedBox := openBox(hostFacts)
				resolvedBox.Display = display
				resolvedBox.GPU = gpu

				t.Run(fmt.Sprintf("display %s, gpu %v on %s", display, gpu, onHost.name), func(t *testing.T) {
					arguments := CreateArguments(resolvedBox, hostFacts)

					// Everything before the image name is a flag.
					for _, argument := range arguments[:len(arguments)-1] {
						flagName, value, _ := strings.Cut(argument, "=")
						if problem := problemWithFlag(flagName, value, resolvedBox, hostFacts); problem != "" {
							t.Errorf("argument %q: %s", argument, problem)
						}
					}
				})
			}
		}
	}
}

// problemWithFlag says why a flag of `podman create` gives the box more than it
// asked for, or returns "" when the flag is fine.
func problemWithFlag(flagName, value string, resolvedBox box.Box, hostFacts host.Host) string {
	switch flagName {
	case "--name", "--hostname", "--label", "--userns", "--user", "--systemd", "--init", "--env", "--shm-size":
		// These describe the box itself and share nothing from the host.
		return ""

	case "--volume":
		source, _, _ := strings.Cut(value, ":")
		switch {
		case source == resolvedBox.HomeVolumeName(), source == resolvedBox.SharedFolder:
			return ""
		case source == hostFacts.WaylandSocket && resolvedBox.Display.UsesWayland():
			return ""
		case source == hostFacts.X11Socket && resolvedBox.Display == box.DisplayX11:
			return ""
		case source == hostFacts.X11Socket && resolvedBox.Display == box.DisplayWaylandAndX11 && hostFacts.HasWayland():
			return ""
		}
		return "the box did not ask for this part of the host"

	case "--publish":
		if !strings.HasPrefix(value, "127.0.0.1:") {
			return "the port is reachable from the network"
		}
		return ""

	case "--device":
		if !resolvedBox.GPU {
			return "the box did not ask for the GPU"
		}
		switch {
		case slices.Contains(hostFacts.RenderDevices, value):
			return ""
		case "--device="+value == nvidiaForComputing.deviceArgument():
			return ""
		case "--device="+value == nvidiaForWindows.deviceArgument():
			// This description includes the devices that control monitors.
			if !sharesDisplay(resolvedBox, hostFacts) {
				return "a box without windows must not get the devices that control monitors"
			}
			return ""
		}
		return "this is not a GPU device for rendering"

	case "--network":
		if value != "pasta:--host-lo-to-ns-lo" {
			return "the box must get its own network"
		}
		return ""

	case "--pid", "--ipc", "--uts", "--cgroupns":
		if value != "private" {
			return "the box must not share this namespace with the host"
		}
		return ""

	case "--tz":
		if value != "local" {
			return "the box must use the time zone of the host"
		}
		return ""

	case "--memory", "--memory-swap":
		if value != strconv.Itoa(resolvedBox.MemoryLimitGB)+"g" {
			return "the box must get the memory limit of its settings, and no swap on top"
		}
		return ""

	case "--pids-limit":
		if value != "16384" {
			return "the box must not start processes without limit"
		}
		return ""

	case "--env-host":
		if value != "false" {
			return "the box must not get the environment variables of the host"
		}
		return ""

	case "--security-opt":
		if value != "label=disable" {
			return "only the SELinux label may be switched off"
		}
		passesNvidia := resolvedBox.GPU && hostFacts.NvidiaDriverLoaded && hostFacts.NvidiaContainerToolkitReady
		if !sharesDisplay(resolvedBox, hostFacts) && !passesNvidia {
			return "nothing in this box needs SELinux switched off"
		}
		return ""
	}
	return "this flag is not on the list of flags a box may get"
}

// sharesDisplay says, independently of package container, whether a box with
// these settings may open windows on this host.
func sharesDisplay(resolvedBox box.Box, hostFacts host.Host) bool {
	sharesWayland := resolvedBox.Display.UsesWayland() && hostFacts.HasWayland()
	sharesX11 := hostFacts.HasX11() && (resolvedBox.Display == box.DisplayX11 || (resolvedBox.Display == box.DisplayWaylandAndX11 && sharesWayland))
	return sharesWayland || sharesX11
}

func TestCreateArgumentsAreFlagsFollowedByTheImage(t *testing.T) {
	arguments := CreateArguments(openBox(waylandHost()), waylandHost())

	// The word "create" is added by podman.Client.CreateContainer, not here.
	flags, last := arguments[:len(arguments)-1], arguments[len(arguments)-1]
	for _, flag := range flags {
		if !strings.HasPrefix(flag, "--") {
			t.Errorf("argument %q before the image name is not a flag", flag)
		}
	}
	if last != "localhost/aibox-demo" {
		t.Errorf("last argument is %q, want the image name", last)
	}
}
