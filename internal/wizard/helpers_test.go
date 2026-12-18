package wizard

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/marwyg/aibox/internal/agents"
	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/host"
)

// A testSession drives the wizard in a test the way Bubble Tea would: it passes key
// presses to Update and reads the screen from View. No terminal is involved.
type testSession struct {
	t     *testing.T
	model model
}

// start opens the wizard in a window of 80 columns and 24 lines.
func start(t *testing.T, options Options) *testSession {
	t.Helper()
	session := &testSession{t: t, model: newModel(options)}
	session.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	return session
}

func (session *testSession) send(message tea.Msg) {
	next, _ := session.model.Update(message)
	session.model = next.(model)
}

// sharedFolderTitle is the title under which the menu shows the shared folder.
const sharedFolderTitle = "Shared folder (host → box)"

// namedKeys are the keys that press knows, under the names Bubble Tea gives them.
var namedKeys = map[string]tea.KeyPressMsg{
	"enter":  {Code: tea.KeyEnter},
	"esc":    {Code: tea.KeyEscape},
	"up":     {Code: tea.KeyUp},
	"down":   {Code: tea.KeyDown},
	"tab":    {Code: tea.KeyTab},
	"ctrl+c": {Code: 'c', Mod: tea.ModCtrl},
	"ctrl+r": {Code: 'r', Mod: tea.ModCtrl},
	"ctrl+s": {Code: 's', Mod: tea.ModCtrl},
	"ctrl+u": {Code: 'u', Mod: tea.ModCtrl}, // empties a text field
	"space":  {Code: tea.KeySpace, Text: " "},
}

// press presses keys by name, for example press("down", "enter"). A name of one
// letter, such as "j", is that letter key.
func (session *testSession) press(names ...string) {
	session.t.Helper()
	for _, name := range names {
		key, isNamed := namedKeys[name]
		if !isNamed {
			if len(name) != 1 {
				session.t.Fatalf("the test helper does not know the key %q", name)
			}
			key = tea.KeyPressMsg{Code: rune(name[0]), Text: name}
		}
		if key.String() != name {
			session.t.Fatalf("the key for %q is called %q by Bubble Tea", name, key.String())
		}
		session.send(key)
	}
}

// typeText types the text one character at a time.
func (session *testSession) typeText(text string) {
	for _, character := range text {
		session.send(tea.KeyPressMsg{Code: character, Text: string(character)})
	}
}

// goTo moves the highlight to the setting with the given title, in the main menu or
// in the submenu that has it.
func (session *testSession) goTo(title string) {
	session.t.Helper()
	for row, shown := range session.model.settings {
		if shown.title == title {
			session.closeSubmenu()
			session.model.highlighted = row
			return
		}
		for partRow, part := range shown.parts {
			if part.title != title {
				continue
			}
			opened, isOpen := session.model.editor.(submenu)
			if !isOpen || opened.setting.title != shown.title {
				session.closeSubmenu()
				session.model.highlighted = row
				session.press("enter")
				opened = session.model.editor.(submenu)
			}
			opened.highlighted = partRow
			session.model.editor = opened
			return
		}
	}
	session.t.Fatalf("the menu has no setting %q", title)
}

// closeSubmenu goes back to the main menu when a submenu is shown.
func (session *testSession) closeSubmenu() {
	if _, isOpen := session.model.editor.(submenu); isOpen {
		session.press("esc")
	}
}

// openedEditor returns the editor that is shown, or nil when that is the main menu
// or a submenu.
func (session *testSession) openedEditor() editor {
	if opened, isOpen := session.model.editor.(submenu); isOpen {
		return opened.editor
	}
	return session.model.editor
}

// open moves to a setting and opens its editor.
func (session *testSession) open(title string) {
	session.t.Helper()
	session.goTo(title)
	session.press("enter")
	if session.openedEditor() == nil {
		session.t.Fatalf("pressing enter on %q opened no editor", title)
	}
}

// goToConfirm moves the highlight of the main menu to the confirm action.
func (session *testSession) goToConfirm() {
	session.closeSubmenu()
	session.model.highlighted = session.model.confirmRow()
}

// lines returns the screen as Bubble Tea would draw it, line by line.
func (session *testSession) lines() []string {
	return strings.Split(session.model.View().Content, "\n")
}

var styleCodes = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

// text returns what is written on the screen as one line of plain text: without
// colours, and with every line break and run of spaces turned into one space.
// This lets tests look for a sentence wherever the screen happened to wrap it.
func (session *testSession) text() string {
	plain := styleCodes.ReplaceAllString(session.model.View().Content, "")
	return strings.Join(strings.Fields(plain), " ")
}

func (session *testSession) expectText(wanted ...string) {
	session.t.Helper()
	text := session.text()
	for _, part := range wanted {
		if !strings.Contains(text, part) {
			session.t.Errorf("the screen should contain %q, but it shows:\n%s", part, session.model.View().Content)
		}
	}
}

func (session *testSession) expectNoText(unwanted ...string) {
	session.t.Helper()
	text := session.text()
	for _, part := range unwanted {
		if strings.Contains(text, part) {
			session.t.Errorf("the screen should not contain %q, but it shows:\n%s", part, session.model.View().Content)
		}
	}
}

// The hosts that the tests run on. waylandHost is a typical modern desktop: a
// Wayland session that also runs an X11 server for older programs.
func waylandHost() host.Host {
	return host.Host{
		Username:      "anna",
		UserID:        1000,
		HomeDirectory: "/home/anna",
		Desktop:       "GNOME",
		WaylandSocket: "/run/user/1000/wayland-0",
		X11Socket:     "/tmp/.X11-unix/X0",
		X11Display:    ":0",
		RenderDevices: []string{"/dev/dri/renderD128"},

		MemoryGB:           31,
		LimitableResources: []string{"cpu", "memory", "pids"},
	}
}

func waylandOnlyHost() host.Host {
	hostFacts := waylandHost()
	hostFacts.X11Socket, hostFacts.X11Display = "", ""
	return hostFacts
}

func x11Host() host.Host {
	hostFacts := waylandHost()
	hostFacts.WaylandSocket = ""
	return hostFacts
}

// headlessHost has no desktop session, like a server reached over SSH.
func headlessHost() host.Host {
	hostFacts := waylandHost()
	hostFacts.WaylandSocket, hostFacts.X11Socket, hostFacts.X11Display = "", "", ""
	return hostFacts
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

// createOptions returns the options for creating a box on the Wayland host,
// starting from the recommended defaults, with a name already filled in.
func createOptions() Options {
	hostFacts := waylandHost()
	draft := openDefaults(hostFacts)
	draft.Name = "demo"
	return Options{Mode: ModeCreate, Draft: draft, Host: hostFacts, Agents: testAgents()}
}

// editOptions returns the options for changing an existing box.
func editOptions() Options {
	options := createOptions()
	options.Mode = ModeEdit
	options.Draft = box.Resolve(options.Draft, options.Host)
	options.Draft.FirstPort = 20000
	return options
}

// setupOptions returns the options for choosing the defaults.
func setupOptions() Options {
	hostFacts := waylandHost()
	return Options{Mode: ModeSetup, Draft: openDefaults(hostFacts), Host: hostFacts, Agents: testAgents()}
}

// testAgents returns the built-in agents, with the user's agents file where it
// would be on the Wayland host. The file does not exist.
func testAgents() agents.Catalog {
	catalog, _ := agents.Load("/home/anna/.config/aibox/agents.toml")
	return catalog
}
