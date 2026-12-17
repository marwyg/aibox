package box

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/marwyg/aibox/internal/distro"
)

func temporaryStore(t *testing.T) Store {
	t.Helper()
	root := t.TempDir()
	return Store{
		ConfigDirectory: filepath.Join(root, "config"),
		DataDirectory:   filepath.Join(root, "data"),
	}
}

func TestStoreForUsesStandardLocations(t *testing.T) {
	noEnvironment := func(string) string { return "" }

	store := StoreFor("/home/anna", noEnvironment)

	if store.ConfigDirectory != "/home/anna/.config/aibox" || store.DataDirectory != "/home/anna/.local/share/aibox" {
		t.Errorf("got %+v", store)
	}
}

func TestStoreForFollowsXDGVariables(t *testing.T) {
	environment := map[string]string{"XDG_CONFIG_HOME": "/custom/config", "XDG_DATA_HOME": "/custom/data"}
	getenv := func(name string) string { return environment[name] }

	store := StoreFor("/home/anna", getenv)

	if store.ConfigDirectory != "/custom/config/aibox" || store.DataDirectory != "/custom/data/aibox" {
		t.Errorf("got %+v", store)
	}
}

func TestSaveAndLoadBox(t *testing.T) {
	store := temporaryStore(t)
	saved := validBox()
	saved.FirstPort = 20000

	if err := store.SaveBox(saved); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.LoadBox("webshop")
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(loaded, saved) {
		t.Errorf("loaded box differs from saved box:\n got %+v\nwant %+v", loaded, saved)
	}
}

func TestLoadBoxThatDoesNotExist(t *testing.T) {
	_, err := temporaryStore(t).LoadBox("ghost")

	if err == nil || !strings.Contains(err.Error(), "no box named") {
		t.Errorf("expected a helpful error, got: %v", err)
	}
}

func TestLoadBoxWhoseFolderWasRenamed(t *testing.T) {
	store := temporaryStore(t)
	if err := store.SaveBox(validBox()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(store.BoxDirectory("webshop"), store.BoxDirectory("renamed")); err != nil {
		t.Fatal(err)
	}

	_, err := store.LoadBox("renamed")

	if err == nil {
		t.Error("a box file that names a different box should be refused")
	}
}

func TestLoadAllBoxesIsSortedAndSkipsOtherFolders(t *testing.T) {
	store := temporaryStore(t)
	for _, name := range []string{"zebra", "apple"} {
		boxToSave := validBox()
		boxToSave.Name = name
		if err := store.SaveBox(boxToSave); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(store.BoxDirectory("empty-folder"), 0o755); err != nil {
		t.Fatal(err)
	}

	boxes, err := store.LoadAllBoxes()
	if err != nil {
		t.Fatal(err)
	}

	if len(boxes) != 2 || boxes[0].Name != "apple" || boxes[1].Name != "zebra" {
		t.Errorf("got %d boxes: %+v", len(boxes), boxes)
	}
}

func TestLoadAllBoxesWithoutAnyBox(t *testing.T) {
	boxes, err := temporaryStore(t).LoadAllBoxes()

	if err != nil || len(boxes) != 0 {
		t.Errorf("got %v boxes and error %v", boxes, err)
	}
}

func TestDeleteBox(t *testing.T) {
	store := temporaryStore(t)
	if err := store.SaveBox(validBox()); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveContainerfile("webshop", "FROM fedora\n"); err != nil {
		t.Fatal(err)
	}

	if err := store.DeleteBox("webshop"); err != nil {
		t.Fatal(err)
	}

	if store.BoxExists("webshop") {
		t.Error("the box still exists")
	}
}

func TestDeleteBoxRefusesDangerousNames(t *testing.T) {
	store := temporaryStore(t)
	if err := store.SaveBox(validBox()); err != nil {
		t.Fatal(err)
	}

	if err := store.DeleteBox(".."); err == nil {
		t.Error("expected an error")
	}
	if !store.BoxExists("webshop") {
		t.Error("deleting \"..\" removed another box")
	}
}

func TestDeleteBoxRemovesEveryFileOfThatBoxAndNothingElse(t *testing.T) {
	store := temporaryStore(t)
	for _, name := range []string{"webshop", "webshop-2"} {
		boxToSave := validBox()
		boxToSave.Name = name
		if err := store.SaveBox(boxToSave); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveContainerfile(name, "FROM fedora\n"); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SaveDefaults(openDefaults(testHost())); err != nil {
		t.Fatal(err)
	}

	if err := store.DeleteBox("webshop"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(store.BoxDirectory("webshop")); !os.IsNotExist(err) {
		t.Errorf("the folder of the deleted box should be gone, stat says: %v", err)
	}
	if _, err := store.LoadBox("webshop-2"); err != nil {
		t.Errorf("the box with the longer name was damaged: %v", err)
	}
	if _, err := os.Stat(store.ContainerfilePath("webshop-2")); err != nil {
		t.Errorf("the Containerfile of the other box was removed: %v", err)
	}
	if _, found, err := store.LoadDefaults(testHost()); err != nil || !found {
		t.Errorf("the defaults were removed: found=%v, err=%v", found, err)
	}
}

func TestDeleteBoxWithANameThatIsNotABoxNameDeletesNothing(t *testing.T) {
	store := temporaryStore(t)
	if err := store.SaveBox(validBox()); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveDefaults(openDefaults(testHost())); err != nil {
		t.Fatal(err)
	}

	// Each of these would be a folder other than the folder of one box: the
	// folder of all boxes, the data folder, the folder of the defaults.
	for _, name := range []string{"", ".", "../boxes", "../../config", "webshop/..", "webshop/", "Webshop"} {
		if err := store.DeleteBox(name); err == nil {
			t.Errorf("%q should be refused", name)
		}
	}

	if !store.BoxExists("webshop") {
		t.Error("the box was deleted")
	}
	if _, found, _ := store.LoadDefaults(testHost()); !found {
		t.Error("the defaults were deleted")
	}
}

func TestUnknownSettingsNamesWhatAiboxIgnoresInASavedFile(t *testing.T) {
	for name, check := range map[string]struct{ content, want string }{
		"every setting is known": {"name = \"webshop\"\nport_count = 2\ndisplay = \"off\"\n", ""},
		"a misspelled setting":   {"name = \"webshop\"\nportcount = 0\n", `"portcount"`},
		"not TOML at all":        {"this is a letter\n", ""},
	} {
		path := filepath.Join(t.TempDir(), "box.toml")
		if err := os.WriteFile(path, []byte(check.content), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := UnknownSettings(path); got != check.want {
			t.Errorf("%s: got %q, want %q", name, got, check.want)
		}
	}
	if got := UnknownSettings(filepath.Join(t.TempDir(), "missing.toml")); got != "" {
		t.Errorf("a missing file: got %q, want nothing", got)
	}
}

func TestReadSettingsFileThatWasWrittenByHand(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		want        Box
		wantMessage string // part of the error; empty when the file can be read
	}{
		{
			name:    "leaves settings that the file does not mention empty",
			content: "distribution = \"fedora\"\nport_count = 2\n",
			want:    Box{Distribution: "fedora", PortCount: 2},
		},
		{
			// A misspelled setting must not be dropped without a word: with this
			// file the box would get the default display, not "off".
			name:        "refuses a misspelled setting and names it",
			content:     "name = \"webshop\"\ndispaly = \"off\"\n",
			wantMessage: `"dispaly"`,
		},
		{
			name:        "refuses every name that aibox does not know",
			content:     "portcount = 0\n\n[future]\nsetting = true\n",
			wantMessage: `"portcount", "future", "future.setting"`,
		},
		{
			name:        "refuses a number written as text",
			content:     "port_count = \"three\"\n",
			wantMessage: "port_count",
		},
		{
			name:        "refuses a file that is not TOML",
			content:     "this is a letter, not a settings file\n",
			wantMessage: "reading box settings from",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "box.toml")
			if err := os.WriteFile(path, []byte(test.content), 0o644); err != nil {
				t.Fatal(err)
			}

			got, err := ReadSettingsFile(path, Box{})

			if test.wantMessage != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantMessage) || !strings.Contains(err.Error(), path) {
					t.Errorf("expected an error that mentions %q and the file, got: %v", test.wantMessage, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("\n got %+v\nwant %+v", got, test.want)
			}
		})
	}
}

func TestReadSettingsFileWithAnotherDistribution(t *testing.T) {
	ubuntu := distro.Ubuntu{}
	fedoraDefaults := Box{Distribution: "fedora", Release: "43", Packages: []string{"vim-enhanced"}, PortCount: 3}
	for _, test := range []struct {
		name, content, wantRelease string
		wantPackages               []string
	}{
		{"takes the release and the packages of that distribution", "distribution = \"ubuntu\"\n",
			ubuntu.DefaultRelease(), ubuntu.DefaultPackages()},
		{"keeps what the file says", "distribution = \"ubuntu\"\nrelease = \"24.04\"\npackages = [\"vim\"]\n",
			"24.04", []string{"vim"}},
		{"changes nothing for the same distribution", "distribution = \"fedora\"\n", "43", []string{"vim-enhanced"}},
		{"changes nothing when the file names none", "systemd = false\n", "43", []string{"vim-enhanced"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "box.toml")
			if err := os.WriteFile(path, []byte(test.content), 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := ReadSettingsFile(path, fedoraDefaults)
			if err != nil {
				t.Fatal(err)
			}
			if got.Release != test.wantRelease || !reflect.DeepEqual(got.Packages, test.wantPackages) || got.PortCount != 3 {
				t.Errorf("got release %q, packages %v and %d ports", got.Release, got.Packages, got.PortCount)
			}
		})
	}
}

func TestDefaultsRoundTrip(t *testing.T) {
	store := temporaryStore(t)

	_, found, err := store.LoadDefaults(testHost())
	if err != nil || found {
		t.Fatalf("before setup: found=%v, err=%v", found, err)
	}

	saved := openDefaults(testHost())
	if err := store.SaveDefaults(saved); err != nil {
		t.Fatal(err)
	}
	loaded, found, err := store.LoadDefaults(testHost())

	if err != nil || !found || !reflect.DeepEqual(loaded, saved) {
		t.Errorf("found=%v, err=%v\n got %+v\nwant %+v", found, err, loaded, saved)
	}

	// Defaults have no name and no ports of their own. The file must not suggest
	// otherwise to a user who reads it.
	written, err := os.ReadFile(store.DefaultsPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, setting := range []string{"name =", "first_port ="} {
		if strings.Contains("\n"+string(written), "\n"+setting) {
			t.Errorf("defaults.toml contains %q:\n%s", setting, written)
		}
	}
}

func TestDefaultsFromBeforeTheMemoryLimitGetTheRecommendedOne(t *testing.T) {
	hostFacts := testHost()
	hostFacts.MemoryGB, hostFacts.LimitableResources = 16, []string{"memory"}

	for _, test := range []struct {
		name string
		file string
		want int
	}{
		{"a file that does not mention the limit", "gpu = true\n", 8},
		{"a user who chose no limit", "memory_limit_gb = 0\n", 0},
		{"a user who chose a limit", "memory_limit_gb = 5\n", 5},
	} {
		store := temporaryStore(t)
		if err := os.MkdirAll(filepath.Dir(store.DefaultsPath()), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(store.DefaultsPath(), []byte(test.file), 0o644); err != nil {
			t.Fatal(err)
		}
		defaults, _, err := store.LoadDefaults(hostFacts)
		if err != nil || defaults.MemoryLimitGB != test.want {
			t.Errorf("%s: got %d GB and error %v, want %d GB", test.name, defaults.MemoryLimitGB, err, test.want)
		}
	}

	// "No limit" must be written down, or it would be forgotten by the next load.
	store := temporaryStore(t)
	chosen := openDefaults(hostFacts)
	chosen.MemoryLimitGB = 0
	if err := store.SaveDefaults(chosen); err != nil {
		t.Fatal(err)
	}
	if loaded, _, err := store.LoadDefaults(hostFacts); err != nil || loaded.MemoryLimitGB != 0 {
		t.Errorf("after saving no limit: got %d GB and error %v", loaded.MemoryLimitGB, err)
	}
}

func TestSavedPackagesAreWrittenOnePerLine(t *testing.T) {
	store := temporaryStore(t)
	saved := validBox()
	saved.Packages = []string{"git", "gcc-c++", "python3"}

	if err := store.SaveBox(saved); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(store.BoxSettingsPath(saved.Name))
	if err != nil {
		t.Fatal(err)
	}

	want := "packages = [\n  \"git\",\n  \"gcc-c++\",\n  \"python3\",\n]\n"
	if !strings.Contains(string(written), want) {
		t.Errorf("box.toml does not list the packages one per line:\n%s", written)
	}
	loaded, err := store.LoadBox(saved.Name)
	if err != nil || !reflect.DeepEqual(loaded.Packages, saved.Packages) {
		t.Errorf("got packages %v and error %v", loaded.Packages, err)
	}
}

func TestLoadBoxRefusesNamesThatAreNotBoxNames(t *testing.T) {
	store := temporaryStore(t)

	for _, name := range []string{"../webshop", "..", "a/b", ""} {
		if _, err := store.LoadBox(name); err == nil {
			t.Errorf("%q should be refused", name)
		}
	}
}

func TestReadSettingsFileKeepsTheStartingValuesForMissingSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "box.toml")
	if err := os.WriteFile(path, []byte("release = \"43\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	startingValues := openDefaults(testHost())

	got, err := ReadSettingsFile(path, startingValues)
	if err != nil {
		t.Fatal(err)
	}

	if got.Release != "43" {
		t.Errorf("the release from the file was not used: %q", got.Release)
	}
	if !got.Systemd || got.PortCount != 3 || got.SharedFolder != startingValues.SharedFolder {
		t.Errorf("settings missing in the file must keep their starting values, got: %+v", got)
	}
}

func TestLoadAllBoxesLeavesOutADamagedBoxAndReportsIt(t *testing.T) {
	store := temporaryStore(t)
	for _, name := range []string{"healthy", "damaged"} {
		boxToSave := validBox()
		boxToSave.Name = name
		if err := store.SaveBox(boxToSave); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(store.BoxSettingsPath("damaged"), []byte("port_count = \"three\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A backup copy next to the boxes is not a box and not a problem.
	if err := os.MkdirAll(store.BoxDirectory("healthy.backup"), 0o755); err != nil {
		t.Fatal(err)
	}

	boxes, loadErrors := store.LoadAllBoxes()

	if len(boxes) != 1 || boxes[0].Name != "healthy" {
		t.Errorf("got boxes %+v, want only the healthy one", boxes)
	}
	if len(loadErrors) != 1 || !strings.Contains(loadErrors[0].Error(), "damaged") {
		t.Errorf("got load errors %v, want one that names the damaged box", loadErrors)
	}
}

func TestSavingRefusesNamesThatAreNotBoxNames(t *testing.T) {
	store := temporaryStore(t)

	if err := store.SaveBox(Box{Name: "../../escaped"}); err == nil {
		t.Error("SaveBox should refuse the name")
	}
	if err := store.SaveContainerfile("../../escaped", "FROM fedora\n"); err == nil {
		t.Error("SaveContainerfile should refuse the name")
	}
	if store.BoxExists("../boxes/anything") {
		t.Error("BoxExists should say no to a name that is not a box name")
	}
	if _, err := os.Stat(filepath.Join(store.DataDirectory, "..", "escaped")); err == nil {
		t.Error("something was written outside the folder of the boxes")
	}
}
