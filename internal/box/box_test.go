package box

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/marwyg/aibox/internal/distro"
	"github.com/marwyg/aibox/internal/host"
)

// testHost is a typical GNOME desktop on Wayland with an AMD or Intel GPU.
func testHost() host.Host {
	return host.Host{
		Username:      "anna",
		UserID:        1000,
		HomeDirectory: "/home/anna",
		Desktop:       "GNOME",
		WaylandSocket: "/run/user/1000/wayland-0",
		RenderDevices: []string{"/dev/dri/renderD128"},
	}
}

// openDefaults returns defaults with everything switched on that the host offers
// safely: windows on a desktop that keeps programs apart, the graphics card, and
// three ports. The tests use it for a box that has every feature, because the
// recommended defaults switch all of them off.
func openDefaults(hostFacts host.Host) Box {
	defaults := RecommendedDefaults(hostFacts)
	if hostFacts.HasWayland() && hostFacts.WaylandProtection() != host.WaylandProtectsNothing {
		defaults.Display = DisplayWayland
	}
	defaults.GPU = hostFacts.HasGPU()
	defaults.PortCount = 3
	return defaults
}

// validBox is a resolved box that passes validation. Tests change one field of it.
func validBox() Box {
	draft := openDefaults(testHost())
	draft.Name = "webshop"
	return Resolve(draft, testHost())
}

func TestPodmanObjectNames(t *testing.T) {
	box := Box{Name: "webshop", User: "anna"}

	checks := map[string]string{
		box.ContainerName():     "aibox-webshop",
		box.ImageName():         "localhost/aibox-webshop",
		box.HomeVolumeName():    "aibox-webshop-home",
		box.HomeInBox():         "/home/anna",
		box.SharedFolderInBox(): "/home/anna/host-share",
	}
	for got, want := range checks {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestTheSharedFolderCanHaveAnotherNameInTheBox(t *testing.T) {
	for _, test := range []struct{ name, wantInBox, wantForUser string }{
		{"", "/home/anna/host-share", "~/host-share"},
		{"projects", "/home/anna/projects", "~/projects"},
	} {
		box := Box{User: "anna", SharedFolderName: test.name}
		if got := box.SharedFolderInBox(); got != test.wantInBox {
			t.Errorf("name %q: the shared folder is at %q, want %q", test.name, got, test.wantInBox)
		}
		if got := box.SharedFolderInBoxForUser(); got != test.wantForUser {
			t.Errorf("name %q: the user reads %q, want %q", test.name, got, test.wantForUser)
		}
	}
}

func TestValidateChecksTheNameOfTheSharedFolderInTheBox(t *testing.T) {
	validate := func(name string) error {
		resolvedBox := validBox()
		resolvedBox.SharedFolderName = name
		return Validate(resolvedBox, testHost())
	}
	for _, name := range []string{"", "host-share", "projects", "Work_2", "web.shop"} {
		if err := validate(name); err != nil {
			t.Errorf("%q should be accepted, got: %v", name, err)
		}
	}
	for description, name := range map[string]string{
		"the home directory itself":               ".",
		"a folder outside the home directory":     "../../etc",
		"a full path":                             "/etc",
		"a folder in a folder":                    "work/webshop",
		"a hidden folder with logins":             ".ssh",
		"a colon, which podman takes apart":       "work:ro",
		"a space, which the Containerfile splits": "my work",
		"shell characters":                        "$(reboot)",
		"a line break":                            "work\nRUN reboot",
		"a name that is too long":                 strings.Repeat("a", 65),
	} {
		if err := validate(name); err == nil || !strings.Contains(err.Error(), "for the shared folder in the box") {
			t.Errorf("%s: %q should be refused, got: %v", description, name, err)
		}
	}
}

func TestForwardedPorts(t *testing.T) {
	tests := []struct {
		name string
		box  Box
		want []int
	}{
		{"lists consecutive ports", Box{FirstPort: 20000, PortCount: 3}, []int{20000, 20001, 20002}},
		{"is empty before ports are picked", Box{FirstPort: 0, PortCount: 3}, nil},
		{"is empty when no ports are wanted", Box{FirstPort: 20000, PortCount: 0}, []int{}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := test.box.ForwardedPorts()
			if len(got) == 0 && len(test.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("got %v, want %v", got, test.want)
			}
		})
	}
}

func TestRecommendedDefaultsInstallNoAgent(t *testing.T) {
	if agents := RecommendedDefaults(testHost()).Agents; agents != nil {
		t.Errorf("got agents %v; installing an agent must be the user's choice", agents)
	}
}

func TestRecommendedDefaultsOpenNothing(t *testing.T) {
	// A box made by just confirming is the most closed box aibox can make,
	// whatever the host could offer.
	for name, hostFacts := range map[string]host.Host{
		"GNOME on Wayland with a graphics card": testHost(),
		"KDE on Wayland":                        {Desktop: "KDE", WaylandSocket: "/run/user/1000/wayland-0"},
		"Sway":                                  {Desktop: "sway", WaylandSocket: "/run/user/1000/wayland-1"},
		"an X11 desktop":                        {X11Socket: "/tmp/.X11-unix/X0", X11Display: ":0"},
		"an NVIDIA card":                        {NvidiaDriverLoaded: true, NvidiaContainerToolkitReady: true},
		"a host about which nothing is known":   {},
	} {
		defaults := RecommendedDefaults(hostFacts)

		if defaults.Display != DisplayOff || defaults.GPU || defaults.PortCount != 0 || defaults.Agents != nil {
			t.Errorf("%s: got display %q, graphics card %v, %d ports, agents %v; want everything off",
				name, defaults.Display, defaults.GPU, defaults.PortCount, defaults.Agents)
		}
		// The defaults are a draft: no name, no picked ports, and a shared
		// folder that still depends on the name of the box.
		if defaults.Name != "" || defaults.FirstPort != 0 || !strings.Contains(defaults.SharedFolder, NamePlaceholder) {
			t.Errorf("%s: the defaults are not a draft: %+v", name, defaults)
		}
	}

	if err := ValidateDefaults(RecommendedDefaults(testHost()), testHost()); err != nil {
		t.Errorf("the recommended defaults must be valid, got: %v", err)
	}
}

func TestRecommendedMemoryLimitIsHalfOfTheMemory(t *testing.T) {
	canLimit := []string{"memory", "pids"}
	for _, test := range []struct {
		name string
		host host.Host
		want int
	}{
		{"half", host.Host{MemoryGB: 31, LimitableResources: canLimit}, 15},
		{"never 0, which would mean no limit", host.Host{MemoryGB: 1, LimitableResources: canLimit}, 1},
		{"no limit when the size is not known", host.Host{LimitableResources: canLimit}, 0},
		{"no limit where podman cannot set one", host.Host{MemoryGB: 31}, 0},
	} {
		if got := RecommendedDefaults(test.host).MemoryLimitGB; got != test.want {
			t.Errorf("%s: got %d GB, want %d GB", test.name, got, test.want)
		}
	}
}

func TestResolve(t *testing.T) {
	draft := Box{Name: "webshop", User: "", SharedFolder: "~/aibox/{name}"}

	resolvedBox := Resolve(draft, testHost())

	if resolvedBox.User != "anna" {
		t.Errorf("an empty user becomes the host user: got %q", resolvedBox.User)
	}
	if resolvedBox.SharedFolder != "/home/anna/aibox/webshop" {
		t.Errorf("got shared folder %q", resolvedBox.SharedFolder)
	}
	if again := Resolve(resolvedBox, testHost()); !reflect.DeepEqual(again, resolvedBox) {
		t.Errorf("resolving twice changed the box: %+v", again)
	}
}

func TestResolveKeepsExplicitValues(t *testing.T) {
	draft := Box{Name: "webshop", User: "dev", SharedFolder: "/data/projects/webshop"}

	resolvedBox := Resolve(draft, testHost())

	if resolvedBox.User != "dev" || resolvedBox.SharedFolder != "/data/projects/webshop" {
		t.Errorf("got user %q and shared folder %q", resolvedBox.User, resolvedBox.SharedFolder)
	}
}

func TestResolveSharedFolder(t *testing.T) {
	tests := []struct {
		name   string
		folder string
		want   string
	}{
		{"turns a lone tilde into the home directory", "~", "/home/anna"},
		{"fills in the name everywhere it is asked for", "/data/{name}/{name}-files", "/data/webshop/webshop-files"},
		{"leaves the home directory of another user alone", "~bob/aibox/{name}", "~bob/aibox/webshop"},
		{"leaves a tilde in the middle of a path alone", "/data/~/{name}", "/data/~/webshop"},
		{"drops a trailing slash", "~/aibox/{name}/", "/home/anna/aibox/webshop"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resolvedBox := Resolve(Box{Name: "webshop", SharedFolder: test.folder}, testHost())

			if resolvedBox.SharedFolder != test.want {
				t.Errorf("got %q, want %q", resolvedBox.SharedFolder, test.want)
			}
		})
	}
}

func TestValidateAcceptsTheRecommendedBox(t *testing.T) {
	if err := Validate(validBox(), testHost()); err != nil {
		t.Errorf("got: %v", err)
	}
}

func TestValidateName(t *testing.T) {
	valid := []string{"a", "webshop", "web-shop-2", "x1"}
	invalid := []string{"", "Webshop", "2fast", "-web", "web-", "web shop", "web_shop", "..", strings.Repeat("a", 41)}

	for _, name := range valid {
		if err := ValidateName(name); err != nil {
			t.Errorf("%q should be accepted, got: %v", name, err)
		}
	}
	for _, name := range invalid {
		if err := ValidateName(name); err == nil {
			t.Errorf("%q should be refused", name)
		}
	}
}

func TestValidateRefusesBadSettings(t *testing.T) {
	tests := []struct {
		name        string
		change      func(*Box)
		wantMessage string
	}{
		{"an unknown distribution", func(resolvedBox *Box) { resolvedBox.Distribution = "templeos" }, "not supported"},
		{"a release with shell characters", func(resolvedBox *Box) { resolvedBox.Release = "43; rm -rf /" }, "release"},
		{"a package name with shell characters", func(resolvedBox *Box) { resolvedBox.Packages = []string{"vim", "$(reboot)"} }, "package name"},
		{"an unknown display value", func(resolvedBox *Box) { resolvedBox.Display = "hologram" }, `"Open windows on your desktop" has the unknown value "hologram"`},
		{"too many ports", func(resolvedBox *Box) { resolvedBox.PortCount = MaximumPortCount + 1 }, "number of forwarded ports"},
		{"a negative port count", func(resolvedBox *Box) { resolvedBox.PortCount = -1 }, "number of forwarded ports"},
		{"a negative memory limit", func(resolvedBox *Box) { resolvedBox.MemoryLimitGB = -1 }, "memory limit must be"},
		{"an absurd memory limit", func(resolvedBox *Box) { resolvedBox.MemoryLimitGB = MaximumMemoryLimitGB + 1 }, "memory limit must be"},
		{"ports below 1024", func(resolvedBox *Box) { resolvedBox.FirstPort = 80 }, "forwarded ports"},
		{"ports beyond 65535", func(resolvedBox *Box) { resolvedBox.FirstPort = 65534 }, "forwarded ports"},
		{"root as the box user", func(resolvedBox *Box) { resolvedBox.User = "root" }, "root"},
		{"a user name with spaces", func(resolvedBox *Box) { resolvedBox.User = "anna smith" }, "user name"},
		{"a user name the system already uses", func(resolvedBox *Box) { resolvedBox.User = "games" }, "already used"},
		{"a systemd account as the box user", func(resolvedBox *Box) { resolvedBox.User = "systemd-network" }, "already used"},
	}
	for _, test := range tests {
		t.Run("refuses "+test.name, func(t *testing.T) {
			resolvedBox := validBox()
			test.change(&resolvedBox)

			err := Validate(resolvedBox, testHost())

			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), test.wantMessage) {
				t.Errorf("the error should mention %q, got: %v", test.wantMessage, err)
			}
		})
	}
}

func TestValidateSharedFolder(t *testing.T) {
	tests := []struct {
		name   string
		folder string
		valid  bool
	}{
		{"accepts a folder in the home directory", "/home/anna/aibox/webshop", true},
		{"accepts a folder on another disk", "/data/projects/webshop", true},
		{"accepts a folder below /mnt", "/mnt/work/webshop", true},
		{"refuses a relative path", "github.com/marwyg/aibox/webshop", false},
		{"refuses a path with a colon", "/home/anna/aibox/web:shop", false},
		{"refuses an unresolved draft path", "~/aibox/webshop", false},
		{"refuses the home directory", "/home/anna", false},
		{"refuses the home directory with a trailing slash", "/home/anna/", false},
		{"refuses a parent of the home directory", "/home", false},
		{"refuses the root directory", "/", false},
		{"refuses the ssh folder", "/home/anna/.ssh", false},
		{"refuses a folder inside a hidden folder", "/home/anna/.config/aibox/share", false},
		{"refuses a system directory", "/etc", false},
		{"refuses a folder inside a system directory", "/usr/share/aibox", false},
		{"refuses a path that climbs back to the home directory", "/home/anna/aibox/..", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateSharedFolder(test.folder, "/home/anna")
			if test.valid && err != nil {
				t.Errorf("got: %v", err)
			}
			if !test.valid && err == nil {
				t.Error("expected an error")
			}
		})
	}
}

// The checks compare paths, so every way of writing a path must lead to the same answer.
func TestValidateSharedFolderWithUnusualSpellings(t *testing.T) {
	tests := []struct {
		name   string
		folder string
		valid  bool
	}{
		{"refuses the home directory written with doubled slashes", "//home//anna", false},
		{"refuses the home directory written with a dot at the end", "/home/anna/.", false},
		{"refuses a path that climbs from a regular folder into a hidden one", "/home/anna/aibox/../.ssh", false},
		{"refuses a path that climbs out of the home directory into a system directory", "/home/anna/../../etc/aibox", false},
		{"refuses a system directory reached through the root directory", "/../etc", false},
		{"refuses the root directory written as its own parent", "/..", false},
		{"refuses the home of another user, even when its name starts like yours", "/home/annabel/aibox", false},
		{"accepts a folder whose name only starts like a system directory", "/variable/aibox", true},
		{"accepts a hidden folder deeper inside a regular folder", "/home/anna/aibox/webshop/.git", true},
		{"accepts spaces and a trailing slash", "/home/anna/my projects/web shop/", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateSharedFolder(test.folder, "/home/anna")
			if test.valid && err != nil {
				t.Errorf("got: %v", err)
			}
			if !test.valid && err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestValidateSharedFolderWhenHomeIsBelowASystemDirectory(t *testing.T) {
	// Fedora Silverblue keeps home directories in /var/home.
	if err := validateSharedFolder("/var/home/anna/aibox/webshop", "/var/home/anna"); err != nil {
		t.Errorf("a folder inside the home directory should be accepted, got: %v", err)
	}
	if err := validateSharedFolder("/var/lib/aibox", "/var/home/anna"); err == nil {
		t.Error("a folder elsewhere below /var should still be refused")
	}
}

func TestValidateReportsEveryProblem(t *testing.T) {
	resolvedBox := validBox()
	resolvedBox.Name = "Bad Name"
	resolvedBox.User = "root"

	err := Validate(resolvedBox, testHost())

	if err == nil || !strings.Contains(err.Error(), "Bad Name") || !strings.Contains(err.Error(), "root") {
		t.Errorf("expected both problems in the error, got: %v", err)
	}
}

func TestProblemsListsOneMessagePerProblemAndValidateJoinsThem(t *testing.T) {
	resolvedBox := validBox()
	resolvedBox.Name = "Bad Name"
	resolvedBox.User = "root"

	problems := Problems(resolvedBox, testHost())

	if len(problems) != 2 || !strings.Contains(problems[0], "Bad Name") || !strings.Contains(problems[1], "root") {
		t.Fatalf("got %q, want one problem about the name and one about the user", problems)
	}
	err := Validate(resolvedBox, testHost())
	if err == nil || err.Error() != problems[0]+"\n"+problems[1] {
		t.Errorf("Validate should list the same problems, one per line, got: %v", err)
	}

	if problems := Problems(validBox(), testHost()); len(problems) != 0 {
		t.Errorf("a valid box has no problems, got %q", problems)
	}
}

func TestDefaultsProblemsListsOneMessagePerProblem(t *testing.T) {
	defaults := openDefaults(testHost())
	defaults.User = "ROOT!"
	defaults.SharedFolder = "~/projects"

	problems := DefaultsProblems(defaults, testHost())

	if len(problems) != 2 || !strings.Contains(problems[0], "ROOT!") || !strings.Contains(problems[1], NamePlaceholder) {
		t.Errorf("got %q, want one problem about the user and one about the shared folder", problems)
	}
}

func TestNameTakenErrorNamesTheBoxAndSaysWhatToDo(t *testing.T) {
	message := NameTakenError("webshop").Error()

	for _, wanted := range []string{`a box named "webshop" already exists`, "choose another name", "`aibox edit webshop`"} {
		if !strings.Contains(message, wanted) {
			t.Errorf("the message should contain %q, got: %s", wanted, message)
		}
	}
}

func TestValidateDefaultsChecksUserAndSharedFolder(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Box)
		valid  bool
	}{
		{"accepts an empty user, which means the host user", func(defaults *Box) { defaults.User = "" }, true},
		{"accepts another place for the shared folders", func(defaults *Box) { defaults.SharedFolder = "~/projects/{name}" }, true},
		{"refuses a shared folder that would be the same for every box", func(defaults *Box) { defaults.SharedFolder = "~/projects" }, false},
		{"refuses an unusable user name", func(defaults *Box) { defaults.User = "ROOT!" }, false},
		{"refuses a shared folder in a system directory", func(defaults *Box) { defaults.SharedFolder = "/etc/{name}" }, false},
		{"refuses the home directory as shared folder", func(defaults *Box) { defaults.SharedFolder = "~" }, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			defaults := openDefaults(testHost())
			test.change(&defaults)

			err := ValidateDefaults(defaults, testHost())

			if test.valid && err != nil {
				t.Errorf("got: %v", err)
			}
			if !test.valid && err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestValidateSharedFolderOutsideTheHomeDirectory(t *testing.T) {
	tests := []struct {
		name   string
		folder string
		valid  bool
	}{
		{"accepts a folder on a separate disk", "/data/projects/webshop", true},
		{"accepts a folder directly inside a mount point", "/mnt/webshop", true},
		{"refuses a top-level folder as a whole", "/mnt", false},
		{"refuses the temporary folder that all programs share", "/tmp", false},
		{"refuses a folder inside the temporary folder", "/tmp/webshop", false},
		{"refuses the home of another user", "/home/bob/webshop", false},
		{"refuses a folder for installed software", "/opt/webshop", false},
		{"refuses the system root of an image-based system", "/sysroot/home/anna", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateSharedFolder(test.folder, "/home/anna")
			if test.valid && err != nil {
				t.Errorf("got: %v", err)
			}
			if !test.valid && err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestValidateSharedFolderProtectsEveryHomeDirectory(t *testing.T) {
	// A program started with another HOME: both folders hold private files.
	homes := []string{"/home/anna/snap/tool/current", "/home/anna"}

	for _, folder := range []string{"/home/anna/.ssh", "/home/anna", "/home/anna/snap/tool/current/.config"} {
		if err := validateSharedFolder(folder, homes...); err == nil {
			t.Errorf("%s should be refused", folder)
		}
	}
	if err := validateSharedFolder("/home/anna/aibox/webshop", homes...); err != nil {
		t.Errorf("a regular folder in the home directory should be accepted, got: %v", err)
	}
}

func TestValidateSharedFolderNeedsAKnownHomeDirectory(t *testing.T) {
	if err := validateSharedFolder("/data/projects/webshop"); err == nil {
		t.Error("without any home directory nothing can be checked, so nothing may be accepted")
	}
	if err := validateSharedFolder("/data/projects/webshop", "/"); err == nil {
		t.Error("a home directory of / protects nothing, so nothing may be accepted")
	}
}

func TestResolveFollowsLinksInTheSharedFolder(t *testing.T) {
	home := t.TempDir()
	privateFolder := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(privateFolder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "aibox"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A link with a harmless name that leads to a private folder.
	if err := os.Symlink(privateFolder, filepath.Join(home, "aibox", "webshop")); err != nil {
		t.Fatal(err)
	}
	hostFacts := host.Host{Username: "anna", UserID: 1000, HomeDirectory: home}
	draft := Box{Name: "webshop", SharedFolder: "~/aibox/{name}"}

	resolvedBox := Resolve(draft, hostFacts)

	if resolvedBox.SharedFolder != privateFolder {
		t.Fatalf("the shared folder should be known by its real location %s, got %s", privateFolder, resolvedBox.SharedFolder)
	}
	if err := validateSharedFolder(resolvedBox.SharedFolder, hostFacts.HomeDirectories()...); err == nil {
		t.Error("a link to a hidden folder of the home directory must be refused")
	}
}

func TestSharedFolderConflict(t *testing.T) {
	others := []Box{
		{Name: "api", SharedFolder: "/home/anna/aibox/api"},
		{Name: "docs", SharedFolder: "/home/anna/work/docs"},
	}
	tests := []struct {
		name   string
		folder string
		valid  bool
	}{
		{"accepts a folder next to the others", "/home/anna/aibox/webshop", true},
		{"accepts a folder whose name starts like another one", "/home/anna/aibox/api-2", true},
		{"refuses the folder of another box", "/home/anna/aibox/api", false},
		{"refuses a folder inside the folder of another box", "/home/anna/aibox/api/sub", false},
		{"refuses a folder that contains the folder of another box", "/home/anna/work", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := SharedFolderConflict(Box{Name: "webshop", SharedFolder: test.folder}, others)
			if test.valid && err != nil {
				t.Errorf("got: %v", err)
			}
			if !test.valid && err == nil {
				t.Error("expected an error")
			}
		})
	}

	err := SharedFolderConflict(Box{Name: "webshop", SharedFolder: "/home/anna/aibox/api"}, others)
	if err == nil || !strings.Contains(err.Error(), `is already the shared folder of box "api"`) {
		t.Errorf("the same folder should be named as such, got: %v", err)
	}

	// A box does not conflict with itself, which matters when it is edited.
	if err := SharedFolderConflict(others[0], others); err != nil {
		t.Errorf("a box conflicted with itself: %v", err)
	}
}

func TestPortsOfABoxFileThatWasEditedByHand(t *testing.T) {
	tests := []struct {
		name string
		box  Box
	}{
		{"a negative number of ports", Box{FirstPort: 20000, PortCount: -1}},
		{"an absurd number of ports", Box{FirstPort: 20000, PortCount: 2_000_000_000}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if ports := test.box.ForwardedPorts(); len(ports) != 0 {
				t.Errorf("got %d ports, want none", len(ports))
			}
			if test.box.PortRange() != "" {
				t.Errorf("got port range %q, want none", test.box.PortRange())
			}
		})
	}
}

func TestPortRange(t *testing.T) {
	if got := (Box{FirstPort: 20000, PortCount: 3}).PortRange(); got != "20000-20002" {
		t.Errorf("got %q", got)
	}
	if got := (Box{FirstPort: 20000, PortCount: 1}).PortRange(); got != "20000" {
		t.Errorf("got %q", got)
	}
}

func TestValidateRefusesUserNamesThatAreGroupsOfTheSystem(t *testing.T) {
	for distribution, users := range map[string][]string{
		"fedora": {"wheel", "users", "tty", "audio", "video"},
		"ubuntu": {"sudo", "users", "tty", "backup", "www-data"},
		"debian": {"sudo", "users", "tty", "backup", "www-data"},
	} {
		for _, user := range users {
			if err := validateUser(user, distribution); err == nil {
				t.Errorf("%s: %q should be refused: a group of that name exists in the box", distribution, user)
			}
		}
	}
	// A name is only taken where it exists. Boxes that use it must stay valid.
	if err := validateUser("backup", "fedora"); err != nil {
		t.Errorf("fedora has no account named backup, but: %v", err)
	}
	// The Ubuntu image has this user, but aibox removes it.
	if err := validateUser("ubuntu", "ubuntu"); err != nil {
		t.Errorf("a box user named ubuntu should be accepted, got: %v", err)
	}
}

func TestChangingTheDistributionStartsFromItsDefaults(t *testing.T) {
	ubuntu := distro.Ubuntu{}
	draft := Box{Distribution: "fedora", Release: "43", Packages: []string{"git"}, GPU: true}

	draft.ChangeDistribution(ubuntu)
	want := Box{Distribution: "ubuntu", Release: ubuntu.DefaultRelease(), Packages: ubuntu.DefaultPackages(), GPU: true}
	if !reflect.DeepEqual(draft, want) {
		t.Errorf("\n got %+v\nwant %+v", draft, want)
	}

	// Choosing it again must not throw the user's own list away.
	draft.Release, draft.Packages = "24.04", []string{"git"}
	draft.ChangeDistribution(ubuntu)
	if draft.Release != "24.04" || len(draft.Packages) != 1 {
		t.Errorf("choosing the same distribution again changed the draft: %+v", draft)
	}
}
