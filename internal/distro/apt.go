package distro

import (
	"regexp"
	"strings"
)

// aptPackages is what Debian and Ubuntu have in common: both install packages with
// apt, and nearly all packages have the same names. Each of the two embeds it and
// adds what is its own.
type aptPackages struct{}

// DefaultPackages makes a box feel like a regular installation instead of a stripped
// container image, with about the same programs as a Fedora box. Every name was
// checked against the package lists of Ubuntu 24.04 and 26.04 and Debian 12 and 13.
func (aptPackages) DefaultPackages() []string {
	return []string{
		// Shell comfort and manual pages.
		"bash-completion", "less", "man-db", "manpages", "manpages-dev", "file", "tree",

		// System tools. apt-utils and whiptail keep apt from printing warnings at
		// every installation. software-properties-common (add-apt-repository) is
		// left out on purpose: it brings the service PackageKit, which apt calls
		// after every command. PackageKit needs polkit, which may not start in a
		// rootless container, so apt waited, ended with "Error: Timeout was
		// reached", and systemd called the box "degraded".
		"procps", "psmisc", "patch", "htop", "lsof", "strace", "time", "bc", "pciutils",
		"apt-utils", "whiptail",

		// Archives.
		"bzip2", "xz-utils", "zip", "unzip", "zstd",

		// Network.
		"curl", "wget", "rsync", "openssh-client", "ca-certificates", "gnupg",
		"iproute2", "iputils-ping", "bind9-dnsutils", "hostname", "netcat-openbsd", "traceroute",

		// Editors.
		"vim", "nano",

		// Development basics. Language toolchains are left to the user.
		"git", "build-essential", "python3", "python3-pip", "python3-venv",
		"jq", "ripgrep", "fd-find", "fzf", "tmux",
	}
}

func (aptPackages) RequiredPackages(features Features) []string {
	// sudo and passwd are needed to create the box user and let it become root.
	packages := []string{"sudo", "passwd"}

	if features.Systemd {
		// systemd comes in parts: systemd-sysv has /sbin/init, the other
		// two start the service manager and the session bus of the box user.
		packages = append(packages, "systemd", "systemd-sysv", "libpam-systemd", "dbus-user-session")
	}
	if features.Display {
		// Without fonts, graphical programs show empty boxes instead of text.
		// xdg-utils lets programs open links and files with the right program.
		packages = append(packages, "fonts-dejavu-core", "fonts-noto-color-emoji", "xdg-utils")
	}
	if features.GPU {
		// The user-space half of the open-source GPU drivers. NVIDIA's proprietary
		// libraries are not installed here; podman injects them from the host.
		packages = append(packages, "libgl1", "libegl1", "libgl1-mesa-dri", "mesa-vulkan-drivers", "libvulkan1")
	}
	return packages
}

// SystemAccountNames lists the accounts of the images and the ones that the packages
// aibox installs add.
func (aptPackages) SystemAccountNames() []string {
	return []string{
		"adm", "audio", "backup", "bin", "cdrom", "clock", "crontab", "daemon", "dialout", "dip",
		"disk", "fax", "floppy", "games", "input", "irc", "kmem", "kvm", "list", "lp", "mail",
		"man", "messagebus", "netdev", "news", "nobody", "nogroup", "operator", "plugdev",
		"polkitd", "proxy", "render", "sasl", "sgx", "shadow", "src", "staff", "sudo", "sync",
		"sys", "tape", "tty", "users", "utmp", "uucp", "video", "voice", "www-data",
	}
}

const (
	// aptPrepare keeps the installers of packages from asking questions, which
	// nobody could answer during a build, and fetches the list of packages, which
	// the image does not have.
	aptPrepare = "export DEBIAN_FRONTEND=noninteractive && apt-get update"

	// aptCleanup also removes the list of packages again. It is out of date after
	// a few days, and apt would then try to download versions that are gone.
	aptCleanup = "apt-get clean && rm -rf /var/lib/apt/lists/*"
)

// InstallCommand leaves out the packages that others only recommend. Among them is
// systemd-resolved, which replaces the file with the name servers that podman gives
// the box and cannot run in a rootless container.
func (aptPackages) InstallCommand() string {
	return aptPrepare + " && apt-get install -y --no-install-recommends"
}

func (aptPackages) CleanupCommand() string { return aptCleanup }

// aptMissingPackage matches apt's two messages for a package that cannot be had:
// "E: Unable to locate package claude" for a name that nobody knows, and "E: Package
// 'dnsutils' has no installation candidate" for one that other packages only mention.
var aptMissingPackage = regexp.MustCompile(
	`^E: (?:Unable to locate package (\S+)|Package '([^']+)' has no installation candidate)$`)

// MissingPackage recognises apt's messages for a package that does not exist.
func (aptPackages) MissingPackage(outputLine string) (string, bool) {
	match := aptMissingPackage.FindStringSubmatch(strings.TrimSpace(outputLine))
	if match == nil {
		return "", false
	}
	return match[1] + match[2], true
}

// The finishing steps that both need.

var allowServicesToStart = SetupStep{
	Reason: "The image forbids services to start when their package is installed. Removing\n" +
		"that rule lets a service that you install in the box later, such as a database,\n" +
		"start by itself as on a normal installation. The packages above were installed\n" +
		"with the rule in place, so that building the box starts nothing.",
	Command: "rm -f /usr/sbin/policy-rc.d",
}

var readShellProfile = SetupStep{
	Reason: "Only login shells read the folder /etc/profile.d, and the .bashrc that every\n" +
		"new user gets sets a prompt of its own afterwards. With this line at their end,\n" +
		"all shells read the script of aibox that is written further below.",
	Command: "for file in /etc/bash.bashrc /etc/skel/.bashrc /root/.bashrc; do echo '" +
		"if [ -r " + ShellProfileFile + " ]; then . " + ShellProfileFile + "; fi' >> \"$file\"; done",
}

var setLanguage = SetupStep{
	Reason: "The image sets no language, and programs then show only English letters\n" +
		"correctly. C.UTF-8 is English with the letters of all languages.",
	Command: `echo 'export LANG="${LANG:-C.UTF-8}"' > /etc/profile.d/language.sh`,
}
