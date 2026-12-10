// Package project describes a ws project, marked by a .ws.json file in its
// root. A multi-repo project's root is not a git repository: it holds one
// clone per sub-project, and the config lists the clones that belong to the
// project. A monorepo project's root is the main checkout of its only
// repository.
package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"herdr-tools/ws/internal/agent"
	"herdr-tools/ws/internal/pathx"
)

// ConfigFile marks a project root and holds its Config.
const ConfigFile = ".ws.json"

// Reserved names cannot be linked or copied into a task root.
var reserved = []string{ConfigFile, StateFile, ".git"}

// Config is the content of ConfigFile.
type Config struct {
	// Link names files and folders of the project root that every task root
	// links to, such as AGENTS.md or .claude. Multi-repo only.
	Link []string `json:"link,omitempty"`
	// Copy names files of the project root that every task root gets its own
	// copy of, such as go.work. Multi-repo only.
	Copy []string `json:"copy,omitempty"`
	// Repos lists the repositories of a multi-repo project, keyed by folder
	// name. A clone in the root that is not listed is not part of the project.
	Repos map[string]RepoConfig `json:"repos,omitempty"`
	// Root makes the project a monorepo: the root is the main checkout of its
	// only repository, and a task root is that repository's worktree.
	Root *RepoConfig `json:"root,omitempty"`
	// Agents chooses the agents of the project: one for new tasks, one for
	// commit messages.
	Agents *Agents `json:"agents,omitempty"`
}

// Agents are the project's agent profiles; a nil profile is not chosen.
type Agents struct {
	// Task starts in the space of a new task.
	Task *agent.Profile `json:"task,omitempty"`
	// Commit writes commit messages; without it, the task's agent does.
	Commit *agent.Profile `json:"commit,omitempty"`
}

// Empty reports that no profile is chosen.
func (a *Agents) Empty() bool { return a == nil || a.Task == nil && a.Commit == nil }

// RepoConfig describes one repository of the project.
type RepoConfig struct {
	// URL is where the repository is cloned from: its origin.
	URL string `json:"url,omitempty"`
	// Copy names files, relative to the repository, copied from its main
	// checkout into the worktree, such as .env.
	Copy []string `json:"copy,omitempty"`
	// Setup is a command run in a new worktree, such as ["npm", "ci"].
	Setup []string `json:"setup,omitempty"`
}

// Project is a loaded project root.
type Project struct {
	Root   string // canonical path
	Config Config //
	// Repos names the repositories: the listed folders, sorted, or for a
	// monorepo the project's folder name.
	Repos []string
}

// ExcludePatterns are what ws writes to a monorepo's .git/info/exclude: its
// files must not show up as untracked in the root or in a task's worktree.
var ExcludePatterns = []string{"/" + ConfigFile, "/" + StateFile}

// StateFile marks a task root; package task reads and writes it.
const StateFile = ".ws-task.json"

// Name is the project's folder name.
func (p *Project) Name() string { return filepath.Base(p.Root) }

// Mono reports a monorepo project.
func (p *Project) Mono() bool { return p.Config.Root != nil }

// TasksDir is the folder that holds the project's task roots: a sibling of
// the root named <root>.tasks.
func (p *Project) TasksDir() string {
	return filepath.Join(filepath.Dir(p.Root), p.Name()+".tasks")
}

// RepoDir is the main checkout of repo: the root itself in a monorepo.
func (p *Project) RepoDir(repo string) string {
	if p.Mono() {
		return p.Root
	}
	return filepath.Join(p.Root, repo)
}

// TaskRepoDir is the worktree of repo in the task root dir: dir itself in a
// monorepo.
func (p *Project) TaskRepoDir(dir, repo string) string {
	if p.Mono() {
		return dir
	}
	return filepath.Join(dir, repo)
}

// Repo returns the settings of repo.
func (p *Project) Repo(repo string) RepoConfig {
	if p.Mono() {
		return *p.Config.Root
	}
	return p.Config.Repos[repo]
}

// ErrMono refuses a change of the repository list of a monorepo project.
var ErrMono = errors.New("a monorepo project has one repository, its root: it cannot add or remove repositories")

// Load reads the project at root.
func Load(root string) (*Project, error) {
	root, err := pathx.Canonical(root)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(root, ConfigFile))
	if err != nil {
		return nil, fmt.Errorf("read project config: %w", err)
	}
	cfg, err := parse(root, data)
	if err != nil {
		return nil, err
	}
	return New(root, cfg)
}

func parse(root string, data []byte) (Config, error) {
	var cfg Config
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", filepath.Join(root, ConfigFile), err)
	}
	return cfg, nil
}

// New checks cfg as the config of the canonical root. A listed repository may
// be missing on disk: ws check reports it.
func New(root string, cfg Config) (*Project, error) {
	p := &Project{Root: root, Config: cfg, Repos: slices.Sorted(maps.Keys(cfg.Repos))}
	if cfg.Root != nil {
		p.Repos = []string{p.Name()}
	}
	if err := p.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(root, ConfigFile), err)
	}
	return p, nil
}

// Create writes cfg as the config of root, which must not have one yet.
func Create(root string, cfg Config) (*Project, error) {
	root, err := pathx.Canonical(root)
	if err != nil {
		return nil, err
	}
	p, err := New(root, cfg)
	if err != nil {
		return nil, err
	}
	unlock, err := lock(root)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := write(root, cfg, false); err != nil {
		return nil, err
	}
	return p, nil
}

// Update changes the config of root with edit under a lock, so two edits do
// not overwrite each other, and writes it atomically. Nothing is written when
// edit fails or the result is not valid.
func Update(root string, edit func(*Config) error) (*Project, error) {
	root, err := pathx.Canonical(root)
	if err != nil {
		return nil, err
	}
	unlock, err := lock(root)
	if err != nil {
		return nil, err
	}
	defer unlock()
	data, err := os.ReadFile(filepath.Join(root, ConfigFile))
	if err != nil {
		return nil, fmt.Errorf("read project config: %w", err)
	}
	cfg, err := parse(root, data)
	if err != nil {
		return nil, err
	}
	if cfg.Repos == nil && cfg.Root == nil {
		cfg.Repos = map[string]RepoConfig{}
	}
	if err := edit(&cfg); err != nil {
		return nil, err
	}
	p, err := New(root, cfg)
	if err != nil {
		return nil, err
	}
	if err := write(root, cfg, true); err != nil {
		return nil, err
	}
	return p, nil
}

// lock takes an exclusive lock on the root folder; the config file itself is
// replaced on every write, so it cannot hold the lock.
func lock(root string) (func(), error) {
	f, err := os.Open(root)
	if err != nil {
		return nil, fmt.Errorf("lock project root: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("lock project root: %w", err)
	}
	return func() { _ = f.Close() }, nil
}

// write stores cfg through a temporary file. Without replace it fails when
// the config exists.
func write(root string, cfg Config, replace bool) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode project config: %w", err)
	}
	dst := filepath.Join(root, ConfigFile)
	tmp, err := os.CreateTemp(root, ConfigFile+".*")
	if err != nil {
		return fmt.Errorf("write project config: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, werr := tmp.Write(append(data, '\n'))
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return fmt.Errorf("write project config: %w", err)
	}
	if replace {
		err = os.Rename(tmp.Name(), dst)
	} else {
		// A hard link never replaces an existing file.
		err = os.Link(tmp.Name(), dst)
	}
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s already exists", dst)
	}
	if err != nil {
		return fmt.Errorf("write project config: %w", err)
	}
	return nil
}

// Detect returns the sub-folders of root that are git checkouts, sorted,
// whether the config lists them or not.
func Detect(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("read project root: %w", err)
	}
	repos := []string{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		_, err := os.Lstat(filepath.Join(root, e.Name(), ".git"))
		switch {
		case err == nil:
			repos = append(repos, e.Name())
		case !errors.Is(err, fs.ErrNotExist):
			return nil, fmt.Errorf("inspect %s: %w", e.Name(), err)
		}
	}
	slices.Sort(repos)
	return repos, nil
}

// ValidName checks that name works as one folder of the project root.
func ValidName(name string) error {
	switch {
	case name == "" || name == "." || name == ".." || strings.ContainsRune(name, filepath.Separator):
		return fmt.Errorf("%q must be one file or folder name of the project root", name)
	case slices.Contains(reserved, name):
		return fmt.Errorf("%q is reserved", name)
	}
	return nil
}

func (p *Project) validate() error {
	if a := p.Config.Agents; a != nil {
		for key, prof := range map[string]*agent.Profile{"task": a.Task, "commit": a.Commit} {
			if prof == nil {
				continue
			}
			if err := prof.Check(); err != nil {
				return fmt.Errorf("agents.%s: %w", key, err)
			}
		}
	}
	if p.Mono() {
		if len(p.Config.Repos) > 0 || len(p.Config.Link) > 0 || len(p.Config.Copy) > 0 {
			return errors.New("root (a monorepo) excludes repos, link and copy")
		}
		return validateRepo("root", *p.Config.Root)
	}
	if len(p.Repos) == 0 {
		return errors.New("repos lists no repository; a monorepo sets root instead")
	}
	seen := map[string]bool{}
	for _, name := range slices.Concat(p.Config.Link, p.Config.Copy) {
		if err := ValidName(name); err != nil {
			return fmt.Errorf("link/copy entry %w", err)
		}
		switch {
		case slices.Contains(p.Repos, name):
			return fmt.Errorf("link/copy entry %q is a repository", name)
		case seen[name]:
			return fmt.Errorf("link/copy entry %q is listed twice", name)
		}
		seen[name] = true
	}
	for repo, rc := range p.Config.Repos {
		if err := ValidName(repo); err != nil {
			return fmt.Errorf("repos: %w", err)
		}
		if err := validateRepo("repos."+repo, rc); err != nil {
			return err
		}
	}
	return nil
}

func validateRepo(key string, rc RepoConfig) error {
	for _, rel := range rc.Copy {
		if !local(rel) {
			return fmt.Errorf("%s.copy: %q must be a relative path inside the repository", key, rel)
		}
		if filepath.Clean(rel) == StateFile {
			return fmt.Errorf("%s.copy: %q is reserved", key, rel)
		}
	}
	if rc.Setup != nil && (len(rc.Setup) == 0 || rc.Setup[0] == "") {
		return fmt.Errorf("%s.setup: needs a program name", key)
	}
	return nil
}

// local reports whether rel stays inside its base and does not touch .git.
func local(rel string) bool {
	if !filepath.IsLocal(rel) {
		return false
	}
	return !slices.Contains(strings.Split(filepath.Clean(rel), string(filepath.Separator)), ".git")
}
