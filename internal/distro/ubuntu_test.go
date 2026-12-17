package distro

import (
	"slices"
	"strings"
	"testing"
)

func TestUbuntuRecognisesAPackageThatDoesNotExist(t *testing.T) {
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
		got, isMissing := Ubuntu{}.MissingPackage(line)
		if got != want || isMissing != (want != "") {
			t.Errorf("MissingPackage(%q) = %q, %v; want %q", line, got, isMissing, want)
		}
	}
}

func TestUbuntuBaseImage(t *testing.T) {
	if got, want := (Ubuntu{}).BaseImage("24.04"), "docker.io/library/ubuntu:24.04"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestUbuntuRequiredPackages(t *testing.T) {
	// Without the last two, systemd never creates /run/user/<id> for the box user.
	withSystemd := Ubuntu{}.RequiredPackages(Features{Systemd: true})
	if want := []string{"sudo", "passwd", "systemd", "systemd-sysv", "libpam-systemd", "dbus-user-session"}; !slices.Equal(withSystemd, want) {
		t.Errorf("got  %v\nwant %v", withSystemd, want)
	}
	if got := (Ubuntu{}).RequiredPackages(Features{}); !slices.Equal(got, []string{"sudo", "passwd"}) {
		t.Errorf("without any feature: got %v", got)
	}
}

// PackageKit cannot start in a box, and apt waits for it at every command.
func TestUbuntuDoesNotInstallWhatBringsPackageKit(t *testing.T) {
	installed := append(Ubuntu{}.DefaultPackages(), Ubuntu{}.RequiredPackages(Features{Systemd: true, Display: true, GPU: true})...)
	for _, name := range []string{"software-properties-common", "packagekit"} {
		if slices.Contains(installed, name) {
			t.Errorf("%q must not be installed", name)
		}
	}
}

// A build has no keyboard: a question from a package would stop it forever.
func TestUbuntuNeverLetsAptAsk(t *testing.T) {
	commands := []string{Ubuntu{}.InstallCommand()}
	for _, setupStep := range (Ubuntu{}).SetupSteps() {
		commands = append(commands, setupStep.Command)
	}
	for _, command := range commands {
		if strings.Contains(command, "apt-get install") &&
			(!strings.HasPrefix(command, "export DEBIAN_FRONTEND=noninteractive && ") || !strings.Contains(command, "install -y")) {
			t.Errorf("this command may ask a question: %s", command)
		}
	}
}
