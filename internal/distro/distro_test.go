package distro

import (
	"slices"
	"strings"
	"testing"
)

func TestFind(t *testing.T) {
	tests := []struct {
		name      string
		search    string
		wantKnown bool
	}{
		{"finds fedora", "fedora", true},
		{"finds ubuntu", "ubuntu", true},
		{"finds debian", "debian", true},
		{"does not find an unsupported distribution", "templeos", false},
		{"does not find the empty name", "", false},
		{"is case-sensitive, like the names in box.toml", "Fedora", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			distribution, known := Find(test.search)

			if known != test.wantKnown {
				t.Fatalf("Find(%q) reported known=%v, want %v", test.search, known, test.wantKnown)
			}
			if known && distribution.Name() != test.search {
				t.Errorf("Find(%q) returned the distribution %q", test.search, distribution.Name())
			}
			if !known && distribution != nil {
				t.Errorf("Find(%q) returned %v together with known=false, want nil", test.search, distribution)
			}
		})
	}
}

func TestDefaultIsFedora(t *testing.T) {
	if got := Default().Name(); got != "fedora" {
		t.Errorf("the default distribution is %q, want \"fedora\"", got)
	}
}

func TestEveryDistributionCanBeFoundByItsName(t *testing.T) {
	for _, distribution := range All() {
		found, known := Find(distribution.Name())
		if !known || found.Name() != distribution.Name() {
			t.Errorf("Find(%q) does not return the distribution of that name", distribution.Name())
		}
	}
}

func TestFedoraBaseImage(t *testing.T) {
	tests := []struct {
		name    string
		release string
		want    string
	}{
		{"uses the default release", Fedora{}.DefaultRelease(), "registry.fedoraproject.org/fedora:latest"},
		{"uses a numbered release", "43", "registry.fedoraproject.org/fedora:43"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := (Fedora{}).BaseImage(test.release); got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
}

func TestFedoraRequiredPackages(t *testing.T) {
	tests := []struct {
		name     string
		features Features
		want     []string
	}{
		{
			"needs only the tools for the box user when no feature is on",
			Features{},
			[]string{"sudo", "shadow-utils"},
		},
		{
			"adds systemd for boxes that boot it",
			Features{Systemd: true},
			[]string{"sudo", "shadow-utils", "systemd"},
		},
		{
			"adds fonts and xdg-utils for boxes that open windows",
			Features{Display: true},
			[]string{"sudo", "shadow-utils", "default-fonts-core-sans", "default-fonts-core-mono",
				"google-noto-color-emoji-fonts", "xdg-utils"},
		},
		{
			"adds the open-source GPU drivers for boxes with a GPU",
			Features{GPU: true},
			[]string{"sudo", "shadow-utils", "mesa-dri-drivers", "mesa-vulkan-drivers", "vulkan-loader"},
		},
		{
			"adds everything when every feature is on",
			Features{Systemd: true, Display: true, GPU: true},
			[]string{"sudo", "shadow-utils", "systemd", "default-fonts-core-sans", "default-fonts-core-mono",
				"google-noto-color-emoji-fonts", "xdg-utils", "mesa-dri-drivers", "mesa-vulkan-drivers",
				"vulkan-loader"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := Fedora{}.RequiredPackages(test.features)
			if !slices.Equal(got, test.want) {
				t.Errorf("got  %v\nwant %v", got, test.want)
			}
		})
	}
}

func TestDefaultPackagesHaveNoDuplicates(t *testing.T) {
	for _, distribution := range All() {
		seen := map[string]bool{}
		for _, name := range distribution.DefaultPackages() {
			if seen[name] {
				t.Errorf("%s lists the default package %q more than once", distribution.Name(), name)
			}
			seen[name] = true
		}
	}
}

// The wizard shows the required packages separately from the default ones. A
// package in both lists would look removable although it is not.
func TestDefaultPackagesDoNotRepeatRequiredPackages(t *testing.T) {
	everyFeature := Features{Systemd: true, Display: true, GPU: true}

	for _, distribution := range All() {
		defaultPackages := distribution.DefaultPackages()
		for _, name := range distribution.RequiredPackages(everyFeature) {
			if slices.Contains(defaultPackages, name) {
				t.Errorf("%s lists %q as a default package and as a required package", distribution.Name(), name)
			}
		}
	}
}

// The wizard lets the user edit the list it gets. That must not change what the
// next caller gets.
func TestDefaultPackagesReturnsAFreshList(t *testing.T) {
	for _, distribution := range All() {
		first := distribution.DefaultPackages()
		original := first[0]
		first[0] = "changed-by-the-caller"

		if got := distribution.DefaultPackages()[0]; got != original {
			t.Errorf("%s: changing the returned list changed the defaults: got %q, want %q",
				distribution.Name(), got, original)
		}
	}
}

// Setup steps are written into the Containerfile: the reason as a comment, the
// command after RUN. Both must be filled in, and a command must stay on one line
// because the Containerfile ends an instruction at the end of the line.
func TestSetupStepsAreComplete(t *testing.T) {
	for _, distribution := range All() {
		for _, setupStep := range append(distribution.SetupSteps(), distribution.FinishingSteps()...) {
			if strings.TrimSpace(setupStep.Reason) == "" {
				t.Errorf("%s: the setup step %q has no reason", distribution.Name(), setupStep.Command)
			}
			if strings.TrimSpace(setupStep.Command) == "" {
				t.Errorf("%s: a setup step has no command (reason: %q)", distribution.Name(), setupStep.Reason)
			}
			if strings.Contains(setupStep.Command, "\n") {
				t.Errorf("%s: the setup step %q spans several lines", distribution.Name(), setupStep.Command)
			}
		}
	}
}

func TestFedoraInstallAndCleanupCommands(t *testing.T) {
	if got, want := (Fedora{}).InstallCommand(), "dnf install -y"; got != want {
		t.Errorf("InstallCommand: got %q, want %q", got, want)
	}
	if got, want := (Fedora{}).CleanupCommand(), "dnf clean all"; got != want {
		t.Errorf("CleanupCommand: got %q, want %q", got, want)
	}
}
