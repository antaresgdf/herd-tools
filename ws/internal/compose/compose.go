// Package compose changes which repositories a project lists in .ws.json,
// and what that means for the worktrees its tasks already have.
package compose

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"herdr-tools/ws/internal/agent"
	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/project"
	"herdr-tools/ws/internal/task"
	"herdr-tools/ws/internal/trash"
)

// Listing is the composition of a project.
type Listing struct {
	Project  string         `json:"project"`
	Root     string         `json:"root"`
	Mono     bool           `json:"mono"`     // a monorepo: its only repository is the root
	Agents   project.Agents `json:"agents"`   // the project's agent profiles
	Repos    []RepoInfo     `json:"repos"`    // listed in .ws.json
	Unlisted []Unlisted     `json:"unlisted"` // clones in the root the config does not list
}

// RepoInfo is a listed repository.
type RepoInfo struct {
	Name    string   `json:"name"`
	URL     string   `json:"url"`    // in .ws.json: where a new clone comes from
	Origin  string   `json:"origin"` // origin of the main checkout: where fetch and push go; "" for none
	Setup   []string `json:"setup"`
	Copy    []string `json:"copy"`
	Missing bool     `json:"missing"` // no main checkout on disk
	Unborn  bool     `json:"unborn"`  // no commits yet: tasks wait for the first one
	Tasks   []string `json:"tasks"`   // tasks with a worktree of it
}

// Unlisted is a clone in the root that is not part of the project.
type Unlisted struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// List describes the composition of p.
func List(ctx context.Context, p *project.Project) (*Listing, error) {
	tasks, _ := task.List(p)
	l := &Listing{Project: p.Name(), Root: p.Root, Mono: p.Mono(), Repos: []RepoInfo{}, Unlisted: []Unlisted{}}
	if p.Config.Agents != nil {
		l.Agents = *p.Config.Agents
	}
	for _, name := range p.Repos {
		rc := p.Repo(name)
		info := RepoInfo{Name: name, URL: rc.URL, Setup: orEmpty(rc.Setup), Copy: orEmpty(rc.Copy), Tasks: []string{}}
		_, err := os.Stat(p.RepoDir(name))
		info.Missing = err != nil
		if !info.Missing {
			born, err := gitx.HasCommits(ctx, p.RepoDir(name))
			if err != nil {
				return nil, err
			}
			info.Unborn = !born
			if info.Origin, err = gitx.OriginURL(ctx, p.RepoDir(name)); err != nil {
				return nil, err
			}
		}
		for _, t := range tasks {
			if _, ok := t.State.Repos[name]; ok {
				info.Tasks = append(info.Tasks, t.Name)
			}
		}
		l.Repos = append(l.Repos, info)
	}
	if p.Mono() {
		return l, nil // a monorepo's sub-folders are its own
	}
	found, err := project.Detect(p.Root)
	if err != nil {
		return nil, err
	}
	for _, name := range found {
		if slices.Contains(p.Repos, name) {
			continue
		}
		url, err := gitx.OriginURL(ctx, p.RepoDir(name))
		if err != nil {
			return nil, err
		}
		l.Unlisted = append(l.Unlisted, Unlisted{Name: name, URL: url})
	}
	return l, nil
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// Add lists the clone name of the root in the project. Without a URL in rc,
// its origin's is recorded.
func Add(ctx context.Context, root, name string, rc project.RepoConfig) (*project.Project, error) {
	if err := multi(root); err != nil {
		return nil, err
	}
	found, err := project.Detect(root)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(found, name) {
		return nil, fmt.Errorf("%s is not a git clone in %s", name, root)
	}
	if rc.URL == "" {
		if rc.URL, err = gitx.OriginURL(ctx, filepath.Join(root, name)); err != nil {
			return nil, err
		}
	}
	return project.Update(root, func(c *project.Config) error {
		if _, ok := c.Repos[name]; ok {
			return fmt.Errorf("%s is already in the project", name)
		}
		c.Repos[name] = rc
		return nil
	})
}

// CloneName is the folder a clone of url gets by default, as git names it.
func CloneName(url string) string {
	base := path.Base(strings.TrimRight(strings.ReplaceAll(url, ":", "/"), "/"))
	return strings.TrimSuffix(base, ".git")
}

// Clone clones url into the root as name and lists it. The settings are
// checked before cloning, so a clone is never left unlisted by a bad rc.
func Clone(ctx context.Context, p *project.Project, url, name string, rc project.RepoConfig) (*project.Project, error) {
	if p.Mono() {
		return nil, project.ErrMono
	}
	if name == "" {
		name = CloneName(url)
	}
	if _, ok := p.Config.Repos[name]; ok {
		return nil, fmt.Errorf("%s is already in the project", name)
	}
	rc.URL = url
	cfg := p.Config
	cfg.Repos = maps.Clone(p.Config.Repos)
	cfg.Repos[name] = rc
	if _, err := project.New(p.Root, cfg); err != nil {
		return nil, err
	}
	dst := p.RepoDir(name)
	if _, err := os.Lstat(dst); err == nil {
		return nil, fmt.Errorf("%s already exists", dst)
	}
	if _, err := gitx.Run(ctx, p.Root, "clone", "--quiet", "--", url, name); err != nil {
		return nil, err
	}
	return project.Update(p.Root, func(c *project.Config) error {
		c.Repos[name] = rc
		return nil
	})
}

// New makes an empty repository name in the root and lists it. With
// firstCommit it gets an empty first commit, so task branches have one to
// start from. The settings are checked before anything is made.
func New(ctx context.Context, p *project.Project, name string, rc project.RepoConfig, firstCommit bool) (*project.Project, error) {
	if p.Mono() {
		return nil, project.ErrMono
	}
	if _, ok := p.Config.Repos[name]; ok {
		return nil, fmt.Errorf("%s is already in the project", name)
	}
	cfg := p.Config
	cfg.Repos = maps.Clone(p.Config.Repos)
	cfg.Repos[name] = rc
	if _, err := project.New(p.Root, cfg); err != nil {
		return nil, err
	}
	dst := p.RepoDir(name)
	if err := os.Mkdir(dst, 0o750); err != nil {
		return nil, fmt.Errorf("create %s: %w", dst, err)
	}
	np, err := func() (*project.Project, error) {
		if err := gitx.Init(ctx, dst); err != nil {
			return nil, err
		}
		if firstCommit {
			if _, err := gitx.FirstCommit(ctx, dst); err != nil {
				return nil, err
			}
		}
		return project.Update(p.Root, func(c *project.Config) error {
			c.Repos[name] = rc
			return nil
		})
	}()
	if err != nil {
		if rerr := os.RemoveAll(dst); rerr != nil {
			return nil, fmt.Errorf("%w\nremove %s by hand: %w", err, dst, rerr)
		}
		return nil, err
	}
	return np, nil
}

// FirstCommit gives the listed repository name, which has no commits, an
// empty first commit so tasks can branch from it. Its index and files stay.
func FirstCommit(ctx context.Context, p *project.Project, name string) error {
	if !slices.Contains(p.Repos, name) {
		return fmt.Errorf("%s is not in the project", name)
	}
	_, err := gitx.FirstCommit(ctx, p.RepoDir(name))
	return err
}

// AgentChange sets or clears one agent profile; nil fields stay as they are.
type AgentChange struct {
	Task, Commit           *agent.Profile
	ClearTask, ClearCommit bool
}

// SetAgents changes the agent profiles of the project at root.
func SetAgents(root string, c AgentChange) (*project.Project, error) {
	return project.Update(root, func(cfg *project.Config) error {
		a := project.Agents{}
		if cfg.Agents != nil {
			a = *cfg.Agents
		}
		switch {
		case c.ClearTask:
			a.Task = nil
		case c.Task != nil:
			a.Task = c.Task
		}
		switch {
		case c.ClearCommit:
			a.Commit = nil
		case c.Commit != nil:
			a.Commit = c.Commit
		}
		cfg.Agents = &a
		if a.Empty() {
			cfg.Agents = nil
		}
		return nil
	})
}

// multi refuses a monorepo project at root.
func multi(root string) error {
	p, err := project.Load(root)
	if err != nil {
		return err
	}
	if p.Mono() {
		return project.ErrMono
	}
	return nil
}

// Settings are the changes Set makes; nil fields stay as they are, and an
// empty Setup clears it. URL changes .ws.json only: SetOrigin changes origin
// too.
type Settings struct {
	URL   *string
	Setup *[]string
	Copy  *[]string
}

// Set changes the settings of the listed repository name.
func Set(root, name string, s Settings) (*project.Project, error) {
	return updateRepo(root, name, func(rc *project.RepoConfig) {
		if s.URL != nil {
			rc.URL = *s.URL
		}
		if s.Setup != nil {
			rc.Setup = *s.Setup
			if len(rc.Setup) == 0 {
				rc.Setup = nil
			}
		}
		if s.Copy != nil {
			rc.Copy = *s.Copy
			if len(rc.Copy) == 0 {
				rc.Copy = nil
			}
		}
	})
}

// updateRepo changes the settings of the listed repository name with fn:
// the root's in a monorepo.
func updateRepo(root, name string, fn func(*project.RepoConfig)) (*project.Project, error) {
	return project.Update(root, func(c *project.Config) error {
		rc, ok := c.Repos[name]
		if c.Root != nil {
			rc, ok = *c.Root, name == filepath.Base(root)
		}
		if !ok {
			return fmt.Errorf("%s is not in the project", name)
		}
		fn(&rc)
		if c.Root != nil {
			c.Root = &rc
		} else {
			c.Repos[name] = rc
		}
		return nil
	})
}

// SetOrigin points origin of the listed repository name at url and records
// url in .ws.json, so new clones come from it too. Git must reach url first:
// nothing changes when it does not. Tasks follow at once, as worktrees share
// their main checkout's remotes. When url has branches they are fetched and
// origin/HEAD is set, so tasks find their base.
func SetOrigin(ctx context.Context, p *project.Project, name, url string) (*project.Project, error) {
	if !slices.Contains(p.Repos, name) {
		return nil, fmt.Errorf("%s is not in the project", name)
	}
	if url == "" {
		return nil, errors.New("give the URL of origin")
	}
	dir := p.RepoDir(name)
	old, err := gitx.OriginURL(ctx, dir)
	if err != nil {
		return nil, err
	}
	branches, err := gitx.RemoteHasBranches(ctx, dir, url)
	if err != nil {
		return nil, fmt.Errorf("cannot reach %s: %w", url, err)
	}
	if err := gitx.SetOrigin(ctx, dir, url); err != nil {
		return nil, err
	}
	np, err := updateRepo(p.Root, name, func(rc *project.RepoConfig) { rc.URL = url })
	if err != nil {
		undo := gitx.RemoveOrigin
		if old != "" {
			undo = func(ctx context.Context, dir string) error { return gitx.SetOrigin(ctx, dir, old) }
		}
		if uerr := undo(ctx, dir); uerr != nil {
			return nil, fmt.Errorf("%w\norigin of %s is now %s; set it back by hand: %w", err, name, url, uerr)
		}
		return nil, err
	}
	if !branches {
		return np, nil
	}
	if _, err := gitx.Run(ctx, dir, "fetch", "--quiet", "origin"); err != nil {
		return nil, fmt.Errorf("origin of %s is now %s, but fetching it failed: %w", name, url, err)
	}
	if _, err := gitx.Run(ctx, dir, "remote", "set-head", "origin", "--auto"); err != nil {
		return nil, fmt.Errorf("origin of %s is now %s, but its default branch is unknown: %w", name, url, err)
	}
	return np, nil
}

// TasksChoice says what removing a repository does to the tasks that have a
// worktree of it. The person chooses: ws never picks one for them.
type TasksChoice string

// Choices for the tasks.
const (
	TasksAsk    TasksChoice = ""       // not chosen: removal waits for a choice
	TasksKeep   TasksChoice = "keep"   // tasks keep their worktrees until they are removed
	TasksRemove TasksChoice = "remove" // the worktrees go now; refused while one has work to lose
)

// RemoveOptions tunes Remove.
type RemoveOptions struct {
	Tasks TasksChoice
	// Trash moves the main checkout to the Trash once no worktree needs it.
	Trash bool
}

// Removal is what Remove does to a repository, and what stops it.
type Removal struct {
	Repo  string    `json:"repo"`
	Path  string    `json:"path"` // the main checkout
	Tasks []TaskUse `json:"tasks"`
	// NeedsChoice: tasks have a worktree of the repository and no TasksChoice was given.
	NeedsChoice bool           `json:"needs_choice"`
	Trash       bool           `json:"trash"`
	Problems    []task.Problem `json:"problems"` // Remove changes nothing while there is one
}

// TaskUse is a task with a worktree of the repository.
type TaskUse struct {
	Task string `json:"task"`
	Path string `json:"path"`
	// Problems stop its worktree from being removed now.
	Problems []task.Problem `json:"problems"`
}

// InspectRemoval checks what removing name from p does and changes nothing.
func InspectRemoval(ctx context.Context, p *project.Project, name string, opts RemoveOptions) (*Removal, error) {
	if p.Mono() {
		return nil, project.ErrMono
	}
	if _, ok := p.Config.Repos[name]; !ok {
		return nil, fmt.Errorf("%s is not in the project", name)
	}
	r := &Removal{Repo: name, Path: p.RepoDir(name), Tasks: []TaskUse{}, Trash: opts.Trash, Problems: []task.Problem{}}
	tasks, errs := task.List(p)
	if len(errs) > 0 {
		return nil, fmt.Errorf("cannot read every task, run ws check: %w", errors.Join(errs...))
	}
	for _, t := range tasks {
		if _, ok := t.State.Repos[name]; !ok {
			continue
		}
		use := TaskUse{Task: t.Name, Path: t.RepoDir(name), Problems: []task.Problem{}}
		if opts.Tasks == TasksRemove {
			list, err := task.CheckDetach(ctx, p, t, name)
			if err != nil {
				return nil, err
			}
			use.Problems = list
			r.Problems = append(r.Problems, list...)
		}
		r.Tasks = append(r.Tasks, use)
	}
	if len(r.Tasks) > 0 && opts.Tasks == TasksAsk {
		r.NeedsChoice = true
		r.Problems = append(r.Problems, task.Problem{Repo: name, Path: r.Path, Kind: "choice",
			Message: fmt.Sprintf("%d tasks have a worktree of it: choose to keep or to remove them", len(r.Tasks))})
	}
	if opts.Trash {
		list, err := trashProblems(ctx, r, opts.Tasks)
		if err != nil {
			return nil, err
		}
		r.Problems = append(r.Problems, list...)
	}
	return r, nil
}

// trashProblems returns what stops the main checkout from going to the Trash.
func trashProblems(ctx context.Context, r *Removal, choice TasksChoice) ([]task.Problem, error) {
	problem := func(kind, msg string) task.Problem {
		return task.Problem{Repo: r.Repo, Path: r.Path, Kind: kind, Message: msg}
	}
	if _, err := os.Stat(r.Path); err != nil {
		return []task.Problem{problem("missing", "is not on disk")}, nil
	}
	var out []task.Problem
	if len(r.Tasks) > 0 && choice == TasksKeep {
		out = append(out, problem("worktrees", "tasks keep worktrees that need it; it can go to the Trash once they are removed"))
	}
	changed, untracked, err := gitx.Changes(ctx, r.Path)
	if err != nil {
		return nil, err
	}
	if changed+untracked > 0 {
		out = append(out, problem("changes", "has uncommitted changes"))
	}
	unpushed, err := gitx.Unpushed(ctx, r.Path)
	if err != nil {
		return nil, err
	}
	if unpushed > 0 {
		out = append(out, problem("unpushed", fmt.Sprintf("has %d commits on local branches that are not on any remote", unpushed)))
	}
	stashes, err := gitx.Stashes(ctx, r.Path)
	if err != nil {
		return nil, err
	}
	if stashes > 0 {
		out = append(out, problem("stash", fmt.Sprintf("has %d stash entries", stashes)))
	}
	return out, nil
}

// ErrRefused means Remove found problems and changed nothing.
var ErrRefused = errors.New("refused: nothing was changed")

// Remove takes name out of p. It checks everything first and changes nothing
// while there is a problem. Then it removes the worktrees the choice says,
// updates .ws.json, and moves the main checkout to the Trash if asked.
func Remove(ctx context.Context, p *project.Project, name string, opts RemoveOptions) (*Removal, error) {
	r, err := InspectRemoval(ctx, p, name, opts)
	if err != nil {
		return nil, err
	}
	if len(r.Problems) > 0 {
		return r, ErrRefused
	}
	if opts.Tasks == TasksRemove {
		for _, use := range r.Tasks {
			t, err := task.Open(p, use.Task)
			if err != nil {
				return r, err
			}
			if err := task.Detach(ctx, p, t, name); err != nil {
				return r, fmt.Errorf("%w\n.ws.json is unchanged; fix the cause and remove %s again", err, name)
			}
		}
	}
	if _, err := project.Update(p.Root, func(c *project.Config) error {
		delete(c.Repos, name)
		return nil
	}); err != nil {
		return r, err
	}
	if opts.Trash {
		if err := moveToTrash(ctx, r.Path); err != nil {
			return r, fmt.Errorf("%s is out of the project, but stays on disk: %w", name, err)
		}
	}
	return r, nil
}

// moveToTrash is trash.Move; tests replace it to keep the person's Trash clean.
var moveToTrash = trash.Move
