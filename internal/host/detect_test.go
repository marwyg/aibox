package host

import (
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// anna is the user account that the fake machines in these tests belong to.
func anna() *user.User {
	return &user.User{Username: "anna", Uid: "1000", HomeDir: "/home/anna"}
}

// fakeFilesystemRoot creates a temporary directory that plays the role of "/" and
// puts the given files into it. The map goes from the full path of each file to
// its content. Detection only asks whether a path exists, so a regular file can
// stand in for a socket or a device.
func fakeFilesystemRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for path, content := range files {
		pathInRoot := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(pathInRoot), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(pathInRoot, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestDetectFrom(t *testing.T) {
	// Every machine in this table belongs to anna, so each case only states the
	// facts it is about; the test adds her to the expected Host.
	tests := []struct {
		name        string
		environment map[string]string
		files       map[string]string
		want        Host
	}{
		{
			name: "finds nothing on a machine without desktop, GPU and SELinux",
			want: Host{},
		},
		{
			name:  "rounds the size of the memory",
			files: map[string]string{"/proc/meminfo": "MemTotal:       32315408 kB\nMemFree:          776000 kB\n"},
			want:  Host{MemoryGB: 31},
		},
		{
			name:  "does not guess the size of the memory",
			files: map[string]string{"/proc/meminfo": "MemTotal: much\n"},
			want:  Host{},
		},
		{
			name: "finds what systemd lets the user limit",
			files: map[string]string{
				"/sys/fs/cgroup/user.slice/user-1000.slice/user@1000.service/cgroup.controllers": "cpu memory pids\n",
				// What the whole machine can limit says nothing about this user.
				"/sys/fs/cgroup/cgroup.controllers": "cpuset cpu io memory pids\n",
			},
			want: Host{LimitableResources: []string{"cpu", "memory", "pids"}},
		},
		{
			name: "describes a typical Wayland desktop with Xwayland and an AMD GPU",
			environment: map[string]string{
				"WAYLAND_DISPLAY": "wayland-0",
				"XDG_RUNTIME_DIR": "/run/user/1000",
				"DISPLAY":         ":0",
			},
			files: map[string]string{
				"/run/user/1000/wayland-0": "",
				"/tmp/.X11-unix/X0":        "",
				"/dev/dri/card1":           "",
				"/dev/dri/renderD128":      "",
				"/sys/fs/selinux/enforce":  "1",
			},
			want: Host{
				WaylandSocket:    "/run/user/1000/wayland-0",
				X11Socket:        "/tmp/.X11-unix/X0",
				X11Display:       ":0",
				RenderDevices:    []string{"/dev/dri/renderD128"},
				SELinuxEnforcing: true,
			},
		},

		// Wayland
		{
			name:        "finds the Wayland socket by its name in the runtime directory",
			environment: map[string]string{"WAYLAND_DISPLAY": "wayland-1", "XDG_RUNTIME_DIR": "/run/user/1000"},
			files:       map[string]string{"/run/user/1000/wayland-1": ""},
			want:        Host{WaylandSocket: "/run/user/1000/wayland-1"},
		},
		{
			name:        "accepts a full path in WAYLAND_DISPLAY and then ignores the runtime directory",
			environment: map[string]string{"WAYLAND_DISPLAY": "/custom/sockets/wayland", "XDG_RUNTIME_DIR": "/run/user/1000"},
			files:       map[string]string{"/custom/sockets/wayland": ""},
			want:        Host{WaylandSocket: "/custom/sockets/wayland"},
		},
		{
			name:        "reports no Wayland when the named socket does not exist",
			environment: map[string]string{"WAYLAND_DISPLAY": "wayland-0", "XDG_RUNTIME_DIR": "/run/user/1000"},
			files:       map[string]string{"/run/user/1000/bus": ""},
			want:        Host{},
		},
		{
			name:        "reports no Wayland when the socket at the full path does not exist",
			environment: map[string]string{"WAYLAND_DISPLAY": "/custom/sockets/wayland"},
			want:        Host{},
		},
		{
			name:        "reports no Wayland when WAYLAND_DISPLAY is not set, even if a socket exists",
			environment: map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"},
			files:       map[string]string{"/run/user/1000/wayland-0": ""},
			want:        Host{},
		},
		{
			name:        "reports no Wayland when a socket name is given without a runtime directory",
			environment: map[string]string{"WAYLAND_DISPLAY": "wayland-0"},
			files:       map[string]string{"/wayland-0": "", "/run/user/1000/wayland-0": ""},
			want:        Host{},
		},

		// X11
		{
			name:        "finds the X11 socket of display 0",
			environment: map[string]string{"DISPLAY": ":0"},
			files:       map[string]string{"/tmp/.X11-unix/X0": ""},
			want:        Host{X11Socket: "/tmp/.X11-unix/X0", X11Display: ":0"},
		},
		{
			name:        "leaves the screen number out of the socket name but keeps it in the display",
			environment: map[string]string{"DISPLAY": ":1.0"},
			files:       map[string]string{"/tmp/.X11-unix/X1": ""},
			want:        Host{X11Socket: "/tmp/.X11-unix/X1", X11Display: ":1.0"},
		},
		{
			name:        "finds a display with a number of several digits",
			environment: map[string]string{"DISPLAY": ":10"},
			files:       map[string]string{"/tmp/.X11-unix/X10": "", "/tmp/.X11-unix/X1": ""},
			want:        Host{X11Socket: "/tmp/.X11-unix/X10", X11Display: ":10"},
		},
		{
			name:        "reports no X11 when the socket of the display does not exist",
			environment: map[string]string{"DISPLAY": ":1"},
			files:       map[string]string{"/tmp/.X11-unix/X0": ""},
			want:        Host{},
		},
		{
			name:        "reports no X11 for a display forwarded through SSH",
			environment: map[string]string{"DISPLAY": "localhost:10.0"},
			files:       map[string]string{"/tmp/.X11-unix/X10": ""},
			want:        Host{},
		},
		{
			name:        "reports no X11 for a display on another machine",
			environment: map[string]string{"DISPLAY": "remote:0"},
			files:       map[string]string{"/tmp/.X11-unix/X0": ""},
			want:        Host{},
		},
		{
			name:  "reports no X11 when DISPLAY is not set, even if a socket exists",
			files: map[string]string{"/tmp/.X11-unix/X0": ""},
			want:  Host{},
		},
		{
			name:        "reports no X11 when DISPLAY has no display number",
			environment: map[string]string{"DISPLAY": ":"},
			files:       map[string]string{"/tmp/.X11-unix/X": ""},
			want:        Host{},
		},
		{
			name:        "reports no X11 when the display number is not a number",
			environment: map[string]string{"DISPLAY": ":-1"},
			files:       map[string]string{"/tmp/.X11-unix/X-1": ""},
			want:        Host{},
		},
		{
			name:        "reports no X11 when the screen number is not a number",
			environment: map[string]string{"DISPLAY": ":0.left"},
			files:       map[string]string{"/tmp/.X11-unix/X0": ""},
			want:        Host{},
		},

		// Render devices
		{
			name:  "finds a render device",
			files: map[string]string{"/dev/dri/renderD128": ""},
			want:  Host{RenderDevices: []string{"/dev/dri/renderD128"}},
		},
		{
			name:  "does not count a card that has no render device",
			files: map[string]string{"/dev/dri/card0": ""},
			want:  Host{},
		},

		// NVIDIA
		{
			name:  "notices the loaded NVIDIA driver while the container toolkit is not installed",
			files: map[string]string{"/proc/driver/nvidia/version": "NVRM version: NVIDIA UNIX x86_64 Kernel Module\n"},
			want:  Host{NvidiaDriverLoaded: true},
		},
		{
			name:        "finds the program of the NVIDIA Container Toolkit in a folder of PATH",
			environment: map[string]string{"PATH": "/usr/local/bin:/usr/bin"},
			files: map[string]string{
				"/proc/driver/nvidia/version": "NVRM version: NVIDIA UNIX x86_64 Kernel Module\n",
				"/usr/bin/nvidia-ctk":         "",
			},
			want: Host{NvidiaDriverLoaded: true, NvidiaContainerToolkitReady: true},
		},
		{
			// aibox makes its own description with the program; one that the
			// toolkit left in /etc/cdi is no use without it.
			name:        "does not take a CDI description of the card for the toolkit",
			environment: map[string]string{"PATH": "/usr/bin"},
			files: map[string]string{
				"/proc/driver/nvidia/version": "NVRM version: NVIDIA UNIX x86_64 Kernel Module\n",
				"/etc/cdi/nvidia.yaml":        "",
				"/var/run/cdi/nvidia.yaml":    "",
			},
			want: Host{NvidiaDriverLoaded: true},
		},
		{
			name:        "does not look for the toolkit in a folder of PATH that is not a full path",
			environment: map[string]string{"PATH": "usr/bin"},
			files:       map[string]string{"/usr/bin/nvidia-ctk": ""},
			want:        Host{},
		},
		{
			name:        "reports the two NVIDIA facts independently of each other",
			environment: map[string]string{"PATH": "/usr/bin"},
			files:       map[string]string{"/usr/bin/nvidia-ctk": ""},
			want:        Host{NvidiaContainerToolkitReady: true},
		},

		// SELinux
		{
			name:  "sees that SELinux is enforcing",
			files: map[string]string{"/sys/fs/selinux/enforce": "1"},
			want:  Host{SELinuxEnforcing: true},
		},
		{
			name:  "sees that SELinux is enforcing when the file ends with a line break",
			files: map[string]string{"/sys/fs/selinux/enforce": "1\n"},
			want:  Host{SELinuxEnforcing: true},
		},
		{
			name:  "treats permissive SELinux as not enforcing",
			files: map[string]string{"/sys/fs/selinux/enforce": "0"},
			want:  Host{},
		},
		{
			name:  "treats an empty SELinux mode file as not enforcing",
			files: map[string]string{"/sys/fs/selinux/enforce": ""},
			want:  Host{},
		},

		// X11 key
		{
			name:        "finds the X11 key in the file that XAUTHORITY names",
			environment: map[string]string{"XAUTHORITY": "/run/user/1000/.mutter-Xwaylandauth.ABC123"},
			files: map[string]string{
				"/run/user/1000/.mutter-Xwaylandauth.ABC123": "key",
				"/home/anna/.Xauthority":                     "older key",
			},
			want: Host{XAuthorityFile: "/run/user/1000/.mutter-Xwaylandauth.ABC123"},
		},
		{
			name:  "finds the X11 key in ~/.Xauthority when XAUTHORITY is not set",
			files: map[string]string{"/home/anna/.Xauthority": "key"},
			want:  Host{XAuthorityFile: "/home/anna/.Xauthority"},
		},
		{
			name:        "reports no X11 key when the file that XAUTHORITY names does not exist",
			environment: map[string]string{"XAUTHORITY": "/run/user/1000/xauth_gone"},
			files:       map[string]string{"/home/anna/.Xauthority": "key"},
			want:        Host{},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := fakeFilesystemRoot(t, test.files)
			getenv := func(name string) string { return test.environment[name] }

			got, err := detectFrom(anna(), getenv, root)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			want := test.want
			want.Username = "anna"
			want.UserID = 1000
			want.HomeDirectory = "/home/anna"
			want.AccountHomeDirectory = "/home/anna"
			if !reflect.DeepEqual(got, want) {
				t.Errorf("\n got %+v\nwant %+v", got, want)
			}
		})
	}
}

func TestDetectFromRefusesUnusableUsers(t *testing.T) {
	tests := []struct {
		name          string
		user          *user.User
		wantInMessage string
	}{
		{
			name:          "refuses root and says to use a normal user",
			user:          &user.User{Username: "root", Uid: "0", HomeDir: "/root"},
			wantInMessage: "run it as your normal user",
		},
		{
			name:          "refuses a user id that is not a number",
			user:          &user.User{Username: "anna", Uid: "S-1-5-21", HomeDir: "/home/anna"},
			wantInMessage: "is not a number",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			noEnvironment := func(string) string { return "" }

			got, err := detectFrom(test.user, noEnvironment, t.TempDir())

			if err == nil {
				t.Fatalf("expected an error, got %+v", got)
			}
			if !strings.Contains(err.Error(), test.wantInMessage) {
				t.Errorf("the error %q does not contain %q", err, test.wantInMessage)
			}
		})
	}
}

// TestDetectOnThisMachine runs the real detection once. What it finds depends on
// the machine, so the test only checks what is true everywhere.
func TestDetectOnThisMachine(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("aibox refuses to run as root, and this test runs as root")
	}

	detected, err := Detect()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if detected.Username == "" {
		t.Errorf("the user name is empty in %+v", detected)
	}
}

func TestHomeDirectoryPrefersTheHOMEVariable(t *testing.T) {
	tests := []struct {
		name         string
		homeVariable string
		want         string
	}{
		{"uses HOME when it is set", "/data/home/anna", "/data/home/anna"},
		{"cleans up a trailing slash", "/data/home/anna/", "/data/home/anna"},
		{"falls back to the user account when HOME is not set", "", "/home/anna"},
		{"falls back to the user account when HOME is not a full path", "somewhere", "/home/anna"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			environment := map[string]string{"HOME": test.homeVariable}
			getenv := func(name string) string { return environment[name] }

			detected, err := detectFrom(anna(), getenv, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}

			if detected.HomeDirectory != test.want {
				t.Errorf("got %q, want %q", detected.HomeDirectory, test.want)
			}
		})
	}
}

func TestDetectFromFindsOnlyTheRenderDevices(t *testing.T) {
	root := fakeFilesystemRoot(t, map[string]string{
		"/dev/dri/card1":      "",
		"/dev/dri/renderD129": "",
		"/dev/dri/renderD128": "",
	})

	detected, err := detectFrom(anna(), func(string) string { return "" }, root)
	if err != nil {
		t.Fatal(err)
	}

	// The card device controls monitors; a box must not get it.
	want := []string{"/dev/dri/renderD128", "/dev/dri/renderD129"}
	if !reflect.DeepEqual(detected.RenderDevices, want) {
		t.Errorf("got %v, want %v", detected.RenderDevices, want)
	}
}

func TestHomeDirectoriesFollowLinksAndCoverBothHomes(t *testing.T) {
	realHome := t.TempDir()
	link := filepath.Join(t.TempDir(), "home-link")
	if err := os.Symlink(realHome, link); err != nil {
		t.Fatal(err)
	}
	account := &user.User{Username: "anna", Uid: "1000", HomeDir: "/home/anna"}
	environment := map[string]string{"HOME": link}

	detected, err := detectFrom(account, func(name string) string { return environment[name] }, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if detected.HomeDirectory != realHome {
		t.Errorf("the home directory should be known by its real location %s, got %s", realHome, detected.HomeDirectory)
	}
	want := []string{realHome, "/home/anna"}
	if !reflect.DeepEqual(detected.HomeDirectories(), want) {
		t.Errorf("got home directories %v, want %v", detected.HomeDirectories(), want)
	}
}

func TestWaylandProtectionDependsOnTheDesktop(t *testing.T) {
	tests := []struct {
		desktop string
		want    WaylandProtection
	}{
		{"GNOME", WaylandSeparatesPrograms},
		{"ubuntu:GNOME", WaylandSeparatesPrograms},
		{"KDE", WaylandTrustsProgramFiles},
		{"sway", WaylandProtectsNothing},
		{"Hyprland", WaylandProtectsNothing},
		{"X-Cinnamon", WaylandProtectsNothing},
		{"", WaylandProtectsNothing},
	}
	for _, test := range tests {
		if got := (Host{Desktop: test.desktop}).WaylandProtection(); got != test.want {
			t.Errorf("desktop %q: got %v, want %v", test.desktop, got, test.want)
		}
	}
}

func TestDetectFromNamesTheDriversOfTheGPUs(t *testing.T) {
	root := fakeFilesystemRoot(t, map[string]string{
		"/dev/dri/renderD128": "",
		"/dev/dri/renderD129": "",
		"/dev/dri/renderD130": "",
	})
	// Two GPUs with the same driver and one with another, as the kernel links them.
	for device, driver := range map[string]string{"renderD128": "i915", "renderD129": "amdgpu", "renderD130": "i915"} {
		deviceFolder := filepath.Join(root, "/sys/class/drm", device, "device")
		if err := os.MkdirAll(deviceFolder, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("../../../bus/pci/drivers/"+driver, filepath.Join(deviceFolder, "driver")); err != nil {
			t.Fatal(err)
		}
	}

	got, err := detectFrom(anna(), func(string) string { return "" }, root)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := []string{"i915", "amdgpu"}; !reflect.DeepEqual(got.GPUDrivers, want) {
		t.Errorf("got drivers %v, want %v", got.GPUDrivers, want)
	}
}

func TestDetectFromNamesTheGraphicsDriverOfAVirtualMachine(t *testing.T) {
	root := fakeFilesystemRoot(t, map[string]string{"/dev/dri/renderD128": ""})
	// The PCI device has the generic virtio driver; the virtio device inside it
	// has the graphics driver.
	deviceFolder := filepath.Join(root, "/sys/class/drm/renderD128/device")
	if err := os.MkdirAll(filepath.Join(deviceFolder, "virtio0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../../bus/pci/drivers/virtio-pci", filepath.Join(deviceFolder, "driver")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../../../bus/virtio/drivers/virtio_gpu", filepath.Join(deviceFolder, "virtio0", "driver")); err != nil {
		t.Fatal(err)
	}

	got, err := detectFrom(anna(), func(string) string { return "" }, root)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := []string{"virtio_gpu"}; !reflect.DeepEqual(got.GPUDrivers, want) {
		t.Errorf("got drivers %v, want %v", got.GPUDrivers, want)
	}
}
