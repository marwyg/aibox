#!/usr/bin/env bash
#
# Writes the files that the packages of a release contain besides the program:
# the tab completion for bash, zsh and fish, and the licenses of the Go libraries
# that are built into the program. Those licenses ask to be passed on with it.
#
# GoReleaser runs this before it builds (see .goreleaser.yaml), and so does COPR
# (see .copr/aibox.spec).
#
# Usage:   scripts/release-files.sh
# Result:  the folder release-files/, which git ignores.

set -eu

cd "$(dirname "$0")/.."

rm -rf release-files
mkdir -p release-files/completion release-files/licenses

# aibox writes an activity log when it runs. It goes to a folder that is deleted
# again, not to the log of the person who builds the packages.
data_home="$(mktemp -d)"
trap 'rm -rf "$data_home"' EXIT
go build -o "$data_home/aibox" ./cmd/aibox
for shell in bash zsh fish; do
	XDG_DATA_HOME="$data_home" "$data_home/aibox" completion "$shell" > "release-files/completion/aibox.$shell"
done

# Only the libraries that end up in the Linux program, not everything in go.mod.
libraries="$(GOOS=linux go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/aibox | sort -u)"
while read -r library folder; do
	# Go names no folder for libraries that were packed together with the source code.
	folder="${folder:-vendor/$library}"
	found=""
	for license in "$folder"/LICENSE* "$folder"/COPYING* "$folder"/NOTICE*; do
		[ -f "$license" ] || continue
		found="yes"
		install -D -m 644 "$license" "release-files/licenses/$library/$(basename "$license")"
	done
	[ -n "$found" ] || { echo "No license file found for $library in $folder." >&2; exit 1; }
done <<< "$libraries"

# The standard library of Go is in the program too. Fedora keeps its license apart.
for license in "$(go env GOROOT)/LICENSE" /usr/share/licenses/golang/LICENSE; do
	if [ -f "$license" ]; then
		install -D -m 644 "$license" release-files/licenses/go/LICENSE
		break
	fi
done
[ -f release-files/licenses/go/LICENSE ] || { echo "No license file found for Go." >&2; exit 1; }
