package podman

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Client offers the podman operations aibox needs, one method each.
type Client struct {
	runner Runner

	// deviceDescriptionDirectory is the only folder from which podman may take
	// descriptions of devices ("CDI specifications") for a box. See
	// deviceDescriptionFlag.
	deviceDescriptionDirectory string
}

// NewClient returns a Client that runs podman through the given runner.
// deviceDescriptionDirectory is aibox's folder of device descriptions
// (box.Store.DeviceDescriptionDirectory).
func NewClient(runner Runner, deviceDescriptionDirectory string) Client {
	return Client{runner: runner, deviceDescriptionDirectory: deviceDescriptionDirectory}
}

// deviceDescriptionFlag makes podman take descriptions of devices from aibox's
// folder only, instead of /etc/cdi and /var/run/cdi. The NVIDIA Container Toolkit
// puts a description of the NVIDIA graphics card there that gives a container
// every device of the card, also the ones that control monitors; aibox writes its
// own descriptions, which give these only to a box that may open windows, and
// this flag makes sure that a box can get no other. Podman reads the descriptions when it starts a container, so the flag is
// needed at every start, not only when the container is created; a box started
// without it by plain `podman start` cannot find its graphics card and does not
// start. Podman accepts this global flag after the command word too.
func (client Client) deviceDescriptionFlag() string {
	return "--cdi-spec-dir=" + client.deviceDescriptionDirectory
}

// Version returns the version of the installed podman, for example "5.8.9". It
// also proves that podman works for this user: the command fails when rootless
// podman is not set up.
func (client Client) Version() (string, error) {
	output, err := client.runner.RunCaptured("version", "--format", "{{.Client.Version}}")
	if err != nil {
		return "", fmt.Errorf("asking podman for its version: %w", err)
	}
	return strings.TrimSpace(output), nil
}

// MinimumMajorVersion is the oldest major version of podman that aibox is made
// for. The documents promise it, and `aibox doctor` checks it. aibox has run on
// podman 5.7, 5.8 and 6.2; older versions of podman 5 are expected to work.
const MinimumMajorVersion = 5

// IsTooOld reports whether a version as podman prints it, for example "4.9.3",
// is older than aibox needs. A version that cannot be read is not called too
// old: aibox does not turn a user away because of a number it does not understand.
func IsTooOld(version string) bool {
	majorText, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(version), "v"), ".")
	major, err := strconv.Atoi(majorText)
	return err == nil && major < MinimumMajorVersion
}

// BuildImage builds the image of a box from its Containerfile. contextDirectory is
// the folder whose files the Containerfile may copy into the image. Podman's
// progress is written to output while it works, because a build can take minutes.
func (client Client) BuildImage(imageName, containerfilePath, contextDirectory string, output io.Writer) error {
	err := client.runner.RunStreamed(output, "build", "--tag", imageName, "--file", containerfilePath, contextDirectory)
	if err != nil {
		return fmt.Errorf("building the image %q: %w", imageName, err)
	}
	return nil
}

// BuildFreshImage builds the image like BuildImage, but repeats every step
// instead of reusing the results of earlier builds. This is what brings updated
// packages into a box.
func (client Client) BuildFreshImage(imageName, containerfilePath, contextDirectory string, output io.Writer) error {
	err := client.runner.RunStreamed(output, "build",
		"--no-cache",   // run every step again, so that packages are installed in their current versions
		"--pull=newer", // fetch the base image again when the registry has a newer one
		"--tag", imageName, "--file", containerfilePath, contextDirectory)
	if err != nil {
		return fmt.Errorf("building the image %q: %w", imageName, err)
	}
	return nil
}

// ImageID returns the id of the image that has this name right now, or "" when
// there is no such image. Building an image under a name that is taken moves the
// name to the new image; the id is how the old one can still be found.
func (client Client) ImageID(name string) (string, error) {
	exists, err := client.ImageExists(name)
	if err != nil || !exists {
		return "", err
	}
	output, err := client.runner.RunCaptured("image", "inspect", "--format", "{{.Id}}", name)
	if err != nil {
		return "", fmt.Errorf("looking up the image %q: %w", name, err)
	}
	return strings.TrimSpace(output), nil
}

// CreateContainer creates a container. flagsAndImage are the flags of
// `podman create` followed by the image name, as container.CreateArguments
// returns them; this package does not look inside them.
func (client Client) CreateContainer(flagsAndImage []string) error {
	// Podman 6.2 does not read the descriptions of devices yet when it creates a
	// container, but an older or newer version might.
	arguments := append([]string{"create", client.deviceDescriptionFlag()}, flagsAndImage...)
	if _, err := client.runner.RunCaptured(arguments...); err != nil {
		return fmt.Errorf("creating the container: %w", err)
	}
	return nil
}

// StartContainer starts a container. Starting a running container changes nothing.
func (client Client) StartContainer(name string) error {
	if _, err := client.runner.RunCaptured("start", client.deviceDescriptionFlag(), name); err != nil {
		return fmt.Errorf("starting the container %q: %w", name, err)
	}
	return nil
}

// WaitForUserSession waits until systemd in a freshly started container has started
// the service manager of the given user, which creates /run/user/<id> and the
// user's session bus. A shell opened before that finds no XDG_RUNTIME_DIR, and
// `systemctl --user` and programs that need the session bus fail in it. The wait
// ends after about 30 seconds; an error then only means that the session is not
// ready yet.
func (client Client) WaitForUserSession(containerName, user string) error {
	if _, err := client.runner.RunCaptured("exec", containerName,
		"sh", "-c", waitForUserSessionScript, "sh", user); err != nil {
		return fmt.Errorf("waiting for the session of user %q in the container %q: %w", user, containerName, err)
	}
	return nil
}

// waitForUserSessionScript checks ten times a second whether the session bus of
// the user named in $1 exists, for at most 30 seconds.
const waitForUserSessionScript = `bus="/run/user/$(id -u "$1")/bus"; tries=0
while [ ! -S "$bus" ]; do
	tries=$((tries + 1)); [ "$tries" -gt 300 ] && exit 1
	sleep 0.1
done`

// CopyXAuthority writes the key of the X server into a running container, at
// the given path, readable by the given user only. The key is passed through
// podman's input, never on a command line, where every user of the computer could
// read it. The file is written under another name first and then renamed, so that
// a program in the box never reads half a key.
func (client Client) CopyXAuthority(containerName, user, pathInContainer string, key []byte) error {
	_, err := client.runner.RunWithInput(key, "exec",
		"--interactive", // podman passes its input on to the command only with this flag
		"--user=root",
		containerName,
		"sh", "-c", copyXAuthorityScript, "sh", user, pathInContainer)
	if err != nil {
		return fmt.Errorf("copying the key of the X server into the container %q: %w", containerName, err)
	}
	return nil
}

// copyXAuthorityScript saves its input as the file $2, owned by the user $1 and
// readable by nobody else.
const copyXAuthorityScript = `mkdir -p "$(dirname "$2")" && umask 077 && cat > "$2.new" && chown "$1:" "$2.new" && mv -f "$2.new" "$2"`

// RunAsUser runs a shell command in a running container as the given user, in a
// login shell in the working directory, so that the command sees the same PATH
// and settings as a shell opened with EnterContainer. What the command prints
// goes to output. It returns an error when the command fails.
func (client Client) RunAsUser(containerName, user, workingDirectory, command string, output io.Writer) error {
	return client.runner.RunStreamed(output, client.asUser(containerName, user, workingDirectory, command)...)
}

// SucceedsAsUser runs a shell command like RunAsUser, quietly, and reports
// whether it succeeded. It is for questions such as "is this program installed?".
func (client Client) SucceedsAsUser(containerName, user, workingDirectory, command string) bool {
	_, err := client.runner.RunCaptured(client.asUser(containerName, user, workingDirectory, command)...)
	return err == nil
}

func (Client) asUser(containerName, user, workingDirectory, command string) []string {
	return []string{"exec", "--user", user, "--workdir", workingDirectory, containerName,
		"/bin/bash", "--login", "-c", command}
}

// StopContainer stops a container. Stopping a stopped container changes nothing.
func (client Client) StopContainer(name string) error {
	if _, err := client.runner.RunCaptured("stop", name); err != nil {
		return fmt.Errorf("stopping the container %q: %w", name, err)
	}
	return nil
}

// exitCodePodmanFailed is the exit status with which podman reports a failure of
// its own, before it ran anything in the container.
const exitCodePodmanFailed = 125

// EnterContainer opens a login shell in a running container and returns when the
// user leaves the shell. The shell runs as the given user and starts in the given
// directory inside the container.
//
// shellStatus is the exit status of the session. A shell ends with the status of
// the last command the user typed: 1 after a failed `grep`, 127 after a mistyped
// command, 130 after ctrl+c. None of that is a failure of aibox, so it is no error.
//
// The status alone cannot tell whether the shell ran. Tried on real podman 5.8:
// a program that is not in the container gives 127, the same as a mistyped last
// command, and a container that is not running gives 255. Only 125 is podman's
// own and is returned as an error. A caller that sees another status than 0 can
// ask whether the container still runs (see `aibox enter`).
func (client Client) EnterContainer(containerName, user, workingDirectory string) (shellStatus int, err error) {
	err = client.runner.RunInteractive("exec",
		"--interactive", // the shell reads the user's keyboard
		"--tty",         // the shell gets a terminal, so prompts, colours and full-screen programs work
		"--user", user,
		"--workdir", workingDirectory,
		containerName,
		"/bin/bash", "--login", // a login shell reads /etc/profile, like a shell on a normal installation
	)
	var commandError *CommandError
	switch {
	case err == nil:
		return 0, nil
	case !errors.As(err, &commandError), commandError.ExitCode == exitCodePodmanFailed:
		return 0, fmt.Errorf("opening a shell in the container %q: %w", containerName, err)
	}
	return commandError.ExitCode, nil
}

// RemoveContainer removes a container, stopping it first when it is running.
// Removing a container that does not exist succeeds.
func (client Client) RemoveContainer(name string) error {
	_, err := client.runner.RunCaptured("rm",
		"--force",  // a running container is stopped first instead of refusing
		"--ignore", // a container that is already gone is not an error
		name,
	)
	if err != nil {
		return fmt.Errorf("removing the container %q: %w", name, err)
	}
	return nil
}

// RemoveImage removes an image. Removing an image that does not exist succeeds.
func (client Client) RemoveImage(name string) error {
	_, err := client.runner.RunCaptured("rmi",
		"--ignore", // an image that is already gone is not an error
		name,
	)
	if err != nil {
		return fmt.Errorf("removing the image %q: %w", name, err)
	}
	return nil
}

// RemoveVolume removes a volume. Removing a volume that does not exist succeeds.
// A volume that a container still uses is not removed; that is an error.
func (client Client) RemoveVolume(name string) error {
	_, err := client.runner.RunCaptured("volume", "rm", name)

	// `podman volume rm` has no --ignore flag. It ends with status 1 exactly when
	// the volume did not exist (see "Exit Status" in `man podman-volume-rm`).
	if endedWithExitCode(err, 1) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("removing the volume %q: %w", name, err)
	}
	return nil
}

// ImageExists reports whether an image with this name is in the local storage.
func (client Client) ImageExists(name string) (bool, error) {
	exists, err := client.exists("image", "exists", name)
	if err != nil {
		return false, fmt.Errorf("checking for the image %q: %w", name, err)
	}
	return exists, nil
}

// VolumeExists reports whether a volume with this name exists.
func (client Client) VolumeExists(name string) (bool, error) {
	exists, err := client.exists("volume", "exists", name)
	if err != nil {
		return false, fmt.Errorf("checking for the volume %q: %w", name, err)
	}
	return exists, nil
}

// exists runs one of podman's "exists" commands. They print nothing and answer
// with the exit status: 0 for yes, 1 for no, anything else for a real failure.
func (client Client) exists(arguments ...string) (bool, error) {
	_, err := client.runner.RunCaptured(arguments...)
	if endedWithExitCode(err, 1) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// endedWithExitCode reports whether err says that podman ran and ended with this exit status.
func endedWithExitCode(err error, exitCode int) bool {
	var commandError *CommandError
	return errors.As(err, &commandError) && commandError.ExitCode == exitCode
}
