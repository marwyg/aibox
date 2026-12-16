package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/container"
	"github.com/marwyg/aibox/internal/containerfile"
	"github.com/marwyg/aibox/internal/distro"
	"github.com/marwyg/aibox/internal/podman"
)

// buildMode says whether an image build may reuse the results of earlier builds.
type buildMode int

const (
	// buildWithCache reuses earlier results, so that only changed steps run again.
	buildWithCache buildMode = iota
	// buildFromScratch repeats every step, which brings updated packages into the box.
	buildFromScratch
)

// buildBox turns the saved settings of a box into a container that is ready to
// start. An existing container of the box is replaced; the home directory lives in
// its own volume and is not affected.
func (app *App) buildBox(savedBox box.Box, mode buildMode) error {
	if err := app.unknownAgentsError(savedBox); err != nil {
		return err
	}
	chosenAgents, _ := app.Agents.Chosen(savedBox.Agents)
	containerfileText, err := containerfile.Generate(savedBox, app.Host, chosenAgents)
	if err != nil {
		return err
	}
	if err := app.Store.SaveContainerfile(savedBox.Name, containerfileText); err != nil {
		return err
	}

	// Podman refuses to create a container when a folder it should share does not exist.
	if err := os.MkdirAll(savedBox.SharedFolder, 0o755); err != nil {
		return fmt.Errorf("creating the shared folder: %w", err)
	}

	for _, warning := range container.Warnings(savedBox, app.Host) {
		app.say("")
		app.note("%s", warning)
	}

	// Before the build, which takes minutes, and before the old container is
	// removed, so that a failure here costs no time and leaves a working box as it was.
	if container.SharesNvidia(savedBox, app.Host) {
		if err := app.saveNvidiaDescriptions(savedBox); err != nil {
			return err
		}
	}

	// The image that the box has now is replaced by the build. Its id is the only
	// way to find it afterwards, because the new image takes over its name.
	previousImageID, err := app.Podman.ImageID(savedBox.ImageName())
	if err != nil {
		return err
	}

	if err := app.buildImage(savedBox, mode); err != nil {
		return err
	}

	if err := app.Podman.RemoveContainer(savedBox.ContainerName()); err != nil {
		return err
	}
	if err := app.Podman.CreateContainer(container.CreateArguments(savedBox, app.Host)); err != nil {
		return err
	}
	app.removeReplacedImage(savedBox, previousImageID)
	return nil
}

// buildImage builds the image of a box. The user sees one line per build step;
// podman's whole output goes into the build log, and its last lines are shown
// when the build fails.
func (app *App) buildImage(savedBox box.Box, mode buildMode) error {
	containerfilePath := app.Store.ContainerfilePath(savedBox.Name)
	contextDirectory := app.Store.BoxDirectory(savedBox.Name)
	logPath := app.Store.BuildLogPath(savedBox.Name)

	logFile, err := os.Create(logPath)
	if err != nil {
		return fmt.Errorf("creating the build log: %w", err)
	}
	defer logFile.Close()

	app.say("")
	if mode == buildFromScratch {
		app.sayWrapped("Building the image of box %q again. A rebuild downloads every package again, "+
			"so it takes a few minutes.", savedBox.Name)
	} else if app.isTheOnlyBox(savedBox.Name) {
		// Podman keeps the result of every step and reuses it for a later build
		// whose steps up to there are the same: the base image, the update, and
		// for boxes with the same settings everything else too.
		app.sayWrapped("Building the image of box %q. The first build downloads packages and takes a few "+
			"minutes. Later boxes are built faster, because podman reuses this work; boxes with the "+
			"same settings take only seconds.", savedBox.Name)
	} else {
		// Announcing "a few minutes" for a build that takes a second teaches the
		// user not to read this line.
		app.sayWrapped("Building the image of box %q. Podman reuses what earlier builds downloaded, "+
			"so this is faster than the first build.", savedBox.Name)
	}
	app.sayWrapped("The whole output of the build goes to %s", logPath)
	app.say("")

	output := &buildOutput{log: logFile, terminal: app.Output, width: app.outputWidth()}
	if distribution, known := distro.Find(savedBox.Distribution); known {
		output.missingPackage = distribution.MissingPackage
	}
	// A build takes minutes, so this is where users press ctrl+c. Without the
	// watch aibox would end without a word and leave the user guessing whether
	// the settings were saved and what to run next.
	interrupted, stopWatching := app.watchInterrupt()
	defer stopWatching()
	if mode == buildFromScratch {
		err = app.Podman.BuildFreshImage(savedBox.ImageName(), containerfilePath, contextDirectory, output)
	} else {
		err = app.Podman.BuildImage(savedBox.ImageName(), containerfilePath, contextDirectory, output)
	}
	if err != nil && interrupted() {
		fmt.Fprintf(logFile, "\nstopped with ctrl+c: %v\n", err)
		// The terminal has just printed "^C" without a line break.
		app.say("")
		return &interruptedError{fmt.Errorf("the build of box %q was stopped with ctrl+c before it finished", savedBox.Name)}
	}
	if err != nil {
		app.say("\nThe last lines of the build:\n")
		for _, line := range output.lastLines() {
			// Podman prints a step of many lines as one line with long runs of
			// spaces. The whole line is in the log; here it must fit the screen.
			app.say("    %s", shortened(strings.Join(strings.Fields(line), " "), app.outputWidth()-4))
		}
		// The command line of podman, with its long paths, goes to the log only:
		// it helps with a bug report, but the user needs to know what to do next.
		fmt.Fprintf(logFile, "\n%v\n", err)
		failure := fmt.Errorf("building the image of box %q failed", savedBox.Name)
		var commandError *podman.CommandError
		if errors.As(err, &commandError) {
			failure = fmt.Errorf("building the image of box %q failed (podman ended with exit status %d)",
				savedBox.Name, commandError.ExitCode)
		}
		hint := releaseHint(savedBox, output.lastLines())
		if hint == "" {
			hint = missingPackagesHint(savedBox, output.missingPackages)
		}
		if hint != "" {
			return &settingError{fmt.Errorf("%w\n\n%s\n\nThe whole output of the build is in %s", failure, hint, logPath)}
		}
		return fmt.Errorf("%w\n\nThe whole output of the build is in %s", failure, logPath)
	}
	return nil
}

// builtWithOtherSettings reports whether the container of a box was created with
// other settings than the saved ones. That is the state after a build that
// failed or was stopped, and after box.toml was changed by hand: the box is not
// what its settings say until it is built again. A container from an older
// aibox carries no fingerprint, and nothing is claimed about it.
func builtWithOtherSettings(savedBox box.Box, found podman.Container) bool {
	return found.State != podman.ContainerMissing &&
		found.SettingsFingerprint != "" &&
		found.SettingsFingerprint != savedBox.SettingsFingerprint()
}

// previousSettingsNote is what the user is told about such a box.
func previousSettingsNote(name string) string {
	return fmt.Sprintf("the settings of box %q were changed after it was built, so it still has its previous "+
		"settings, also for what it can reach. Run `aibox rebuild %s` to build it with the saved settings.", name, name)
}

// isTheOnlyBox reports whether no other box is saved. The first build on a
// computer is then most likely still ahead, with all its downloads.
func (app *App) isTheOnlyBox(name string) bool {
	// Boxes that cannot be read are still boxes that were built once.
	others, unreadable := app.Store.LoadAllBoxes()
	for _, other := range others {
		if other.Name != name {
			return false
		}
	}
	return len(unreadable) == 0
}

// watchInterrupt is App.WatchInterrupt for an app that may have none.
func (app *App) watchInterrupt() (interrupted func() bool, stop func()) {
	if app.WatchInterrupt == nil {
		return func() bool { return false }, func() {}
	}
	return app.WatchInterrupt()
}

// interruptedError is a build that the user stopped with ctrl+c. Nothing is
// wrong with the settings or with podman, so the advice differs from that for a
// build that failed.
type interruptedError struct{ error }

func (err *interruptedError) Unwrap() error { return err.error }

// stoppedByTheUser reports whether a build ended because the user pressed ctrl+c.
func stoppedByTheUser(err error) bool {
	var target *interruptedError
	return errors.As(err, &target)
}

// settingError is a failed build that a setting of the box caused, such as a
// release or a package that does not exist. Building it again with the same
// settings cannot help, so it is not suggested.
type settingError struct{ error }

func (err *settingError) Unwrap() error { return err.error }

// failedBecauseOfASetting reports whether a build failed because of a setting.
func failedBecauseOfASetting(err error) bool {
	var target *settingError
	return errors.As(err, &target)
}

// removeReplacedImage removes the image that a box had before it was built again,
// once the new container no longer needs it. Without this, every rebuild would
// leave more than a gigabyte behind in podman's storage.
//
// Nothing is said when the image cannot be removed. That happens when another box
// still uses it: two boxes with the same settings get the same image.
func (app *App) removeReplacedImage(builtBox box.Box, previousImageID string) {
	if previousImageID == "" {
		return
	}
	currentImageID, err := app.Podman.ImageID(builtBox.ImageName())
	if err != nil || currentImageID == previousImageID {
		// A build that changed nothing keeps the same image.
		return
	}
	_ = app.Podman.RemoveImage(previousImageID)
}

// buildOutput receives everything podman prints while it builds an image. All of
// it goes into the build log. The user sees only the lines with which podman
// starts each step, such as "STEP 3/9: RUN dnf upgrade -y", because the package
// manager prints hundreds of lines that would push everything else off the screen.
type buildOutput struct {
	log      io.Writer
	terminal io.Writer
	width    int // the length at which a step line is cut off; some steps list dozens of packages

	unfinishedLine []byte   // the start of a line whose end podman has not printed yet
	recentLines    []string // the last lines podman printed, for when the build fails

	// missingPackage recognises the package manager's message for a package that
	// does not exist (see distro.Distro); missingPackages collects those packages.
	// They are collected from every line, because the message is often followed by
	// more lines than the user sees at the end.
	missingPackage  func(line string) (string, bool)
	missingPackages []string
}

const (
	// linesShownWhenABuildFails is how many of podman's last lines the user sees
	// when a build fails. They usually hold the error of the package manager.
	linesShownWhenABuildFails = 25

	// stepLineIndentation is put in front of every step line.
	stepLineIndentation = "  "
)

func (output *buildOutput) Write(data []byte) (int, error) {
	if _, err := output.log.Write(data); err != nil {
		return 0, err
	}
	output.unfinishedLine = append(output.unfinishedLine, data...)
	for {
		line, rest, found := bytes.Cut(output.unfinishedLine, []byte("\n"))
		if !found {
			break
		}
		output.receiveLine(string(line))
		output.unfinishedLine = rest
	}
	return len(data), nil
}

func (output *buildOutput) receiveLine(line string) {
	line = strings.TrimRight(line, "\r")
	output.recentLines = append(output.recentLines, line)
	if len(output.recentLines) > linesShownWhenABuildFails {
		output.recentLines = output.recentLines[1:]
	}
	if output.missingPackage != nil {
		if name, isMissing := output.missingPackage(line); isMissing && !slices.Contains(output.missingPackages, name) {
			output.missingPackages = append(output.missingPackages, name)
		}
	}
	if strings.HasPrefix(line, "STEP ") {
		// A step spreads over several lines in the Containerfile; podman prints it
		// with their indentation. One space between words is enough here.
		step := strings.Join(strings.Fields(line), " ")
		fmt.Fprintf(output.terminal, "%s%s\n", stepLineIndentation, shortened(step, output.width-len(stepLineIndentation)))
	}
}

// releaseHint explains a build that failed because the registry has no image for
// the chosen release. The release is only checked for its form before the build,
// because which releases exist is known only to the registry.
func releaseHint(failedBox box.Box, lastLines []string) string {
	for _, line := range lastLines {
		if strings.Contains(line, "manifest unknown") {
			return fmt.Sprintf("There is no release %q of %s. Choose another release with `aibox edit %s`.",
				failedBox.Release, failedBox.Distribution, failedBox.Name)
		}
	}
	return ""
}

// missingPackagesHint names the packages of a failed build that do not exist.
func missingPackagesHint(failedBox box.Box, missingPackages []string) string {
	if len(missingPackages) == 0 {
		return ""
	}
	quoted := make([]string, len(missingPackages))
	for index, name := range missingPackages {
		quoted[index] = fmt.Sprintf("%q", name)
	}
	if len(missingPackages) == 1 {
		return fmt.Sprintf("The package %s does not exist in %s. Correct or remove it in the package list "+
			"with `aibox edit %s`.", quoted[0], failedBox.Distribution, failedBox.Name)
	}
	return fmt.Sprintf("The packages %s do not exist in %s. Correct or remove them in the package list "+
		"with `aibox edit %s`.", strings.Join(quoted, ", "), failedBox.Distribution, failedBox.Name)
}

// lastLines returns the last lines podman printed, including a last line that
// did not end with a line break.
func (output *buildOutput) lastLines() []string {
	if len(output.unfinishedLine) == 0 {
		return output.recentLines
	}
	return append(output.recentLines, string(output.unfinishedLine))
}

// shortened cuts text off after the given number of characters and marks the cut.
func shortened(text string, length int) string {
	characters := []rune(text)
	if len(characters) <= length {
		return text
	}
	return string(characters[:length-1]) + "…"
}

// sayWhatTheBoxCanReach tells the user what programs in the box can reach on this
// computer. It is shown whenever a box was built, so that also a box that was
// created without the settings menu comes with its security notes.
//
// It comes before the lines that say how to go on, so that those are the last
// thing on the screen.
func (app *App) sayWhatTheBoxCanReach(builtBox box.Box) {
	app.say("\nWhat programs in box %q can reach:", builtBox.Name)
	for _, entry := range container.Summary(builtBox, app.Host) {
		app.sayListItem(entry)
	}
	if app.Host.SELinuxEnforcing {
		// The label stays when the box is deleted, and nothing else on the host
		// shows that aibox changed it, so the way back is given here.
		app.sayListItem(container.SharedFolderLabelNote + " To undo it once the box is deleted: " +
			"`restorecon -R " + podman.ShellQuoted(builtBox.SharedFolder) + "`")
	}
	app.sayWrapped("Each point is explained in the settings menu (`aibox edit %s`) and in docs/SECURITY.md.", builtBox.Name)
}
