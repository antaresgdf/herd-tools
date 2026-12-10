// Package task manages task roots: one folder per task holding a git worktree
// of every repository of a project on the branch named after the task. In a
// monorepo the task root is the worktree itself.
package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"herdr-tools/ws/internal/ops"
	"herdr-tools/ws/internal/pathx"
	"herdr-tools/ws/internal/project"
)

// StateFile marks a task root and records what ws made there.
const StateFile = project.StateFile

const stateVersion = 2

// ErrOutside is returned by Resolve for a folder in no project or task.
var ErrOutside = errors.New("not inside a ws project or task")

// State is the content of StateFile.
type State struct {
	Version     int                  `json:"version"`
	Task        string               `json:"task"`
	ProjectRoot string               `json:"project_root"`
	CreatedAt   time.Time            `json:"created_at"`
	Repos       map[string]RepoState `json:"repos"`
}

// RepoState is what ws recorded for one worktree of the task.
type RepoState struct {
	// Base is where the task's branch started, such as origin/master.
	Base string `json:"base"`
	// Setup is the setup command that last ran in the worktree without
	// failing; empty when none did. ws check compares it with .ws.json.
	Setup []string `json:"setup,omitempty"`
}

// Task is a task root on disk. Its branch has the task's name. In a monorepo
// the task root is the worktree of the project's repository.
type Task struct {
	Name  string
	Dir   string
	State State

	project *project.Project
}

// RepoDir is the task's worktree of repo.
func (t *Task) RepoDir(repo string) string { return t.project.TaskRepoDir(t.Dir, repo) }

// Repos lists the repositories recorded for the task, sorted.
func (t *Task) Repos() []string {
	repos := make([]string, 0, len(t.State.Repos))
	for r := range t.State.Repos {
		repos = append(repos, r)
	}
	slices.Sort(repos)
	return repos
}

// Targets are the task's worktrees.
func (t *Task) Targets() []ops.Target {
	repos := t.Repos()
	out := make([]ops.Target, 0, len(repos))
	for _, r := range repos {
		out = append(out, ops.Target{Repo: r, Dir: t.RepoDir(r), Base: t.State.Repos[r].Base})
	}
	return out
}

var namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// ValidateName checks that name works as a folder name and a git branch name.
func ValidateName(name string) error {
	if !namePattern.MatchString(name) || strings.Contains(name, "..") || strings.HasSuffix(name, ".lock") || strings.HasSuffix(name, ".") {
		return fmt.Errorf("invalid task name %q: use letters, digits, '.', '_' and '-', such as DRAIK-530", name)
	}
	return nil
}

// Open loads the task name of p. It fails when the folder is missing or is not
// a task root of p.
func Open(p *project.Project, name string) (*Task, error) {
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	dir := filepath.Join(p.TasksDir(), name)
	st, err := readState(dir)
	if err != nil {
		return nil, err
	}
	if msg := st.mismatch(p, name); msg != "" {
		return nil, fmt.Errorf("%s: %s", dir, msg)
	}
	return &Task{Name: name, Dir: dir, State: st, project: p}, nil
}

func readState(dir string) (State, error) {
	path := filepath.Join(dir, StateFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, fmt.Errorf("%s is not a ws task root: %s is missing", dir, StateFile)
	}
	if err != nil {
		return State{}, fmt.Errorf("read task state: %w", err)
	}
	var st State
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&st); err != nil {
		return State{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return st, nil
}

// mismatch explains why st cannot be task name of p, or returns "".
func (st State) mismatch(p *project.Project, name string) string {
	switch {
	case st.Version != stateVersion:
		return fmt.Sprintf("%s has version %d, ws knows %d", StateFile, st.Version, stateVersion)
	case st.Task != name:
		return fmt.Sprintf("%s belongs to task %q", StateFile, st.Task)
	case !pathx.Same(st.ProjectRoot, p.Root):
		return fmt.Sprintf("%s belongs to project %s", StateFile, st.ProjectRoot)
	}
	for repo, rs := range st.Repos {
		if rs.Base == "" {
			return fmt.Sprintf("%s: repos.%s has no base", StateFile, repo)
		}
	}
	return ""
}

func writeState(dir string, st State) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("encode task state: %w", err)
	}
	tmp, err := os.CreateTemp(dir, StateFile+".*")
	if err != nil {
		return fmt.Errorf("write task state: %w", err)
	}
	_, werr := tmp.Write(append(data, '\n'))
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write task state: %w", err)
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, StateFile)); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write task state: %w", err)
	}
	return nil
}

// Resolve finds, from dir upward, the task root or project root dir is in.
// The task is nil inside a project root.
func Resolve(dir string) (*project.Project, *Task, error) {
	start, err := pathx.Canonical(dir)
	if err != nil {
		return nil, nil, err
	}
	for d := start; ; d = filepath.Dir(d) {
		if exists(filepath.Join(d, StateFile)) {
			st, err := readState(d)
			if err != nil {
				return nil, nil, err
			}
			p, err := project.Load(st.ProjectRoot)
			if err != nil {
				return nil, nil, fmt.Errorf("project of task %s: %w", d, err)
			}
			t, err := Open(p, st.Task)
			if err != nil {
				return nil, nil, err
			}
			if !pathx.Same(t.Dir, d) {
				return nil, nil, fmt.Errorf("task %s is outside its project's tasks folder %s", d, p.TasksDir())
			}
			return p, t, nil
		}
		if exists(filepath.Join(d, project.ConfigFile)) {
			p, err := project.Load(d)
			return p, nil, err
		}
		if d == filepath.Dir(d) {
			return nil, nil, fmt.Errorf("%s: %w: no %s found", start, ErrOutside, project.ConfigFile)
		}
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// List returns the task roots of p, sorted by name. A folder of the tasks
// folder that is not a valid task of p is returned as an error entry.
func List(p *project.Project) ([]*Task, []error) {
	entries, err := os.ReadDir(p.TasksDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []error{fmt.Errorf("read tasks folder: %w", err)}
	}
	var tasks []*Task
	var errs []error
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		t, err := Open(p, e.Name())
		if err != nil {
			errs = append(errs, err)
			continue
		}
		tasks = append(tasks, t)
	}
	return tasks, errs
}
