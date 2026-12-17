package distro

import (
	"regexp"
	"strings"
)

// Ubuntu is the Ubuntu Linux distribution.
type Ubuntu struct{}

func (Ubuntu) Name() string { return "ubuntu" }

// DefaultRelease is "latest", which stands for the newest release with long-term
// support, not for the newest release of all.
func (Ubuntu) DefaultRelease() string { return "latest" }

func (Ubuntu) BaseImage(release string) string {
	return "docker.io/library/ubuntu:" + release
}

// DefaultPackages makes a box feel like a regular Ubuntu installation instead of a
// stripped container image, with about the same programs as a Fedora box. Every
// name was checked against the package lists of Ubuntu 24.04 and 26.04.
func (Ubuntu) DefaultPackages() []string {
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

func (Ubuntu) RequiredPackages(features Features) []string {
	// sudo and passwd are needed to create the box user and let it become root.
	packages := []string{"sudo", "passwd"}

	if features.Systemd {
		// Ubuntu splits systemd into parts: systemd-sysv has /sbin/init, the other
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

// SystemAccountNames lists the accounts of the Ubuntu image and the ones that the
// packages aibox installs add.
func (Ubuntu) SystemAccountNames() []string {
	return []string{
		"adm", "audio", "backup", "bin", "cdrom", "clock", "crontab", "daemon", "dialout", "dip",
		"disk", "fax", "floppy", "games", "input", "irc", "kmem", "kvm", "list", "lp", "mail",
		"man", "messagebus", "netdev", "news", "nobody", "nogroup", "operator", "plugdev",
		"polkitd", "proxy", "render", "sasl", "sgx", "shadow", "src", "staff", "sudo", "sync",
		"sys", "tape", "tty", "users", "utmp", "uucp", "video", "voice", "www-data",
	}
}

// SetupSteps runs before the packages are installed because it changes how apt
// installs them. The user of the image is removed here as well, before a package
// can add files that belong to it.
func (Ubuntu) SetupSteps() []SetupStep {
	return []SetupStep{
		{
			Reason: "The Ubuntu image has a user named ubuntu, with the numeric id that the first user\n" +
				"of a computer gets. You probably have that id too, and the box user needs it.",
			Command: "if id ubuntu >/dev/null 2>&1; then userdel --remove ubuntu; fi",
		},
		{
			Reason: "The Ubuntu image leaves out documentation and replaces the command man with a\n" +
				"notice. Removing both makes manual pages available for every package installed\n" +
				"from here on.",
			Command: "rm -f /etc/dpkg/dpkg.cfg.d/excludes" +
				` && if [ "$(dpkg-divert --truename /usr/bin/man)" = /usr/bin/man.REAL ]; then` +
				" rm -f /usr/bin/man && dpkg-divert --quiet --remove --rename /usr/bin/man; fi",
		},
		{
			Reason: "The packages that are already in the image (such as coreutils and bash) were\n" +
				"installed without their manual pages. They are updated first and then installed\n" +
				"again, this time with their manual pages. Updating first also brings the fixes\n" +
				"that were released after the image was made.",
			Command: aptPrepare + " && apt-get upgrade -y" +
				" && apt-get install -y --reinstall $(dpkg-query --show --showformat='${binary:Package} ')" +
				" && " + aptCleanup,
		},
	}
}

func (Ubuntu) FinishingSteps() []SetupStep {
	return []SetupStep{
		{
			Reason: "The Ubuntu image forbids services to start when their package is installed.\n" +
				"Removing that rule lets a service that you install in the box later, such as a\n" +
				"database, start by itself as on a normal Ubuntu. The packages above were installed\n" +
				"with the rule in place, so that building the box starts nothing.",
			Command: "rm -f /usr/sbin/policy-rc.d",
		},
		{
			Reason: "Only login shells of Ubuntu read the folder /etc/profile.d, and the .bashrc that\n" +
				"every new user gets sets a prompt of its own afterwards. With this line at their\n" +
				"end, all shells read the script of aibox that is written further below.",
			Command: "for file in /etc/bash.bashrc /etc/skel/.bashrc /root/.bashrc; do echo '" +
				"if [ -r " + ShellProfileFile + " ]; then . " + ShellProfileFile + "; fi' >> \"$file\"; done",
		},
		{
			Reason: "Ubuntu installs games and some other programs, such as cowsay, in folders of\n" +
				"their own. A login puts these on PATH, but entering a box with podman is not a\n" +
				"login.",
			Command: `echo 'case ":$PATH:" in *:/usr/games:*) ;; *) export PATH="$PATH:/usr/games:/usr/local/games" ;; esac'` +
				" > /etc/profile.d/games.sh",
		},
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
func (Ubuntu) InstallCommand() string {
	return aptPrepare + " && apt-get install -y --no-install-recommends"
}

func (Ubuntu) CleanupCommand() string { return aptCleanup }

// aptMissingPackage matches apt's two messages for a package that cannot be had:
// "E: Unable to locate package claude" for a name that nobody knows, and "E: Package
// 'dnsutils' has no installation candidate" for one that other packages only mention.
var aptMissingPackage = regexp.MustCompile(
	`^E: (?:Unable to locate package (\S+)|Package '([^']+)' has no installation candidate)$`)

// MissingPackage recognises apt's messages for a package that does not exist.
func (Ubuntu) MissingPackage(outputLine string) (string, bool) {
	match := aptMissingPackage.FindStringSubmatch(strings.TrimSpace(outputLine))
	if match == nil {
		return "", false
	}
	return match[1] + match[2], true
}
