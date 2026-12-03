package xauthority

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

// file builds an Xauthority file from entries.
func file(entries ...entry) []byte {
	var built bytes.Buffer
	for _, written := range entries {
		write(&built, written)
	}
	return built.Bytes()
}

func cookie(family uint16, address, display, key string) entry {
	return entry{family, []byte(address), []byte(display), []byte(cookieKind), []byte(key)}
}

func TestForBox(t *testing.T) {
	tests := []struct {
		name          string
		desktopFile   []byte
		displayNumber string
		want          []entry
	}{
		{
			name: "turns the entry for this computer into one for any hostname",
			// What mutter and KDE write: the key for the computer's own name.
			desktopFile:   file(cookie(familyLocal, "laptop", "0", "secret")),
			displayNumber: "0",
			want:          []entry{cookie(familyWildcard, "", "0", "secret")},
		},
		{
			name:          "keeps an entry that is already for any hostname",
			desktopFile:   file(cookie(familyWildcard, "", "1", "secret")),
			displayNumber: "1",
			want:          []entry{cookie(familyWildcard, "", "1", "secret")},
		},
		{
			name:          "uses an entry without display number for the box's display",
			desktopFile:   file(cookie(familyLocal, "laptop", "", "secret")),
			displayNumber: "0",
			want:          []entry{cookie(familyWildcard, "", "0", "secret")},
		},
		{
			name: "leaves out the keys of other displays, of network connections and of other kinds",
			desktopFile: file(
				cookie(familyLocal, "laptop", "1", "other display"),
				cookie(0, "\x7f\x00\x00\x01", "0", "network"), // family 0: connections over IPv4
				entry{familyLocal, []byte("laptop"), []byte("0"), []byte("XDM-AUTHORIZATION-1"), []byte("old kind")},
				cookie(familyLocal, "laptop", "0", "secret"),
			),
			displayNumber: "0",
			want:          []entry{cookie(familyWildcard, "", "0", "secret")},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := ForBox(test.desktopFile, test.displayNumber)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			gotEntries, err := parse(got)
			if err != nil {
				t.Fatalf("the written file cannot be read: %v", err)
			}
			if !reflect.DeepEqual(gotEntries, test.want) {
				t.Errorf("\n got %+v\nwant %+v", gotEntries, test.want)
			}
		})
	}
}

func TestForBoxRefusesFilesWithoutAUsableKey(t *testing.T) {
	tests := []struct {
		name          string
		desktopFile   []byte
		wantInMessage string
	}{
		{
			name:          "an empty file",
			desktopFile:   nil,
			wantInMessage: "no key for display :0",
		},
		{
			name:          "a file with keys for other displays only",
			desktopFile:   file(cookie(familyLocal, "laptop", "1", "secret")),
			wantInMessage: "no key for display :0",
		},
		{
			name:          "a file that ends in the middle of an entry",
			desktopFile:   file(cookie(familyLocal, "laptop", "0", "secret"))[:12],
			wantInMessage: "damaged",
		},
		{
			name:          "a file that ends after the family",
			desktopFile:   []byte{0x01},
			wantInMessage: "damaged",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := ForBox(test.desktopFile, "0")
			if err == nil || !strings.Contains(err.Error(), test.wantInMessage) {
				t.Errorf("got error %v, want one containing %q", err, test.wantInMessage)
			}
		})
	}
}
