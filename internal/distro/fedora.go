package distro

import "strings"

// Fedora is the Fedora Linux distribution.
type Fedora struct{}

func (Fedora) Name() string { return "fedora" }

func (Fedora) DefaultRelease() string { return "latest" }

func (Fedora) BaseImage(release string) string {
	return "registry.fedoraproject.org/fedora:" + release
}

// DefaultPackages makes a box feel like a regular Fedora installation instead of a
// stripped container image: an editor, manual pages, network tools, a compiler.
// Every name was checked against the Fedora repositories.
func (Fedora) DefaultPackages() []string {
	return []string{
		// Shell comfort and manual pages.
		"bash-completion", "less", "man-db", "man-pages", "which", "file", "tree",
		"glibc-langpack-en", "ncurses",

		// System tools.
		"util-linux", "procps-ng", "psmisc", "findutils", "diffutils", "patch",
		"htop", "lsof", "strace", "time", "bc", "pciutils", "dnf5-plugins",

		// Archives.
		"tar", "gzip", "bzip2", "xz", "zip", "unzip", "zstd",

		// Network.
		"curl", "wget2-wget", "rsync", "openssh-clients", "ca-certificates", "gnupg2",
		"iproute", "iputils", "bind-utils", "hostname", "nmap-ncat", "traceroute",

		// Editors.
		"vim-enhanced", "nano",

		// Development basics. Language toolchains are left to the user.
		"git", "gcc", "gcc-c++", "make", "python3", "python3-pip",
		"jq", "ripgrep", "fd-find", "fzf", "tmux",
	}
}

func (Fedora) RequiredPackages(features Features) []string {
	// sudo and shadow-utils are needed to create the box user and let it become root.
	packages := []string{"sudo", "shadow-utils"}

	if features.Systemd {
		packages = append(packages, "systemd")
	}
	if features.Display {
		// Without fonts, graphical programs show empty boxes instead of text.
		// xdg-utils lets programs open links and files with the right program.
		packages = append(packages,
			"default-fonts-core-sans", "default-fonts-core-mono",
			"google-noto-color-emoji-fonts", "xdg-utils")
	}
	if features.GPU {
		// The user-space half of the open-source GPU drivers. NVIDIA's proprietary
		// libraries are not installed here; podman injects them from the host.
		packages = append(packages,
			"mesa-dri-drivers", "mesa-vulkan-drivers", "vulkan-loader")
	}
	return packages
}

func (Fedora) SystemAccountNames() []string {
	return []string{
		"adm", "audio", "bin", "cdrom", "clock", "daemon", "dbus", "dialout", "disk",
		"floppy", "ftp", "games", "halt", "input", "kmem", "kvm", "lock", "lp", "mail",
		"man", "mem", "nobody", "operator", "polkitd", "render", "sgx", "shutdown",
		"sync", "sys", "tape", "tss", "tty", "users", "utmp", "video", "wheel",
	}
}

// SetupSteps runs before the packages are installed because it changes how dnf
// installs them.
func (Fedora) SetupSteps() []SetupStep {
	return []SetupStep{
		{
			Reason: "The Fedora image tells dnf to leave out documentation. Removing that setting\n" +
				"makes manual pages available for every package installed from here on.",
			Command: "sed -i '/^tsflags=nodocs/d' /etc/dnf/dnf.conf",
		},
		{
			Reason: "The packages that are already in the image (such as coreutils and bash) were\n" +
				"installed without their manual pages. They are updated first and then installed\n" +
				"again, this time with their manual pages. Updating first also brings the fixes\n" +
				"that were released after the image was made, and it makes sure that every\n" +
				"installed version is still available for reinstalling.",
			Command: "dnf upgrade -y" +
				" && dnf reinstall -y --skip-unavailable $(rpm -qa --queryformat '%{NAME}\\n' | grep -v '^gpg-pubkey$')" +
				" && dnf clean all",
		},
	}
}

func (Fedora) FinishingSteps() []SetupStep { return nil }

func (Fedora) InstallCommand() string { return "dnf install -y" }

func (Fedora) CleanupCommand() string { return "dnf clean all" }

// MissingPackage recognises dnf's message for a package that no repository has,
// for example "No match for argument: claude".
func (Fedora) MissingPackage(outputLine string) (string, bool) {
	name, found := strings.CutPrefix(strings.TrimSpace(outputLine), "No match for argument:")
	name = strings.TrimSpace(name)
	if !found || name == "" {
		return "", false
	}
	return name, true
}
