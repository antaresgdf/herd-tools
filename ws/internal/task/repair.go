package task

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/ops"
	"herdr-tools/ws/internal/pathx"
	"herdr-tools/ws/internal/project"
)

// CheckDetach returns what stops Detach from taking repo out of task t: the
// worktree is not one git can remove, or removing it would lose changes or
// commits not on origin. A worktree that is already gone stops nothing.
func CheckDetach(ctx context.Context, p *project.Project, t *Task, repo string) ([]Problem, error) {
	if !exists(t.RepoDir(repo)) {
		return []Problem{}, nil
	}
	pr, err := checkRemovable(ctx, p, t, repo)
	if err != nil {
		return nil, err
	}
	if pr != nil {
		return []Problem{*pr}, nil
	}
	list := ops.Status(ctx, []ops.Target{{Repo: repo, Dir: t.RepoDir(repo), Base: t.State.Repos[repo].Base}})
	out, err := dirtyProblems(ctx, list[0], t.Name)
	if err != nil {
		return nil, err
	}
	for i := range out {
		// Nothing overrides these here: the worktree stays until they are solved.
		out[i].Forceable = false
		out[i].Message = detachMessage(out[i])
	}
	if out == nil {
		out = []Problem{}
	}
	return out, nil
}

func detachMessage(pr Problem) string {
	switch pr.Kind {
	case "changes":
		return "has uncommitted changes; commit or discard them first"
	case "unpushed":
		return "has commits not on origin; push them first"
	}
	return pr.Message
}

// Detach removes the worktree of repo from task t and forgets repo in the
// task's state. The task branch and its commits stay in the main checkout.
func Detach(ctx context.Context, p *project.Project, t *Task, repo string) error {
	list, err := CheckDetach(ctx, p, t, repo)
	if err != nil {
		return err
	}
	if len(list) > 0 {
		return fmt.Errorf("%s: %s", repo, formatProblem(list[0]))
	}
	main := p.RepoDir(repo)
	if exists(t.RepoDir(repo)) {
		if _, err := gitx.Run(ctx, main, "worktree", "remove", t.RepoDir(repo)); err != nil {
			return err
		}
	}
	if exists(main) {
		if _, err := gitx.Run(ctx, main, "worktree", "prune"); err != nil {
			return err
		}
	}
	delete(t.State.Repos, repo)
	return writeState(t.Dir, t.State)
}

// Repair asks git to link the worktree of repo in task t with its main
// checkout again, after either was moved by hand.
func Repair(ctx context.Context, p *project.Project, t *Task, repo string) error {
	_, err := gitx.Run(ctx, p.RepoDir(repo), "worktree", "repair", t.RepoDir(repo))
	return err
}

// Relocate adopts the task root dir, whose state names another project root,
// into p: the project was moved. It records p's root and repairs the
// worktrees, then returns the task.
func Relocate(ctx context.Context, p *project.Project, dir string) (*Task, error) {
	st, err := readState(dir)
	if err != nil {
		return nil, err
	}
	if !pathx.Same(filepath.Dir(dir), p.TasksDir()) {
		return nil, fmt.Errorf("%s is not in the tasks folder %s", dir, p.TasksDir())
	}
	st.ProjectRoot = p.Root
	if p.Mono() {
		// The state names the repository after the project's folder.
		st.Repos = renameOnly(st.Repos, p.Name())
	}
	if err := writeState(dir, st); err != nil {
		return nil, err
	}
	t, err := Open(p, st.Task)
	if err != nil {
		return nil, err
	}
	for _, repo := range t.Repos() {
		if exists(p.RepoDir(repo)) && exists(t.RepoDir(repo)) {
			if err := Repair(ctx, p, t, repo); err != nil {
				return nil, err
			}
		}
	}
	return t, nil
}

// renameOnly keys the only entry of repos by name.
func renameOnly(repos map[string]RepoState, name string) map[string]RepoState {
	if len(repos) != 1 {
		return repos
	}
	for _, rs := range repos {
		return map[string]RepoState{name: rs}
	}
	return repos
}

// RenameRepo follows a main checkout renamed from old to name in the project
// root: the worktree of task t moves to its new name and is linked with the
// renamed checkout, and the state records the new name.
func RenameRepo(ctx context.Context, p *project.Project, t *Task, old, name string) error {
	rs, ok := t.State.Repos[old]
	if !ok {
		return fmt.Errorf("task %s has no repository %s", t.Name, old)
	}
	from, to := t.RepoDir(old), t.RepoDir(name)
	if exists(from) {
		if exists(to) {
			return fmt.Errorf("%s already exists", to)
		}
		// git cannot move a worktree whose link is broken: repair it in place first.
		if _, err := gitx.Run(ctx, p.RepoDir(name), "worktree", "repair", from); err != nil {
			return err
		}
		if _, err := gitx.Run(ctx, p.RepoDir(name), "worktree", "move", from, to); err != nil {
			return err
		}
	}
	delete(t.State.Repos, old)
	t.State.Repos[name] = rs
	return writeState(t.Dir, t.State)
}

// StaleLinks returns the links in task t to entries of the project root that
// the config no longer names in link.
func StaleLinks(p *project.Project, t *Task) ([]string, error) {
	if p.Mono() {
		return nil, nil // the task root is a worktree: its links are the repository's
	}
	entries, err := os.ReadDir(t.Dir)
	if err != nil {
		return nil, fmt.Errorf("read task root: %w", err)
	}
	var out []string
	for _, e := range entries {
		if e.Type()&fs.ModeSymlink == 0 || slices.Contains(p.Config.Link, e.Name()) {
			continue
		}
		target, err := os.Readlink(filepath.Join(t.Dir, e.Name()))
		if err != nil {
			return nil, err
		}
		if filepath.Dir(target) == p.Root {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// Unlink removes the link name from task t; it refuses anything but a link.
func Unlink(t *Task, name string) error {
	path := filepath.Join(t.Dir, name)
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		return errors.New(path + " is not a link; ws does not delete it")
	}
	return os.Remove(path)
}

// Moved reports whether dir, a folder of p's tasks folder, is a task root of
// p whose state still names an old project root: the project was moved.
func Moved(p *project.Project, dir string) bool {
	st, err := readState(dir)
	return err == nil && st.Version == stateVersion && st.Task == filepath.Base(dir) &&
		!pathx.Same(st.ProjectRoot, p.Root)
}

// SetupDrift reports whether the setup that last ran in the worktree of repo
// in task t differs from the one .ws.json names now.
func SetupDrift(p *project.Project, t *Task, repo string) bool {
	return !slices.Equal(t.State.Repos[repo].Setup, p.Repo(repo).Setup)
}

// RunSetup runs the current setup of repo in its worktree of task t and
// records it. Without a setup in .ws.json it only records that none ran.
func RunSetup(ctx context.Context, p *project.Project, t *Task, repo string, out io.Writer) error {
	argv := p.Repo(repo).Setup
	if len(argv) > 0 {
		_, _ = fmt.Fprintf(out, "==> %s: %s\n", repo, strings.Join(argv, " "))
		if err := runSetup(ctx, t.RepoDir(repo), argv, out); err != nil {
			return fmt.Errorf("setup of %s failed: %w", repo, err)
		}
	}
	rs := t.State.Repos[repo]
	rs.Setup = slices.Clone(argv)
	t.State.Repos[repo] = rs
	return writeState(t.Dir, t.State)
}
