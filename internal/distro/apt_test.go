package distro

import (
	"slices"
	"strings"
	"testing"
)

func TestAptRecognisesAPackageThatDoesNotExist(t *testing.T) {
	cases := map[string]string{
		"E: Unable to locate package claude":                     "claude",
		"E: Package 'dnsutils' has no installation candidate":    "dnsutils",
		"  E: Unable to locate package foo-bar ":                 "foo-bar",
		"E: Unable to locate package ":                           "",
		"Package dnsutils is not available, but is referred to":  "",
		"curl is already the newest version (8.18.0-1ubuntu2).":  "",
		"E: Unable to acquire the dpkg frontend lock, try again": "",
	}
	for line, want := range cases {
		got, isMissing := aptPackages{}.MissingPackage(line)
		if got != want || isMissing != (want != "") {
			t.Errorf("MissingPackage(%q) = %q, %v; want %q", line, got, isMissing, want)
		}
	}
}

func TestBaseImagesOfUbuntuAndDebian(t *testing.T) {
	if got, want := (Ubuntu{}).BaseImage("24.04"), "docker.io/library/ubuntu:24.04"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := (Debian{}).BaseImage("12"), "docker.io/library/debian:12"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAptRequiredPackages(t *testing.T) {
	// Without the last two, systemd never creates /run/user/<id> for the box user.
	withSystemd := aptPackages{}.RequiredPackages(Features{Systemd: true})
	if want := []string{"sudo", "passwd", "systemd", "systemd-sysv", "libpam-systemd", "dbus-user-session"}; !slices.Equal(withSystemd, want) {
		t.Errorf("got  %v\nwant %v", withSystemd, want)
	}
	if got := (aptPackages{}).RequiredPackages(Features{}); !slices.Equal(got, []string{"sudo", "passwd"}) {
		t.Errorf("without any feature: got %v", got)
	}
}

// PackageKit cannot start in a box, and apt waits for it at every command.
func TestAptDoesNotInstallWhatBringsPackageKit(t *testing.T) {
	installed := append(aptPackages{}.DefaultPackages(), aptPackages{}.RequiredPackages(Features{Systemd: true, Display: true, GPU: true})...)
	for _, name := range []string{"software-properties-common", "packagekit"} {
		if slices.Contains(installed, name) {
			t.Errorf("%q must not be installed", name)
		}
	}
}

// A build has no keyboard: a question from a package would stop it forever.
func TestABuildNeverLetsAptAsk(t *testing.T) {
	commands := []string{aptPackages{}.InstallCommand()}
	for _, setupStep := range append(Ubuntu{}.SetupSteps(), Debian{}.SetupSteps()...) {
		commands = append(commands, setupStep.Command)
	}
	for _, command := range commands {
		for _, changesPackages := range []string{"apt-get install", "apt-get upgrade"} {
			if strings.Contains(command, changesPackages) &&
				(!strings.HasPrefix(command, "export DEBIAN_FRONTEND=noninteractive && ") || !strings.Contains(command, changesPackages+" -y")) {
				t.Errorf("this command may ask a question: %s", command)
			}
		}
	}
}

// The image of neither sets a language. The one of Ubuntu has a script that looks as
// if it did, but it only replaces a language that does not exist.
func TestUbuntuAndDebianSetALanguageWithAllLetters(t *testing.T) {
	for _, distribution := range []Distro{Ubuntu{}, Debian{}} {
		if !slices.Contains(distribution.FinishingSteps(), setLanguage) {
			t.Errorf("%s: no step sets the language", distribution.Name())
		}
	}
}
