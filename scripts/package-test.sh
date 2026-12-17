#!/usr/bin/env bash
#
# Checks an aibox that was installed from its RPM or .deb: the program runs, and
# the shells find the files for the tab key. It creates no box; that is what
# scripts/host-test.sh does.
#
# GitHub runs this after installing each package (.github/workflows/check.yml).
#
# Usage:   scripts/package-test.sh

set -eu

echo "== The program"
test "$(command -v aibox)" = /usr/bin/aibox
aibox --version

echo "== Its podman"
podman --version

echo "== Tab completion"
test -s /usr/share/bash-completion/completions/aibox
test -s /usr/share/fish/vendor_completions.d/aibox.fish
# Debian's zsh and everyone else's look in different folders.
test -s /usr/share/zsh/site-functions/_aibox || test -s /usr/share/zsh/vendor-completions/_aibox
# The question these files ask aibox when the user types "aibox reb" and presses
# the tab key.
suggestion="$(aibox __complete reb | head -n 1)"
test "${suggestion%%$'\t'*}" = rebuild

echo "== Licenses"
find /usr/share/licenses/aibox /usr/share/doc/aibox -name 'LICENSE*' -path '*cobra*' 2>/dev/null | grep -q .

echo "The package works."
