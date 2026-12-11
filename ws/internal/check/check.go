// Package check compares what a project's config wants (.ws.json), what ws
// recorded for each task (.ws-task.json) and what is on disk (folders and
// git's worktree records), and offers a fix for each difference it can fix.
//
// Checking only reads. A fix runs only when it is asked for by its id, and
// never deletes work: a fix that would is not offered.
package check

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"herdr-tools/ws/internal/compose"
	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/pathx"
	"herdr-tools/ws/internal/project"
	"herdr-tools/ws/internal/task"
)

// Report is what Check found.
type Report struct {
	Project  string    `json:"project"`
	Root     string    `json:"root"`
	Findings []Finding `json:"findings"`
}

// Finding is one difference.
type Finding struct {
	ID      string `json:"id"` // stable while the difference lasts; names its fix
	Kind    string `json:"kind"`
	Task    string `json:"task,omitempty"`
	Repo    string `json:"repo,omitempty"`
	Path    string `json:"path"`
	Message string `json:"message"`
	Fix     *Fix   `json:"fix,omitempty"` // nil: it has to be solved by hand

	apply func(context.Context, *project.Project, io.Writer) error
}

// Fix is what fixing a finding does.
type Fix struct {
	Label string `json:"label"`
}

// Kinds of findings.
const (
	KindMissingClone = "missing-clone"  // a listed repository has no main checkout
	KindMovedProject = "moved-project"  // a task names an old project root
	KindInvalidTask  = "invalid-task"   // a folder of the tasks folder is not a task of the project
	KindIncomplete   = "incomplete"     // ws up would add worktrees, links or copies
	KindUnregistered = "unregistered"   // git does not list a task's worktree
	KindRetired      = "retired"        // a task keeps a repository the project no longer lists
	KindStaleLink    = "stale-link"     // a task links a root entry the config no longer names
	KindStaleRecord  = "stale-record"   // git keeps a record of a task worktree that is gone
	KindTaskProblem  = "task-problem"   // ws up refuses the task for this reason
	KindSetup        = "setup-changed"  // a worktree last ran another setup than .ws.json names
	KindOrigin       = "origin-differs" // origin of a main checkout is not the URL .ws.json names
)

// Check compares p with its tasks and the disk. It changes nothing.
func Check(ctx context.Context, p *project.Project) (*Report, error) {
	c := &checker{p: p, r: &Report{Project: p.Name(), Root: p.Root, Findings: []Finding{}}}
	if err := c.clones(ctx); err != nil {
		return nil, err
	}
	if err := c.tasks(ctx); err != nil {
		return nil, err
	}
	if err := c.records(ctx); err != nil {
		return nil, err
	}
	return c.r, nil
}

type checker struct {
	p     *project.Project
	r     *Report
	valid []*task.Task // the tasks that open, found by tasks()
}

func (c *checker) add(f Finding) { c.r.Findings = append(c.r.Findings, f) }

// clones reports listed repositories without a main checkout, and those
// whose origin is not the URL .ws.json names.
func (c *checker) clones(ctx context.Context) error {
	l, err := compose.List(ctx, c.p)
	if err != nil {
		return err
	}
	for _, repo := range l.Repos {
		if !repo.Missing {
			c.origin(repo)
			continue
		}
		f := Finding{ID: "clone:" + repo.Name, Kind: KindMissingClone, Repo: repo.Name, Path: c.p.RepoDir(repo.Name)}
		renamed := slices.IndexFunc(l.Unlisted, func(u compose.Unlisted) bool { return repo.URL != "" && sameURL(u.URL, repo.URL) })
		switch {
		case renamed >= 0:
			to := l.Unlisted[renamed].Name
			f.ID = "rename:" + repo.Name + ":" + to
			f.Message = fmt.Sprintf("the main checkout is missing; %s is a clone of the same URL, it looks renamed", to)
			f.Fix = &Fix{Label: "Use " + to + " in the project and its tasks"}
			f.apply = func(ctx context.Context, p *project.Project, _ io.Writer) error { return rename(ctx, p, repo.Name, to) }
		case repo.URL != "":
			f.Message = "the main checkout is missing"
			f.Fix = &Fix{Label: "Clone " + repo.URL}
			f.apply = func(ctx context.Context, p *project.Project, _ io.Writer) error {
				_, err := gitx.Run(ctx, p.Root, "clone", "--quiet", "--", repo.URL, repo.Name)
				return err
			}
		default:
			f.Message = "the main checkout is missing and .ws.json has no URL to clone it from; clone it by hand or remove it from the project"
		}
		c.add(f)
	}
	return nil
}

// origin reports a main checkout whose origin is not the URL in .ws.json.
// Fetch and push use origin, so the fix records its URL. A checkout without
// origin gets the URL of .ws.json as origin.
func (c *checker) origin(repo compose.RepoInfo) {
	if repo.Origin == "" && repo.URL == "" || sameURL(repo.Origin, repo.URL) {
		return
	}
	f := Finding{ID: "origin:" + repo.Name, Kind: KindOrigin, Repo: repo.Name, Path: c.p.RepoDir(repo.Name)}
	switch {
	case repo.Origin == "":
		f.Message = fmt.Sprintf("has no origin; .ws.json clones it from %s", repo.URL)
		f.Fix = &Fix{Label: "Set origin to " + repo.URL}
		f.apply = func(ctx context.Context, p *project.Project, _ io.Writer) error {
			_, err := compose.SetOrigin(ctx, p, repo.Name, repo.URL)
			return err
		}
	default:
		f.Message = fmt.Sprintf("origin is %s, but .ws.json clones it from %s", repo.Origin, cmp.Or(repo.URL, "nowhere"))
		f.Fix = &Fix{Label: "Record " + repo.Origin + " in .ws.json"}
		f.apply = func(_ context.Context, p *project.Project, _ io.Writer) error {
			_, err := compose.Set(p.Root, repo.Name, compose.Settings{URL: &repo.Origin})
			return err
		}
	}
	c.add(f)
}

// sameURL compares two remote URLs, ignoring a trailing .git or slash.
func sameURL(a, b string) bool {
	norm := func(s string) string { return strings.TrimSuffix(strings.TrimRight(s, "/"), ".git") }
	return a != "" && norm(a) == norm(b)
}

// rename follows a main checkout renamed from old to name: .ws.json and the
// tasks use the new name.
func rename(ctx context.Context, p *project.Project, old, name string) error {
	np, err := project.Update(p.Root, func(c *project.Config) error {
		rc, ok := c.Repos[old]
		if !ok {
			return fmt.Errorf("%s is not in the project", old)
		}
		delete(c.Repos, old)
		c.Repos[name] = rc
		return nil
	})
	if err != nil {
		return err
	}
	tasks, _ := task.List(np)
	for _, t := range tasks {
		if _, ok := t.State.Repos[old]; !ok {
			continue
		}
		if err := task.RenameRepo(ctx, np, t, old, name); err != nil {
			return fmt.Errorf("task %s: %w", t.Name, err)
		}
	}
	return nil
}

// tasks reports every folder of the tasks folder.
func (c *checker) tasks(ctx context.Context) error {
	entries, err := os.ReadDir(c.p.TasksDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read tasks folder: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(c.p.TasksDir(), e.Name())
		t, err := task.Open(c.p, e.Name())
		switch {
		case err == nil:
			c.valid = append(c.valid, t)
			if err := c.task(ctx, t); err != nil {
				return fmt.Errorf("task %s: %w", t.Name, err)
			}
		case task.Moved(c.p, dir):
			c.add(Finding{ID: "relocate:" + e.Name(), Kind: KindMovedProject, Task: e.Name(), Path: dir,
				Message: "the task names an old project root: the project was moved",
				Fix:     &Fix{Label: "Record the new project root and repair the worktrees"},
				apply: func(ctx context.Context, p *project.Project, _ io.Writer) error {
					_, err := task.Relocate(ctx, p, dir)
					return err
				}})
		default:
			c.add(Finding{ID: "invalid:" + e.Name(), Kind: KindInvalidTask, Task: e.Name(), Path: dir, Message: err.Error()})
		}
	}
	return nil
}

func (c *checker) task(ctx context.Context, t *task.Task) error {
	pl, err := task.Inspect(ctx, c.p, t.Name, task.UpOptions{Setup: task.SetupNone})
	if err != nil {
		return err
	}
	blocked := false
	troubled := map[string]bool{} // repositories ws up has a problem with
	for _, pr := range pl.Problems {
		troubled[pr.Repo] = true
		switch pr.Kind {
		case task.KindMissingClone:
			// Reported once for the project; the task follows its fix.
			blocked = true
		case task.KindUnborn:
			// Not a difference to fix: a new repository waits for its first
			// commit, and ws repo ls shows that.
			blocked = true
		case task.KindUnregistered:
			c.add(Finding{ID: "repair:" + t.Name + ":" + pr.Repo, Kind: KindUnregistered, Task: t.Name, Repo: pr.Repo, Path: pr.Path,
				Message: pr.Message, Fix: &Fix{Label: "Link the worktree with its main checkout again (git worktree repair)"},
				apply: func(ctx context.Context, p *project.Project, _ io.Writer) error {
					return task.Repair(ctx, p, t, pr.Repo)
				}})
			blocked = true
		default:
			c.add(Finding{ID: "problem:" + t.Name + ":" + pr.Repo + ":" + pr.Path, Kind: KindTaskProblem, Task: t.Name, Repo: pr.Repo, Path: pr.Path, Message: pr.Message})
			blocked = true
		}
	}
	if len(pl.Actions) > 0 && !blocked {
		parts := make([]string, 0, len(pl.Actions))
		for _, a := range pl.Actions {
			parts = append(parts, string(a.Kind)+" "+filepath.Base(a.Path))
		}
		c.add(Finding{ID: "up:" + t.Name, Kind: KindIncomplete, Task: t.Name, Path: t.Dir,
			Message: "the task lacks what the project config wants: " + strings.Join(parts, ", "),
			Fix:     &Fix{Label: "Complete the task (ws up " + t.Name + ")"},
			apply: func(ctx context.Context, p *project.Project, out io.Writer) error {
				pl, err := task.Prepare(ctx, p, t.Name, task.UpOptions{Fetch: true})
				if err != nil {
					return err
				}
				if len(pl.Problems) > 0 {
					return errors.New(pl.Problems[0].Path + " " + pl.Problems[0].Message)
				}
				return task.Apply(ctx, pl, out)
			}})
	}
	for _, repo := range t.Repos() {
		if !slices.Contains(c.p.Repos, repo) {
			if err := c.retired(ctx, t, repo); err != nil {
				return err
			}
			continue
		}
		// A missing worktree is incomplete: ws up makes it and runs its setup.
		if _, err := os.Stat(t.RepoDir(repo)); err == nil && !troubled[repo] && task.SetupDrift(c.p, t, repo) {
			c.setup(t, repo)
		}
	}
	links, err := task.StaleLinks(c.p, t)
	if err != nil {
		return err
	}
	for _, name := range links {
		c.add(Finding{ID: "unlink:" + t.Name + ":" + name, Kind: KindStaleLink, Task: t.Name, Path: filepath.Join(t.Dir, name),
			Message: "links to the project root, but .ws.json no longer names it in link",
			Fix:     &Fix{Label: "Remove the link"},
			apply: func(_ context.Context, _ *project.Project, _ io.Writer) error {
				return task.Unlink(t, name)
			}})
	}
	return nil
}

// setup reports a worktree whose last setup is not the one .ws.json names.
func (c *checker) setup(t *task.Task, repo string) {
	want, ran := strings.Join(c.p.Repo(repo).Setup, " "), strings.Join(t.State.Repos[repo].Setup, " ")
	f := Finding{ID: "setup:" + t.Name + ":" + repo, Kind: KindSetup, Task: t.Name, Repo: repo, Path: t.RepoDir(repo)}
	switch {
	case ran == "":
		f.Message = "setup `" + want + "` has not run in this worktree"
		f.Fix = &Fix{Label: "Run " + want}
	case want == "":
		f.Message = "the worktree ran setup `" + ran + "`, which .ws.json no longer names"
		f.Fix = &Fix{Label: "Forget the old setup"}
	default:
		f.Message = "setup is now `" + want + "`; the worktree last ran `" + ran + "`"
		f.Fix = &Fix{Label: "Run " + want}
	}
	f.apply = func(ctx context.Context, p *project.Project, out io.Writer) error {
		return task.RunSetup(ctx, p, t, repo, out)
	}
	c.add(f)
}

// retired reports repo, which task t keeps after the project dropped it.
func (c *checker) retired(ctx context.Context, t *task.Task, repo string) error {
	f := Finding{ID: "detach:" + t.Name + ":" + repo, Kind: KindRetired, Task: t.Name, Repo: repo, Path: t.RepoDir(repo),
		Message: "the project no longer lists it; the task keeps its worktree"}
	if _, err := os.Stat(c.p.RepoDir(repo)); err != nil {
		f.Message += ", and its main checkout is gone: copy what you need out of the worktree, then remove it by hand"
		c.add(f)
		return nil
	}
	problems, err := task.CheckDetach(ctx, c.p, t, repo)
	if err != nil {
		return err
	}
	if len(problems) > 0 {
		f.Message += "; it " + problems[0].Message
	} else {
		f.Fix = &Fix{Label: "Remove the worktree; branch " + t.Name + " stays"}
		f.apply = func(ctx context.Context, p *project.Project, _ io.Writer) error {
			return task.Detach(ctx, p, t, repo)
		}
	}
	c.add(f)
	return nil
}

// records reports git records of worktrees in the tasks folder that are gone
// and that no task wants back: ws up prunes the ones it re-creates.
func (c *checker) records(ctx context.Context) error {
	for _, repo := range c.p.Repos {
		main := c.p.RepoDir(repo)
		if _, err := os.Stat(main); err != nil {
			continue
		}
		list, err := gitx.Worktrees(ctx, main)
		if err != nil {
			return err
		}
		for _, wt := range list {
			if !wt.Prunable || !pathx.Within(wt.Path, c.p.TasksDir()) || c.wanted(repo, wt.Path) {
				continue
			}
			c.add(Finding{ID: "prune:" + repo + ":" + wt.Path, Kind: KindStaleRecord, Repo: repo, Path: wt.Path,
				Message: "git keeps a record of this worktree, but the folder is gone",
				Fix:     &Fix{Label: "Drop the record (git worktree prune)"},
				apply: func(ctx context.Context, _ *project.Project, _ io.Writer) error {
					_, err := gitx.Run(ctx, main, "worktree", "prune")
					return err
				}})
		}
	}
	return nil
}

// wanted reports whether a valid task expects a worktree of repo at path.
func (c *checker) wanted(repo, path string) bool {
	return slices.ContainsFunc(c.valid, func(t *task.Task) bool { return pathx.Same(t.RepoDir(repo), path) })
}

// Result is what one fix did.
type Result struct {
	ID    string `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// ErrUnknownFix means an id names no finding with a fix.
var ErrUnknownFix = errors.New("no such fix: run ws check for the current ones")

// Apply runs the fixes ids name, in order. Each runs against a fresh check,
// so one fix sees what the fixes before it changed. It stops at the first
// failure: later fixes may depend on it.
func Apply(ctx context.Context, root string, ids []string, out io.Writer) ([]Result, error) {
	results := []Result{}
	for _, id := range ids {
		p, err := project.Load(root)
		if err != nil {
			return results, err
		}
		r, err := Check(ctx, p)
		if err != nil {
			return results, err
		}
		i := slices.IndexFunc(r.Findings, func(f Finding) bool { return f.ID == id && f.Fix != nil })
		if i < 0 {
			return results, fmt.Errorf("%s: %w", id, ErrUnknownFix)
		}
		if err := r.Findings[i].apply(ctx, p, out); err != nil {
			results = append(results, Result{ID: id, Error: err.Error()})
			return results, fmt.Errorf("%s: %w", id, err)
		}
		results = append(results, Result{ID: id, OK: true})
	}
	return results, nil
}

// Fixable returns the ids of every finding of r that has a fix.
func (r *Report) Fixable() []string {
	var ids []string
	for _, f := range r.Findings {
		if f.Fix != nil {
			ids = append(ids, f.ID)
		}
	}
	return ids
}
