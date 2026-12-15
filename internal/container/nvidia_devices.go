package container

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// NvidiaDescription is a description of the NVIDIA graphics card as boxes get it,
// ready to be saved in aibox's folder of device descriptions
// (box.Store.DeviceDescriptionDirectory). It is a file in the CDI format, which
// podman reads when it starts a box.
type NvidiaDescription struct {
	// FileName is the name of the file in aibox's folder.
	FileName string

	// Content is the description itself, as JSON.
	Content []byte

	// Boxes says which boxes get the card this way, for the activity log, for
	// example "boxes without windows".
	Boxes string

	// LeftOut names the devices of the card that these boxes do not get, each once.
	LeftOut []string
}

// nvidiaAccess is one of the two ways in which a box can get the NVIDIA card.
type nvidiaAccess struct {
	fileName string
	boxes    string

	// kind is the name under which the description offers the card to podman.
	// It must differ from the name the NVIDIA Container Toolkit uses itself,
	// "nvidia.com/gpu": podman would otherwise prefer the toolkit's own
	// description in /etc/cdi or /var/run/cdi, which gives a box every device
	// of the card.
	kind string

	// isNeeded says which device files the box gets.
	isNeeded func(path string) bool
}

// The two descriptions. whatIsShared decides which one a box gets.
var (
	nvidiaForComputing = nvidiaAccess{
		fileName: "nvidia.json",
		boxes:    "boxes without windows",
		kind:     "aibox.local/nvidia",
		isNeeded: isNeededForComputing,
	}
	nvidiaForWindows = nvidiaAccess{
		fileName: "nvidia-windows.json",
		boxes:    "boxes that may open windows",
		kind:     "aibox.local/nvidia-windows",
		isNeeded: isNeededForWindows,
	}
)

// deviceArgument asks podman for every NVIDIA card in this description.
func (access nvidiaAccess) deviceArgument() string {
	return "--device=" + access.kind + "=all"
}

// NvidiaDescriptions turns the description of the NVIDIA graphics card that the
// NVIDIA Container Toolkit gives (the JSON that `nvidia-ctk cdi generate
// --format=json` prints) into the two descriptions that boxes are created with:
// one for boxes without windows and one for boxes that may open windows.
//
// The toolkit's description gives a container every device of the card, also
// the two that control monitors: /dev/dri/card1 (or another number) and
// /dev/nvidia-modeset. With them, a program in the box can read the name and
// serial number of every monitor, and may be able to take over the screen at a
// moment when the desktop does not hold it, for example to show a fake login
// screen. Computing and drawing need neither of them. Showing windows that are
// drawn by the card does: NVIDIA's OpenGL finds the card that the desktop draws
// on through the first one, and NVIDIA's Vulkan crashes without the second one
// (tried with an RTX 5070 Ti on Hyprland). So each description is changed in
// two ways:
//
//   - Only the devices that its isNeeded names are kept. Every other device is
//     left out, also one that NVIDIA adds in a later version: aibox cannot know
//     what it does, and a missing device makes a feature in the box fail
//     visibly, where an unknown device would open the box silently.
//   - It is given aibox's own name (see nvidiaAccess.kind).
//
// Everything else stays as the toolkit wrote it: the libraries and programs of
// the driver, the variables and the setup steps ("hooks"). One of these steps
// links /dev/dri/by-path/<card>-card to the monitor device; in a box without
// windows that link leads nowhere.
func NvidiaDescriptions(toolkitDescription []byte) ([]NvidiaDescription, error) {
	var descriptions []NvidiaDescription
	for _, access := range []nvidiaAccess{nvidiaForComputing, nvidiaForWindows} {
		content, leftOut, err := describeNvidiaCard(toolkitDescription, access)
		if err != nil {
			return nil, err
		}
		descriptions = append(descriptions, NvidiaDescription{
			FileName: access.fileName, Content: content, Boxes: access.boxes, LeftOut: leftOut,
		})
	}
	return descriptions, nil
}

// describeNvidiaCard makes one of the descriptions that NvidiaDescriptions returns.
func describeNvidiaCard(toolkitDescription []byte, access nvidiaAccess) (content []byte, leftOut []string, err error) {
	var description jsonObject
	if err := json.Unmarshal(toolkitDescription, &description); err != nil {
		return nil, nil, fmt.Errorf("reading the description of the NVIDIA card: %w", err)
	}

	var devices []jsonObject
	if err := json.Unmarshal(description["devices"], &devices); err != nil {
		return nil, nil, fmt.Errorf("reading the devices in the description of the NVIDIA card: %w", err)
	}
	// aibox asks podman for the device "all", which the toolkit always describes.
	// Without it, starting the box would fail with a message about CDI.
	if !slices.ContainsFunc(devices, func(device jsonObject) bool { return string(device["name"]) == `"all"` }) {
		return nil, nil, errors.New(`the description of the NVIDIA card has no device named "all"`)
	}

	// Each device lists its own device files, and the description as a whole
	// lists those that every device needs.
	for _, device := range devices {
		device["containerEdits"], err = keepNeededDevices(device["containerEdits"], access.isNeeded, &leftOut)
		if err != nil {
			return nil, nil, err
		}
	}
	description["devices"], err = json.Marshal(devices)
	if err != nil {
		return nil, nil, err
	}
	description["containerEdits"], err = keepNeededDevices(description["containerEdits"], access.isNeeded, &leftOut)
	if err != nil {
		return nil, nil, err
	}

	description["kind"], err = json.Marshal(access.kind)
	if err != nil {
		return nil, nil, err
	}

	// Indented, so that a person who looks at the file can read it.
	content, err = json.MarshalIndent(description, "", "  ")
	return content, leftOut, err
}

// jsonObject is an object of a JSON document, read only one level deep: each
// value stays the JSON text it was. Written back, it gives the same values, also
// for fields that aibox does not know. A description with fields from a newer
// CDI version therefore keeps them.
type jsonObject map[string]json.RawMessage

// keepNeededDevices takes the "containerEdits" of a CDI description, which say
// what podman adds to a container, and removes from its "deviceNodes" every
// device that isNeeded does not name. The paths of the removed devices are added
// to leftOut, each once. Edits without device files are returned as they are.
func keepNeededDevices(editsText json.RawMessage, isNeeded func(path string) bool, leftOut *[]string) (json.RawMessage, error) {
	if len(editsText) == 0 {
		return editsText, nil
	}
	var edits jsonObject
	if err := json.Unmarshal(editsText, &edits); err != nil {
		return nil, fmt.Errorf("reading the description of the NVIDIA card: %w", err)
	}
	if len(edits["deviceNodes"]) == 0 {
		return editsText, nil
	}

	var devices []jsonObject
	if err := json.Unmarshal(edits["deviceNodes"], &devices); err != nil {
		return nil, fmt.Errorf("reading the device files in the description of the NVIDIA card: %w", err)
	}
	// Starts empty rather than nil, so that it is written as [] and not as null.
	keptDevices := []jsonObject{}
	for _, device := range devices {
		var path string
		if err := json.Unmarshal(device["path"], &path); err != nil {
			return nil, fmt.Errorf("reading a device file in the description of the NVIDIA card: %w", err)
		}
		if isNeeded(path) {
			keptDevices = append(keptDevices, device)
		} else if !slices.Contains(*leftOut, path) {
			*leftOut = append(*leftOut, path)
		}
	}

	keptText, err := json.Marshal(keptDevices)
	if err != nil {
		return nil, err
	}
	edits["deviceNodes"] = keptText
	return json.Marshal(edits)
}

// isNeededForComputing reports whether a box with an NVIDIA graphics card gets
// the device file at path. These are the devices that computing (CUDA) and
// drawing without windows (Vulkan, OpenGL) need; with them, both work in a box.
// Tested with an RTX 5070 Ti and driver 620 (see docs/SECURITY.md).
//
//   - /dev/nvidia0, /dev/nvidia1, ...: one per card, for its computing and memory.
//   - /dev/nvidiactl: the driver's control device, which every NVIDIA program opens first.
//   - /dev/nvidia-uvm and /dev/nvidia-uvm-tools: the memory that CUDA shares
//     between the card and the main memory.
//   - /dev/dri/renderD128, ...: the render devices, the same ones AMD and Intel
//     cards use.
func isNeededForComputing(path string) bool {
	switch path {
	case "/dev/nvidiactl", "/dev/nvidia-uvm", "/dev/nvidia-uvm-tools":
		return true
	}
	if number, isCard := strings.CutPrefix(path, "/dev/nvidia"); isCard {
		return isDecimalNumber(number)
	}
	if number, isRenderDevice := strings.CutPrefix(path, "/dev/dri/renderD"); isRenderDevice {
		return isDecimalNumber(number)
	}
	return false
}

// isNeededForWindows reports whether a box with an NVIDIA graphics card that may
// open windows gets the device file at path: the devices for computing, and the
// two that control monitors, /dev/dri/card1, ... and /dev/nvidia-modeset, which
// windows drawn by the card need (see NvidiaDescriptions).
func isNeededForWindows(path string) bool {
	if path == "/dev/nvidia-modeset" {
		return true
	}
	if number, isMonitorDevice := strings.CutPrefix(path, "/dev/dri/card"); isMonitorDevice {
		return isDecimalNumber(number)
	}
	return isNeededForComputing(path)
}

// isDecimalNumber reports whether text is one or more of the digits 0 to 9.
func isDecimalNumber(text string) bool {
	if text == "" {
		return false
	}
	for _, character := range text {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}
