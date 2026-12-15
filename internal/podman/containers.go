package podman

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/marwyg/aibox/internal/box"
)

// ContainerState says whether a container exists and whether it is running.
//
// The zero value is ContainerMissing. Looking up a name that is not in the map
// returned by ContainerStates therefore gives the right answer.
type ContainerState int

const (
	// ContainerMissing: there is no container with this name.
	ContainerMissing ContainerState = iota
	// ContainerRunning: the container is running; a shell can be opened in it.
	ContainerRunning
	// ContainerStopped: the container exists but is not running. This includes a
	// container that was created and never started.
	ContainerStopped
)

// String returns the state as a word, for messages and test output.
func (state ContainerState) String() string {
	switch state {
	case ContainerRunning:
		return "running"
	case ContainerStopped:
		return "stopped"
	}
	return "missing"
}

// Container is what aibox needs to know about the container of a box.
//
// The zero value describes a container that does not exist. Looking up a name
// that is not in the map returned by Containers therefore gives the right answer.
type Container struct {
	State ContainerState

	// SettingsFingerprint is the value of the label box.SettingsLabel: the
	// fingerprint of the settings the container was created with. It is empty
	// for a container that an older aibox created without the label.
	SettingsFingerprint string

	// HasNvidiaCard is true when the container was created with the NVIDIA
	// graphics card, as the label box.NvidiaCardLabel says.
	HasNvidiaCard bool
}

// Container returns the state and the settings fingerprint of the container with this name.
func (client Client) Container(name string) (Container, error) {
	// The name filter is a regular expression that matches anywhere in a name.
	// "^" and "$" make it match the whole name only, so that asking for "aibox-web"
	// does not find "aibox-web-2".
	containers, err := client.listContainers("--filter", "name=^"+regexp.QuoteMeta(name)+"$")
	if err != nil {
		return Container{}, fmt.Errorf("looking up the container %q: %w", name, err)
	}
	return containersByName(containers)[name], nil
}

// ContainerState returns the state of the container with this name.
func (client Client) ContainerState(name string) (ContainerState, error) {
	found, err := client.Container(name)
	return found.State, err
}

// Containers returns every container that aibox created, keyed by container
// name. Containers of other programs are left out.
func (client Client) Containers() (map[string]Container, error) {
	containers, err := client.listContainers("--filter", "label="+box.MadeByAiboxLabel)
	if err != nil {
		return nil, fmt.Errorf("listing the containers of aibox: %w", err)
	}
	return containersByName(containers), nil
}

// ContainerStates returns the state of every container that aibox created,
// keyed by container name. Containers of other programs are left out.
func (client Client) ContainerStates() (map[string]ContainerState, error) {
	containers, err := client.Containers()
	if err != nil {
		return nil, err
	}
	states := map[string]ContainerState{}
	for name, found := range containers {
		states[name] = found.State
	}
	return states, nil
}

// PublishedHostPorts returns every port on the host that a container of this
// user publishes, in rising order. Stopped containers count too: their ports are
// taken again as soon as they start. Containers of other users, such as root, are
// not visible to rootless podman and are not included.
func (client Client) PublishedHostPorts() ([]int, error) {
	containers, err := client.listContainers()
	if err != nil {
		return nil, fmt.Errorf("listing the ports that containers publish: %w", err)
	}

	// Containers in one pod all report the ports of the pod, so a port can appear
	// several times. The map keeps each port once.
	isPublished := map[int]bool{}
	for _, container := range containers {
		for _, published := range container.Ports {
			for port := published.HostPort; port < published.HostPort+published.Range; port++ {
				isPublished[port] = true
			}
		}
	}

	ports := make([]int, 0, len(isPublished))
	for port := range isPublished {
		ports = append(ports, port)
	}
	sort.Ints(ports)
	return ports, nil
}

// listedContainer is the part of one entry of `podman ps --format json` that
// aibox reads. The field names are the ones podman writes.
type listedContainer struct {
	// Names holds the name of the container. Podman writes a list, but a
	// container made by podman has exactly one name.
	Names []string `json:"Names"`

	// State is podman's word for the state: "created", "running", "exited",
	// "paused" and a few rarer ones.
	State string `json:"State"`

	// Ports lists the published ports. It is null for a container without any.
	Ports []publishedPortRange `json:"Ports"`

	// Labels are the labels of the container, among them the ones aibox sets.
	Labels map[string]string `json:"Labels"`
}

// publishedPortRange is one entry of "Ports": Range ports in a row, starting at
// HostPort on the host. A single published port has Range 1.
type publishedPortRange struct {
	HostPort int `json:"host_port"`
	Range    int `json:"range"`
}

// listContainers runs `podman ps` for all containers, running or not, narrowed
// down by the given filter arguments, and reads its JSON output.
func (client Client) listContainers(filterArguments ...string) ([]listedContainer, error) {
	arguments := []string{"ps",
		"--all", // without it podman lists running containers only
		"--format", "json",
	}
	arguments = append(arguments, filterArguments...)

	output, err := client.runner.RunCaptured(arguments...)
	if err != nil {
		return nil, err
	}

	// Podman prints "[]" when there are no containers. Printing nothing is read
	// the same way.
	if strings.TrimSpace(output) == "" {
		return nil, nil
	}

	var containers []listedContainer
	if err := json.Unmarshal([]byte(output), &containers); err != nil {
		return nil, fmt.Errorf("reading the container list that podman printed: %w", err)
	}
	return containers, nil
}

// containersByName turns a container list into what aibox reads of each
// container, by name.
func containersByName(containers []listedContainer) map[string]Container {
	byName := map[string]Container{}
	for _, listed := range containers {
		found := Container{
			State:               ContainerStopped,
			SettingsFingerprint: listed.Labels[box.SettingsLabel],
			HasNvidiaCard:       listed.Labels[box.NvidiaCardLabel] == "true",
		}
		if listed.State == "running" {
			found.State = ContainerRunning
		}
		for _, name := range listed.Names {
			byName[name] = found
		}
	}
	return byName
}
