// Package agents knows the AI agents that aibox can install in a box: their
// names, how they are installed, and how aibox finds out that one is installed.
//
// The entries live in agents.toml, next to this file, not in code: installers of
// these tools change now and then, and a change should be a one-line edit. A user
// can change an entry, or add one, in a file of the same format (see Load), so
// that a changed installer never has to wait for a new release of aibox.
package agents

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

//go:embed agents.toml
var builtinFile string

// Agent is one AI agent that aibox can install.
type Agent struct {
	// ID is the key of the entry, for example "claude-code". box.toml stores it.
	ID string `toml:"-"`

	Title       string `toml:"title"`
	Description string `toml:"description"`
	Website     string `toml:"website"`

	// Install is a shell command that installs the agent. It runs in a login
	// shell as the box user, in the home directory of the box.
	Install string `toml:"install"`

	// Check is a shell command that succeeds when the agent is installed.
	Check string `toml:"check"`

	// Path lists folders in the home directory, such as ".local/bin", that hold
	// the commands of the agent. Every shell in the box adds them to PATH.
	Path []string `toml:"path"`

	// Packages lists, per distribution, the packages the installer needs, such as
	// curl. They are installed when the box is built.
	Packages map[string][]string `toml:"packages"`

	// ChangedByUser is true when the user's file changes or adds this agent. When
	// its installer fails, that file is the first place to look.
	ChangedByUser bool `toml:"-"`
}

// Catalog is the list of agents aibox knows, sorted by title.
type Catalog struct {
	agents []Agent

	// userFile is the file in which the user can change or add agents, whether it
	// exists or not. It is "" for the built-in agents alone.
	userFile string
}

var (
	idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

	// packagePattern is the rule of package box for package names. The names are
	// written into the Containerfile unquoted, so nothing else may get through.
	packagePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+._-]*$`)
)

// Builtin returns the agents that come with aibox.
func Builtin() Catalog {
	catalog, err := parse(builtinFile, Catalog{}, "")
	if err != nil {
		// The file is part of aibox and checked by its tests.
		panic(err)
	}
	return catalog
}

// Load returns the built-in agents, changed and extended by the file at
// userFile, when that file exists. An entry in the user's file with the key of a
// built-in agent changes only the fields it names.
// When the file cannot be used, Load returns the built-in agents and the error.
func Load(userFile string) (Catalog, error) {
	builtin := Builtin()
	builtin.userFile = userFile

	content, err := os.ReadFile(userFile)
	if errors.Is(err, os.ErrNotExist) {
		return builtin, nil
	}
	if err != nil {
		return builtin, err
	}
	catalog, err := parse(string(content), builtin, userFile)
	catalog.userFile = userFile
	return catalog, err
}

// parse reads a file of agents on top of the agents of base. userFile is the
// path of the user's file, or "" for the built-in list.
func parse(content string, base Catalog, userFile string) (Catalog, error) {
	source := userFile
	if userFile == "" {
		source = "the built-in list of agents"
	}
	var entries map[string]toml.Primitive
	metadata, err := toml.Decode(content, &entries)
	if err != nil {
		return base, fmt.Errorf("reading %s: %w", source, err)
	}

	agents := slices.Clone(base.agents)
	for id, entry := range entries {
		if !idPattern.MatchString(id) {
			return base, fmt.Errorf("reading %s: %q is not usable as the name of an agent; "+
				"use lowercase letters, digits and hyphens", source, id)
		}
		index := slices.IndexFunc(agents, func(known Agent) bool { return known.ID == id })
		agent := Agent{ID: id}
		if index >= 0 {
			agent = agents[index]
		}
		// Decoding into a filled-in agent changes only the fields the entry names.
		if err := metadata.PrimitiveDecode(entry, &agent); err != nil {
			return base, fmt.Errorf("reading agent %q in %s: %w", id, source, err)
		}
		agent.ID = id
		agent.ChangedByUser = userFile != ""
		if problem := agent.problem(); problem != "" {
			return base, fmt.Errorf("reading agent %q in %s: %s", id, source, problem)
		}
		if index >= 0 {
			agents[index] = agent
		} else {
			agents = append(agents, agent)
		}
	}

	// What is left over is a name that no agent has, most likely a misspelled one.
	// With "instal" instead of "install" the user's command would never be used,
	// and the built-in one would run in its place without a word.
	if unknown := metadata.Undecoded(); len(unknown) > 0 {
		return base, fmt.Errorf("reading %s: it contains %q, which aibox does not know; check the spelling "+
			"(the fields are title, description, website, install, check, path and packages)", source, unknown[0].String())
	}

	slices.SortFunc(agents, func(a, b Agent) int { return strings.Compare(a.Title, b.Title) })
	return Catalog{agents: agents}, nil
}

// problem says what keeps an entry from being used, or returns "".
func (agent Agent) problem() string {
	switch {
	case strings.TrimSpace(agent.Title) == "":
		return "it needs a title"
	case strings.TrimSpace(agent.Install) == "":
		return "it needs an install command"
	case strings.TrimSpace(agent.Check) == "":
		return "it needs a check command"
	}
	for _, folder := range agent.Path {
		if folder == "" || strings.HasPrefix(folder, "/") || slices.Contains(strings.Split(folder, "/"), "..") ||
			strings.ContainsAny(folder, "\"'`$\\ \n") {
			return fmt.Sprintf("the path %q must be a plain folder inside the home directory, such as \".local/bin\"", folder)
		}
	}
	for distribution, names := range agent.Packages {
		for _, name := range names {
			if !packagePattern.MatchString(name) {
				return fmt.Sprintf("the package %q for %s is not a usable package name", name, distribution)
			}
		}
	}
	return ""
}

// All returns every agent, sorted by title.
func (catalog Catalog) All() []Agent {
	return slices.Clone(catalog.agents)
}

// Find returns the agent with the given ID.
func (catalog Catalog) Find(id string) (Agent, bool) {
	index := slices.IndexFunc(catalog.agents, func(agent Agent) bool { return agent.ID == id })
	if index < 0 {
		return Agent{}, false
	}
	return catalog.agents[index], true
}

// Chosen returns the agents with the given IDs, in the order of the IDs, and the
// IDs that the catalog does not know.
func (catalog Catalog) Chosen(ids []string) (chosen []Agent, unknown []string) {
	for _, id := range ids {
		if agent, known := catalog.Find(id); known {
			chosen = append(chosen, agent)
		} else {
			unknown = append(unknown, id)
		}
	}
	return chosen, unknown
}

// UserFile returns the file in which the user can change or add agents, or ""
// when the catalog holds only the built-in agents.
func (catalog Catalog) UserFile() string {
	return catalog.userFile
}

// UnknownError is the problem of a box that names an agent the catalog does not
// know, for example after an entry was removed from the user's file. removal says
// how to take the agent out of the box, for example "untick it under AI agents";
// it is the first of the two ways out the message offers.
func (catalog Catalog) UnknownError(id, removal string) error {
	message := fmt.Sprintf("the AI agent %q is unknown to aibox; %s", id, removal)
	if catalog.userFile != "" {
		message += ", or describe it in " + catalog.userFile
	}
	return errors.New(message)
}
