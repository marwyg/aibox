package host

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// nvidiaToolkitProgram is the program of the NVIDIA Container Toolkit.
const nvidiaToolkitProgram = "nvidia-ctk"

// NvidiaCardDescriptionCommand is the command that DescribeNvidiaCard runs, as
// the user would type it. It is shown in the activity log and in errors.
const NvidiaCardDescriptionCommand = nvidiaToolkitProgram + " cdi generate --format=json"

// DescribeNvidiaCard asks the NVIDIA Container Toolkit for the current
// description of the NVIDIA graphics card in the CDI format, as JSON: which
// device files, libraries and programs a container needs to use the card.
//
// The description is made new every time, rather than read from the one the
// toolkit keeps in /etc/cdi or /var/run/cdi, for two reasons: the toolkit keeps
// it as YAML, which Go cannot read without an extra library, and a kept copy
// can be out of date after an update of the driver. Making it takes a fraction
// of a second and needs no administrator rights.
func DescribeNvidiaCard() ([]byte, error) {
	program, arguments, _ := strings.Cut(NvidiaCardDescriptionCommand, " ")
	command := exec.Command(program, strings.Fields(arguments)...)
	var errorOutput bytes.Buffer
	command.Stderr = &errorOutput

	description, err := command.Output()
	if err == nil {
		return description, nil
	}
	if errors.Is(err, exec.ErrNotFound) {
		return nil, fmt.Errorf("the program %q of the NVIDIA Container Toolkit was not found", nvidiaToolkitProgram)
	}
	// The toolkit reports every step on its error output; the reason for a
	// failure is in the last line.
	lines := strings.Split(strings.TrimSpace(errorOutput.String()), "\n")
	return nil, fmt.Errorf("`%s` failed: %w: %s", NvidiaCardDescriptionCommand, err, lines[len(lines)-1])
}
