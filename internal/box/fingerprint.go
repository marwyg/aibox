package box

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// SettingsFingerprint returns a short text that is the same for equal settings
// and differs when a setting differs.
//
// aibox puts it on the container of a box as a label. Settings are saved before
// a box is built, so that a failed build can be repeated. When that build fails or
// is stopped, or when box.toml is changed by hand and the box is not rebuilt, the
// saved settings say one thing and the container that exists is another. Comparing
// the label with the fingerprint of the saved settings shows that, and aibox can
// tell the user instead of letting them believe the box is what its settings say.
//
// Settings at their empty value (false, 0, "", an empty list) are left out. A
// later aibox with a new setting therefore gets the same fingerprint for an
// existing box as long as that setting is not used, and does not report every
// box as changed after an update.
func (savedBox Box) SettingsFingerprint() string {
	// Going through the TOML form means that exactly what box.toml holds counts.
	encoded, err := toml.Marshal(savedBox)
	if err != nil {
		return ""
	}
	var settings map[string]any
	if err := toml.Unmarshal(encoded, &settings); err != nil {
		return ""
	}

	names := make([]string, 0, len(settings))
	for name, value := range settings {
		if !isEmptySetting(value) {
			names = append(names, name)
		}
	}
	slices.Sort(names)

	var canonical strings.Builder
	for _, name := range names {
		fmt.Fprintf(&canonical, "%s=%v\n", name, settings[name])
	}
	sum := sha256.Sum256([]byte(canonical.String()))
	// 16 characters are far more than needed to tell the settings of one box apart.
	return hex.EncodeToString(sum[:])[:16]
}

func isEmptySetting(value any) bool {
	reflected := reflect.ValueOf(value)
	if reflected.Kind() == reflect.Slice {
		return reflected.Len() == 0
	}
	// The values come out of a TOML decoder, so they are plain texts, numbers and
	// truth values, which reflect can compare with their zero value.
	return reflected.IsZero()
}
