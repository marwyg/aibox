# SPDX-License-Identifier: Apache-2.0
#
# How COPR builds the RPM of aibox from its source code (see Makefile here). The
# RPM on the releases page comes from .goreleaser.yaml instead. Both must contain
# the same files.

# The version comes from the git tag. A source package has no git history, so the
# Makefile writes the version as aibox_version into the first line of this file.
%{!?aibox_version: %{error: build the source package with .copr/Makefile}}

# The program is built without what a debugger needs, like the one of a release.
%global debug_package %{nil}

Name:           aibox
Version:        %{aibox_version}
Release:        1%{?dist}
Summary:        Isolated development containers for AI coding agents
# aibox itself is Apache-2.0; the rest are the Go libraries in the program.
License:        Apache-2.0 AND BSD-3-Clause AND MIT
URL:            https://github.com/marwyg/aibox
Source0:        %{name}-%{version}.tar.gz

# aibox was never tried on another kind of processor.
ExclusiveArch:  x86_64
BuildRequires:  golang
Requires:       podman

%description
aibox creates isolated containers, called boxes, in which AI coding agents can
work without access to your private files. Each box is a rootless podman
container that shares exactly one folder with you.

%prep
%autosetup

%build
# Go must not download another version of itself or any library.
export GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0
scripts/release-files.sh
go build -trimpath -o aibox \
    -ldflags "-s -w -X github.com/marwyg/aibox/internal/cli.packagedVersion=%{version}" \
    ./cmd/aibox

%install
install -D -m 755 aibox %{buildroot}%{_bindir}/aibox
install -D -m 644 release-files/completion/aibox.bash %{buildroot}%{_datadir}/bash-completion/completions/aibox
install -D -m 644 release-files/completion/aibox.fish %{buildroot}%{_datadir}/fish/vendor_completions.d/aibox.fish
install -D -m 644 release-files/completion/aibox.zsh %{buildroot}%{_datadir}/zsh/site-functions/_aibox
mv release-files/licenses libraries

%check
# aibox takes its version from git when it can, and there is no git here.
test "$(XDG_DATA_HOME="$PWD" ./aibox --version)" = "aibox version %{version}"

%files
%license LICENSE NOTICE libraries
%{_bindir}/aibox
%{_datadir}/bash-completion/completions/aibox
%{_datadir}/fish/vendor_completions.d/aibox.fish
%{_datadir}/zsh/site-functions/_aibox
