package box

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/marwyg/aibox/internal/distro"
	"github.com/marwyg/aibox/internal/host"
)

// Limits for forwarded ports. Ports below 1024 need root on the host. These are
// the limits of what a box.toml may contain; aibox itself picks ports from a
// narrower range (see package ports).
const (
	MaximumPortCount   = 50
	LowestAllowedPort  = 1024
	HighestAllowedPort = 65535
)

// MaximumMemoryLimitGB is far more memory than any host has. It only keeps numbers
// out that podman could not read.
const MaximumMemoryLimitGB = 100_000

// Names end up as hostnames, podman object names, user names and words in shell
// commands inside the Containerfile. These patterns keep them safe for all of that.
var (
	boxNamePattern     = regexp.MustCompile(`^[a-z][a-z0-9-]{0,38}[a-z0-9]$|^[a-z]$`)
	userNamePattern    = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
	releasePattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9.]{0,19}$`)
	packageNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+._-]*$`)

	// One folder directly in the home directory, and not a hidden one: those hold
	// the settings and logins of the programs in the box, which the shared folder
	// would cover up and write to the host instead.
	sharedFolderNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

// ValidateName checks a box name. The name is used as the hostname of the box,
// so it follows hostname rules.
func ValidateName(name string) error {
	if name == "" {
		return errors.New("the box needs a name")
	}
	if !boxNamePattern.MatchString(name) {
		return fmt.Errorf("the name %q is not usable; use lowercase letters, digits and hyphens, "+
			"start with a letter, and use at most 40 characters", name)
	}
	return nil
}

// NameTakenError says that a new box cannot have this name because another box
// has it. The command line and the settings menu both report it with this text.
func NameTakenError(name string) error {
	return fmt.Errorf("a box named %q already exists; choose another name, "+
		"or change that box with `aibox edit %s`", name, name)
}

// Problems lists what is wrong with a resolved box (see Resolve), one message per
// problem. The list is empty when the box can be created.
func Problems(resolvedBox Box, hostFacts host.Host) []string {
	checks := []error{
		ValidateName(resolvedBox.Name),
		validateUser(resolvedBox.User),
		validateSharedFolder(resolvedBox.SharedFolder, hostFacts.HomeDirectories()...),
		validateFirstPort(resolvedBox),
	}
	checks = append(checks, validateCommonSettings(resolvedBox)...)
	return messagesOfFailedChecks(checks)
}

// DefaultsProblems lists what is wrong with a draft that is used as the user's
// defaults, one message per problem. Defaults have no box name, so the user and
// the shared folder are checked the way they would turn out for a box with a
// sample name. That finds a wrong shared folder when the defaults are chosen, not
// later when the first box is created.
func DefaultsProblems(defaults Box, hostFacts host.Host) []string {
	sampleBox := defaults
	sampleBox.Name = "example"
	sampleBox = Resolve(sampleBox, hostFacts)

	checks := []error{
		validateUser(sampleBox.User),
		validateSharedFolder(sampleBox.SharedFolder, hostFacts.HomeDirectories()...),
		validateSharedFolderOfDefaults(defaults.SharedFolder),
	}
	checks = append(checks, validateCommonSettings(defaults)...)
	return messagesOfFailedChecks(checks)
}

// Validate checks a resolved box (see Resolve). It returns nil when the box can be
// created, or an error that lists every problem of Problems, one per line.
func Validate(resolvedBox Box, hostFacts host.Host) error {
	return oneErrorFor(Problems(resolvedBox, hostFacts))
}

// ValidateDefaults checks a draft that is used as the user's defaults. It returns
// nil when the defaults can be saved, or an error that lists every problem of
// DefaultsProblems, one per line.
func ValidateDefaults(defaults Box, hostFacts host.Host) error {
	return oneErrorFor(DefaultsProblems(defaults, hostFacts))
}

// validateCommonSettings checks the settings that mean the same in a draft and in
// a resolved box.
func validateCommonSettings(draftOrBox Box) []error {
	return []error{
		validateDistribution(draftOrBox.Distribution, draftOrBox.Release),
		validatePackages(draftOrBox.Packages),
		validateSharedFolderName(draftOrBox.SharedFolderName),
		validateDisplay(draftOrBox.Display),
		validatePortCount(draftOrBox.PortCount),
		validateMemoryLimit(draftOrBox.MemoryLimitGB),
	}
}

// messagesOfFailedChecks returns the message of every check that found a problem.
// A check that found nothing is nil.
func messagesOfFailedChecks(checks []error) []string {
	var problems []string
	for _, err := range checks {
		if err != nil {
			problems = append(problems, err.Error())
		}
	}
	return problems
}

// oneErrorFor returns an error that lists the problems, one per line, or nil when
// there are none.
func oneErrorFor(problems []string) error {
	if len(problems) == 0 {
		return nil
	}
	return errors.New(strings.Join(problems, "\n"))
}

func validateDistribution(name, release string) error {
	if _, known := distro.Find(name); !known {
		return fmt.Errorf("the distribution %q is not supported", name)
	}
	if !releasePattern.MatchString(release) {
		return fmt.Errorf("the release %q is not usable; use \"latest\" or the number of a release", release)
	}
	return nil
}

func validatePackages(packages []string) error {
	for _, name := range packages {
		if !packageNamePattern.MatchString(name) {
			return fmt.Errorf("%q is not a valid package name", name)
		}
	}
	return nil
}

func validateSharedFolderName(name string) error {
	if name != "" && !sharedFolderNamePattern.MatchString(name) {
		return fmt.Errorf("the name %q for the shared folder in the box is not usable; use one name without "+
			"slashes, such as %q, made of letters, digits, dots, hyphens and underscores, start with a letter "+
			"or a digit, and use at most 64 characters", name, DefaultSharedFolderName)
	}
	return nil
}

func validateDisplay(display Display) error {
	switch display {
	case DisplayOff, DisplayWayland, DisplayWaylandAndX11, DisplayX11:
		return nil
	}
	return fmt.Errorf("the setting %q has the unknown value %q", DisplaySettingTitle, string(display))
}

func validatePortCount(count int) error {
	if count < 0 || count > MaximumPortCount {
		return fmt.Errorf("the number of forwarded ports must be between 0 and %d", MaximumPortCount)
	}
	return nil
}

func validateMemoryLimit(limitGB int) error {
	if limitGB < 0 || limitGB > MaximumMemoryLimitGB {
		return fmt.Errorf("the memory limit must be between 1 and %d GB, or 0 for no limit", MaximumMemoryLimitGB)
	}
	return nil
}

// validateFirstPort checks the port range once ports have been picked. FirstPort
// is 0 before that, which is fine.
func validateFirstPort(resolvedBox Box) error {
	if resolvedBox.FirstPort == 0 {
		return nil
	}
	lastPort := resolvedBox.FirstPort + resolvedBox.PortCount - 1
	if resolvedBox.FirstPort < LowestAllowedPort || lastPort > HighestAllowedPort {
		return fmt.Errorf("the forwarded ports %d-%d must lie between %d and %d",
			resolvedBox.FirstPort, lastPort, LowestAllowedPort, HighestAllowedPort)
	}
	return nil
}

// systemAccountNames are users and groups that exist in a freshly installed
// system. Creating the box user, or its group of the same name, under one of these
// names would fail while the box image is built.
var systemAccountNames = []string{
	"adm", "audio", "bin", "cdrom", "clock", "daemon", "dbus", "dialout", "disk",
	"floppy", "ftp", "games", "halt", "input", "kmem", "kvm", "lock", "lp", "mail",
	"man", "mem", "nobody", "operator", "polkitd", "render", "sgx", "shutdown",
	"sync", "sys", "tape", "tss", "tty", "users", "utmp", "video", "wheel",
}

func validateUser(user string) error {
	if user == "root" {
		return errors.New("the box user cannot be root: the box needs a normal user " +
			"that matches your user on your host computer")
	}
	if !userNamePattern.MatchString(user) {
		return fmt.Errorf("the user name %q is not usable; use lowercase letters, digits, hyphens and underscores, "+
			"start with a letter or an underscore, and use at most 32 characters", user)
	}
	if slices.Contains(systemAccountNames, user) || strings.HasPrefix(user, "systemd-") {
		return fmt.Errorf("the user name %q is already used by the system inside the box; choose another one", user)
	}
	return nil
}

// foldersOfTheSystem must never be shared with a box, and neither must anything
// inside them. They belong to the system, to all users together (/tmp holds the
// sockets of other programs), or to other users (/home). Sharing a folder also
// changes its SELinux label so that containers may use it, and doing that to one
// of these folders can break the host.
var foldersOfTheSystem = []string{
	"/bin", "/boot", "/dev", "/etc", "/home", "/lib", "/lib64", "/opt", "/proc",
	"/root", "/run", "/sbin", "/srv", "/sys", "/sysroot", "/tmp", "/usr", "/var",
}

// validateSharedFolder refuses folders that would expose private data to the box
// or damage the host when their SELinux label is changed. The folder must already
// be at its real location (see Resolve); a path through a symbolic link could
// otherwise look harmless and lead to a private folder.
//
// homeDirectories are the home directories of the user. A folder inside one of
// them is fine unless it is hidden; everywhere else only folders that clearly
// belong to nobody else are accepted.
func validateSharedFolder(folder string, homeDirectories ...string) error {
	if !filepath.IsAbs(folder) {
		return fmt.Errorf("the shared folder %q must be a full path or start with ~, such as %q", folder, "~/aibox/"+NamePlaceholder)
	}
	if strings.Contains(folder, ":") {
		// Podman separates the parts of a mount with colons, so it would misread the path.
		return fmt.Errorf("the shared folder %q contains a colon, which podman cannot handle in a path", folder)
	}
	folder = filepath.Clean(folder)

	if err := validateHomeDirectories(homeDirectories); err != nil {
		return err
	}
	isInsideHome := false
	for _, homeDirectory := range homeDirectories {
		homeDirectory = filepath.Clean(homeDirectory)

		if isSameOrParent(folder, homeDirectory) {
			return fmt.Errorf("the shared folder %q would expose your whole home directory to the box; "+
				"choose a folder inside it, such as %q", folder, "~/aibox/"+NamePlaceholder)
		}
		if isHiddenFolderInHome(folder, homeDirectory) {
			return fmt.Errorf("the shared folder %q is inside a hidden folder of your home directory: "+
				"hidden folders hold private settings and keys; choose a regular folder", folder)
		}
		if isSameOrParent(homeDirectory, folder) {
			isInsideHome = true
		}
	}
	if isInsideHome {
		// A regular folder inside the home directory is fine, even on systems where
		// the home directory itself lies below /var (Fedora Silverblue).
		return nil
	}

	for _, folderOfTheSystem := range foldersOfTheSystem {
		if isSameOrParent(folderOfTheSystem, folder) {
			return fmt.Errorf("the shared folder %q is inside %q, which belongs to the system or to other users; "+
				"choose a folder in your home directory", folder, folderOfTheSystem)
		}
	}
	if filepath.Dir(folder) == "/" {
		// Folders such as /mnt, /media or /data hold many things at once.
		return fmt.Errorf("the shared folder %q is a top-level folder of your host computer; "+
			"choose a folder inside it, such as %q", folder, filepath.Join(folder, NamePlaceholder))
	}
	return nil
}

// validateHomeDirectories makes sure that aibox knows which folder is the home
// directory. Without that, it could not keep the home directory out of a box.
func validateHomeDirectories(homeDirectories []string) error {
	if len(homeDirectories) == 0 {
		return errors.New("aibox could not find out where your home directory is, so it cannot check " +
			"that the shared folder keeps your private files out of the box; set the HOME variable")
	}
	for _, homeDirectory := range homeDirectories {
		if filepath.Clean(homeDirectory) == "/" || !filepath.IsAbs(homeDirectory) {
			return fmt.Errorf("your home directory is %q, so aibox cannot tell your private files from "+
				"the rest of the computer; run aibox as a user with a home directory of its own", homeDirectory)
		}
	}
	return nil
}

// validateSharedFolderOfDefaults makes sure that every new box gets a folder of
// its own. Two boxes that share one folder could overwrite each other's files, and
// deleting one box together with its folder would delete the files of the other.
func validateSharedFolderOfDefaults(folder string) error {
	if !strings.Contains(folder, NamePlaceholder) {
		return fmt.Errorf("the shared folder %q must contain %s, which is replaced by the name of each box, "+
			"so that every box gets its own folder; for example %q", folder, NamePlaceholder, "~/aibox/"+NamePlaceholder)
	}
	return nil
}

// ValidateSharedFolder checks the shared folder of a resolved box on its own,
// without looking at other boxes.
func ValidateSharedFolder(resolvedBox Box, hostFacts host.Host) error {
	return validateSharedFolder(resolvedBox.SharedFolder, hostFacts.HomeDirectories()...)
}

// SharedFolderConflict returns an error when the shared folder of a box is, lies
// inside, or contains the shared folder of another box. Folders that overlap let a
// program in one box change what the other box sees, and deleting one box together
// with its folder would delete files of the other.
//
// savedBoxes may contain the checked box itself; the box of the same name is skipped.
func SharedFolderConflict(resolvedBox Box, savedBoxes []Box) error {
	folder := filepath.Clean(resolvedBox.SharedFolder)
	for _, otherBox := range savedBoxes {
		if otherBox.Name == resolvedBox.Name {
			continue
		}
		otherFolder := filepath.Clean(otherBox.SharedFolder)
		if folder == otherFolder {
			return fmt.Errorf("the folder %q is already the shared folder of box %q: "+
				"every box needs a folder of its own; choose another one", folder, otherBox.Name)
		}
		if isSameOrParent(folder, otherFolder) || isSameOrParent(otherFolder, folder) {
			return fmt.Errorf("the shared folder %q overlaps with %q, the shared folder of box %q: "+
				"every box needs a folder of its own; choose another one", folder, otherFolder, otherBox.Name)
		}
	}
	return nil
}

// isSameOrParent reports whether child is parent itself or lies somewhere below it.
// Both paths must be clean and absolute.
func isSameOrParent(parent, child string) bool {
	if parent == child || parent == "/" {
		return true
	}
	return strings.HasPrefix(child, parent+"/")
}

// isHiddenFolderInHome reports whether folder lies in a dot-folder directly inside
// the home directory, such as ~/.ssh or ~/.config.
func isHiddenFolderInHome(folder, homeDirectory string) bool {
	if !isSameOrParent(homeDirectory, folder) {
		return false
	}
	insideHome := strings.TrimPrefix(folder, homeDirectory+"/")
	return strings.HasPrefix(insideHome, ".")
}
