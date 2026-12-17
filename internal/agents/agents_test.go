package agents

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/marwyg/aibox/internal/distro"
)

func TestBuiltinAgentsAreComplete(t *testing.T) {
	all := Builtin().All()

	var ids []string
	for _, agent := range all {
		ids = append(ids, agent.ID)
		if agent.problem() != "" || agent.Description == "" || agent.Website == "" {
			t.Errorf("agent %q is incomplete: %+v", agent.ID, agent)
		}
		if len(agent.Path) == 0 {
			t.Errorf("agent %q should say where its commands are", agent.ID)
		}
		for _, distribution := range distro.All() {
			if len(agent.Packages[distribution.Name()]) == 0 {
				t.Errorf("agent %q should name the packages its installer needs on %s", agent.ID, distribution.Name())
			}
		}
	}
	// Sorted by title: Antigravity CLI, Claude Code, OpenCode.
	if want := []string{"antigravity", "claude-code", "opencode"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("got agents %v, want %v", ids, want)
	}
}

func writeUserFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "agents.toml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadWithoutAUserFileGivesTheBuiltinAgents(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.toml")
	catalog, err := Load(missing)
	if err != nil || !reflect.DeepEqual(catalog.All(), Builtin().All()) {
		t.Errorf("got %+v, %v", catalog, err)
	}
	// The file does not exist yet, but it is where the user would describe an agent.
	if catalog.UserFile() != missing {
		t.Errorf("got user file %q", catalog.UserFile())
	}
}

func TestAUserFileChangesOnlyTheFieldsItNames(t *testing.T) {
	path := writeUserFile(t, "[claude-code]\ninstall = \"curl -fsSL https://example.org/new.sh | bash\"\n")

	catalog, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	claude, _ := catalog.Find("claude-code")
	builtin, _ := Builtin().Find("claude-code")
	if claude.Install != "curl -fsSL https://example.org/new.sh | bash" {
		t.Errorf("the install command was not replaced: %q", claude.Install)
	}
	if claude.Title != builtin.Title || claude.Check != builtin.Check || !reflect.DeepEqual(claude.Path, builtin.Path) {
		t.Errorf("fields the file does not name must keep their built-in values: %+v", claude)
	}
}

func TestAUserFileCanAddAnAgent(t *testing.T) {
	path := writeUserFile(t, `[aider]
title = "Aider"
install = "pipx install aider-chat"
check = "aider --version"
path = [".local/bin"]
packages = { fedora = ["pipx"] }
`)

	catalog, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	aider, found := catalog.Find("aider")
	if !found || aider.Packages["fedora"][0] != "pipx" {
		t.Errorf("the new agent is missing: %+v", aider)
	}
	if all := catalog.All(); all[0].ID != "aider" {
		t.Errorf("the agents should stay sorted by title, got %q first", all[0].ID)
	}
}

func TestAUserFileWithMistakesIsRefusedWithItsName(t *testing.T) {
	for name, content := range map[string]string{
		"not TOML":            "this is not toml\n",
		"name not usable":     "[\"Claude Code\"]\ntitle = \"x\"\ninstall = \"x\"\ncheck = \"x\"\n",
		"no install command":  "[new]\ntitle = \"New\"\ncheck = \"new --version\"\n",
		"path outside home":   "[claude-code]\npath = [\"/usr/bin\"]\n",
		"path leaving home":   "[claude-code]\npath = [\"../other\"]\n",
		"path with a quote":   "[claude-code]\npath = [\"bin\\\"; rm -rf ~\"]\n",
		"number for the text": "[claude-code]\ntitle = 3\n",
		// Without the refusal the built-in installer would run in place of the user's.
		"misspelled field":   "[claude-code]\ninstal = \"true\"\n",
		"package not usable": "[claude-code]\npackages = { fedora = [\"curl; rm -rf ~\"] }\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := writeUserFile(t, content)
			_, err := Load(path)
			if err == nil || !strings.Contains(err.Error(), path) {
				t.Errorf("expected an error that names the file, got %v", err)
			}
		})
	}
}

func TestChosenKeepsTheOrderAndReportsUnknownAgents(t *testing.T) {
	chosen, unknown := Builtin().Chosen([]string{"opencode", "gemini", "claude-code"})

	if len(chosen) != 2 || chosen[0].ID != "opencode" || chosen[1].ID != "claude-code" {
		t.Errorf("got %+v", chosen)
	}
	if !reflect.DeepEqual(unknown, []string{"gemini"}) {
		t.Errorf("got unknown %v", unknown)
	}
}

func TestUnknownErrorSaysHowToRemoveOrDescribeTheAgent(t *testing.T) {
	err := Builtin().UnknownError("gemini", "untick it")
	if want := `the AI agent "gemini" is unknown to aibox; untick it`; err.Error() != want {
		t.Errorf("got %v", err)
	}

	catalog, _ := Load("/home/anna/.config/aibox/agents.toml")
	err = catalog.UnknownError("gemini", "untick it")
	want := `the AI agent "gemini" is unknown to aibox; untick it, or describe it in /home/anna/.config/aibox/agents.toml`
	if err.Error() != want {
		t.Errorf("got %v", err)
	}
}

func TestAgentsFromTheUserFileAreMarked(t *testing.T) {
	path := writeUserFile(t, "[claude-code]\ninstall = \"true\"\n")

	catalog, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, agent := range catalog.All() {
		if agent.ChangedByUser != (agent.ID == "claude-code") {
			t.Errorf("agent %q: ChangedByUser is %v", agent.ID, agent.ChangedByUser)
		}
	}
}
