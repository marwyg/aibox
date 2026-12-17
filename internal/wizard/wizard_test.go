package wizard

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/marwyg/aibox/internal/box"
)

func TestMenuListsEverySettingWithItsValue(t *testing.T) {
	session := start(t, createOptions())

	session.expectText(
		"Create a new box",
		"> Name demo",
		"Distribution fedora",
		"Release latest",
		"systemd Yes",
		"Packages 54 packages",
		"User anna (same as on your host computer)",
		"Shared folder (host → box) ~/aibox/demo → ~/host-share",
		"Open windows on your desktop Yes — Wayland programs only",
		"Graphics card (GPU) Yes",
		"Forwarded ports 3 ports (chosen when the box is built)",
		"Create box",
		"Cancel",
	)
}

func TestMenuValuesStartInOneColumn(t *testing.T) {
	session := start(t, createOptions())

	valueColumns := []int{}
	for _, line := range session.lines() {
		plain := styleCodes.ReplaceAllString(line, "")
		for _, value := range []string{"fedora", "latest", "54 packages", "anna (same", "~/aibox"} {
			if column := strings.Index(plain, value); column >= 0 {
				valueColumns = append(valueColumns, lipgloss.Width(plain[:column]))
			}
		}
	}
	if len(valueColumns) != 5 {
		t.Fatalf("found %d of the 5 values on the screen", len(valueColumns))
	}
	if slices.Min(valueColumns) != slices.Max(valueColumns) {
		t.Errorf("the values start in different columns: %v", valueColumns)
	}
}

func TestMovingThroughTheMenu(t *testing.T) {
	session := start(t, createOptions())
	session.expectText("> Name", "It is also the hostname inside the box")

	session.press("down")
	session.expectText("> Distribution", "The Linux distribution the box is built from")

	session.press("j")
	session.expectText("> Release")

	session.press("k", "up")
	session.expectText("> Name")

	// Moving up from the first row continues at the bottom, with the actions.
	session.press("up")
	session.expectText("> Cancel", "Leaves without creating a box")
	session.press("up")
	session.expectText("> Create box", "Creates the box with the settings shown above")
	session.press("down", "down")
	session.expectText("> Name")
}

func TestPanelExplainsTheHighlightedSetting(t *testing.T) {
	session := start(t, createOptions())

	session.goTo(sharedFolderTitle)
	session.expectText(
		"The one folder that your host computer and the box both use",
		"Security: Programs in the box can read, change and delete everything in this folder",
	)

	session.goTo("Forwarded ports")
	session.expectText(
		"to be reached from your host computer at localhost:<port>",
		"Security: Every program on your host computer can reach these apps",
	)

	// For a setting with choices, the panel shows the note of the current choice.
	session.goTo("Open windows on your desktop")
	session.expectText("Security: Programs in the box can show windows")
	session.goTo("systemd")
	session.expectNoText("Security:")
}

func TestOpeningASettingShowsItsEditor(t *testing.T) {
	session := start(t, createOptions())

	session.press("down", "down", "enter")
	session.expectText("Release", "The version of the distribution", "> latest", "enter accept", "esc back without change")
	session.expectNoText("Create box")

	session.press("esc")
	session.expectText("Create a new box", "> Release latest", "Create box")
}

func TestConfirmingReturnsTheEditedDraft(t *testing.T) {
	session := start(t, createOptions())

	session.open("systemd")
	session.press("down", "enter")
	session.open("Forwarded ports")
	session.press("ctrl+u")
	session.typeText("5")
	session.press("enter")

	session.goToConfirm()
	session.press("enter")

	if !session.model.finished || !session.model.confirmed {
		t.Fatalf("finished=%v confirmed=%v, want both true", session.model.finished, session.model.confirmed)
	}
	if session.model.draft.Systemd || session.model.draft.PortCount != 5 {
		t.Errorf("the draft does not hold the changes: %+v", session.model.draft)
	}
	// The result stays a draft; resolving it is the caller's job.
	if session.model.draft.User != "" || session.model.draft.SharedFolder != "~/aibox/{name}" {
		t.Errorf("the draft was resolved: user %q, shared folder %q", session.model.draft.User, session.model.draft.SharedFolder)
	}
}

func TestConfirmingWithProblemsStaysInTheWizard(t *testing.T) {
	options := createOptions()
	options.Draft.Name = ""
	options.Draft.Release = "not a release"
	session := start(t, options)

	session.goToConfirm()
	session.press("enter")

	if session.model.finished {
		t.Fatal("the wizard ended although the draft has problems")
	}
	session.expectText(
		"Please change these settings first:",
		"- The box needs a name",
		`- The release "not a release" is not usable`,
		"> Create box",
	)

	// Once the problems are solved, the same action ends the wizard.
	session.open("Name")
	session.typeText("demo")
	session.press("enter")
	session.open("Release")
	session.press("ctrl+u")
	session.typeText("43")
	session.press("enter")
	session.goToConfirm()
	session.expectNoText("Please change these settings first:")
	session.press("enter")
	if !session.model.finished || !session.model.confirmed {
		t.Errorf("finished=%v confirmed=%v, want both true", session.model.finished, session.model.confirmed)
	}
}

func TestConfirmingRefusesANameThatIsTaken(t *testing.T) {
	options := createOptions()
	options.ExistingNames = []string{"web", "demo"}
	session := start(t, options)

	session.goToConfirm()
	session.press("enter")

	if session.model.finished {
		t.Fatal("the wizard ended although the name is taken")
	}
	session.expectText(`A box named "demo" already exists`)
}

func TestCancelling(t *testing.T) {
	cases := []struct {
		name   string
		cancel func(session *testSession)
	}{
		{"with esc on the main menu", func(session *testSession) { session.press("esc") }},
		{"with q on the main menu", func(session *testSession) { session.press("q") }},
		{"with ctrl+c on the main menu", func(session *testSession) { session.press("ctrl+c") }},
		{"with the cancel action", func(session *testSession) { session.press("up", "enter") }},
		{"with ctrl+c inside an editor", func(session *testSession) { session.open("Name"); session.press("ctrl+c") }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			session := start(t, createOptions())
			testCase.cancel(session)
			if !session.model.finished || session.model.confirmed {
				t.Errorf("finished=%v confirmed=%v, want true and false", session.model.finished, session.model.confirmed)
			}
		})
	}
}

func TestEscInsideAnEditorOnlyLeavesTheEditor(t *testing.T) {
	session := start(t, createOptions())
	session.open("Name")
	session.press("esc")

	if session.model.finished {
		t.Error("esc inside an editor ended the wizard")
	}
	session.expectText("Create a new box")
}

func TestEditModeLocksNameAndUser(t *testing.T) {
	session := start(t, editOptions())
	session.expectText(
		"Change the settings of a box",
		"Name demo (cannot be changed)",
		"User anna (cannot be changed)",
		"Forwarded ports 20000-20002",
		"Save and rebuild",
	)

	for _, title := range []string{"Name", "User"} {
		session.goTo(title)
		session.press("enter")
		if session.model.editor != nil {
			t.Errorf("%s can be opened in ModeEdit", title)
		}
		session.expectText("Note: This cannot be changed after the box has been created.")
	}

	// The other settings stay editable, and confirming works as in ModeCreate.
	session.open("systemd")
	session.press("down", "enter")
	session.goToConfirm()
	session.press("enter")
	if !session.model.confirmed || session.model.draft.Systemd {
		t.Errorf("confirmed=%v systemd=%v, want true and false", session.model.confirmed, session.model.draft.Systemd)
	}
}

func TestEditModeIgnoresExistingNames(t *testing.T) {
	// The box being changed is itself one of the existing boxes.
	options := editOptions()
	options.ExistingNames = []string{"demo"}
	session := start(t, options)

	session.goToConfirm()
	session.press("enter")
	if !session.model.confirmed {
		t.Errorf("the box could not be saved under its own name:\n%s", session.text())
	}
}

func TestEditModeForgetsThePickedPortsOnlyWhenANewNumberIsAccepted(t *testing.T) {
	session := start(t, editOptions())

	// A number that is refused changes nothing, and neither does a number that
	// was typed and then given up with esc.
	session.open("Forwarded ports")
	session.press("ctrl+u")
	session.typeText("51")
	session.press("enter")
	session.expectText("must be between 0 and 50")
	session.press("ctrl+u")
	session.typeText("7")
	session.press("esc")
	if session.model.draft.PortCount != 3 || session.model.draft.FirstPort != 20000 {
		t.Errorf("got %d ports from %d, want the 3 ports from 20000 that the box has",
			session.model.draft.PortCount, session.model.draft.FirstPort)
	}
	session.expectText("Forwarded ports 20000-20002")

	// An accepted number needs a new block of ports, which aibox picks at the rebuild.
	session.open("Forwarded ports")
	session.press("ctrl+u")
	session.typeText("5")
	session.press("enter")
	if session.model.draft.PortCount != 5 || session.model.draft.FirstPort != 0 {
		t.Errorf("got %d ports from %d, want 5 ports that are not picked yet",
			session.model.draft.PortCount, session.model.draft.FirstPort)
	}
	session.expectText("Forwarded ports 5 ports (chosen when the box is built)")
}

func TestEditModeDoesNotSaveAValueThatAiboxDoesNotKnow(t *testing.T) {
	// A box.toml that was edited by hand can hold any text as its display setting.
	options := editOptions()
	options.Draft.Display = box.Display("vnc")
	session := start(t, options)
	session.expectText("Open windows on your desktop vnc")

	session.goToConfirm()
	session.press("enter")
	if session.model.finished {
		t.Fatal("the wizard ended although the display setting is not known")
	}
	session.expectText(`The setting "Open windows on your desktop" has the unknown value "vnc"`)

	// Choosing one of the known values repairs the box. The unknown value is the
	// last choice, so one step down arrives at the first one, "No".
	session.open("Open windows on your desktop")
	session.press("down", "enter")
	session.goToConfirm()
	session.press("enter")
	if !session.model.confirmed || session.model.draft.Display != box.DisplayOff {
		t.Errorf("confirmed=%v display=%q, want true and %q", session.model.confirmed, session.model.draft.Display, box.DisplayOff)
	}
}

func TestSetupModeHasNoNameAndChecksOnlyDefaults(t *testing.T) {
	session := start(t, setupOptions())
	session.expectText(
		"Default settings for new boxes",
		"Choose once how new boxes start. Each box can still be set up differently.",
		"> Distribution",
		"Shared folder (host → box) ~/aibox/{name} → ~/host-share",
		"Save defaults",
	)
	for _, shown := range session.model.settings {
		if shown.title == "Name" {
			t.Error("ModeSetup shows the name setting")
		}
	}

	// A draft without a name would not pass box.Validate. In ModeSetup it is
	// checked with box.ValidateDefaults, which does not look at the name.
	session.goToConfirm()
	session.press("enter")
	if !session.model.finished || !session.model.confirmed {
		t.Fatalf("the defaults could not be saved:\n%s", session.text())
	}
}

func TestSetupModeRefusesInvalidDefaults(t *testing.T) {
	options := setupOptions()
	options.Draft.PortCount = box.MaximumPortCount + 1
	session := start(t, options)

	session.goToConfirm()
	session.press("enter")

	if session.model.finished {
		t.Fatal("invalid defaults were saved")
	}
	session.expectText("The number of forwarded ports must be between 0 and 50")
}

// everyScreen visits the main menu with each row highlighted and every editor,
// and calls check for each of these screens.
func everyScreen(t *testing.T, options Options, width, height int, check func(screenName string, session *testSession)) {
	session := start(t, options)
	session.send(tea.WindowSizeMsg{Width: width, Height: height})

	for row := range len(session.model.settings) + 2 {
		session.model.highlighted = row
		check("main menu", session)
	}
	for row, shown := range session.model.settings {
		if shown.lockedIn(options.Mode) {
			continue
		}
		session.model.highlighted = row
		session.press("enter")
		switch {
		case shown.choices != nil:
			for range shown.choices(options.Draft, options.Host) {
				check("editor of "+shown.title, session)
				session.press("down")
			}
		case shown.toggles != nil:
			for range shown.toggles(options.Draft) {
				check("editor of "+shown.title, session)
				session.press("down")
			}
		default:
			// An input that is refused adds its message to the screen.
			session.typeText(" !")
			session.press("enter", "ctrl+s")
			check("editor of "+shown.title, session)
		}
		session.press("esc")
	}
}

func TestNothingIsWiderThanTheTerminal(t *testing.T) {
	modes := map[string]Options{"create": createOptions(), "edit": editOptions(), "setup": setupOptions()}
	// A long folder name must wrap inside its column instead of being cut off.
	longFolder := createOptions()
	longFolder.Draft.SharedFolder = "~/projects/customers/a-customer-with-a-long-name/experiments/{name}"
	modes["create with a long shared folder"] = longFolder
	// A host on which every note is shown.
	manyNotes := createOptions()
	manyNotes.Host.SELinuxEnforcing = true
	manyNotes.Host.NvidiaDriverLoaded = true
	manyNotes.Draft.Display = box.DisplayX11
	modes["create with many notes"] = manyNotes

	for modeName, options := range modes {
		for _, width := range []int{80, 60, 120} {
			everyScreen(t, options, width, 24, func(screenName string, session *testSession) {
				if widest := lipgloss.Width(session.model.View().Content); widest > width {
					t.Errorf("%s, %s, %d columns: the screen is %d columns wide:\n%s",
						modeName, screenName, width, widest, session.model.View().Content)
				}
			})
		}
	}
}

func TestLongValuesAreShownInFull(t *testing.T) {
	options := createOptions()
	options.Draft.SharedFolder = "~/projects/customers/a-customer-with-a-long-name/experiments/{name}"
	session := start(t, options)

	plain := styleCodes.ReplaceAllString(session.model.View().Content, "")
	withoutLayout := strings.Join(strings.Fields(plain), "")
	if !strings.Contains(withoutLayout, "~/projects/customers/a-customer-with-a-long-name/experiments/demo→~/host-share") {
		t.Errorf("the shared folder is not shown in full:\n%s", plain)
	}
}

func TestTheMainMenuFitsInto24Lines(t *testing.T) {
	// The usual Fedora desktop, where the display setting has its longest note.
	fedoraDesktop := createOptions()
	fedoraDesktop.Host.SELinuxEnforcing = true

	// KDE Plasma has the longest note of the display setting.
	kde := createOptions()
	kde.Host.Desktop = "KDE"
	kde.Host.SELinuxEnforcing = true
	// An X11 desktop with a real graphics card: both settings carry the mark.
	x11 := createOptions()
	x11.Host = x11Host()
	x11.Host.SELinuxEnforcing = true
	x11.Host.GPUDrivers = []string{"amdgpu"}
	x11.Draft = openDefaults(x11.Host)
	x11.Draft.Name = "demo"
	x11.Draft.Display = box.DisplayX11

	// The same desktop, with a choice that is meant for a Wayland session.
	x11WithWaylandChoice := x11
	x11WithWaylandChoice.Draft.Display = box.DisplayWayland

	// An NVIDIA card on a desktop that does not keep programs apart, with windows
	// and the graphics card on: both settings speak of the devices that control
	// monitors, besides SELinux and the untested marks.
	nvidiaWithWindows := createOptions()
	nvidiaWithWindows.Host.Desktop = "Hyprland"
	nvidiaWithWindows.Host.SELinuxEnforcing = true
	nvidiaWithWindows.Host.NvidiaDriverLoaded = true
	nvidiaWithWindows.Host.NvidiaContainerToolkitReady = true
	nvidiaWithWindows.Draft.Display = box.DisplayWayland
	nvidiaWithWindows.Draft.GPU = true

	// The confirm action of a running box has the longest text of all.
	runningBox := editOptions()
	runningBox.BoxIsRunning = true

	cases := map[string]Options{
		"create": createOptions(), "create with SELinux": fedoraDesktop,
		"edit": editOptions(), "edit of a running box": runningBox, "setup": setupOptions(),
		"create on KDE Plasma": kde, "create on an X11 desktop": x11,
		"create on an X11 desktop with the Wayland choice": x11WithWaylandChoice,
		"create with an NVIDIA card and windows":           nvidiaWithWindows,
	}
	// The notes of the display setting depend on the desktop and on the choice,
	// so every Wayland desktop that aibox tells apart is tried with every
	// choice, with SELinux and an NVIDIA card, which add their own sentences.
	for _, desktop := range []string{"GNOME", "KDE", "Hyprland"} {
		for _, display := range []box.Display{box.DisplayWayland, box.DisplayWaylandAndX11, box.DisplayX11} {
			options := createOptions()
			options.Host.Desktop = desktop
			options.Host.SELinuxEnforcing = true
			options.Host.NvidiaDriverLoaded = true
			options.Host.NvidiaContainerToolkitReady = true
			options.Draft.Display = display
			options.Draft.GPU = true
			cases["create on "+desktop+" with display "+string(display)] = options
		}
	}

	for name, options := range cases {
		everyScreen(t, options, 80, 24, func(screenName string, session *testSession) {
			if height := len(session.lines()); height > 24 {
				t.Errorf("%s, %s: the screen is %d lines high", name, screenName, height)
			}
			if text := session.text(); strings.Contains(text, "This window is too small") {
				t.Errorf("%s, %s: %s", name, screenName, text)
			}
		})
	}
}

func TestTheConfirmActionSaysThatEveryBoxHasNetworkAccess(t *testing.T) {
	// The network is no setting, so no row explains it. The user reads it where
	// the box is confirmed, before it exists.
	for name, options := range map[string]Options{"create": createOptions(), "edit": editOptions(), "setup": setupOptions()} {
		session := start(t, options)
		session.goToConfirm()

		screen := strings.Join(strings.Fields(strings.Join(session.lines(), " ")), " ")
		for _, want := range []string{"reach the internet and your local network", "aibox cannot restrict that yet"} {
			if !strings.Contains(screen, want) {
				t.Errorf("%s: the confirm action should say %q, but the screen shows:\n%s", name, want, strings.Join(session.lines(), "\n"))
			}
		}
	}
}

func TestEscAsksBeforeItThrowsChangesAway(t *testing.T) {
	for _, leaveKey := range []string{"esc", "q"} {
		session := start(t, createOptions())
		// The user changes a setting: the box gets no graphics card.
		session.open("Graphics card (GPU)")
		session.press("down", "enter")
		if session.model.draft.GPU {
			t.Fatal("the test did not change the setting")
		}

		// One key too many must not lose the change.
		session.press(leaveKey)
		if session.model.finished {
			t.Fatalf("%s closed the menu and threw the changes away without asking", leaveKey)
		}
		session.expectText("Leave the menu?", "The settings you changed here will be lost", "y leave without saving")
		if height := len(session.lines()); height > 24 {
			t.Errorf("the screen with the question is %d lines high", height)
		}

		// Any other key goes back, and the change is still there.
		session.press("down")
		if session.model.finished || session.model.draft.GPU {
			t.Fatalf("after going back: finished=%v, graphics card=%v", session.model.finished, session.model.draft.GPU)
		}
		session.expectNoText("Leave the menu?")

		// Asked again, "y" leaves without saving.
		session.press(leaveKey, "y")
		if !session.model.finished || session.model.confirmed {
			t.Errorf("after %s and y: finished=%v confirmed=%v, want true and false", leaveKey, session.model.finished, session.model.confirmed)
		}
	}
}

func TestEscLeavesAtOnceWhenNothingWasChanged(t *testing.T) {
	session := start(t, createOptions())
	// Opening an editor and leaving it with esc changes nothing.
	session.open(sharedFolderTitle)
	session.press("esc")

	session.press("esc")

	if !session.model.finished || session.model.confirmed {
		t.Errorf("finished=%v confirmed=%v, want true and false: there is nothing to ask about",
			session.model.finished, session.model.confirmed)
	}
}

func TestTheMenuMarksAnUntestedDesktop(t *testing.T) {
	sway := createOptions()
	sway.Host.Desktop = "sway"
	session := start(t, sway)
	session.goTo(box.DisplaySettingTitle)
	session.expectText("Untested: aibox has not been tried on this desktop yet")

	// GNOME on Wayland is what aibox was tested on.
	session = start(t, createOptions())
	session.goTo(box.DisplaySettingTitle)
	session.expectNoText("Untested")
}

func TestSaveAndRebuildSaysWhatIsKeptAndWhatIsLost(t *testing.T) {
	session := start(t, editOptions())
	session.goToConfirm()

	screen := strings.Join(strings.Fields(strings.Join(session.lines(), " ")), " ")
	// Not only packages: everything outside the home directory goes.
	for _, want := range []string{
		"The home directory and the shared folder are kept.",
		"packages installed by hand, changed system files and the data of services are lost.",
	} {
		if !strings.Contains(screen, want) {
			t.Errorf("the confirm action should say %q, but the screen shows:\n%s", want, strings.Join(session.lines(), "\n"))
		}
	}
}

func TestSaveAndRebuildWarnsThatARunningBoxIsStopped(t *testing.T) {
	running := editOptions()
	running.BoxIsRunning = true
	session := start(t, running)
	session.goToConfirm()
	screen := strings.Join(strings.Fields(strings.Join(session.lines(), " ")), " ")
	if !strings.Contains(screen, "The box is running: it will be stopped, and every program in it ends.") {
		t.Errorf("the confirm action does not warn about the running box:\n%s", strings.Join(session.lines(), "\n"))
	}
	// This is the longest text of any confirm action; it must still fit.
	if height := len(session.lines()); height > 24 {
		t.Errorf("the screen is %d lines high", height)
	}
	session.expectNoText("This window is too small")

	// A stopped box loses nothing, and creating a box stops nothing.
	for name, options := range map[string]Options{"a stopped box": editOptions(), "create": createOptions()} {
		session := start(t, options)
		session.goToConfirm()
		for _, line := range session.lines() {
			if strings.Contains(line, "The box is running") {
				t.Errorf("%s: the confirm action speaks of a running box:\n%s", name, strings.Join(session.lines(), "\n"))
			}
		}
	}
}

func TestTheSharedFolderSaysThatItsSELinuxLabelChanges(t *testing.T) {
	withSELinux := createOptions()
	withSELinux.Host.SELinuxEnforcing = true
	session := start(t, withSELinux)
	session.goTo(sharedFolderTitle)
	session.expectText("changes its SELinux label for good")

	// A host without SELinux has no labels to speak of.
	session = start(t, createOptions())
	session.goTo(sharedFolderTitle)
	session.expectNoText("SELinux label")
}

func TestAWindowThatIsTooSmallSaysSo(t *testing.T) {
	session := start(t, createOptions())

	// Without blank lines the main menu just fits into 22 lines.
	session.send(tea.WindowSizeMsg{Width: 80, Height: 22})
	session.expectText("Create box", "esc cancel")
	if height := len(session.lines()); height > 22 {
		t.Errorf("the screen is %d lines high", height)
	}

	session.send(tea.WindowSizeMsg{Width: 80, Height: 12})
	session.expectText("This window is too small to show the settings. Please make it at least 22 lines high")
	session.expectNoText("Distribution")

	session.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	session.expectText("Create box", "esc cancel")
}

func TestActionsStayInPlaceWhileMoving(t *testing.T) {
	session := start(t, createOptions())

	confirmLine := func() int {
		return slices.IndexFunc(session.lines(), func(line string) bool { return strings.Contains(line, "Create box") })
	}
	wanted := confirmLine()
	for range len(session.model.settings) + 2 {
		session.press("down")
		if got := confirmLine(); got != wanted {
			t.Fatalf("with row %d highlighted, the confirm action is on line %d instead of %d",
				session.model.highlighted, got, wanted)
		}
	}
}

func TestViewUsesTheWholeWindow(t *testing.T) {
	session := start(t, createOptions())
	if !session.model.View().AltScreen {
		t.Error("the wizard should use the alternate screen so that the terminal is restored afterwards")
	}
}

func TestTypingTheOldNumberOfPortsAgainKeepsThePorts(t *testing.T) {
	session := start(t, editOptions())

	for _, number := range []string{"5", "3"} {
		session.open("Forwarded ports")
		session.press("ctrl+u")
		session.typeText(number)
		session.press("enter")
	}

	if session.model.draft.FirstPort != 20000 {
		t.Errorf("the box has 3 ports as before, but its ports were forgotten (FirstPort=%d)", session.model.draft.FirstPort)
	}
}
