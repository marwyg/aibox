// Package distro holds what aibox knows about each Linux distribution a box can be
// based on: which image to start from, how packages are installed, and which
// packages make the box feel like a normal installation.
//
// To support another distribution, add a file next to fedora.go that implements
// Distro and add it to the list in All.
package distro

// Distro describes one Linux distribution.
type Distro interface {
	// Name is the identifier stored in box.toml, for example "fedora".
	Name() string

	// DefaultRelease is the release used when the user does not choose one.
	DefaultRelease() string

	// BaseImage returns the container image a box of this release starts from.
	BaseImage(release string) string

	// DefaultPackages is the starting list of packages shown in the wizard. The
	// user can add to it and remove from it.
	DefaultPackages() []string

	// RequiredPackages returns the packages aibox itself depends on for the given
	// features. They are installed in addition to the user's list and cannot be
	// removed in the wizard.
	RequiredPackages(features Features) []string

	// SystemAccountNames lists users and groups that exist in a freshly installed
	// system. Creating the box user, or its group of the same name, under one of
	// these names would fail while the box image is built.
	SystemAccountNames() []string

	// SetupSteps returns the shell commands that prepare the image before packages
	// are installed, for example enabling the installation of manual pages.
	SetupSteps() []SetupStep

	// FinishingSteps returns the shell commands that are run after the packages are
	// installed and before the box user is created.
	FinishingSteps() []SetupStep

	// InstallCommand returns the beginning of the shell command that installs
	// packages, for example "dnf install -y". The package names are written
	// after it. The Containerfile puts each name on its own line, which is why
	// this is not a function that returns the finished command.
	InstallCommand() string

	// CleanupCommand returns the shell command that removes what the package
	// manager downloaded, so that it does not stay in the image.
	CleanupCommand() string

	// MissingPackage reads one line that the package manager printed during a
	// build. When the line says that a package does not exist, it returns the
	// name of that package.
	MissingPackage(outputLine string) (packageName string, isMissing bool)
}

// SetupStep is one shell command that changes the image, together with the reason
// for it. The reason is written as a comment above the command in the
// Containerfile, so that users can see why their box is built this way.
type SetupStep struct {
	// Reason is one or more full sentences. It may span several lines.
	Reason string

	// Command is run by the shell as root while the image is built.
	Command string
}

// ShellProfileFile is where package containerfile puts the script that every shell
// of a box reads. A distribution whose shells do not read this folder by themselves
// points them to it in its SetupSteps.
const ShellProfileFile = "/etc/profile.d/aibox.sh"

// Features lists the box features that need extra packages.
type Features struct {
	Systemd bool // the box boots systemd
	Display bool // programs in the box may open windows on the host desktop
	GPU     bool // the host GPU is available in the box
}

// All returns every supported distribution. The first one is the default.
func All() []Distro {
	return []Distro{Fedora{}, Ubuntu{}, Debian{}}
}

// Find returns the distribution with the given name.
func Find(name string) (Distro, bool) {
	for _, distribution := range All() {
		if distribution.Name() == name {
			return distribution, true
		}
	}
	return nil, false
}

// Default returns the distribution used when the user does not choose one.
func Default() Distro {
	return All()[0]
}
