// Package xauthority prepares the key with which programs in a box prove to the
// X server of the desktop that they may connect.
//
// An X server lets in only programs that show its key, a random value that the
// desktop creates at login and writes into an Xauthority file. The file lists one
// entry per display: which computer and display the key is for, and the key itself.
// X programs pick the entry whose computer name is their own hostname. A box has
// another hostname than the computer it runs on, so the entries of the desktop's
// file would not match inside the box. ForBox therefore writes the key again in an
// entry that matches any hostname, which is what `xauth nmerge` with the family
// "ffff" does.
package xauthority

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// The family of an entry says what kind of connection it is for. Only two kinds
// matter for the local socket that a box gets.
const (
	familyLocal    = 256   // connections through a local socket, from the computer named in the entry
	familyWildcard = 65535 // connections from any computer
)

// The only kind of key that desktops use today.
const cookieKind = "MIT-MAGIC-COOKIE-1"

// entry is one entry of an Xauthority file.
type entry struct {
	family  uint16
	address []byte // the computer name for familyLocal
	display []byte // the display number as text, such as "0"; empty means every display
	kind    []byte // the kind of key, such as "MIT-MAGIC-COOKIE-1"
	key     []byte
}

// ForBox returns an Xauthority file for a box that connects to the display with
// the given number (such as "0" for DISPLAY=:0). It holds the keys of that display
// from the desktop's file, in entries that match any hostname, and nothing else:
// the box gets no keys for other displays or for connections over the network.
func ForBox(desktopFile []byte, displayNumber string) ([]byte, error) {
	entries, err := parse(desktopFile)
	if err != nil {
		return nil, err
	}

	var boxFile bytes.Buffer
	for _, found := range entries {
		isForLocalSocket := found.family == familyLocal || found.family == familyWildcard
		isForThisDisplay := len(found.display) == 0 || string(found.display) == displayNumber
		if !isForLocalSocket || !isForThisDisplay || string(found.kind) != cookieKind {
			continue
		}
		write(&boxFile, entry{
			family:  familyWildcard,
			display: []byte(displayNumber),
			kind:    found.kind,
			key:     found.key,
		})
	}
	if boxFile.Len() == 0 {
		return nil, fmt.Errorf("the Xauthority file holds no key for display :%s", displayNumber)
	}
	return boxFile.Bytes(), nil
}

// parse reads every entry of an Xauthority file. The file is a plain list of
// entries. Each entry is the family as a 16-bit number, followed by four fields
// (address, display, kind, key), each written as its length in 16 bits and then
// its bytes. All numbers are big-endian.
func parse(file []byte) ([]entry, error) {
	var entries []entry
	reader := bytes.NewReader(file)
	for reader.Len() > 0 {
		var parsed entry
		if err := binary.Read(reader, binary.BigEndian, &parsed.family); err != nil {
			return nil, errDamaged
		}
		for _, field := range []*[]byte{&parsed.address, &parsed.display, &parsed.kind, &parsed.key} {
			var length uint16
			if err := binary.Read(reader, binary.BigEndian, &length); err != nil {
				return nil, errDamaged
			}
			if int(length) > reader.Len() {
				return nil, errDamaged
			}
			*field = make([]byte, length)
			// Read cannot fail: the length was checked against what is left.
			_, _ = reader.Read(*field)
		}
		entries = append(entries, parsed)
	}
	return entries, nil
}

var errDamaged = errors.New("the Xauthority file is damaged: an entry ends early")

// write appends one entry in the format that parse reads.
func write(file *bytes.Buffer, written entry) {
	_ = binary.Write(file, binary.BigEndian, written.family)
	for _, field := range [][]byte{written.address, written.display, written.kind, written.key} {
		_ = binary.Write(file, binary.BigEndian, uint16(len(field)))
		file.Write(field)
	}
}
