package container

import (
	"strings"
	"testing"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/host"
)

func TestDisplayExposureDependsOnTheDesktop(t *testing.T) {
	gnome := waylandHost()
	kde := waylandHost()
	kde.Desktop = "KDE"
	sway := waylandHost()
	sway.Desktop = "sway"
	hyprland := waylandHost()
	hyprland.Desktop = "Hyprland"

	tests := []struct {
		name    string
		display box.Display
		host    host.Host
		want    string
	}{
		{"says nothing for a box without display", box.DisplayOff, gnome, ""},
		{"says that GNOME keeps programs apart", box.DisplayWayland, gnome, "cannot see other windows"},
		// Tried in a box on KDE Plasma: the clipboard and the keystrokes.
		{"says that KDE shares the clipboard", box.DisplayWayland, kde, "clipboard at any time"},
		{"says that a box can type on KDE", box.DisplayWayland, kde, "send keystrokes to other programs without KDE asking you"},
		{"says what typing into a terminal means on KDE", box.DisplayWayland, kde, "they can run commands as you"},
		// KDE offered it to a program in a box, but no picture was taken.
		{"does not claim more than was tried on KDE", box.DisplayWayland, kde, "may be able to capture your screen"},
		{"says that other Wayland desktops protect nothing", box.DisplayWayland, sway, "capture your screen, read the clipboard and send keystrokes"},
		// Tried in a box on Hyprland: screen, clipboard and keystrokes.
		{"says what a box can do on Hyprland", box.DisplayWayland, hyprland, "capture your screen, read the clipboard and send keystrokes"},
		{"names every case when there is no desktop session", box.DisplayWayland, hostWithoutDesktop(), "depends on the desktop"},
		{"adds what X11 programs on a Wayland desktop expose", box.DisplayWaylandAndX11, gnome, "watch and control older programs, such as many Electron apps"},
		{"says that an X11 desktop exposes everything", box.DisplayX11, x11Host(), "every keystroke"},
		{"mentions SELinux where it is switched off", box.DisplayWayland, gnome, "switches off SELinux"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := DisplayExposure(test.display, test.host)
			if test.want == "" && got != "" {
				t.Errorf("got %q, want nothing", got)
			}
			if !strings.Contains(got, test.want) {
				t.Errorf("expected %q in: %s", test.want, got)
			}
		})
	}

	withoutSELinux := waylandHost()
	withoutSELinux.SELinuxEnforcing = false
	if strings.Contains(DisplayExposure(box.DisplayWayland, withoutSELinux), "SELinux") {
		t.Error("SELinux is mentioned on a host that does not use it")
	}
}

func TestTheFixedExposureSentencesSayWhatMatters(t *testing.T) {
	// These sentences are security statements. Each test row pins the words that
	// must not get lost or turn into their opposite when a text is reworded.
	for _, check := range []struct{ name, sentence, mustContain string }{
		{"shared folder: running is not the only danger", SharedFolderExposure, "git or an editor can run it just by opening the folder"},
		{"shared folder: full rights", SharedFolderExposure, "with your full rights"},
		{"network: internet", NetworkExposure, "can reach the internet"},
		{"network: local network", NetworkExposure, "the devices in your local network"},
		{"network reminder", NetworkReminder, "can reach the internet and your local network"},
		{"network reminder: no restriction", NetworkReminder, "cannot restrict that yet"},
		{"ports: other devices", PortsExposure, "Other devices in your network cannot."},
	} {
		if !strings.Contains(check.sentence, check.mustContain) {
			t.Errorf("%s: %q should contain %q", check.name, check.sentence, check.mustContain)
		}
	}
}

func TestWhatWasNeverTestedIsMarkedAsUntested(t *testing.T) {
	// The computers aibox has run on: GNOME on Wayland with the virtual graphics
	// card of a virtual machine, KDE Plasma on Wayland, and Hyprland on Wayland, once
	// with an AMD and an NVIDIA card and once with an Intel card.
	tested := waylandHost()
	tested.GPUDrivers = []string{"virtio_gpu"}
	hyprland := tested
	hyprland.Desktop = "Hyprland"
	hyprland.RenderDevices = []string{"/dev/dri/renderD128", "/dev/dri/renderD129"}
	hyprland.GPUDrivers = []string{"amdgpu", "nvidia"}
	hyprland.NvidiaDriverLoaded, hyprland.NvidiaContainerToolkitReady = true, true
	kde := tested
	kde.Desktop = "KDE"
	sway := tested
	sway.Desktop = "sway"
	intelCard := tested
	intelCard.GPUDrivers = []string{"i915"}
	intelCardOnNewDriver := tested
	intelCardOnNewDriver.GPUDrivers = []string{"xe"}
	nvidiaOnCommunityDriver := tested
	nvidiaOnCommunityDriver.GPUDrivers = []string{"nouveau"}

	for _, check := range []struct {
		name            string
		hostFacts       host.Host
		display         box.Display
		wantDisplayNote string // "" when nothing may be marked
		wantCardNote    string
	}{
		{"the tested computer with GNOME", tested, box.DisplayWayland, "", ""},
		{"the tested computer with Hyprland", hyprland, box.DisplayWaylandAndX11, "", ""},
		{"KDE Plasma", kde, box.DisplayWaylandAndX11, "", ""},
		{"Sway", sway, box.DisplayWayland, "Untested: aibox has not been tried on this desktop yet", ""},
		{"an X11 desktop", x11Host(), box.DisplayX11, "Untested: aibox has not been tried on this desktop yet", "Untested"},
		{"an Intel card", intelCard, box.DisplayWayland, "", ""},
		{"an Intel card on the newer driver", intelCardOnNewDriver, box.DisplayWayland, "", "Untested: aibox has not been tried with this kind of graphics card yet"},
		{"an NVIDIA card on the community driver", nvidiaOnCommunityDriver, box.DisplayWayland, "", "Untested"},
		// Over SSH nothing is known about the desktop, so nothing is claimed about it.
		{"no desktop session", hostWithoutDesktop(), box.DisplayWayland, "", ""},
	} {
		for what, got := range map[string]struct{ text, want string }{
			"windows":       {DisplayExposure(check.display, check.hostFacts), check.wantDisplayNote},
			"graphics card": {GPUExposure(check.hostFacts), check.wantCardNote},
		} {
			if got.want == "" && strings.Contains(got.text, "Untested") {
				t.Errorf("%s, %s: marked as untested although it was tested or nothing is claimed:\n%s", check.name, what, got.text)
			}
			if got.want != "" && !strings.Contains(got.text, got.want) {
				t.Errorf("%s, %s: should say %q:\n%s", check.name, what, got.want, got.text)
			}
		}
	}

	// The summary after a build uses the same word.
	summary := strings.Join(Summary(withDisplay(openBox(sway), box.DisplayWayland), sway), "\n")
	if !strings.Contains(summary, "Untested on this desktop.") {
		t.Errorf("the summary on Sway does not say that it is untested:\n%s", summary)
	}
	if strings.Contains(strings.Join(Summary(openBox(tested), tested), "\n"), "Untested") {
		t.Error("the summary on the tested computer says \"untested\"")
	}
}

func TestTheShortSummarySaysTheSameAsTheFullSentences(t *testing.T) {
	// The summary after a build is a short form of the sentences in the menu. A
	// short form must not drop the point of the sentence or turn it around.
	gnome := waylandHost()
	gnome.SELinuxEnforcing = true
	kde := waylandHost()
	kde.Desktop = "KDE"
	sway := waylandHost()
	sway.Desktop = "sway"

	withX11 := openBox(gnome)
	withX11.Display = box.DisplayWaylandAndX11
	onlyX11 := openBox(x11Host())
	onlyX11.Display = box.DisplayX11

	for _, check := range []struct {
		name     string
		summary  []string
		wanted   []string
		unwanted []string
	}{
		{"GNOME", Summary(openBox(gnome), gnome), []string{
			"read, change and delete everything in it", "like a download from a stranger",
			"Network: the internet and your local network; aibox cannot restrict that yet",
			"every program on your host computer can reach them, other devices in your network cannot",
			"use the clipboard while focused; they cannot see other windows or keystrokes",
			"direct access to the graphics driver",
			"SELinux: switched off for this box",
		}, []string{"capture your screen"}},
		{"KDE Plasma", Summary(openBox(kde), kde), []string{
			"read the clipboard at any time and send keystrokes to other programs", "may be able to capture your screen",
		}, []string{"while focused", "cannot see other windows"}},
		{"Sway", Summary(withDisplay(openBox(sway), box.DisplayWayland), sway), []string{"capture your screen, read the clipboard and send keystrokes to other programs"}, []string{"cannot see other windows"}},
		{"Wayland and X11", Summary(withX11, gnome), []string{"Through X11 they can also observe and control programs"}, nil},
		{"X11 desktop", Summary(onlyX11, x11Host()), []string{"read every keystroke and window, and control other programs"}, []string{"cannot see"}},
	} {
		text := strings.Join(check.summary, "\n")
		for _, want := range check.wanted {
			if !strings.Contains(text, want) {
				t.Errorf("%s: the summary should say %q:\n%s", check.name, want, text)
			}
		}
		for _, unwanted := range check.unwanted {
			if strings.Contains(text, unwanted) {
				t.Errorf("%s: the summary must not say %q:\n%s", check.name, unwanted, text)
			}
		}
		for _, entry := range check.summary {
			if len(entry) > 230 {
				t.Errorf("%s: this entry is longer than three lines:\n%s", check.name, entry)
			}
		}
	}
}

func withDisplay(changed box.Box, display box.Display) box.Box {
	changed.Display = display
	return changed
}

func TestGPUExposureMentionsSELinuxOnlyForNvidia(t *testing.T) {
	if strings.Contains(GPUExposure(waylandHost()), "SELinux") {
		t.Error("render devices do not need SELinux switched off")
	}
	if !strings.Contains(GPUExposure(nvidiaHost()), "SELinux") {
		t.Error("an NVIDIA card needs SELinux switched off, and the note must say so")
	}
}

func TestSummaryDescribesWhatTheBoxReallyGets(t *testing.T) {
	recommended := strings.Join(Summary(openBox(waylandHost()), waylandHost()), "\n")
	for _, want := range []string{"Shared folder /home/anna/aibox/demo", "Network:", "Forwarded ports 20000-20002", "Windows on your desktop:", "Graphics card:"} {
		if !strings.Contains(recommended, want) {
			t.Errorf("expected %q in the summary:\n%s", want, recommended)
		}
	}

	// The same box, built where there is no desktop and no GPU, gets neither.
	withoutDesktop := strings.Join(Summary(openBox(waylandHost()), hostWithoutDesktop()), "\n")
	for _, unwanted := range []string{"Windows on your desktop:", "Graphics card:"} {
		if strings.Contains(withoutDesktop, unwanted) {
			t.Errorf("the summary mentions %q although the box does not get it:\n%s", unwanted, withoutDesktop)
		}
	}

	minimal := strings.Join(Summary(minimalBox(waylandHost()), waylandHost()), "\n")
	if strings.Contains(minimal, "Forwarded ports") {
		t.Errorf("a box without ports must not list any:\n%s", minimal)
	}
}

func TestWarningsExplainWhyAnX11DesktopIsNotSharedAsOlderPrograms(t *testing.T) {
	resolvedBox := openBox(waylandHost())
	resolvedBox.Display = box.DisplayWaylandAndX11

	warnings := strings.Join(Warnings(resolvedBox, x11Host()), "\n")

	if !strings.Contains(warnings, "X11 desktop") || !strings.Contains(warnings, "not shared") {
		t.Errorf("expected an explanation that the X11 server is not shared, got:\n%s", warnings)
	}
}
