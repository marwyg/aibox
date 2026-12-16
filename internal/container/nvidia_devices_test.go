package container

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// toolkitDescription reads the example in testdata: what the NVIDIA Container
// Toolkit printed for a computer with one NVIDIA card, shortened, plus one
// device that aibox does not know (/dev/nvidia-caps/nvidia-cap1) and one field
// that a newer CDI version might add ("futureField").
func toolkitDescription(t *testing.T) []byte {
	t.Helper()
	description, err := os.ReadFile(filepath.Join("testdata", "nvidia-toolkit-description.json"))
	if err != nil {
		t.Fatal(err)
	}
	return description
}

// devicePaths lists the paths of every device file in a CDI description, from
// all its devices and from its common part.
func devicePaths(t *testing.T, description []byte) []string {
	t.Helper()
	type edits struct {
		DeviceNodes []struct{ Path string } `json:"deviceNodes"`
	}
	var parsed struct {
		Devices []struct {
			ContainerEdits edits `json:"containerEdits"`
		} `json:"devices"`
		ContainerEdits edits `json:"containerEdits"`
	}
	if err := json.Unmarshal(description, &parsed); err != nil {
		t.Fatalf("the description is not valid JSON: %v\n%s", err, description)
	}
	allEdits := []edits{parsed.ContainerEdits}
	for _, device := range parsed.Devices {
		allEdits = append(allEdits, device.ContainerEdits)
	}
	var paths []string
	for _, edits := range allEdits {
		for _, node := range edits.DeviceNodes {
			if !slices.Contains(paths, node.Path) {
				paths = append(paths, node.Path)
			}
		}
	}
	slices.Sort(paths)
	return paths
}

// nvidiaDescriptionsByFile makes aibox's two descriptions of the card from the
// example in testdata, by the names of their files.
func nvidiaDescriptionsByFile(t *testing.T) map[string]NvidiaDescription {
	t.Helper()
	descriptions, err := NvidiaDescriptions(toolkitDescription(t))
	if err != nil {
		t.Fatal(err)
	}
	byFile := map[string]NvidiaDescription{}
	for _, description := range descriptions {
		byFile[description.FileName] = description
	}
	if len(byFile) != 2 {
		t.Fatalf("got the descriptions %v, want two with different files", byFile)
	}
	return byFile
}

func TestNvidiaDescriptionsGiveEachKindOfBoxOnlyTheDevicesItNeeds(t *testing.T) {
	computing := []string{"/dev/dri/renderD129", "/dev/nvidia-uvm", "/dev/nvidia-uvm-tools", "/dev/nvidia0", "/dev/nvidiactl"}
	cases := []struct {
		access      nvidiaAccess
		wantDevices []string
		wantLeftOut []string
	}{
		// The devices that control monitors, and the one aibox does not know, are left out.
		{nvidiaForComputing, computing,
			[]string{"/dev/dri/card1", "/dev/nvidia-modeset", "/dev/nvidia-caps/nvidia-cap1"}},
		// Windows drawn by the card need the devices that control monitors.
		{nvidiaForWindows, append([]string{"/dev/dri/card1", "/dev/nvidia-modeset"}, computing...),
			[]string{"/dev/nvidia-caps/nvidia-cap1"}},
	}
	byFile := nvidiaDescriptionsByFile(t)

	for _, testCase := range cases {
		t.Run(testCase.access.boxes, func(t *testing.T) {
			description := byFile[testCase.access.fileName]

			want := slices.Sorted(slices.Values(testCase.wantDevices))
			if got := devicePaths(t, description.Content); !slices.Equal(got, want) {
				t.Errorf("the boxes get the devices %v, want %v", got, want)
			}
			if !slices.Equal(description.LeftOut, testCase.wantLeftOut) {
				t.Errorf("left out %v, want %v, each once", description.LeftOut, testCase.wantLeftOut)
			}
			if description.Boxes != testCase.access.boxes {
				t.Errorf("the activity log would say %q, want %q", description.Boxes, testCase.access.boxes)
			}
		})
	}
}

func TestNvidiaDescriptionsOfferTheCardUnderTheNameThatPodmanIsAskedFor(t *testing.T) {
	byFile := nvidiaDescriptionsByFile(t)

	for _, access := range []nvidiaAccess{nvidiaForComputing, nvidiaForWindows} {
		var parsed struct{ Kind string }
		if err := json.Unmarshal(byFile[access.fileName].Content, &parsed); err != nil {
			t.Fatal(err)
		}
		// Not the toolkit's own name, or podman would take the toolkit's description.
		if parsed.Kind == "nvidia.com/gpu" {
			t.Errorf("%s: the description has the name of the toolkit's own", access.fileName)
		}
		// The name in the description and the one podman is asked for must match,
		// or the box does not start.
		if want := "--device=" + parsed.Kind + "=all"; access.deviceArgument() != want {
			t.Errorf("%s: podman is asked for %q, but the description offers %q", access.fileName, access.deviceArgument(), want)
		}
	}
	if nvidiaForComputing.kind == nvidiaForWindows.kind {
		t.Error("the two descriptions have the same name, so podman could not tell them apart")
	}
}

// The whole descriptions are compared with files in testdata, so that a change
// to anything aibox passes on to podman shows up in the diff.
func TestNvidiaDescriptionsKeepEverythingElseAsTheToolkitWroteIt(t *testing.T) {
	for fileName, description := range nvidiaDescriptionsByFile(t) {
		compareWithGoldenFile(t, "box-"+fileName, string(description.Content)+"\n")
		for _, kept := range []string{"libcuda.so.620.85.02", "update-ldcache", "NVIDIA_VISIBLE_DEVICES=void", "futureField"} {
			if !strings.Contains(string(description.Content), kept) {
				t.Errorf("%s: %q is missing from the description", fileName, kept)
			}
		}
	}
}

func TestNvidiaDescriptionsRefuseWhatTheyCannotRead(t *testing.T) {
	cases := []struct {
		name        string
		description string
		wantError   string
	}{
		{"text that is not JSON", "level=error msg=\"failed to initialize NVML\"", "reading the description of the NVIDIA card"},
		{"a description without the device that aibox asks podman for",
			`{"kind":"nvidia.com/gpu","devices":[{"name":"0","containerEdits":{}}]}`, `no device named "all"`},
		{"a device file without a path",
			`{"kind":"nvidia.com/gpu","devices":[{"name":"all","containerEdits":{"deviceNodes":[{"major":195}]}}]}`,
			"reading a device file"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NvidiaDescriptions([]byte(testCase.description))

			if err == nil || !strings.Contains(err.Error(), testCase.wantError) {
				t.Errorf("got error %v, want one that contains %q", err, testCase.wantError)
			}
		})
	}
}

func TestWhichNvidiaDevicesABoxGets(t *testing.T) {
	cases := []struct {
		path                     string
		forComputing, forWindows bool
	}{
		{"/dev/nvidia0", true, true},
		{"/dev/nvidia12", true, true},
		{"/dev/nvidiactl", true, true},
		{"/dev/nvidia-uvm", true, true},
		{"/dev/nvidia-uvm-tools", true, true},
		{"/dev/dri/renderD128", true, true},

		// They control monitors, and windows drawn by the card need them.
		{"/dev/dri/card1", false, true},
		{"/dev/dri/card0", false, true},
		{"/dev/nvidia-modeset", false, true},

		// Unknown to aibox, so left out of both.
		{"/dev/nvidia-caps/nvidia-cap1", false, false},
		{"/dev/nvidia-fs0", false, false},
		{"/dev/nvidia", false, false},
		{"/dev/nvidia0x", false, false},
		{"/dev/dri/renderD", false, false},
		{"/dev/dri/card", false, false},
		{"/dev/dri/renderD128/../card1", false, false},
		{"/dev/dri/card1/../../nvidia-fs0", false, false},
	}

	for _, testCase := range cases {
		if got := isNeededForComputing(testCase.path); got != testCase.forComputing {
			t.Errorf("isNeededForComputing(%q) = %v, want %v", testCase.path, got, testCase.forComputing)
		}
		if got := isNeededForWindows(testCase.path); got != testCase.forWindows {
			t.Errorf("isNeededForWindows(%q) = %v, want %v", testCase.path, got, testCase.forWindows)
		}
	}
}
