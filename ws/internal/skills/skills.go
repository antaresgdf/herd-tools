// Package skills installs Herdr's agent skills for the coding agents on this
// computer. Each skill folder agents read (~/.agents/skills, which many agents
// share, or an agent's own) gets its own copy, so installing for one agent
// never changes what another reads. A skill holds no manual of its own: it
// loads the one the installed herdr-app or hc prints, so it never falls behind
// them.
package skills

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Skill is one skill this package installs.
type Skill struct {
	Name        string
	Description string
	Command     string // prints the manual
}

// Herdr are the skills of Herdr's two programs.
var Herdr = []Skill{
	{
		Name: "herdr-app",
		Description: "Drive the Herdr app window with the `herdr-app` CLI. Use for showing spaces, tabs and panes " +
			"(space.new, tab.new, pane.split, agent.focus), inspecting the window (ls, status, commands, shot), and " +
			"customizing Herdr layouts, keys, settings, themes or mods in ~/.config/herdr-app.",
		Command: "herdr-app --skill",
	},
	{
		Name: "herdr-core",
		Description: "Run and coordinate programs and coding agents in persistent herdr-core terminals with the `hc` CLI. " +
			"Use for delegating tasks to agents (hc run --bg, templates), waiting on them (hc wait), messaging, reading " +
			"their screens, slow builds/tests in background terminals, remote machines (hc run/exec/file --on), and " +
			"handling <hc from=...> reports.",
		Command: "hc --skill",
	},
}

// Find returns the skill of that name.
func Find(name string) (Skill, error) {
	for _, s := range Herdr {
		if s.Name == name {
			return s, nil
		}
	}
	return Skill{}, fmt.Errorf("unknown skill %q", name)
}

func (s Skill) frontmatter() string {
	return fmt.Sprintf("---\nname: %s\ndescription: %s\nallowed-tools: Bash(%s)\n---\n", s.Name, s.Description, s.Command)
}

// Document is the SKILL.md this package writes. Claude Code replaces the !`…`
// line with the manual when it loads the skill; other agents read the sentence
// and run the command themselves.
func (s Skill) Document() string {
	return s.frontmatter() + fmt.Sprintf("\nThe manual below is printed by `%[1]s`. If it is not here, run `%[1]s` and follow it.\n\n!`%[1]s`\n", s.Command)
}

// legacy are documents this package may replace: the stub Herdr's setup wrote.
func (s Skill) legacy() []string {
	return []string{s.frontmatter() + fmt.Sprintf("\n!`%s`\n", s.Command)}
}

// own reports whether a SKILL.md is one this package or Herdr wrote.
func (s Skill) own(doc string) bool {
	return doc == s.Document() || slices.Contains(s.legacy(), doc)
}

// Where agents read skills. Agents not listed in either table are not supported.
var (
	// canonicalReaders read ~/.agents/skills themselves.
	canonicalReaders = []string{"amp", "codex", "command-code", "copilot", "crush", "dsh-tui", "gemini", "goose", "kimi", "muse", "omp", "opencode", "pi", "qoder"}
	// ownFolders are agents with a folder of their own, relative to home.
	ownFolders = map[string][]string{
		"antigravity": {".gemini", "config", "skills"},
		"claude":      {".claude", "skills"},
		"cursor":      {".cursor", "skills"},
		"droid":       {".factory", "skills"},
		"grok":        {".grok", "skills"},
		"kiro":        {".kiro", "skills"},
	}
)

// CanonicalID names the target of ~/.agents/skills.
const CanonicalID = "agents"

// States of a skill in a target.
const (
	Installed = "installed" // this package's current document
	Outdated  = "outdated"  // an older copy this package or Herdr wrote
	Missing   = "missing"
	Modified  = "modified" // something else is there: the person's own
)

// Target is a folder agents read skills from.
type Target struct {
	ID     string            `json:"id"` // CanonicalID or an agent's key
	Dir    string            `json:"dir"`
	Agents []string          `json:"agents"` // the given agents that read it
	Skills map[string]string `json:"skills"` // skill name -> state
}

// Report is where each given agent reads skills and what each folder holds.
type Report struct {
	Targets     []Target `json:"targets"`
	Unsupported []string `json:"unsupported"` // agents whose skill folder is unknown
}

// Home is a home folder with the targets in it.
type Home struct {
	Dir string
	// Trash moves a path away where the person can bring it back.
	Trash func(ctx context.Context, path string) error
}

func (h Home) canonical() string { return filepath.Join(h.Dir, ".agents", "skills") }

func (h Home) targetDir(id string) (string, error) {
	if id == CanonicalID {
		return h.canonical(), nil
	}
	seg, ok := ownFolders[id]
	if !ok {
		return "", fmt.Errorf("unknown skill folder %q", id)
	}
	return filepath.Join(append([]string{h.Dir}, seg...)...), nil
}

// Status reports the targets of the given agents: ~/.agents/skills when one of
// them reads it, then each folder of their own. Every target holds its own copy.
func (h Home) Status(agents []string) (Report, error) {
	r := Report{Targets: []Target{}, Unsupported: []string{}}
	canon := Target{ID: CanonicalID, Dir: h.canonical(), Agents: []string{}}
	var own []Target
	for _, a := range agents {
		switch {
		case slices.Contains(canonicalReaders, a):
			canon.Agents = append(canon.Agents, a)
		case ownFolders[a] != nil:
			dir, _ := h.targetDir(a)
			own = append(own, Target{ID: a, Dir: dir, Agents: []string{a}})
		default:
			r.Unsupported = append(r.Unsupported, a)
		}
	}
	slices.SortFunc(own, func(a, b Target) int { return strings.Compare(a.ID, b.ID) })
	targets := own
	if len(canon.Agents) > 0 {
		targets = append([]Target{canon}, own...)
	}
	for _, t := range targets {
		t.Skills = map[string]string{}
		for _, s := range Herdr {
			state, err := h.state(t.ID, s)
			if err != nil {
				return Report{}, err
			}
			t.Skills[s.Name] = state
		}
		r.Targets = append(r.Targets, t)
	}
	return r, nil
}

// path is where the target holds the skill.
func (h Home) path(id string, s Skill) (string, error) {
	dir, err := h.targetDir(id)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, s.Name), nil
}

// state is what the target holds for the skill. Only a folder with a SKILL.md
// this package or Herdr wrote is Herdr's; a link is the person's.
func (h Home) state(id string, s Skill) (string, error) {
	path, err := h.path(id, s)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Missing, nil
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return Modified, nil
	}
	file := filepath.Join(path, "SKILL.md")
	if info, err := os.Lstat(file); errors.Is(err, os.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return Modified, nil
	} else if err != nil {
		return "", err
	}
	doc, err := os.ReadFile(file)
	switch {
	case err != nil:
		return "", err
	case string(doc) == s.Document():
		return Installed, nil
	case s.own(string(doc)):
		return Outdated, nil
	default:
		return Modified, nil
	}
}

// discard takes away what a target holds for a skill: a link is removed, a
// folder or file goes to the Trash.
func (h Home) discard(ctx context.Context, path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return os.Remove(path)
	}
	return h.Trash(ctx, path)
}

// Install writes the skill into the target and touches no other folder. An
// older copy goes to the Trash; something the person made goes only with force.
func (h Home) Install(ctx context.Context, id string, s Skill, force bool) error {
	path, err := h.path(id, s)
	if err != nil {
		return err
	}
	state, err := h.state(id, s)
	if err != nil {
		return err
	}
	switch state {
	case Installed:
		return nil
	case Modified:
		if !force {
			return fmt.Errorf("%s holds a skill that Herdr did not write: replace it to install", path)
		}
		fallthrough
	case Outdated:
		if err := h.discard(ctx, path); err != nil {
			return err
		}
	}
	return writeAtomic(filepath.Join(path, "SKILL.md"), s.Document())
}

// Remove moves Herdr's copy of the skill in the target to the Trash. What the
// person made stays.
func (h Home) Remove(ctx context.Context, id string, s Skill) error {
	path, err := h.path(id, s)
	if err != nil {
		return err
	}
	state, err := h.state(id, s)
	if err != nil {
		return err
	}
	switch state {
	case Missing:
		return nil
	case Modified:
		return fmt.Errorf("%s holds a skill that Herdr did not write: remove it by hand", path)
	}
	return h.Trash(ctx, path)
}

// writeAtomic writes a file through a temporary one, so readers never see half of it.
func writeAtomic(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".SKILL-*")
	if err != nil {
		return err
	}
	_, err = tmp.WriteString(text)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
