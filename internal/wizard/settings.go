package wizard

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/marwyg/aibox/internal/agents"
	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/container"
	"github.com/marwyg/aibox/internal/distro"
	"github.com/marwyg/aibox/internal/host"
)

// A setting is one line of the main menu. This file declares every setting once;
// the menu, the editors and the tests all read the list returned by allSettings.
//
// A setting is edited in one of three ways, and it fills in the fields for that
// way: by choosing from a list (choices), by ticking items in a list (menuValue,
// toggles and storeTicked), by typing text (menuValue, editableText and
// storeText), or by typing several texts (menuValue and fields). A setting with
// parts is not edited itself: it opens a submenu with other settings.
type setting struct {
	title string

	// description says in one to three sentences what the setting does.
	description string

	// hostNote returns a sentence about this computer that matters for the
	// setting, or "" when there is nothing to say. It may be nil.
	hostNote func(hostFacts host.Host) string

	// securityNote says what a program inside the box can do because of this
	// setting. Settings with choices leave it empty: each choice has its own note.
	securityNote string

	// onlyForOneBox marks a setting that makes no sense as a default for all
	// boxes. It is absent in ModeSetup.
	onlyForOneBox bool

	// fixedAfterCreation marks a setting that an existing box cannot change. It is
	// shown but locked in ModeEdit.
	fixedAfterCreation bool

	// choices returns the choices the user has. Exactly one of them is marked as
	// current.
	choices func(draft box.Box, hostFacts host.Host) []choice

	// The next three fields are for a setting that is edited by typing. They all
	// deal with the value of the setting and differ in who reads it.
	//
	// menuValue returns the current value as the main menu shows it, for example
	// "54 packages". Settings with choices leave it nil: the menu shows the label
	// of the current choice (see shownInMenu).
	//
	// editableText returns the current value as the editor shows it for changing,
	// for example the package names, one per line.
	//
	// storeText stores what the user typed in the editor. It returns an error only
	// when the text cannot be read at all, for example letters where a number is
	// needed; whether the value is allowed is checked afterwards with the rules of
	// package box (see check.go).
	menuValue    func(draft box.Box, hostFacts host.Host) string
	editableText func(draft box.Box) string
	storeText    func(draft *box.Box, text string) error

	// multiline marks a setting whose text is a list with one item per line. It
	// is edited in a larger text area. defaultText returns the list that the
	// reset key puts there.
	multiline   bool
	defaultText func(draft box.Box) string

	// fields are the parts of a setting that consists of several short texts, such
	// as the two names of the shared folder.
	fields []textField

	// parts are the settings of a submenu. menuValue then sums up their values, so
	// that the main menu still shows everything that makes the box less isolated.
	parts []setting

	// toggles returns the items of a setting that is edited by ticking any number
	// of them, such as the AI agents. storeTicked stores the IDs of the items that
	// are ticked when the user accepts, in the order of the list.
	toggles     func(draft box.Box) []toggle
	storeTicked func(draft *box.Box, ticked []string)
}

// A textField is one of several texts that make up a setting. Its functions do what
// the functions of the same name in setting do.
type textField struct {
	label string

	// description says what to type. It is shown while the field is highlighted.
	description string

	editableText func(draft box.Box) string
	storeText    func(draft *box.Box, text string) error
}

// A toggle is one item of a setting that is edited by ticking items.
type toggle struct {
	id    string
	label string

	// description says what ticking the item means.
	description string

	// note says why the item cannot be used, or is empty. An item with a note is
	// marked as "not available" in the list.
	note string

	ticked bool
}

// A choice is one of the values the user can pick for a setting that is edited by
// choosing from a list.
type choice struct {
	label string

	// description says what picking this choice means.
	description string

	// hostNote says why this computer cannot provide the choice right now. It is
	// empty for choices that work. A choice with a hostNote is marked as "not
	// available right now" in the list.
	hostNote string

	// securityNote says what a program inside the box can do with this choice.
	securityNote string

	// current is true for the choice the draft has at the moment.
	current bool

	// choose writes the choice into the draft.
	choose func(draft *box.Box)
}

// agentsSecurityNote is what the AI agents setting means for the isolation of the box.
const agentsSecurityNote = "aibox downloads each installer from its maker and runs it " +
	"inside the box. An agent can read and change everything the box can reach, including the shared folder."

// allSettings returns every setting in the order of the main menu, which goes from
// the inside of the box to the outside: what the box is, what works in it, what it
// can reach, and how much it may use. The AI agents on offer come from catalog.
func allSettings(catalog agents.Catalog) []setting {
	return []setting{
		{
			title: "Name",
			description: "The name you use in aibox commands to refer to this box. It is also the " +
				"hostname inside the box. Use lowercase letters, digits and hyphens.",
			onlyForOneBox:      true,
			fixedAfterCreation: true,
			menuValue: func(draft box.Box, _ host.Host) string {
				if draft.Name == "" {
					return "(not chosen yet)"
				}
				return draft.Name
			},
			editableText: func(draft box.Box) string { return draft.Name },
			storeText: func(draft *box.Box, text string) error {
				draft.Name = text
				return nil
			},
		},
		{
			title: "System",
			description: "The Linux system inside the box: its distribution and release, the installed " +
				"packages, systemd, and the user you work as.",
			menuValue: systemValue,
			parts:     systemSettings(),
		},
		{
			title: "AI agents",
			description: "AI coding agents that aibox installs in the box when it first starts. " +
				"They update themselves. You log in to each one once per box.",
			securityNote: agentsSecurityNote,
			menuValue: func(draft box.Box, _ host.Host) string {
				return agentsValue(draft, catalog)
			},
			toggles: func(draft box.Box) []toggle { return agentToggles(draft, catalog) },
			storeTicked: func(draft *box.Box, ticked []string) {
				// No agent is stored as no list at all, the way a new box starts.
				draft.Agents = nil
				if len(ticked) > 0 {
					draft.Agents = ticked
				}
			},
		},
		{
			title:        "Shared folder (host → box)",
			description:  "The one folder that your host computer and the box both use.",
			securityNote: container.SharedFolderExposure,
			hostNote: func(hostFacts host.Host) string {
				if hostFacts.SELinuxEnforcing {
					return container.SharedFolderLabelNote
				}
				return ""
			},
			menuValue: sharedFolderValue,
			fields: []textField{
				{
					label: "On your host computer",
					description: "~ stands for your home directory on your host computer, " + box.NamePlaceholder +
						" for the name of the box.",
					editableText: func(draft box.Box) string { return draft.SharedFolder },
					storeText: func(draft *box.Box, text string) error {
						draft.SharedFolder = text
						return nil
					},
				},
				{
					label: "In the box",
					description: "The name of the folder in the home directory of the box. If the box already has a " +
						"folder of that name, the shared folder hides it.",
					editableText: func(draft box.Box) string { return draft.SharedFolderInBoxForUser() },
					storeText:    storeSharedFolderName,
				},
			},
		},
		{
			title: "Desktop, devices and ports",
			description: "What connects the box with your host computer, besides the shared folder: windows " +
				"on your desktop, the graphics card, and ports for reaching the apps in the box.",
			securityNote: "Everything that is switched on here makes the box less isolated. Each of the " +
				"settings says what it opens up.",
			menuValue: connectionsValue,
			parts:     connectionSettings(),
		},
		{
			title: box.MemoryLimitSettingTitle,
			description: "How many GB of memory the programs in the box can use together; 0 means no " +
				"limit. If they need more, Linux stops one of them, so that a runaway program does " +
				"not freeze your host computer.",
			hostNote:     memoryNote,
			menuValue:    memoryLimitValue,
			editableText: func(draft box.Box) string { return strconv.Itoa(draft.MemoryLimitGB) },
			storeText: func(draft *box.Box, text string) error {
				limitGB, err := strconv.Atoi(text)
				if err != nil {
					return fmt.Errorf("%q is not a whole number; enter the limit in GB, or 0 for no limit", text)
				}
				draft.MemoryLimitGB = limitGB
				return nil
			},
		},
	}
}

// systemSettings returns the settings of the submenu about the system in the box.
// The ones that are changed most often come first.
func systemSettings() []setting {
	return []setting{
		{
			title: "Distribution",
			description: "The Linux distribution the box is built from. It decides which package " +
				"manager and which package names are used inside the box. Choosing another " +
				"distribution resets the release and the package list to its defaults.",
			choices: distributionChoices,
		},
		{
			title: "Release",
			description: "The version of the distribution: \"latest\", or the number of a release. " +
				"\"latest\" stands for the newest release available when the box is built, which can be " +
				"newer than the release on your host computer.",
			menuValue:    func(draft box.Box, _ host.Host) string { return draft.Release },
			editableText: func(draft box.Box) string { return draft.Release },
			storeText: func(draft *box.Box, text string) error {
				draft.Release = text
				return nil
			},
		},
		{
			title: "Packages",
			description: "The packages that are installed when the box is built, one per line, with " +
				"the names used by the chosen distribution. Packages you install by hand inside " +
				"the box are gone after a rebuild; the packages listed here are installed again.",
			menuValue: func(draft box.Box, _ host.Host) string {
				return counted(len(draft.Packages), "package")
			},
			editableText: func(draft box.Box) string { return strings.Join(draft.Packages, "\n") },
			storeText: func(draft *box.Box, text string) error {
				// Fields splits at spaces and line breaks alike, so a pasted
				// "git make gcc" works as well as one name per line.
				draft.Packages = strings.Fields(text)
				return nil
			},
			multiline:   true,
			defaultText: defaultPackagesText,
		},
		{
			title: "systemd",
			description: "With systemd the box boots like a normal Linux installation and services " +
				"can be managed with systemctl. Without it the box starts faster and is simpler.",
			choices: func(draft box.Box, _ host.Host) []choice {
				return []choice{
					{
						label:       "Yes",
						description: "The box boots systemd. Services such as a database can be started and enabled with systemctl.",
						current:     draft.Systemd,
						choose:      func(draft *box.Box) { draft.Systemd = true },
					},
					{
						label:       "No",
						description: "No service manager runs in the box. Programs that should keep running are started by hand.",
						current:     !draft.Systemd,
						choose:      func(draft *box.Box) { draft.Systemd = false },
					},
				}
			},
		},
		{
			title: "User",
			description: "The name of the user that you and your programs work as inside the box. " +
				"Leave it empty to use the same name as on your host computer.",
			fixedAfterCreation: true,
			menuValue: func(draft box.Box, hostFacts host.Host) string {
				if draft.User == "" {
					return hostFacts.Username + " (same as on your host computer)"
				}
				return draft.User
			},
			editableText: func(draft box.Box) string { return draft.User },
			storeText: func(draft *box.Box, text string) error {
				draft.User = text
				return nil
			},
		},
	}
}

// connectionSettings returns the settings of the submenu about what connects the
// box with the host. A new setting that opens the box belongs here, and into
// connectionsValue, so that the main menu shows that it is switched on.
func connectionSettings() []setting {
	return []setting{
		{
			title:       box.DisplaySettingTitle,
			description: "Lets programs in the box show windows on your desktop, such as a browser.",
			choices:     displayChoices,
		},
		{
			title: "Graphics card (GPU)",
			description: "Makes the graphics card of your host computer usable inside the box, for example " +
				"for 3D programs or for running AI models locally.",
			hostNote: graphicsCardNote,
			choices: func(draft box.Box, hostFacts host.Host) []choice {
				// With an NVIDIA card, what the box gets also depends on the display setting.
				withCard := followedBy(container.GPUExposure(hostFacts),
					container.NvidiaWindowsExposure(withGPU(draft), hostFacts))
				return []choice{
					{
						label:        "Yes",
						description:  "Programs in the box can use the graphics card.",
						securityNote: withCard,
						current:      draft.GPU,
						choose:       func(draft *box.Box) { draft.GPU = true },
					},
					{
						label:       "No",
						description: "Programs in the box cannot use the graphics card. Graphics are computed by the processor, which is slower.",
						current:     !draft.GPU,
						choose:      func(draft *box.Box) { draft.GPU = false },
					},
				}
			},
		},
		{
			title: "Forwarded ports",
			description: "How many ports are forwarded from your host computer into the box. Apps in " +
				"the box can use these ports to be reached from your host computer at " +
				"localhost:<port>. aibox picks the next free ports from 20000 upward.",
			securityNote: container.PortsExposure,
			menuValue:    forwardedPortsValue,
			editableText: func(draft box.Box) string { return strconv.Itoa(draft.PortCount) },
			storeText: func(draft *box.Box, text string) error {
				count, err := strconv.Atoi(text)
				if err != nil {
					return fmt.Errorf("%q is not a number; enter how many ports to forward, from 0 to %d",
						text, box.MaximumPortCount)
				}
				if count != draft.PortCount {
					// A different number of ports needs a new block of ports, which
					// aibox picks when the box is built. Forgetting the old block
					// keeps the menu from showing ports the box will not get.
					draft.FirstPort = 0
				}
				draft.PortCount = count
				return nil
			},
		},
	}
}

// settingsFor returns the settings that the main menu shows.
func settingsFor(options Options) []setting {
	var shown []setting
	for _, candidate := range allSettings(options.Agents) {
		if options.Mode == ModeSetup && candidate.onlyForOneBox {
			continue
		}
		shown = append(shown, candidate)
	}
	return shown
}

// lockedIn reports whether the setting is shown but cannot be changed in a mode.
func (menuSetting setting) lockedIn(mode Mode) bool {
	return mode == ModeEdit && menuSetting.fixedAfterCreation
}

// explanation returns what the setting tells the user about itself, whatever its
// current value is.
func (menuSetting setting) explanation(hostFacts host.Host) explanation {
	explained := explanation{description: menuSetting.description, securityNote: menuSetting.securityNote}
	if menuSetting.hostNote != nil {
		explained.hostNotes = []string{menuSetting.hostNote(hostFacts)}
	}
	return explained
}

// currentChoice returns the choice that the draft has at the moment.
func (menuSetting setting) currentChoice(draft box.Box, hostFacts host.Host) choice {
	for _, offered := range menuSetting.choices(draft, hostFacts) {
		if offered.current {
			return offered
		}
	}
	// Not reached: every choices function marks one choice as current, if
	// necessary with keepUnknownValue.
	return choice{}
}

// shownInMenu returns the current value of the setting as the main menu shows it:
// the label of the current choice, or the menuValue of a setting that is typed.
func (menuSetting setting) shownInMenu(draft box.Box, hostFacts host.Host) string {
	if menuSetting.choices != nil {
		return menuSetting.currentChoice(draft, hostFacts).label
	}
	return menuSetting.menuValue(draft, hostFacts)
}

// keepUnknownValue makes sure that one choice is marked as current. A box file
// edited by hand can hold a value that aibox does not know. The wizard must show
// such a value instead of silently replacing it, so it is added as an extra choice.
func keepUnknownValue(choices []choice, value string) []choice {
	for _, offered := range choices {
		if offered.current {
			return choices
		}
	}
	return append(choices, choice{
		label:       value,
		description: "This is the value stored at the moment.",
		// Not a fact about the host, but it marks the choice as unusable in the
		// same way as a choice that this computer cannot provide.
		hostNote: "aibox does not know this value. Choose one of the others.",
		current:  true,
		choose:   func(*box.Box) {},
	})
}

func distributionChoices(draft box.Box, _ host.Host) []choice {
	var choices []choice
	for _, distribution := range distro.All() {
		choices = append(choices, choice{
			label: distribution.Name(),
			description: fmt.Sprintf("The default release is %q and the package list starts with %s.",
				distribution.DefaultRelease(), counted(len(distribution.DefaultPackages()), "package")),
			current: distribution.Name() == draft.Distribution,
			choose:  func(draft *box.Box) { chooseDistribution(draft, distribution) },
		})
	}
	return keepUnknownValue(choices, draft.Distribution)
}

// chooseDistribution switches the draft to another distribution. Releases and
// package names differ between distributions, so the draft starts again from the
// defaults of the new one. Choosing the distribution the draft already has
// changes nothing, so that the user's package list is not lost by accident.
func chooseDistribution(draft *box.Box, distribution distro.Distro) {
	if draft.Distribution == distribution.Name() {
		return
	}
	draft.Distribution = distribution.Name()
	draft.Release = distribution.DefaultRelease()
	draft.Packages = distribution.DefaultPackages()
}

// defaultPackagesText returns the default package list of the draft's
// distribution in the form the packages editor shows it.
func defaultPackagesText(draft box.Box) string {
	distribution, known := distro.Find(draft.Distribution)
	if !known {
		// There is no default list to go back to, so the list stays as it is.
		return strings.Join(draft.Packages, "\n")
	}
	return strings.Join(distribution.DefaultPackages(), "\n")
}

// systemValue sums up the system in the box. The user is named only when it is not
// the usual one, the same as on the host.
func systemValue(draft box.Box, hostFacts host.Host) string {
	entries := []string{draft.Distribution + " " + draft.Release, counted(len(draft.Packages), "package")}
	if draft.Systemd {
		entries = append(entries, "systemd")
	} else {
		entries = append(entries, "no systemd")
	}
	if draft.User != "" && draft.User != hostFacts.Username {
		entries = append(entries, "user "+draft.User)
	}
	return strings.Join(entries, ", ")
}

// connectionsValue lists what is switched on of the connections between the box
// and the host. X11 is named, because it isolates the box much less than Wayland.
func connectionsValue(draft box.Box, _ host.Host) string {
	var switchedOn []string
	switch draft.Display {
	case box.DisplayOff:
	case box.DisplayWayland:
		switchedOn = append(switchedOn, "windows")
	case box.DisplayWaylandAndX11:
		switchedOn = append(switchedOn, "windows (also X11)")
	case box.DisplayX11:
		switchedOn = append(switchedOn, "windows (X11)")
	default:
		// A value from a box file edited by hand must not look like "switched off".
		switchedOn = append(switchedOn, fmt.Sprintf("windows (unknown value %q)", string(draft.Display)))
	}
	if draft.GPU {
		switchedOn = append(switchedOn, "graphics card")
	}
	if portRange := draft.PortRange(); portRange != "" {
		switchedOn = append(switchedOn, "ports "+portRange)
	} else if draft.PortCount != 0 {
		switchedOn = append(switchedOn, counted(draft.PortCount, "port"))
	}
	if len(switchedOn) == 0 {
		return "none"
	}
	return strings.Join(switchedOn, ", ")
}

// sharedFolderValue shows where the folder is on the host and in the box. While
// the box has no name yet, the placeholder stays visible in the path instead of
// leaving a gap.
func sharedFolderValue(draft box.Box, hostFacts host.Host) string {
	if draft.Name == "" {
		draft.Name = box.NamePlaceholder
	}
	folderOnHost := box.Resolve(draft, hostFacts).SharedFolder
	if insideHome, isInside := strings.CutPrefix(folderOnHost, hostFacts.HomeDirectory+"/"); isInside {
		// Short, so that both paths fit on one line.
		folderOnHost = "~/" + insideHome
	}
	return folderOnHost + " → " + draft.SharedFolderInBoxForUser()
}

// storeSharedFolderName stores the name that the shared folder has in the box. The
// menu shows it as "~/host-share", so it is accepted with and without "~/".
func storeSharedFolderName(draft *box.Box, text string) error {
	draft.SharedFolderName = strings.TrimPrefix(text, "~/")
	if draft.SharedFolderName == box.DefaultSharedFolderName {
		// Stored the way a box has it that never changed this setting. Otherwise
		// aibox would take an older box for a changed one.
		draft.SharedFolderName = ""
	}
	return nil
}

// forwardedPortsValue shows the ports the box has, or how many it will get while
// they have not been picked.
func forwardedPortsValue(draft box.Box, _ host.Host) string {
	if draft.PortCount == 0 {
		return "none"
	}
	if portRange := draft.PortRange(); portRange != "" {
		return portRange
	}
	return counted(draft.PortCount, "port") + " (chosen when the box is built)"
}

func memoryLimitValue(draft box.Box, hostFacts host.Host) string {
	if draft.MemoryLimitGB == 0 {
		return "no limit"
	}
	value := strconv.Itoa(draft.MemoryLimitGB) + " GB"
	if container.MemoryLimitIsTooHigh(draft, hostFacts) {
		// Most likely a typing mistake, such as an 8 typed behind the 15 that was there.
		value += fmt.Sprintf(" (your host computer has %d GB)", hostFacts.MemoryGB)
	}
	return value
}

// memoryNote helps to choose a limit: it says how much memory there is to share.
func memoryNote(hostFacts host.Host) string {
	switch {
	case !hostFacts.CanLimit("memory"):
		return "Podman cannot limit memory on your host computer, so a limit has no effect."
	case hostFacts.MemoryGB == 0:
		return ""
	}
	return fmt.Sprintf("Your host computer has %d GB. aibox recommends half of it; each box has its own limit.",
		hostFacts.MemoryGB)
}

// followedBy adds a sentence to a text, with a space between them. An empty
// sentence adds nothing.
func followedBy(text, sentence string) string {
	if sentence == "" {
		return text
	}
	return text + " " + sentence
}

// withGPU is the draft as it would be with the graphics card switched on.
func withGPU(draft box.Box) box.Box {
	draft.GPU = true
	return draft
}

func graphicsCardNote(hostFacts host.Host) string {
	switch {
	case !hostFacts.HasGPU():
		return "No graphics card was found on your host computer."
	case hostFacts.NvidiaDriverLoaded && !hostFacts.NvidiaContainerToolkitReady:
		return "Your host computer uses the NVIDIA driver, but the NVIDIA Container Toolkit is not " +
			"installed. Until it is, the box is created without access to the NVIDIA card. " +
			"`aibox doctor` shows the steps."
	}
	return ""
}

// A displayChoice is one value of the display setting, with the texts that do not
// depend on the host. displayChoices makes a choice of it.
type displayChoice struct {
	display     box.Display
	label       string
	description string
}

// allDisplayChoices lists the ways a box can reach the desktop, from the most
// isolated to the least isolated.
func allDisplayChoices() []displayChoice {
	return []displayChoice{
		{
			display:     box.DisplayOff,
			label:       "No",
			description: "Programs in the box cannot open windows. They are used through the terminal.",
		},
		{
			display:     box.DisplayWayland,
			label:       "Yes — Wayland programs only",
			description: "Programs in the box that support Wayland can open windows on your desktop.",
		},
		{
			display: box.DisplayWaylandAndX11,
			label:   "Yes — also older X11 programs",
			description: "Like the Wayland choice, and the X11 server of your Wayland desktop is shared " +
				"as well, for programs that do not support Wayland.",
		},
		{
			display:     box.DisplayX11,
			label:       "Yes — X11",
			description: "Programs in the box can open windows through the X11 server of your desktop.",
		},
	}
}

// displayChoices returns the display choices that make sense on this computer,
// plus the choice the draft has at the moment, whatever it is.
func displayChoices(draft box.Box, hostFacts host.Host) []choice {
	var choices []choice
	for _, candidate := range allDisplayChoices() {
		isCurrent := candidate.display == draft.Display
		if !offersDisplay(candidate.display, hostFacts) && !isCurrent {
			continue
		}
		choices = append(choices, choice{
			label:       candidate.label,
			description: candidate.description,
			hostNote:    missingDisplayServer(candidate.display, hostFacts),
			// What a display setting exposes depends on the desktop of this computer.
			securityNote: container.DisplayExposure(candidate.display, hostFacts),
			current:      isCurrent,
			choose:       func(draft *box.Box) { draft.Display = candidate.display },
		})
	}
	return keepUnknownValue(choices, string(draft.Display))
}

// offersDisplay reports whether a display choice is offered on this computer.
func offersDisplay(display box.Display, hostFacts host.Host) bool {
	if !hostFacts.HasWayland() && !hostFacts.HasX11() {
		// No desktop session is running, for example because the user is logged in
		// over SSH. The user must still be able to decide what a box should do
		// later, so everything is offered; displayChoices marks what is missing.
		return true
	}
	switch display {
	case box.DisplayWayland:
		return hostFacts.HasWayland()
	case box.DisplayWaylandAndX11:
		return hostFacts.HasWayland() && hostFacts.HasX11()
	case box.DisplayX11:
		// On a Wayland desktop the X11 server is only a helper for older programs.
		// Sharing it alone has no advantage over the Wayland choices.
		return !hostFacts.HasWayland()
	}
	return true
}

// missingDisplayServer says what this computer lacks for a display choice. It
// returns "" when nothing is missing.
func missingDisplayServer(display box.Display, hostFacts host.Host) string {
	switch {
	case display.UsesWayland() && !hostFacts.HasWayland():
		return "No Wayland session was found on your host computer right now."
	case display.UsesX11() && !hostFacts.HasX11():
		return "No X11 server was found on your host computer right now."
	}
	return ""
}

// agentsValue shows the chosen agents by their titles. An agent that aibox does
// not know is shown by its ID, so that it is not silently dropped.
func agentsValue(draft box.Box, catalog agents.Catalog) string {
	var names []string
	for _, id := range draft.Agents {
		if agent, known := catalog.Find(id); known {
			names = append(names, agent.Title)
		} else {
			names = append(names, id+" (unknown)")
		}
	}
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// agentToggles lists every agent aibox knows, followed by the agents the draft
// names but aibox does not know. Those are ticked and can only be unticked.
func agentToggles(draft box.Box, catalog agents.Catalog) []toggle {
	var toggles []toggle
	for _, agent := range catalog.All() {
		// An agent that the user added may have neither.
		description := agent.Description
		if agent.Website != "" {
			description = strings.TrimSpace(description + " More about it: " + agent.Website)
		}
		toggles = append(toggles, toggle{
			id:          agent.ID,
			label:       agent.Title,
			description: description,
			ticked:      slices.Contains(draft.Agents, agent.ID),
		})
	}
	_, unknown := catalog.Chosen(draft.Agents)
	for _, id := range unknown {
		note := "aibox does not know this agent. Untick it"
		if catalog.UserFile() != "" {
			note += ", or describe it in " + catalog.UserFile()
		}
		toggles = append(toggles, toggle{
			id:          id,
			label:       id,
			description: "This agent is named in the settings at the moment.",
			note:        note + ".",
			ticked:      true,
		})
	}
	return toggles
}

// counted returns a number with its noun, for example "1 port" or "54 packages".
func counted(count int, noun string) string {
	if count == 0 {
		return "none"
	}
	if count == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", count, noun)
}
