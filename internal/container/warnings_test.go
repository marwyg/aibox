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
			name: "says nothing about a host without desktop when the box wants no display and no GPU",
			box:  minimalBox(waylandHost()),
			host: hostWithoutDesktop(),
		},
		{
			name: "explains a missing Wayland socket and a missing GPU",
			box:  openBox(waylandHost()),
			host: hostWithoutDesktop(),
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
			host: hostWithoutDesktop(),
			warnings: [][]string{
				{"no Wayland socket"},
				{"no X11 socket"},
				{"no graphics card was found"},
			},
		},
		{
			name: "gives the commands that set up the NVIDIA Container Toolkit",
			box:  openBox(hostWithoutToolkit),
			host: hostWithoutToolkit,
			warnings: [][]string{
				{
					"NVIDIA Container Toolkit",
					"sudo dnf install nvidia-container-toolkit",
					"sudo nvidia-ctk cdi generate --output=/etc/cdi/nvidia.yaml",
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
