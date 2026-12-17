package container

import (
	"strings"
	"testing"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/host"
)

func TestWarnings(t *testing.T) {
	waylandAndX11Box := openBox(waylandHost())
	waylandAndX11Box.Display = box.DisplayWaylandAndX11

	x11Box := openBox(waylandHost())
	x11Box.Display = box.DisplayX11

	waylandOnlyHost := waylandHost()
	waylandOnlyHost.X11Socket = ""
	waylandOnlyHost.X11Display = ""

	hostWithoutToolkit := nvidiaHost()
	hostWithoutToolkit.NvidiaContainerToolkitReady = false

	hostWithoutMemoryLimits := waylandHost()
	hostWithoutMemoryLimits.LimitableResources = []string{"pids"}

	boxWithTooHighLimit := openBox(waylandHost())
	boxWithTooHighLimit.MemoryLimitGB = 158
	boxWithAllMemory := openBox(waylandHost())
	boxWithAllMemory.MemoryLimitGB = waylandHost().MemoryGB

	noDesktopButLimits := hostWithoutDesktop()
	noDesktopButLimits.LimitableResources = []string{"memory", "pids"}

	// Each case lists, per expected warning, a few words that warning must contain.
	cases := []struct {
		name     string
		box      box.Box
		host     host.Host
		warnings [][]string
	}{
		{
			name: "says nothing when the host offers everything the box wants",
			box:  openBox(waylandHost()),
			host: waylandHost(),
		},
		{
			name:     "explains a memory limit that podman cannot set",
			box:      openBox(waylandHost()),
			host:     hostWithoutMemoryLimits,
			warnings: [][]string{{"cannot limit memory", `set "Memory limit" to 0`}},
		},
		{
			name:     "explains a memory limit that is more than the host has",
			box:      boxWithTooHighLimit,
			host:     waylandHost(),
			warnings: [][]string{{"158 GB", "your host computer has 31 GB", "no effect"}},
		},
		{
			name: "says nothing about a memory limit of everything the host has",
			box:  boxWithAllMemory,
			host: waylandHost(),
		},
		{
			name: "says nothing about a host without desktop when the box wants no display and no GPU",
			box:  minimalBox(waylandHost()),
			host: hostWithoutDesktop(),
		},
		{
			name: "explains a missing Wayland socket and a missing GPU",
			box:  openBox(waylandHost()),
			host: noDesktopButLimits,
			warnings: [][]string{
				{"Wayland", "no Wayland socket", "desktop", "rebuild"},
				{"graphics card", "no graphics card was found on your host computer", "turn the graphics card setting off"},
			},
		},
		{
			name: "explains a missing X11 socket",
			box:  x11Box,
			host: waylandOnlyHost,
			warnings: [][]string{
				{"X11", "no X11 socket", "desktop", "rebuild"},
			},
		},
		{
			name: "explains both missing sockets for wayland+x11",
			box:  waylandAndX11Box,
			host: noDesktopButLimits,
			warnings: [][]string{
				{"no Wayland socket"},
				{"no X11 socket"},
				{"no graphics card was found"},
			},
		},
		{
			name: "gives the command that installs the NVIDIA Container Toolkit",
			box:  openBox(hostWithoutToolkit),
			host: hostWithoutToolkit,
			warnings: [][]string{
				{
					"NVIDIA Container Toolkit",
					"sudo dnf install nvidia-container-toolkit",
					"aibox never runs sudo itself",
				},
			},
		},
		{
			name: "says nothing about NVIDIA when the box does not want the GPU",
			box:  minimalBox(hostWithoutToolkit),
			host: hostWithoutToolkit,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := Warnings(testCase.box, testCase.host)

			if len(got) != len(testCase.warnings) {
				t.Fatalf("got %d warnings, want %d:\n%s", len(got), len(testCase.warnings), strings.Join(got, "\n"))
			}
			for i, wantedWords := range testCase.warnings {
				for _, words := range wantedWords {
					if !strings.Contains(got[i], words) {
						t.Errorf("warning %d does not mention %q:\n%s", i+1, words, got[i])
					}
				}
			}
		})
	}
}
