package container

import (
	"strings"
	"testing"

	"aibox/internal/box"
	"aibox/internal/host"
)

func TestDisplayExposureDependsOnTheDesktop(t *testing.T) {
	gnome := waylandHost()
	kde := waylandHost()
	kde.Desktop = "KDE"
	sway := waylandHost()
	sway.Desktop = "sway"

	tests := []struct {
		name    string
		display box.Display
		host    host.Host
		want    string
	}{
		{"says nothing for a box without display", box.DisplayOff, gnome, ""},
		{"says that GNOME keeps programs apart", box.DisplayWayland, gnome, "cannot see other windows"},
		{"says that KDE shares the clipboard", box.DisplayWayland, kde, "clipboard at any time"},
		{"says that other Wayland desktops protect nothing", box.DisplayWayland, sway, "capture your screen"},
		{"names every case when there is no desktop session", box.DisplayWayland, hostWithoutDesktop(), "depends on the desktop"},
		{"adds what X11 programs on a Wayland desktop expose", box.DisplayWaylandAndX11, gnome, "still use X11"},
		{"says that an X11 desktop exposes everything", box.DisplayX11, x11Host(), "every keystroke"},
		{"mentions SELinux where it is switched off", box.DisplayWayland, gnome, "switch off SELinux"},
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

func TestGPUExposureMentionsSELinuxOnlyForNvidia(t *testing.T) {
	if strings.Contains(GPUExposure(waylandHost()), "SELinux") {
		t.Error("render devices do not need SELinux switched off")
	}
	if !strings.Contains(GPUExposure(nvidiaHost()), "SELinux") {
		t.Error("an NVIDIA card needs SELinux switched off, and the note must say so")
	}
}

func TestSummaryDescribesWhatTheBoxReallyGets(t *testing.T) {
	recommended := strings.Join(Summary(recommendedBox(waylandHost()), waylandHost()), "\n")
	for _, want := range []string{"Shared folder /home/anna/aibox/demo", "Network:", "Forwarded ports 20000-20002", "Windows on your desktop:", "Graphics card:"} {
		if !strings.Contains(recommended, want) {
			t.Errorf("expected %q in the summary:\n%s", want, recommended)
		}
	}

	// The same box, built where there is no desktop and no GPU, gets neither.
	withoutDesktop := strings.Join(Summary(recommendedBox(waylandHost()), hostWithoutDesktop()), "\n")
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
	resolvedBox := recommendedBox(waylandHost())
	resolvedBox.Display = box.DisplayWaylandAndX11

	warnings := strings.Join(Warnings(resolvedBox, x11Host()), "\n")

	if !strings.Contains(warnings, "X11 desktop") || !strings.Contains(warnings, "not shared") {
		t.Errorf("expected an explanation that the X11 server is not shared, got:\n%s", warnings)
	}
}
