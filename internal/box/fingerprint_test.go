package box

import "testing"

func TestSettingsFingerprintTellsSettingsApart(t *testing.T) {
	built := Box{Name: "webshop", Distribution: "fedora", Release: "latest", Systemd: true, Packages: []string{"git", "vim"},
		User: "anna", SharedFolder: "/home/anna/aibox/webshop", Display: DisplayWayland, GPU: true, PortCount: 3, FirstPort: 20000}

	if fingerprint := built.SettingsFingerprint(); len(fingerprint) != 16 {
		t.Fatalf("got the fingerprint %q, want 16 characters", fingerprint)
	}
	if built.SettingsFingerprint() != built.SettingsFingerprint() {
		t.Error("the same settings gave two fingerprints")
	}

	// Each of these is a change that the container only gets when it is built again.
	for name, change := range map[string]func(*Box){
		"graphics card off":       func(changed *Box) { changed.GPU = false },
		"no windows":              func(changed *Box) { changed.Display = DisplayOff },
		"no ports":                func(changed *Box) { changed.PortCount, changed.FirstPort = 0, 0 },
		"other ports":             func(changed *Box) { changed.FirstPort = 20003 },
		"another folder":          func(changed *Box) { changed.SharedFolder = "/home/anna/projects" },
		"another name in the box": func(changed *Box) { changed.SharedFolderName = "projects" },
		"a package more":          func(changed *Box) { changed.Packages = []string{"git", "vim", "nginx"} },
		"an agent":                func(changed *Box) { changed.Agents = []string{"claude-code"} },
		"no systemd":              func(changed *Box) { changed.Systemd = false },
		"another release":         func(changed *Box) { changed.Release = "43" },
		"packages reordered":      func(changed *Box) { changed.Packages = []string{"vim", "git"} },
	} {
		changed := built
		change(&changed)
		if changed.SettingsFingerprint() == built.SettingsFingerprint() {
			t.Errorf("%s: the fingerprint did not change", name)
		}
	}
}

func TestSettingsFingerprintIgnoresHowAnEmptySettingIsWritten(t *testing.T) {
	// A box read from box.toml has an empty list where a new box has none. And a
	// setting that a later aibox adds is empty for every box that exists.
	withoutLists := Box{Name: "webshop", Distribution: "fedora", User: "anna"}
	withEmptyLists := Box{Name: "webshop", Distribution: "fedora", User: "anna", Packages: []string{}, Agents: []string{}}

	if withoutLists.SettingsFingerprint() != withEmptyLists.SettingsFingerprint() {
		t.Error("an empty list changed the fingerprint")
	}
}

func TestSettingsFingerprintSurvivesSavingAndLoading(t *testing.T) {
	store := Store{DataDirectory: t.TempDir()}
	saved := Box{Name: "webshop", Distribution: "fedora", Release: "latest", User: "anna",
		SharedFolder: "/home/anna/aibox/webshop", Packages: []string{"git"}, PortCount: 3, FirstPort: 20000}
	if err := store.SaveBox(saved); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.LoadBox("webshop")

	if err != nil {
		t.Fatal(err)
	}
	if loaded.SettingsFingerprint() != saved.SettingsFingerprint() {
		t.Errorf("the fingerprint changed from %q to %q by saving and loading", saved.SettingsFingerprint(), loaded.SettingsFingerprint())
	}
}
