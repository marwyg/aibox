package distro

// Ubuntu is the Ubuntu Linux distribution.
type Ubuntu struct{ aptPackages }

func (Ubuntu) Name() string { return "ubuntu" }

// DefaultRelease is "latest", which stands for the newest release with long-term
// support, not for the newest release of all.
func (Ubuntu) DefaultRelease() string { return "latest" }

func (Ubuntu) BaseImage(release string) string {
	return "docker.io/library/ubuntu:" + release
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
		allowServicesToStart,
		readShellProfile,
		setLanguage,
		{
			Reason: "Ubuntu installs games and some other programs, such as cowsay, in folders of\n" +
				"their own. A login puts these on PATH, but entering a box with podman is not a\n" +
				"login.",
			Command: `echo 'case ":$PATH:" in *:/usr/games:*) ;; *) export PATH="$PATH:/usr/games:/usr/local/games" ;; esac'` +
				" > /etc/profile.d/games.sh",
		},
	}
}
