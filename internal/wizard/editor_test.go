package wizard

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/distro"
)

func TestChoiceEditorTogglesSystemd(t *testing.T) {
	session := start(t, createOptions())

	session.open("systemd")
	session.expectText("> Yes (current)", "The box boots systemd", "↑/↓ move", "enter choose")
	session.press("down")
	session.expectText("> No", "No service manager runs in the box")
	session.press("enter")

	if session.model.draft.Systemd {
		t.Error("systemd is still switched on")
	}
	session.expectText("> systemd No")

	// And back again, this time moving with the letter keys.
	session.press("enter", "k", "enter")
	if !session.model.draft.Systemd {
		t.Error("systemd is still switched off")
	}
}

func TestChoiceEditorKeepsTheValueOnEsc(t *testing.T) {
	session := start(t, createOptions())

	session.open("Graphics card (GPU)")
	session.press("down", "esc")

	if !session.model.draft.GPU {
		t.Error("esc changed the setting")
	}
	session.expectText("Graphics card (GPU) Yes")
}

func TestChoosingADisplayShowsItsSecurityNote(t *testing.T) {
	options := createOptions()
	options.Host = x11Host()
	options.Draft.Display = box.DisplayOff
	session := start(t, options)

	session.open("Open windows on your desktop")
	session.expectText("> No (current)", "Programs in the box cannot open windows")
	session.expectNoText("Security:")

	session.press("down")
	session.expectText(
		"> Yes — X11",
		"Security: Programs in the box can read every keystroke and every window on your desktop, including your browser",
	)
	session.press("enter")

	if session.model.draft.Display != box.DisplayX11 {
		t.Errorf("display is %q, want %q", session.model.draft.Display, box.DisplayX11)
	}
	// Back on the main menu, the panel keeps showing the note of the chosen value.
	session.expectText("Open windows on your desktop Yes — X11", "Security: Programs in the box can read every keystroke")
}

func TestChoosingX11OnAWaylandDesktop(t *testing.T) {
	session := start(t, createOptions())

	session.open("Open windows on your desktop")
	session.expectText("> Yes — Wayland programs only (current)", "They cannot see other windows or read keys typed into other programs")
	session.press("down")
	session.expectText("> Yes — also older X11 programs", "Security:", "watch and control older programs")
	session.press("enter")

	if session.model.draft.Display != box.DisplayWaylandAndX11 {
		t.Errorf("display is %q, want %q", session.model.draft.Display, box.DisplayWaylandAndX11)
	}
}

func TestTextEditorRefusesAnInvalidName(t *testing.T) {
	session := start(t, createOptions())

	session.open("Name")
	session.press("ctrl+u")
	session.typeText("Bad Name")
	session.press("enter")

	if session.openedEditor() == nil {
		t.Fatal("the editor closed although the name is invalid")
	}
	session.expectText("This value cannot be used:", `The name "Bad Name" is not usable`)

	// Typing on removes the message, because it was about the old text.
	session.typeText("x")
	session.expectNoText("This value cannot be used:")

	session.press("esc")
	if session.model.draft.Name != "demo" {
		t.Errorf("the name is %q, want the old name %q", session.model.draft.Name, "demo")
	}
	session.expectText("> Name demo")
}

func TestTextEditorRefusesANameThatIsTaken(t *testing.T) {
	options := createOptions()
	options.ExistingNames = []string{"web", "api"}
	session := start(t, options)

	session.open("Name")
	session.press("ctrl+u")
	session.typeText("web")
	session.press("enter")

	if session.openedEditor() == nil {
		t.Fatal("the editor closed although the name is taken")
	}
	session.expectText(`A box named "web" already exists; choose another name`)

	session.press("ctrl+u")
	session.typeText("web2")
	session.press("enter")
	if session.openedEditor() != nil || session.model.draft.Name != "web2" {
		t.Errorf("the free name was not accepted; the name is %q", session.model.draft.Name)
	}
}

func TestTextEditorForForwardedPorts(t *testing.T) {
	cases := []struct {
		name        string
		typed       string
		wantRefusal string
		wantCount   int
	}{
		{name: "accepts a number", typed: "7", wantCount: 7},
		{name: "accepts zero", typed: "0", wantCount: 0},
		{name: "accepts the maximum", typed: "50", wantCount: 50},
		{name: "ignores spaces around the number", typed: " 12 ", wantCount: 12},
		{name: "refuses a word", typed: "many", wantRefusal: `"many" is not a number`},
		{name: "refuses an empty field", typed: "", wantRefusal: `"" is not a number`},
		{name: "refuses a number that is too large", typed: "51", wantRefusal: "must be between 0 and 50"},
		{name: "refuses a negative number", typed: "-1", wantRefusal: "must be between 0 and 50"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			session := start(t, createOptions())
			session.open("Forwarded ports")
			session.press("ctrl+u")
			session.typeText(testCase.typed)
			session.press("enter")

			if testCase.wantRefusal != "" {
				if session.openedEditor() == nil {
					t.Fatal("the editor closed although the input is invalid")
				}
				session.expectText("This value cannot be used:", testCase.wantRefusal)
				if session.model.draft.PortCount != 3 {
					t.Errorf("the port count changed to %d", session.model.draft.PortCount)
				}
				return
			}
			if session.openedEditor() != nil {
				t.Fatalf("the input was refused:\n%s", session.text())
			}
			if session.model.draft.PortCount != testCase.wantCount {
				t.Errorf("the port count is %d, want %d", session.model.draft.PortCount, testCase.wantCount)
			}
		})
	}
}

func TestTextEditorForTheMemoryLimit(t *testing.T) {
	session := start(t, createOptions())
	session.expectText("Memory limit 15 GB")
	session.open("Memory limit")
	session.expectText("Your host computer has 31 GB", "0 means no limit")

	for _, refused := range []struct{ typed, message string }{
		{"lots", `"lots" is not a whole number`},
		{"1.5", `"1.5" is not a whole number`},
		{"-1", "The memory limit must be between 1 and"},
	} {
		session.press("ctrl+u")
		session.typeText(refused.typed)
		session.press("enter")
		if session.openedEditor() == nil {
			t.Fatalf("the editor accepted %q", refused.typed)
		}
		session.expectText(refused.message)
	}

	session.press("ctrl+u")
	session.typeText("0")
	session.press("enter")
	if session.openedEditor() != nil || session.model.draft.MemoryLimitGB != 0 {
		t.Fatalf("0 was not accepted; the limit is %d", session.model.draft.MemoryLimitGB)
	}
	session.expectText("Memory limit no limit")
}

// The editor opens with the limit that is set, so typing an 8 behind 15 gives 158.
func TestTheMenuSaysWhenTheMemoryLimitIsMoreThanTheHostHas(t *testing.T) {
	session := start(t, createOptions())
	session.open(box.MemoryLimitSettingTitle)
	session.typeText("8")
	session.press("enter")
	session.expectText("Memory limit 158 GB (your host computer has 31 GB)")
}

func TestTheMenuSaysWhenPodmanCannotLimitMemory(t *testing.T) {
	options := createOptions()
	options.Host.LimitableResources = nil
	session := start(t, options)
	session.goTo(box.MemoryLimitSettingTitle)
	session.expectText("a limit has no effect")
}

func TestFieldsEditorForTheSharedFolder(t *testing.T) {
	session := start(t, createOptions())

	session.open(sharedFolderTitle)
	session.expectText("> On your host computer ~/aibox/{name} In the box ~/host-share", "~ stands for your home directory",
		"Security: Programs in the box can read, change and delete everything in this folder")
	session.press("ctrl+u")
	session.typeText("~")
	session.press("enter")
	session.expectText("These values cannot be used:", "would expose your whole home directory to the box")

	session.press("ctrl+u")
	session.typeText("~/work/{name}")
	session.press("down")
	session.expectText("On your host computer ~/work/{name} > In the box ~/host-share", "the shared folder hides it")
	session.press("ctrl+u")
	session.typeText("projects")
	// Both fields are stored, whichever is highlighted.
	session.press("up", "enter")

	draft := session.model.draft
	if draft.SharedFolder != "~/work/{name}" || draft.SharedFolderName != "projects" {
		t.Errorf("the shared folder is %q, and %q in the box", draft.SharedFolder, draft.SharedFolderName)
	}
	session.expectText("> Shared folder (host → box) ~/work/demo → ~/projects")
}

func TestFieldsEditorKeepsEveryValueOnEsc(t *testing.T) {
	session := start(t, createOptions())
	session.open(sharedFolderTitle)
	session.typeText("-changed")
	session.press("tab")
	session.typeText("-changed")
	session.press("esc")

	session.expectText("~/aibox/demo → ~/host-share")
	if session.model.hasChanges() {
		t.Error("esc changed the draft")
	}
}

func TestFieldsEditorForTheNameOfTheSharedFolderInTheBox(t *testing.T) {
	for _, test := range []struct{ typed, wantStored, wantShown string }{
		{"projects", "projects", "~/projects"},
		{"~/code", "code", "~/code"},
		// The usual name, typed or left empty, is as if it was never changed.
		{"host-share", "", "~/host-share"},
		{"", "", "~/host-share"},
	} {
		options := createOptions()
		options.Draft.SharedFolderName = "earlier"
		session := start(t, options)
		session.open(sharedFolderTitle)
		session.press("down", "ctrl+u")
		session.typeText("work/webshop")
		session.press("enter")
		session.expectText("These values cannot be used:", "use one name without slashes")

		session.press("ctrl+u")
		session.typeText(test.typed)
		session.press("enter")
		if session.model.draft.SharedFolderName != test.wantStored {
			t.Errorf("typing %q stored %q, want %q", test.typed, session.model.draft.SharedFolderName, test.wantStored)
		}
		session.expectText("~/aibox/demo → " + test.wantShown)
	}
}

func TestTextEditorRefusesTheSharedFolderOfAnotherBoxAtOnce(t *testing.T) {
	for _, mode := range []string{"create", "edit"} {
		t.Run("when the menu is used to "+mode+" a box", func(t *testing.T) {
			options := createOptions()
			if mode == "edit" {
				options = editOptions()
			}
			options.OtherBoxes = []box.Box{{Name: "shop", SharedFolder: "/home/anna/work/shop"}}
			session := start(t, options)

			session.open(sharedFolderTitle)
			for _, overlapping := range []string{"~/work/shop", "~/work/shop/{name}", "~/work"} {
				session.press("ctrl+u")
				session.typeText(overlapping)
				session.press("enter")
				session.expectText(`the shared folder of box "shop"`)
			}

			session.press("ctrl+u")
			session.typeText("~/work/{name}")
			session.press("enter")
			if session.model.draft.SharedFolder != "~/work/{name}" {
				t.Errorf("a folder next to that of the other box was refused; the shared folder is %q", session.model.draft.SharedFolder)
			}
		})
	}
}

func TestAHomeDirectoryAsSharedFolderGetsOneMessageOnly(t *testing.T) {
	options := createOptions()
	options.OtherBoxes = []box.Box{{Name: "shop", SharedFolder: "/home/anna/aibox/shop"}}
	draft := options.Draft
	draft.SharedFolder = "~"

	problems := problemsOf(options, draft)

	if len(problems) != 1 || !strings.Contains(problems[0], "whole home directory") {
		t.Errorf("want only the message about the home directory, got %q", problems)
	}
}

func TestTextEditorForTheUser(t *testing.T) {
	session := start(t, createOptions())

	session.open("User")
	session.typeText("root")
	session.press("enter")
	session.expectText("The box user cannot be root")

	session.press("ctrl+u")
	session.typeText("dev")
	session.press("enter")
	session.expectText("> User dev")

	// Emptying the field goes back to the user name of the host.
	session.press("enter", "ctrl+u", "enter")
	if session.model.draft.User != "" {
		t.Errorf("the user is %q, want it empty", session.model.draft.User)
	}
	session.expectText("> User anna (same as on your host computer)")
}

func TestTextEditorAcceptsPastedText(t *testing.T) {
	session := start(t, createOptions())

	session.open("Release")
	session.press("ctrl+u")
	session.send(tea.PasteMsg{Content: "43"})
	session.press("enter")

	if session.model.draft.Release != "43" {
		t.Errorf("the release is %q, want %q", session.model.draft.Release, "43")
	}
}

func TestAnIncompleteDraftDoesNotBlockOtherSettings(t *testing.T) {
	// A new box has no name at first. That is a problem of the draft, but it must
	// not stop the user from changing the release before choosing the name.
	options := createOptions()
	options.Draft.Name = ""
	session := start(t, options)

	session.open("Release")
	session.press("ctrl+u")
	session.typeText("43")
	session.press("enter")

	if session.openedEditor() != nil || session.model.draft.Release != "43" {
		t.Errorf("the release was not accepted:\n%s", session.text())
	}
}

func TestListEditorChangesThePackages(t *testing.T) {
	options := createOptions()
	options.Draft.Packages = []string{"git", "make"}
	session := start(t, options)
	session.expectText("System fedora latest, 2 packages")

	session.open("Packages")
	session.expectText("git", "make", "ctrl+s accept", "ctrl+r reset to the default list", "esc back without change")
	// The cursor starts at the top. Names can be separated by spaces or line breaks.
	session.typeText("htop  jq")
	session.press("enter")
	session.typeText("curl")
	session.press("enter", "ctrl+s")

	want := []string{"htop", "jq", "curl", "git", "make"}
	if !slices.Equal(session.model.draft.Packages, want) {
		t.Errorf("the packages are %v, want %v", session.model.draft.Packages, want)
	}
	session.expectText("> Packages 5 packages")
}

func TestListEditorReportsInvalidPackageNames(t *testing.T) {
	options := createOptions()
	options.Draft.Packages = []string{"git"}
	session := start(t, options)

	session.open("Packages")
	session.typeText("rm;-rf")
	session.press("enter", "ctrl+s")

	if session.openedEditor() == nil {
		t.Fatal("the editor closed although a package name is invalid")
	}
	session.expectText("This list cannot be used:", `"rm;-rf" is not a valid package name`)

	session.press("esc")
	if !slices.Equal(session.model.draft.Packages, []string{"git"}) {
		t.Errorf("the packages changed to %v", session.model.draft.Packages)
	}
}

func TestListEditorResetsToTheDefaultPackages(t *testing.T) {
	options := createOptions()
	options.Draft.Packages = []string{"only-this"}
	session := start(t, options)

	session.open("Packages")
	session.press("ctrl+r")
	session.expectNoText("only-this")
	session.press("ctrl+s")

	if !slices.Equal(session.model.draft.Packages, distro.Default().DefaultPackages()) {
		t.Errorf("the packages are %v, want the default list", session.model.draft.Packages)
	}
}

func TestListEditorAcceptsMoreLinesThanTheTextAreaDefault(t *testing.T) {
	// The text area of the Bubbles library stops at 99 lines unless told otherwise.
	var packages []string
	for range 150 {
		packages = append(packages, "package")
	}
	options := createOptions()
	options.Draft.Packages = packages
	session := start(t, options)

	session.open("Packages")
	session.typeText("one-more")
	session.press("enter", "ctrl+s")

	if len(session.model.draft.Packages) != 151 {
		t.Errorf("the list has %d packages, want 151", len(session.model.draft.Packages))
	}
}

func TestListEditorFillsTheWindow(t *testing.T) {
	session := start(t, createOptions())
	session.open("Packages")

	for _, height := range []int{24, 40, 30} {
		session.send(tea.WindowSizeMsg{Width: 80, Height: height})
		if got := len(session.lines()); got != height {
			t.Errorf("in a window of %d lines the editor is %d lines high", height, got)
		}
	}

	// A refusal takes its lines from the list, not from below the window.
	session.typeText("not!valid ")
	session.press("ctrl+s")
	if got := len(session.lines()); got != 30 {
		t.Errorf("with a refusal the editor is %d lines high, want 30", got)
	}
	if !strings.Contains(session.text(), "This list cannot be used:") {
		t.Error("the refusal is not shown")
	}
}

func TestTextFieldFollowsTheWindowWidth(t *testing.T) {
	session := start(t, createOptions())
	session.open(sharedFolderTitle)
	session.press("ctrl+u")
	session.typeText(strings.Repeat("long-folder-name/", 10))

	for _, width := range []int{80, 50, 100} {
		session.send(tea.WindowSizeMsg{Width: width, Height: 24})
		for _, line := range session.lines() {
			if len([]rune(styleCodes.ReplaceAllString(line, ""))) > width {
				t.Errorf("at %d columns this line is too wide:\n%s", width, line)
			}
		}
	}
}

func TestAgentsAreTickedInTheirOwnEditor(t *testing.T) {
	session := start(t, createOptions())
	session.expectText("AI agents none")

	session.open("AI agents")
	session.expectText("[ ] Antigravity CLI", "[ ] Claude Code", "[ ] OpenCode",
		"Security: aibox downloads each installer", "space tick or untick")

	// Claude Code and OpenCode, in the order of the list.
	session.press("down", "down", "space", "up", "space")
	session.expectText("[x] Claude Code", "[x] OpenCode")
	session.press("enter")

	if want := []string{"claude-code", "opencode"}; !slices.Equal(session.model.draft.Agents, want) {
		t.Errorf("got agents %v, want %v", session.model.draft.Agents, want)
	}
	session.expectText("AI agents Claude Code, OpenCode")
}

func TestEnterOnAnAgentWithNothingTickedSaysWhatEnterDoes(t *testing.T) {
	session := start(t, createOptions())
	session.open("AI agents")

	// What a user does who knows the other lists of the menu: move to the
	// entry and press enter. That would leave the box without the agent.
	session.press("down", "enter")

	if session.openedEditor() == nil {
		t.Fatal("the list closed with nothing ticked, and without a word")
	}
	session.expectText("Nothing is ticked.", "Press space to tick Claude Code", "Press enter again to go on with nothing ticked")
	if height := len(session.lines()); height > 24 {
		t.Errorf("the screen with the hint is %d lines high", height)
	}
	if session.model.draft.Agents != nil {
		t.Errorf("aibox ticked %v itself; choosing an agent must stay the user's act", session.model.draft.Agents)
	}

	// space does what the hint says.
	session.press("space", "enter")
	if want := []string{"claude-code"}; !slices.Equal(session.model.draft.Agents, want) {
		t.Errorf("got agents %v, want %v", session.model.draft.Agents, want)
	}
}

func TestEnterTwiceAcceptsAListWithNothingTicked(t *testing.T) {
	session := start(t, createOptions())
	session.open("AI agents")

	session.press("enter", "enter")

	if session.openedEditor() != nil || session.model.draft.Agents != nil {
		t.Errorf("editor open: %v, agents: %v; want the list closed with no agent", session.openedEditor() != nil, session.model.draft.Agents)
	}
}

func TestTheHintAboutEnterDoesNotGetInTheWay(t *testing.T) {
	// A user who unticked the last agent meant to: no hint.
	options := createOptions()
	options.Draft.Agents = []string{"opencode"}
	session := start(t, options)
	session.open("AI agents")
	session.press("down", "down", "space", "enter")
	if session.openedEditor() != nil {
		t.Error("the list stayed open after its last agent was unticked on purpose")
	}

	// A list with a ticked agent is accepted at once.
	session = start(t, options)
	session.open("AI agents")
	session.press("enter")
	if session.openedEditor() != nil {
		t.Error("the list stayed open although an agent is ticked")
	}

	// Moving on after the hint takes it away again.
	session = start(t, createOptions())
	session.open("AI agents")
	session.press("enter", "down")
	session.expectNoText("Nothing is ticked.")
}

func TestUntickingEveryAgentLeavesNoList(t *testing.T) {
	options := createOptions()
	options.Draft.Agents = []string{"opencode"}
	session := start(t, options)

	session.open("AI agents")
	session.press("down", "down", "space", "enter")

	if session.model.draft.Agents != nil {
		t.Errorf("got agents %#v, want nil like a new box", session.model.draft.Agents)
	}
}

func TestEscLeavesTheAgentsAsTheyWere(t *testing.T) {
	session := start(t, createOptions())

	session.open("AI agents")
	session.press("space", "esc")

	if session.openedEditor() != nil || session.model.draft.Agents != nil {
		t.Errorf("esc should close the editor without change, got agents %v", session.model.draft.Agents)
	}
	// Opened again, the editor shows the stored value, not the abandoned tick.
	session.open("AI agents")
	session.expectText("[ ] Antigravity CLI")
}

func TestAnUnknownAgentIsShownAndCanOnlyBeUnticked(t *testing.T) {
	options := createOptions()
	options.Draft.Agents = []string{"claude-code", "gemini"}
	session := start(t, options)

	session.expectText("AI agents Claude Code, gemini (unknown)")
	session.goToConfirm()
	session.expectText(`Please change these settings first:`,
		`The AI agent "gemini" is unknown to aibox; untick it under "AI agents", `+
			`or describe it in /home/anna/.config/aibox/agents.toml`)
	session.press("enter")
	if session.model.finished {
		t.Fatal("a box with an unknown agent must not be confirmed")
	}

	session.open("AI agents")
	session.press("up") // from the first row to the last one, the unknown agent
	session.expectText("[x] gemini (not available)", "Note: aibox does not know this agent. Untick it")
	session.press("space")
	session.expectText("[ ] gemini")
	session.press("space")
	session.expectText("[ ] gemini")
	session.press("enter")

	if want := []string{"claude-code"}; !slices.Equal(session.model.draft.Agents, want) {
		t.Errorf("got agents %v, want %v", session.model.draft.Agents, want)
	}
	session.goToConfirm()
	session.expectNoText("Please change these settings first")
}

func TestTheDefaultsCanNameAgents(t *testing.T) {
	session := start(t, setupOptions())

	session.open("AI agents")
	session.press("down", "space", "enter")

	if want := []string{"claude-code"}; !slices.Equal(session.model.draft.Agents, want) {
		t.Errorf("got agents %v, want %v", session.model.draft.Agents, want)
	}
}
