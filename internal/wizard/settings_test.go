package wizard

import (
	"slices"
	"strings"
	"testing"

	"github.com/marwyg/aibox/internal/agents"
	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/distro"
	"github.com/marwyg/aibox/internal/host"
)

func TestEverySettingExplainsItselfAndCanBeEdited(t *testing.T) {
	hostFacts := waylandHost()
	draft := openDefaults(hostFacts)

	for _, checked := range withParts(allSettings(agents.Builtin())) {
		t.Run(checked.title, func(t *testing.T) {
			if checked.title == "" || checked.description == "" {
				t.Error("the title or the description is missing")
			}
			if checked.shownInMenu(draft, hostFacts) == "" {
				t.Error("the menu would show no value")
			}

			hasChoices := checked.choices != nil
			hasToggles := checked.toggles != nil && checked.storeTicked != nil && checked.menuValue != nil
			hasText := checked.editableText != nil && checked.storeText != nil && checked.menuValue != nil
			hasFields := len(checked.fields) > 0 && checked.menuValue != nil
			for _, field := range checked.fields {
				if field.label == "" || field.description == "" || field.editableText == nil || field.storeText == nil {
					t.Errorf("the field %q is incomplete", field.label)
				}
			}
			hasParts := len(checked.parts) > 0 && checked.menuValue != nil
			ways := 0
			for _, has := range []bool{hasChoices, hasToggles, hasText, hasFields, hasParts} {
				if has {
					ways++
				}
			}
			if ways != 1 {
				t.Fatal("a setting must be edited in exactly one way: by choices, by ticking, by text, by several texts or in a submenu")
			}
			if checked.multiline && checked.defaultText == nil {
				t.Error("a list needs a default to reset to")
			}
			if !hasChoices {
				return
			}

			currentCount := 0
			for _, offered := range checked.choices(draft, hostFacts) {
				if offered.label == "" || offered.description == "" || offered.choose == nil {
					t.Errorf("the choice %q is incomplete", offered.label)
				}
				if offered.current {
					currentCount++
				}
			}
			if currentCount != 1 {
				t.Errorf("%d choices are marked as current, want exactly 1", currentCount)
			}
		})
	}
}

// labels returns the labels of the choices, with a "*" after the current one and
// a "?" after those that this computer cannot provide.
func labels(choices []choice) []string {
	var result []string
	for _, offered := range choices {
		label := offered.label
		if offered.current {
			label += "*"
		}
		if offered.hostNote != "" {
			label += "?"
		}
		result = append(result, label)
	}
	return result
}

func TestDisplayChoicesDependOnTheHost(t *testing.T) {
	const (
		no         = "No"
		wayland    = "Yes — Wayland programs only"
		waylandX11 = "Yes — also older X11 programs"
		x11        = "Yes — X11"
	)
	cases := []struct {
		name    string
		host    host.Host
		current box.Display
		want    []string
	}{
		{
			name: "a Wayland desktop with an X11 server offers both Wayland choices",
			host: waylandHost(), current: box.DisplayWayland,
			want: []string{no, wayland + "*", waylandX11},
		},
		{
			name: "a Wayland desktop without an X11 server offers Wayland only",
			host: waylandOnlyHost(), current: box.DisplayOff,
			want: []string{no + "*", wayland},
		},
		{
			name: "an X11 desktop offers X11 only",
			host: x11Host(), current: box.DisplayOff,
			want: []string{no + "*", x11},
		},
		{
			name: "a computer without a desktop offers everything and marks what is missing",
			host: headlessHost(), current: box.DisplayOff,
			want: []string{no + "*", wayland + "?", waylandX11 + "?", x11 + "?"},
		},
		{
			name: "a Wayland value stays visible on an X11 desktop",
			host: x11Host(), current: box.DisplayWayland,
			want: []string{no, wayland + "*?", x11},
		},
		{
			name: "an X11 value stays visible on a Wayland desktop",
			host: waylandHost(), current: box.DisplayX11,
			want: []string{no, wayland, waylandX11, x11 + "*"},
		},
		{
			name: "the X11 addition stays visible without an X11 server",
			host: waylandOnlyHost(), current: box.DisplayWaylandAndX11,
			want: []string{no, wayland, waylandX11 + "*?"},
		},
		{
			name: "a value that aibox does not know stays visible",
			host: waylandHost(), current: box.Display("vnc"),
			want: []string{no, wayland, waylandX11, "vnc*?"},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			draft := box.Box{Display: testCase.current}
			got := labels(displayChoices(draft, testCase.host))
			if !slices.Equal(got, testCase.want) {
				t.Errorf("got  %q\nwant %q", got, testCase.want)
			}
		})
	}
}

func TestDisplayChoicesWriteTheirValue(t *testing.T) {
	wanted := map[string]box.Display{
		"No":                            box.DisplayOff,
		"Yes — Wayland programs only":   box.DisplayWayland,
		"Yes — also older X11 programs": box.DisplayWaylandAndX11,
		"Yes — X11":                     box.DisplayX11,
	}
	choices := displayChoices(box.Box{Display: box.DisplayOff}, headlessHost())
	if len(choices) != len(wanted) {
		t.Fatalf("got %d choices, want %d", len(choices), len(wanted))
	}
	for _, offered := range choices {
		draft := box.Box{}
		offered.choose(&draft)
		if draft.Display != wanted[offered.label] {
			t.Errorf("%q writes %q, want %q", offered.label, draft.Display, wanted[offered.label])
		}
	}
}

func TestDisplayChoicesOnAHeadlessHostInTheWizard(t *testing.T) {
	// During setup on a computer without a desktop session, the user must still
	// be able to choose a default for later.
	options := setupOptions()
	options.Host = headlessHost()
	options.Draft = openDefaults(options.Host)
	session := start(t, options)
	session.goTo(box.DisplaySettingTitle)
	session.expectText("Open windows on your desktop No")

	session.open("Open windows on your desktop")
	session.expectText(
		"> No (current)",
		"Yes — Wayland programs only (not available right now)",
		"Yes — also older X11 programs (not available right now)",
		"Yes — X11 (not available right now)",
	)
	session.press("down")
	session.expectText("Note: No Wayland session was found on your host computer right now.")
	session.press("enter")

	if session.model.draft.Display != box.DisplayWayland {
		t.Errorf("display is %q, want %q", session.model.draft.Display, box.DisplayWayland)
	}
	session.expectText("Note: No Wayland session was found on your host computer right now.")
}

func TestSELinuxIsMentionedOnlyWhereItIsActive(t *testing.T) {
	const sentence = "switches off SELinux"

	for _, enforcing := range []bool{true, false} {
		hostFacts := waylandHost()
		hostFacts.SELinuxEnforcing = enforcing
		for _, offered := range displayChoices(box.Box{Display: box.DisplayOff}, hostFacts) {
			mentioned := strings.Contains(offered.securityNote, sentence)
			wanted := enforcing && offered.label != "No"
			if mentioned != wanted {
				t.Errorf("SELinux enforcing=%v, choice %q: SELinux mentioned=%v, want %v",
					enforcing, offered.label, mentioned, wanted)
			}
		}
	}
}

func TestGraphicsCardNotes(t *testing.T) {
	cases := []struct {
		name string
		host host.Host
		want string // part of the note; empty when there should be no note
	}{
		{"says nothing when a card is ready", host.Host{RenderDevices: []string{"/dev/dri/renderD128"}}, ""},
		{"says nothing when NVIDIA is set up", host.Host{NvidiaDriverLoaded: true, NvidiaContainerToolkitReady: true}, ""},
		{"says when no card was found", host.Host{}, "No graphics card was found"},
		{"points to aibox doctor when the NVIDIA toolkit is missing", host.Host{NvidiaDriverLoaded: true}, "`aibox doctor` shows the steps"},
		{
			"mentions the missing toolkit next to a second card that works",
			host.Host{NvidiaDriverLoaded: true, RenderDevices: []string{"/dev/dri/renderD128"}}, "created without access to the NVIDIA card",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := graphicsCardNote(testCase.host)
			if testCase.want == "" && got != "" {
				t.Errorf("unexpected note %q", got)
			}
			if !strings.Contains(got, testCase.want) {
				t.Errorf("the note %q should contain %q", got, testCase.want)
			}
		})
	}
}

func TestGraphicsCardNotesAreShownInTheWizard(t *testing.T) {
	options := createOptions()
	options.Host.RenderDevices = nil
	session := start(t, options)

	session.goTo("Graphics card (GPU)")
	session.expectText("Note: No graphics card was found on your host computer.")
	session.press("enter")
	session.expectText(
		"Note: No graphics card was found on your host computer.",
		"Security: Programs in the box get direct access to the graphics driver",
	)
}

// A box with an NVIDIA card gets the devices of the card that control monitors
// only when it may open windows too, and the menu says so at the graphics card
// setting, and nowhere else. The display setting has no room for it on some
// desktops (see TestTheMainMenuFitsInto24Lines).
func TestTheMenuSaysWhenTheNvidiaCardComesWithItsMonitorDevices(t *testing.T) {
	const sentence = "With windows, the box also gets the NVIDIA devices that control your monitors: " +
		"it can read their serial numbers and may take over the screen if your desktop crashes."

	cases := []struct {
		name         string
		nvidia       bool
		display      box.Display
		gpu          bool
		wantSentence bool
	}{
		{"NVIDIA card, windows and graphics card", true, box.DisplayWayland, true, true},
		{"NVIDIA card, graphics card without windows", true, box.DisplayOff, true, false},
		{"NVIDIA card, windows without graphics card", true, box.DisplayWayland, false, false},
		{"AMD card, windows and graphics card", false, box.DisplayWayland, true, false},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			options := createOptions()
			options.Host.NvidiaDriverLoaded = testCase.nvidia
			options.Host.NvidiaContainerToolkitReady = testCase.nvidia
			options.Draft.Display = testCase.display
			options.Draft.GPU = testCase.gpu
			session := start(t, options)

			session.goTo("Graphics card (GPU)")
			if testCase.wantSentence {
				session.expectText(sentence)
			} else {
				session.expectNoText("devices that control your monitors")
			}
		})
	}
}

func TestForwardedPortsValue(t *testing.T) {
	cases := []struct {
		name      string
		portCount int
		firstPort int
		want      string
	}{
		{"shows the count while no ports are picked", 3, 0, "3 ports (chosen when the box is built)"},
		{"uses the singular for one port", 1, 0, "1 port (chosen when the box is built)"},
		{"shows none for zero ports", 0, 0, "none"},
		{"shows the range once ports are picked", 3, 20000, "20000-20002"},
		{"shows a single picked port", 1, 20000, "20000"},
		{"shows none for zero ports of an existing box", 0, 20000, "none"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			draft := box.Box{PortCount: testCase.portCount, FirstPort: testCase.firstPort}
			if got := forwardedPortsValue(draft, host.Host{}); got != testCase.want {
				t.Errorf("got %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestSharedFolderValue(t *testing.T) {
	hostFacts := waylandHost()
	cases := []struct {
		name   string
		draft  box.Box
		wanted string
	}{
		{"fills in the name", box.Box{Name: "web", SharedFolder: "~/aibox/{name}"}, "~/aibox/web → ~/host-share"},
		{"keeps the placeholder while there is no name", box.Box{SharedFolder: "~/aibox/{name}"}, "~/aibox/{name} → ~/host-share"},
		{"shows a full path as it is", box.Box{Name: "web", SharedFolder: "/srv/boxes/web"}, "/srv/boxes/web → ~/host-share"},
		{"shows another name in the box", box.Box{Name: "web", SharedFolder: "~/aibox/{name}", SharedFolderName: "projects"}, "~/aibox/web → ~/projects"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := sharedFolderValue(testCase.draft, hostFacts); got != testCase.wanted {
				t.Errorf("got %q, want %q", got, testCase.wanted)
			}
		})
	}
}

// otherDistribution is a second distribution for tests; aibox itself may know
// only one.
type otherDistribution struct{ distro.Fedora }

func (otherDistribution) Name() string              { return "other" }
func (otherDistribution) DefaultRelease() string    { return "stable" }
func (otherDistribution) DefaultPackages() []string { return []string{"apt-utils"} }

func TestChoosingAnotherDistributionStartsFromItsDefaults(t *testing.T) {
	draft := box.Box{Distribution: "fedora", Release: "43", Packages: []string{"git"}}

	chooseDistribution(&draft, otherDistribution{})

	if draft.Distribution != "other" || draft.Release != "stable" || !slices.Equal(draft.Packages, []string{"apt-utils"}) {
		t.Errorf("the draft was not switched to the other distribution: %+v", draft)
	}
}

func TestChoosingTheSameDistributionKeepsReleaseAndPackages(t *testing.T) {
	session := start(t, createOptions())
	session.model.draft.Release = "43"
	session.model.draft.Packages = []string{"git"}

	session.open("Distribution")
	session.expectText("> fedora (current)")
	session.press("enter")

	if session.model.draft.Release != "43" || !slices.Equal(session.model.draft.Packages, []string{"git"}) {
		t.Errorf("choosing the same distribution again changed the draft: %+v", session.model.draft)
	}
}

func TestAnUnknownDistributionStaysVisible(t *testing.T) {
	options := createOptions()
	options.Draft.Distribution = "plan9"
	session := start(t, options)
	session.expectText("System plan9 latest")
	session.goTo("Distribution")
	session.expectText("Distribution plan9")

	session.open("Distribution")
	session.expectText("> plan9 (current) (not available right now)", "Note: aibox does not know this value")

	// Leaving with enter on the unknown value changes nothing.
	session.press("enter")
	if session.model.draft.Distribution != "plan9" {
		t.Errorf("the distribution changed to %q", session.model.draft.Distribution)
	}

	// The reset key of the packages editor has no default list to offer then.
	session.model.draft.Packages = []string{"git"}
	session.open("Packages")
	session.press("ctrl+r")
	session.expectText("git")
}

func TestChangingThePortCountForgetsThePickedPorts(t *testing.T) {
	portsSetting := findSetting(t, "Forwarded ports")
	draft := box.Box{PortCount: 3, FirstPort: 20000}

	// Typing the same number keeps the ports the box already has.
	if err := portsSetting.storeText(&draft, "3"); err != nil || draft.FirstPort != 20000 {
		t.Errorf("same count: FirstPort=%d, err=%v", draft.FirstPort, err)
	}

	// A different number needs a new block, so the old one must not be shown any more.
	if err := portsSetting.storeText(&draft, "5"); err != nil || draft.FirstPort != 0 || draft.PortCount != 5 {
		t.Errorf("new count: PortCount=%d, FirstPort=%d, err=%v", draft.PortCount, draft.FirstPort, err)
	}
}

// withParts returns the settings, each submenu followed by the settings in it.
func withParts(settings []setting) []setting {
	var all []setting
	for _, listed := range settings {
		all = append(all, listed)
		all = append(all, withParts(listed.parts)...)
	}
	return all
}

// findSetting returns the setting with the given title.
func findSetting(t *testing.T, title string) setting {
	t.Helper()
	for _, candidate := range withParts(allSettings(agents.Builtin())) {
		if candidate.title == title {
			return candidate
		}
	}
	t.Fatalf("there is no setting titled %q", title)
	return setting{}
}
