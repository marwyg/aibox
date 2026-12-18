package distro

// Debian is the Debian Linux distribution.
type Debian struct{ aptPackages }

func (Debian) Name() string { return "debian" }

// DefaultRelease is "latest", which stands for the current stable release.
func (Debian) DefaultRelease() string { return "latest" }

func (Debian) BaseImage(release string) string {
	return "docker.io/library/debian:" + release
}

// SetupSteps is short: unlike the images of Fedora and Ubuntu, the one of Debian has
// its manual pages.
func (Debian) SetupSteps() []SetupStep {
	return []SetupStep{
		{
			Reason: "Update the packages that are already in the image. This brings the fixes that\n" +
				"were released after the image was made.",
			Command: aptPrepare + " && apt-get upgrade -y && " + aptCleanup,
		},
	}
}

func (Debian) FinishingSteps() []SetupStep {
	return []SetupStep{
		allowServicesToStart,
		readShellProfile,
		setLanguage,
	}
}
