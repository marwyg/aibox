package containerfile

import (
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/marwyg/aibox/internal/agents"
	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/distro"
	"github.com/marwyg/aibox/internal/host"
)

// update is set by `make update-golden`, which runs the tests of this package
// with -update. The golden tests then write the current output to testdata/
// instead of comparing with it.
var update = flag.Bool("update", false, "rewrite the golden files in testdata/ with the current output")

// waylandHost is a typical Wayland desktop with an AMD or Intel GPU.
func waylandHost() host.Host {
	return host.Host{
		Username:      "anna",
		UserID:        1000,
		HomeDirectory: "/home/anna",
		WaylandSocket: "/run/user/1000/wayland-0",
		RenderDevices: []string{"/dev/dri/renderD128"},
	}
}

// openBox is a box on waylandHost with systemd, windows on the host desktop and
// the graphics card all switched on. The recommended defaults switch the last two off.
func openBox() box.Box {
	draft := box.RecommendedDefaults(waylandHost())
	draft.Display = box.DisplayWayland
	draft.GPU = true
	draft.PortCount = 3
	draft.Name = "webshop"
	return box.Resolve(draft, waylandHost())
}

// serverHost is a machine without a desktop and without a GPU. Its user has a
// different id than the usual 1000, to show where the id ends up.
func serverHost() host.Host {
	return host.Host{
		Username:      "ben",
		UserID:        1001,
		HomeDirectory: "/home/ben",
	}
}

// minimalBox has every optional feature switched off and only a few packages.
func minimalBox() box.Box {
	return box.Box{
		Name:         "scratch",
		Distribution: "fedora",
		Release:      "43",
		Systemd:      false,
		Packages:     []string{"git", "curl"},
		User:         "ben",
		SharedFolder: "/home/ben/aibox/scratch",
		Display:      box.DisplayOff,
		GPU:          false,
	}
}

// withDistribution returns the box with another distribution, so that comparing the
// golden files shows what differs between two of them.
func withDistribution(changedBox box.Box, distribution distro.Distro) box.Box {
	changedBox.ChangeDistribution(distribution)
	return changedBox
}

func TestGenerateMatchesGoldenFiles(t *testing.T) {
	tests := []struct {
		name       string
		box        box.Box
		host       host.Host
		goldenFile string
	}{
		{"recommended box with systemd, display and GPU", openBox(), waylandHost(), "open.Containerfile"},
		{"minimal box without systemd, display and GPU", minimalBox(), serverHost(), "minimal.Containerfile"},
		{"recommended box with Ubuntu", withDistribution(openBox(), distro.Ubuntu{}), waylandHost(), "ubuntu.Containerfile"},
		{"recommended box with Debian", withDistribution(openBox(), distro.Debian{}), waylandHost(), "debian.Containerfile"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Generate promises correct output only for valid boxes, so the
			// examples must be valid.
			if err := box.Validate(test.box, test.host); err != nil {
				t.Fatalf("the test box is not valid: %v", err)
			}

			got, err := Generate(test.box, test.host, nil)
			if err != nil {
				t.Fatalf("Generate failed: %v", err)
			}
			compareWithGoldenFile(t, test.goldenFile, got)
		})
	}
}

// compareWithGoldenFile fails the test when got differs from the file in testdata/.
// With -update it writes got to that file instead.
func compareWithGoldenFile(t *testing.T, fileName, got string) {
	t.Helper()
	path := filepath.Join("testdata", fileName)

	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatalf("updating the golden file: %v", err)
		}
		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the golden file (create it with `make update-golden`): %v", err)
	}
	if got != string(want) {
		t.Errorf("the output differs from %s.\n"+
			"If the change is intended, run `make update-golden` and review the diff.\n"+
			"--- got ---\n%s\n--- want ---\n%s", path, got, want)
	}
}

func TestGenerateRefusesUnknownDistribution(t *testing.T) {
	resolvedBox := minimalBox()
	resolvedBox.Distribution = "templeos"

	got, err := Generate(resolvedBox, serverHost(), nil)

	if err == nil {
		t.Fatal("expected an error for an unknown distribution, got none")
	}
	if got != "" {
		t.Errorf("expected no Containerfile next to the error, got:\n%s", got)
	}
	for _, expected := range []string{`"templeos"`, `"scratch"`} {
		if !strings.Contains(err.Error(), expected) {
			t.Errorf("the error should mention %s, got: %v", expected, err)
		}
	}
}

func TestPackagesAreSortedAndWithoutDuplicates(t *testing.T) {
	resolvedBox := minimalBox()
	// sudo is also one of the packages aibox adds itself, and zip is listed twice.
	resolvedBox.Packages = []string{"zip", "sudo", "git", "zip", "curl"}

	containerfile, err := Generate(resolvedBox, serverHost(), nil)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	want := `RUN dnf install -y \
        curl \
        git \
        shadow-utils \
        sudo \
        zip \
    && dnf clean all
`
	if !strings.Contains(containerfile, want) {
		t.Errorf("expected this package installation:\n%s\ngot this Containerfile:\n%s", want, containerfile)
	}
}

func TestGenerateDoesNotReorderThePackagesOfTheBox(t *testing.T) {
	resolvedBox := minimalBox()
	resolvedBox.Packages = []string{"zip", "git", "curl"}

	if _, err := Generate(resolvedBox, serverHost(), nil); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	want := []string{"zip", "git", "curl"}
	if !slices.Equal(resolvedBox.Packages, want) {
		t.Errorf("Generate changed the package list of the box to %v, want %v", resolvedBox.Packages, want)
	}
}

func TestNamesAndUserIDAppearWhereExpected(t *testing.T) {
	resolvedBox := minimalBox()
	resolvedBox.Name = "lab"
	resolvedBox.User = "carla"
	resolvedBox.Release = "42"
	resolvedBox.Systemd = true
	hostFacts := serverHost()
	hostFacts.UserID = 1234

	containerfile, err := Generate(resolvedBox, hostFacts, nil)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	expectedParts := map[string]string{
		"the box name in the header":          `# Containerfile of the box "lab", generated by aibox.`,
		"the command that changes settings":   "aibox edit lab",
		"the release in the base image":       "FROM registry.fedoraproject.org/fedora:42\n",
		"the labels, before every RUN step":   "LABEL aibox=true aibox.build-steps=2\n",
		"the user id of the box user":         "        --uid 1234 \\\n",
		"the home directory of the box user":  "        --home-dir /home/carla \\\n",
		"the name of the box user":            "        --shell /bin/bash \\\n        carla\n",
		"the sudo rule for the box user":      "RUN echo 'carla ALL=(ALL) NOPASSWD: ALL' > /etc/sudoers.d/aibox \\\n    && chmod 0440 /etc/sudoers.d/aibox\n",
		"the shared folder owned by the user": "RUN mkdir /home/carla/host-share \\\n    && chown carla:carla /home/carla/host-share\n",
		"the prompt example":                  "[carla@lab (aibox) ~]$",
		"lingering for the box user":          "    && touch /var/lib/systemd/linger/carla \\\n",
		"the runtime directory of the user":   "create /run/user/1234.",
	}
	for description, part := range expectedParts {
		if !strings.Contains(containerfile, part) {
			t.Errorf("%s is missing; expected to find:\n%s", description, part)
		}
	}
}

func TestStartCommandDependsOnSystemd(t *testing.T) {
	tests := []struct {
		name    string
		systemd bool
		want    string
		notWant string
	}{
		{"boots systemd when the box uses it", true, `CMD ["/sbin/init"]`, "sleep"},
		{"sleeps forever when the box does not use systemd", false, `CMD ["sleep", "infinity"]`, "systemctl"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resolvedBox := minimalBox()
			resolvedBox.Systemd = test.systemd

			containerfile, err := Generate(resolvedBox, serverHost(), nil)
			if err != nil {
				t.Fatalf("Generate failed: %v", err)
			}

			if !strings.HasSuffix(containerfile, test.want+"\n") {
				t.Errorf("the Containerfile should end with %s, got:\n%s", test.want, containerfile)
			}
			if strings.Contains(containerfile, test.notWant) {
				t.Errorf("the Containerfile should not contain %q, got:\n%s", test.notWant, containerfile)
			}
		})
	}
}

// The script is copied with a heredoc that ends at the first line that is exactly
// "EOF". This test makes sure the whole script arrives in the box, unchanged.
func TestShellProfileIsCopiedCompletely(t *testing.T) {
	containerfile, err := Generate(minimalBox(), serverHost(), nil)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	_, afterHeredocStart, found := strings.Cut(containerfile, "COPY <<'EOF' /etc/profile.d/aibox.sh\n")
	if !found {
		t.Fatalf("no heredoc with a quoted EOF found in:\n%s", containerfile)
	}
	copiedScript, _, found := strings.Cut(afterHeredocStart, "EOF\n")
	if !found {
		t.Fatalf("the heredoc is never closed in:\n%s", containerfile)
	}
	if copiedScript != shellProfileScript {
		t.Errorf("the heredoc ends too early; this is what would be copied:\n%s", copiedScript)
	}
}

func TestTheAgentsOfABoxGetTheirPackagesAndTheirFoldersOnPath(t *testing.T) {
	chosen, _ := agents.Builtin().Chosen([]string{"claude-code", "opencode"})

	containerfile, err := Generate(minimalBox(), serverHost(), chosen)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"        curl \\\n",
		"        tar \\\n",
		`case ":$PATH:" in *":$HOME/.local/bin:"*) ;; *) PATH="$HOME/.local/bin:$PATH" ;; esac`,
		`case ":$PATH:" in *":$HOME/.opencode/bin:"*) ;; *) PATH="$HOME/.opencode/bin:$PATH" ;; esac`,
	} {
		if !strings.Contains(containerfile, want) {
			t.Errorf("the Containerfile should contain %q, got:\n%s", want, containerfile)
		}
	}
	if strings.Count(containerfile, `PATH="$HOME/.local/bin:$PATH"`) != 1 {
		t.Error("a folder that two agents share should be added once")
	}
	// The agents themselves are installed when the box runs, not in the image.
	if strings.Contains(containerfile, "install.sh") {
		t.Error("the installers of the agents must not run during the build")
	}
}

func TestThePathOfTheAgentsWorksInAShellAndIsAddedOnlyOnce(t *testing.T) {
	chosen, _ := agents.Builtin().Chosen([]string{"opencode"})
	script := agentsPath(chosen)

	// Reading the profile twice, as nested shells do, must not add the folder twice.
	output, err := exec.Command("sh", "-c", script+script+`echo "$PATH"`).Output()
	if err != nil {
		t.Fatal(err)
	}
	path := strings.TrimSpace(string(output))
	if strings.Count(path, "/.opencode/bin") != 1 || !strings.HasPrefix(path, os.Getenv("HOME")+"/.opencode/bin:") {
		t.Errorf("got PATH %q", path)
	}
}

func TestABoxWithoutAgentsHasNoAgentPath(t *testing.T) {
	if agentsPath(nil) != "" {
		t.Error("a box without agents should get no extra PATH lines")
	}
}
