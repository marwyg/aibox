package distro

import "testing"

func TestFedoraRecognisesAPackageThatDoesNotExist(t *testing.T) {
	cases := map[string]string{
		"No match for argument: claude":                             "claude",
		"  No match for argument: foo-bar ":                         "foo-bar",
		"No match for argument: ":                                   "",
		`Package "curl-8.21.0-9.fc45.x86_64" is already installed.`: "",
	}
	for line, want := range cases {
		got, isMissing := Fedora{}.MissingPackage(line)
		if got != want || isMissing != (want != "") {
			t.Errorf("MissingPackage(%q) = %q, %v; want %q", line, got, isMissing, want)
		}
	}
}
