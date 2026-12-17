package cli

import (
	"runtime/debug"
	"testing"
)

func TestVersionOfBuild(t *testing.T) {
	for _, test := range []struct {
		name    string
		written string
		isKnown bool
		want    string
	}{
		{"a release has the number of its git tag", "v0.1.0", true, "0.1.0"},
		{"a build between releases names its commit", "v0.1.1-0.20261217063540-aeb2fc1f4d49", true, "0.1.1-0.20261217063540-aeb2fc1f4d49"},
		{"a build without git history", "(devel)", true, "development"},
		{"a build that says nothing about its version", "", true, "development"},
		{"a program without build information", "", false, "development"},
	} {
		var build *debug.BuildInfo
		if test.isKnown {
			build = &debug.BuildInfo{Main: debug.Module{Version: test.written}}
		}
		if got := versionOfBuild(build, test.isKnown); got != test.want {
			t.Errorf("%s: got %q, want %q", test.name, got, test.want)
		}
	}
}
