package cli

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/container"
	"github.com/marwyg/aibox/internal/host"
	"github.com/marwyg/aibox/internal/podman"
	"github.com/marwyg/aibox/internal/xauthority"
)

func newStartCommand(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "start [name]",
		Short: "Start a box without entering it",
		Long: "Start a box without opening a shell in it, for example to have its services and\n" +
			"servers running. `aibox enter` starts a box by itself, so this is rarely needed.",
		Args:              atMostOneBoxName,
		ValidArgsFunction: app.completeBoxNames,
		RunE: app.withBoxNamePreferring("Which box do you want to start?",
			listPreference{
				prefer:       func(state podman.ContainerState) bool { return state == podman.ContainerStopped },
				needsNothing: func(state podman.ContainerState) bool { return state == podman.ContainerRunning },
				nothingToDo:  "Every box is running already.",
			},
			func(name string) error {
				return app.start(name)
			}),
	}
}

func (app *App) start(name string) error {
	savedBox, err := app.Store.LoadBox(name)
	if err != nil {
		return err
	}
	if err := app.ensureRunning(savedBox); err != nil {
		return err
	}
	app.say("Box %q is running.", name)
	return nil
}

// ensureRunning starts the container of a box unless it is running already.
// `aibox enter` uses it too.
func (app *App) ensureRunning(savedBox box.Box) error {
	found, err := app.Podman.Container(savedBox.ContainerName())
	if err != nil {
		return err
	}
	if builtWithOtherSettings(savedBox, found) {
		// The box works, so this is no error. But the user must not believe that
		// a setting they switched off is off.
		app.note("%s", previousSettingsNote(savedBox.Name))
	}

	switch found.State {
	case podman.ContainerMissing:
		return fmt.Errorf("box %q has settings but no container, probably because building it failed; "+
			"run `aibox rebuild %s`", savedBox.Name, savedBox.Name)
	case podman.ContainerStopped:
		// What counts is the container the box has. The saved settings can be newer:
		// when a build fails, the box keeps its previous container.
		if found.HasNvidiaCard && !app.Host.NvidiaCardIsUsable() {
			return app.nvidiaCardIsMissing(savedBox)
		}
		// A container that an older aibox created has no label; its settings tell.
		if found.HasNvidiaCard || container.SharesNvidia(savedBox, app.Host) {
			if err := app.saveNvidiaDescriptions(savedBox); err != nil {
				return err
			}
		}
		if err := app.startContainer(savedBox); err != nil {
			return err
		}
	}

	// Also a box that was running already needs the key: the user may have logged
	// in again since the box was started, and the old key is then worthless.
	app.shareXAuthority(savedBox)
	app.installAgents(savedBox)
	return nil
}

// startContainer starts the container of a stopped box.
func (app *App) startContainer(savedBox box.Box) error {
	if err := app.Podman.StartContainer(savedBox.ContainerName()); err != nil {
		return fmt.Errorf("%w%s", err, app.hintForFailedStart(savedBox))
	}

	// systemd needs a moment to boot. A shell opened earlier would lack the user's
	// runtime directory and session bus for as long as it runs.
	if savedBox.Systemd {
		if err := app.Podman.WaitForUserSession(savedBox.ContainerName(), savedBox.User); err != nil {
			app.note("systemd in box %q has not finished starting; `systemctl --user` may not work "+
				"in a shell opened now. (%v)", savedBox.Name, err)
		}
	}
	return nil
}

// nvidiaCardIsMissing explains why a box that was created with the NVIDIA
// graphics card cannot start now. Podman would fail with a message about a
// device or a CDI description that it cannot find; this says what that means.
func (app *App) nvidiaCardIsMissing(savedBox box.Box) error {
	if !app.Host.NvidiaDriverLoaded {
		return fmt.Errorf("starting box %q: it was built with the NVIDIA graphics card, and no NVIDIA driver "+
			"is loaded now, for example because the card is an external one that is not connected; connect "+
			"the card and start the box again, or run `aibox rebuild %s` to use the box without it",
			savedBox.Name, savedBox.Name)
	}
	return fmt.Errorf("starting box %q: it was built with the NVIDIA graphics card, and the NVIDIA Container "+
		"Toolkit is not installed now; install it (`aibox doctor` shows how) and start the box again, or run "+
		"`aibox rebuild %s` to use the box without it", savedBox.Name, savedBox.Name)
}

// saveNvidiaDescriptions writes the two descriptions of the NVIDIA graphics card
// that boxes get, one for boxes without windows and one for boxes that may open
// windows (see container.NvidiaDescriptions), into aibox's folder, from which
// podman takes them when it creates or starts a box. They are made anew every
// time, so that they fit the driver that is installed now. Only a box with the
// NVIDIA card needs them.
func (app *App) saveNvidiaDescriptions(savedBox box.Box) error {
	failed := func(err error) error {
		return fmt.Errorf("preparing the NVIDIA graphics card for box %q: %w; to use the box without it, "+
			"switch the graphics card off with `aibox edit %s`", savedBox.Name, err, savedBox.Name)
	}

	app.Activity.Record("ran: %s", host.NvidiaCardDescriptionCommand)
	toolkitDescription, err := app.DescribeNvidiaCard()
	if err != nil {
		return failed(err)
	}
	descriptions, err := container.NvidiaDescriptions(toolkitDescription)
	if err != nil {
		return failed(err)
	}
	for _, description := range descriptions {
		app.Activity.Record("devices of the NVIDIA card that %s do not get: %s",
			description.Boxes, strings.Join(description.LeftOut, ", "))
		if err := app.Store.SaveDeviceDescription(description.FileName, description.Content); err != nil {
			return failed(err)
		}
	}
	return nil
}

// shareXAuthority gives a box that may open windows through X11 the current key
// of the X server, without which the X server turns its programs away. Desktops
// make a new key at every login, so the key is copied every time the box is
// started or entered. A box without the key still works, only its X11 windows
// do not open; a failure is therefore a note, not an error.
func (app *App) shareXAuthority(savedBox box.Box) {
	if !container.SharesX11(savedBox, app.Host) || app.Host.XAuthorityFile == "" {
		// Without a key file the X server lets programs in by other rules, such
		// as `xhost +si:localuser:<user>`, or not at all.
		return
	}
	desktopKeys, err := os.ReadFile(app.Host.XAuthorityFile)
	if err != nil {
		app.note("programs in box %q cannot open X11 windows: reading the key of the X server: %v", savedBox.Name, err)
		return
	}
	boxKeys, err := xauthority.ForBox(desktopKeys, app.Host.X11DisplayNumber())
	if err == nil {
		err = app.Podman.CopyXAuthority(savedBox.ContainerName(), savedBox.User, container.XAuthorityFileInBox, boxKeys)
	}
	if err != nil {
		app.note("programs in box %q cannot open X11 windows: %v", savedBox.Name, err)
	}
}

// hintForFailedStart explains the most likely reason why a box does not start:
// the box shares the socket of the desktop's display server, and that socket is
// not there. This happens after starting aibox outside the desktop session, for
// example over SSH.
func (app *App) hintForFailedStart(savedBox box.Box) string {
	// Podman's own message for this case is three lines about "pasta" and
	// "Listen failed for HOST TCP port". The box is not running, so a port of
	// its own that cannot be used is held by something else.
	if busy := app.portsHeldByOtherPrograms(savedBox); len(busy) > 0 {
		return fmt.Sprintf("\n\nIn plain words: %s of this box is used by another program on your host computer, "+
			"so the box cannot start. Stop that program and start the box again, or run `aibox rebuild %s`, "+
			"which gives the box new ports.", describeBusyPorts(busy), savedBox.Name)
	}

	waylandIsMissing := savedBox.Display.UsesWayland() && !app.Host.HasWayland()
	x11IsMissing := savedBox.Display.UsesX11() && !app.Host.HasX11()
	if !waylandIsMissing && !x11IsMissing {
		return ""
	}
	return fmt.Sprintf("\n\nThis box shows its windows on your desktop, but aibox found no desktop session here. "+
		"Start the box from a terminal on your desktop. To use the box without a desktop, "+
		"run `aibox rebuild %s` here; it is then created without access to the display.", savedBox.Name)
}

// portsHeldByOtherPrograms returns the forwarded ports of a box that cannot be
// used right now. It is only meaningful for a box that is not running: a running
// box holds its ports itself.
func (app *App) portsHeldByOtherPrograms(savedBox box.Box) []int {
	var busy []int
	for _, port := range savedBox.ForwardedPorts() {
		if !app.CanBind(port) {
			busy = append(busy, port)
		}
	}
	return busy
}

func describeBusyPorts(busy []int) string {
	if len(busy) == 1 {
		return fmt.Sprintf("port %d", busy[0])
	}
	numbers := make([]string, len(busy))
	for index, port := range busy {
		numbers[index] = strconv.Itoa(port)
	}
	return "ports " + strings.Join(numbers[:len(numbers)-1], ", ") + " and " + numbers[len(numbers)-1]
}
