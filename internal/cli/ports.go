package cli

import (
	"slices"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/ports"
)

// pickPorts chooses the forwarded ports of a box: the lowest free block of ports
// that no other box and no other container uses. It returns the box with these
// ports.
//
// ownPorts are the ports the box has had so far, when it is being changed. They
// count as free: the box may keep them or get a block that overlaps them, although
// its container still holds them at this moment.
func (app *App) pickPorts(resolvedBox box.Box, ownPorts []int) (box.Box, error) {
	takenByOthers, err := app.portsTakenByOthers(resolvedBox.Name, ownPorts)
	if err != nil {
		return box.Box{}, err
	}
	canBind := func(port int) bool {
		return slices.Contains(ownPorts, port) || app.CanBind(port)
	}

	firstPort, err := ports.FindFreeBlock(resolvedBox.PortCount, takenByOthers, canBind)
	if err != nil {
		return box.Box{}, err
	}
	resolvedBox.FirstPort = firstPort
	return resolvedBox, nil
}

// portsTakenByOthers lists the ports that the box with the given name must not
// use: the ports of every other box, running or not, and the ports that any other
// container on this computer publishes.
func (app *App) portsTakenByOthers(boxName string, ownPorts []int) ([]int, error) {
	taken := app.portsOfOtherBoxes(boxName)

	published, err := app.Podman.PublishedHostPorts()
	if err != nil {
		return nil, err
	}
	for _, port := range published {
		// Podman also lists the ports of the box's own container.
		if !slices.Contains(ownPorts, port) {
			taken = append(taken, port)
		}
	}
	return taken, nil
}

// portsOfOtherBoxes lists the ports that belong to every box except the named one.
func (app *App) portsOfOtherBoxes(boxName string) []int {
	var portsOfOthers []int
	for _, otherBox := range app.loadBoxes() {
		if otherBox.Name != boxName {
			portsOfOthers = append(portsOfOthers, otherBox.ForwardedPorts()...)
		}
	}
	return portsOfOthers
}

// describePorts shows the forwarded ports of a box the way the user reads them:
// "none", "20000" or "20000-20002".
func describePorts(savedBox box.Box) string {
	if savedBox.PortRange() == "" {
		return "none"
	}
	return savedBox.PortRange()
}
