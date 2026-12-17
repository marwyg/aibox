package box

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/marwyg/aibox/internal/distro"
	"github.com/marwyg/aibox/internal/host"
)

// Store reads and writes aibox's files on the host:
//
//	<ConfigDirectory>/defaults.toml            the user's defaults for new boxes
//	<ConfigDirectory>/agents.toml              the user's changes to the AI agents (optional)
//	<DataDirectory>/boxes/<name>/box.toml      the settings of one box
//	<DataDirectory>/boxes/<name>/Containerfile the Containerfile generated for it
//	<DataDirectory>/boxes/<name>/build.log     everything podman printed while building it
//	<DataDirectory>/aibox.log                  the activity log (see package activitylog)
//	<DataDirectory>/devices/nvidia*.json       the NVIDIA graphics card as boxes get it
type Store struct {
	ConfigDirectory string
	DataDirectory   string
}

// StoreFor returns the store at the standard locations: ~/.config/aibox and
// ~/.local/share/aibox, or the places XDG_CONFIG_HOME and XDG_DATA_HOME point to.
// getenv is normally os.Getenv; tests pass their own.
func StoreFor(homeDirectory string, getenv func(string) string) Store {
	configHome := getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		configHome = filepath.Join(homeDirectory, ".config")
	}
	dataHome := getenv("XDG_DATA_HOME")
	if dataHome == "" {
		dataHome = filepath.Join(homeDirectory, ".local", "share")
	}
	return Store{
		ConfigDirectory: filepath.Join(configHome, "aibox"),
		DataDirectory:   filepath.Join(dataHome, "aibox"),
	}
}

// DefaultsPath is the path of the file that holds the user's defaults.
func (store Store) DefaultsPath() string {
	return filepath.Join(store.ConfigDirectory, "defaults.toml")
}

// BoxDirectory is the directory that holds the files of one box. It is also the
// build context when the box image is built.
func (store Store) BoxDirectory(name string) string {
	return filepath.Join(store.DataDirectory, "boxes", name)
}

// BoxSettingsPath is the path of the box.toml of one box, the file that holds its settings.
func (store Store) BoxSettingsPath(name string) string {
	return filepath.Join(store.BoxDirectory(name), "box.toml")
}

// ContainerfilePath is the path of the generated Containerfile of one box.
func (store Store) ContainerfilePath(name string) string {
	return filepath.Join(store.BoxDirectory(name), "Containerfile")
}

// AgentsPath is the file in which the user can change or add AI agents.
func (store Store) AgentsPath() string {
	return filepath.Join(store.ConfigDirectory, "agents.toml")
}

// ActivityLogPath is the file in which aibox records what it does.
func (store Store) ActivityLogPath() string {
	return filepath.Join(store.DataDirectory, "aibox.log")
}

// DeviceDescriptionDirectory is the folder from which podman takes the
// descriptions of devices for boxes, such as the NVIDIA graphics card, instead of
// the folders /etc/cdi and /var/run/cdi of the host (see podman.Client).
func (store Store) DeviceDescriptionDirectory() string {
	return filepath.Join(store.DataDirectory, "devices")
}

// DeviceDescriptionPath is the path of one file in DeviceDescriptionDirectory.
func (store Store) DeviceDescriptionPath(fileName string) string {
	return filepath.Join(store.DeviceDescriptionDirectory(), fileName)
}

// BuildLogPath is the path of the file that holds podman's whole output from the
// last build of one box.
func (store Store) BuildLogPath(name string) string {
	return filepath.Join(store.BoxDirectory(name), "build.log")
}

// SaveDefaults writes the user's defaults.
func (store Store) SaveDefaults(defaults Box) error {
	if err := writeTOML(store.DefaultsPath(), defaults); err != nil {
		return fmt.Errorf("saving your defaults: %w", err)
	}
	return nil
}

// LoadDefaults reads the user's defaults. found is false when the user has not
// run the setup yet.
//
// Defaults that were saved before the memory limit existed do not mention it. The
// user never decided against a limit, so they get the recommended one. Someone who
// chose "no limit" has a 0 in the file.
func (store Store) LoadDefaults(hostFacts host.Host) (defaults Box, found bool, err error) {
	defaults.MemoryLimitGB = RecommendedMemoryLimitGB(hostFacts)
	_, err = toml.DecodeFile(store.DefaultsPath(), &defaults)
	if errors.Is(err, fs.ErrNotExist) {
		return Box{}, false, nil
	}
	if err != nil {
		return Box{}, false, fmt.Errorf("reading your defaults from %q: %w", store.DefaultsPath(), err)
	}
	return defaults, true, nil
}

// SaveBox writes the settings of a box.
func (store Store) SaveBox(boxToSave Box) error {
	if err := ValidateName(boxToSave.Name); err != nil {
		// A name like "../x" must never be turned into a path.
		return err
	}
	if err := writeTOML(store.BoxSettingsPath(boxToSave.Name), boxToSave); err != nil {
		return fmt.Errorf("saving box %q: %w", boxToSave.Name, err)
	}
	return nil
}

// SaveDeviceDescription writes a description of devices for boxes, such as the
// NVIDIA graphics card as boxes get it (see container.NvidiaDescriptions), into
// DeviceDescriptionDirectory. Podman may read the file at any moment, to start
// another box; writeFile replaces it in one step, so podman never reads half of it.
func (store Store) SaveDeviceDescription(fileName string, description []byte) error {
	if err := writeFile(store.DeviceDescriptionPath(fileName), description); err != nil {
		return fmt.Errorf("saving the description of devices %q: %w", fileName, err)
	}
	return nil
}

// SaveContainerfile writes the generated Containerfile of a box, so that the user
// can read exactly what the box image is built from.
func (store Store) SaveContainerfile(name, content string) error {
	if err := ValidateName(name); err != nil {
		return err
	}
	if err := writeFile(store.ContainerfilePath(name), []byte(content)); err != nil {
		return fmt.Errorf("saving the Containerfile of box %q: %w", name, err)
	}
	return nil
}

// BoxExists reports whether a box with this name has been saved.
func (store Store) BoxExists(name string) bool {
	if ValidateName(name) != nil {
		return false
	}
	_, err := os.Stat(store.BoxSettingsPath(name))
	return err == nil
}

// LoadBox reads the settings of a box.
func (store Store) LoadBox(name string) (Box, error) {
	if err := ValidateName(name); err != nil {
		// A name like "../x" must never be turned into a path.
		return Box{}, err
	}
	var savedBox Box
	_, err := toml.DecodeFile(store.BoxSettingsPath(name), &savedBox)
	if errors.Is(err, fs.ErrNotExist) {
		return Box{}, fmt.Errorf("there is no box named %q; run `aibox list` to see your boxes", name)
	}
	if err != nil {
		return Box{}, fmt.Errorf("reading box %q from %q: %w", name, store.BoxSettingsPath(name), err)
	}
	if savedBox.Name != name {
		return Box{}, fmt.Errorf("the file %q describes a box named %q, but it is the settings file of box %q",
			store.BoxSettingsPath(name), savedBox.Name, name)
	}
	return savedBox, nil
}

// ReadSettingsFile reads box settings from a file at any place, for example a
// box.toml copied from another computer. Settings that the file does not mention
// keep their value from startingValues, which is a draft. The result is a draft
// as well (see the package comment): nothing in it has been resolved or checked.
//
// A file that names another distribution than startingValues, but no release or no
// packages, gets the defaults of that distribution for them. The ones in
// startingValues belong to the other distribution and do not exist in this one.
func ReadSettingsFile(path string, startingValues Box) (Box, error) {
	draft := startingValues
	// The decoder writes a list into the memory of the list that is there, which
	// would change startingValues as well.
	draft.Packages = slices.Clone(startingValues.Packages)
	draft.Agents = slices.Clone(startingValues.Agents)
	metadata, err := toml.DecodeFile(path, &draft)
	if err != nil {
		return Box{}, fmt.Errorf("reading box settings from %q: %w", path, err)
	}
	// A misspelled setting would otherwise be dropped without a word, and the box
	// would get the default instead: with "dispaly = \"off\"" a box that opens
	// windows. Nothing has been created yet, so stopping here costs nothing.
	if unknown := quotedKeys(metadata.Undecoded()); unknown != "" {
		return Box{}, fmt.Errorf("the settings file %q contains %s, which aibox does not know; "+
			"check the spelling (docs/MANUAL.md lists every setting)", path, unknown)
	}
	distribution, known := distro.Find(draft.Distribution)
	if known && startingValues.Distribution != "" {
		changedDraft := startingValues
		changedDraft.ChangeDistribution(distribution)
		if !metadata.IsDefined("release") {
			draft.Release = changedDraft.Release
		}
		if !metadata.IsDefined("packages") {
			draft.Packages = changedDraft.Packages
		}
	}
	return draft, nil
}

// UnknownSettings returns the names in a saved settings file (a box.toml or the
// defaults) that are no settings of aibox, in quotes and separated by commas. It
// returns "" when there are none or when the file cannot be read.
//
// Such a name is usually a misspelled setting in a file that was changed by hand.
// Reading the file does not fail because of it: the file may also come from a
// newer aibox, and an existing box must stay usable. The caller tells the user.
func UnknownSettings(path string) string {
	var settings Box
	metadata, err := toml.DecodeFile(path, &settings)
	if err != nil {
		return ""
	}
	return quotedKeys(metadata.Undecoded())
}

func quotedKeys(keys []toml.Key) string {
	quoted := make([]string, 0, len(keys))
	for _, key := range keys {
		quoted = append(quoted, strconv.Quote(key.String()))
	}
	return strings.Join(quoted, ", ")
}

// LoadAllBoxes reads every saved box, sorted by name. A box whose file cannot be
// read does not stop the others from loading: it is left out and described in
// loadErrors, so that one damaged file never locks the user out of all boxes.
func (store Store) LoadAllBoxes() (boxes []Box, loadErrors []error) {
	entries, err := os.ReadDir(filepath.Join(store.DataDirectory, "boxes"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []error{fmt.Errorf("listing boxes: %w", err)}
	}

	for _, entry := range entries {
		// Other folders, such as a backup copy named "webshop.old", are not boxes.
		if !entry.IsDir() || !store.BoxExists(entry.Name()) {
			continue
		}
		savedBox, err := store.LoadBox(entry.Name())
		if err != nil {
			loadErrors = append(loadErrors, err)
			continue
		}
		boxes = append(boxes, savedBox)
	}
	sort.Slice(boxes, func(i, j int) bool { return boxes[i].Name < boxes[j].Name })
	return boxes, loadErrors
}

// DeleteBox removes the saved files of a box. It does not touch the shared folder
// or any podman object.
func (store Store) DeleteBox(name string) error {
	if err := ValidateName(name); err != nil {
		// Guards against removing the wrong directory through a name like "..".
		return err
	}
	if err := os.RemoveAll(store.BoxDirectory(name)); err != nil {
		return fmt.Errorf("deleting the files of box %q: %w", name, err)
	}
	return nil
}

// writeTOML saves the settings of a box. The packages are written one per line,
// because the list is long and people edit it by hand.
func writeTOML(path string, settings Box) error {
	content, err := toml.Marshal(settings)
	if err != nil {
		return err
	}
	content, err = packagesOnePerLine(content, settings.Packages)
	if err != nil {
		return err
	}
	return writeFile(path, content)
}

// packagesOnePerLine replaces the line "packages = [...]" that the encoder wrote
// with a list that has one package per line.
func packagesOnePerLine(content []byte, packages []string) ([]byte, error) {
	if len(packages) == 0 {
		return content, nil
	}
	list := "packages = [\n"
	for _, name := range packages {
		// Encoding each name on its own quotes it exactly as the encoder would.
		encoded, err := toml.Marshal(map[string]string{"p": name})
		if err != nil {
			return nil, err
		}
		list += "  " + strings.TrimSpace(strings.TrimPrefix(string(encoded), "p = ")) + ",\n"
	}
	list += "]"

	lines := strings.Split(string(content), "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "packages = [") {
			lines[i] = list
			return []byte(strings.Join(lines, "\n")), nil
		}
	}
	return nil, errors.New("writing the settings: the list of packages is missing")
}

// writeFile creates the parent directories and replaces the file in one step, so
// that an interrupted write never leaves a half-written file behind.
func writeFile(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temporaryPath := path + ".tmp"
	if err := os.WriteFile(temporaryPath, content, 0o644); err != nil {
		return err
	}
	return os.Rename(temporaryPath, path)
}
