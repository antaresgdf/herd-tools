package task

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"herdr-tools/ws/internal/fanout"
	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/ops"
	"herdr-tools/ws/internal/pathx"
	"herdr-tools/ws/internal/project"
)

// SetupMode chooses which worktrees run their repository's setup command.
type SetupMode int

// Setup modes.
const (
	SetupNew  SetupMode = iota // worktrees made by this run
	SetupAll                   // every worktree of the task
	SetupNone                  // none
)

// UpOptions tunes Prepare.
type UpOptions struct {
	// Base is where new branches start in repositories the task gets for the
	// first time. Empty means origin's default branch. A repository keeps the
	// base recorded when the task first got it.
	Base  string
	Setup SetupMode
	// Fetch fetches origin in repositories that get a new worktree, before
	// branches are looked up.
	Fetch bool
}

// ActionKind names a step of a plan.
type ActionKind string

// Plan steps, in the order Apply runs them.
const (
	ActMkdir   ActionKind = "mkdir"
	ActPrune   ActionKind = "prune"
	ActAdd     ActionKind = "worktree"
	ActExclude ActionKind = "exclude"
	ActLink    ActionKind = "link"
	ActCopy    ActionKind = "copy"
	ActState   ActionKind = "state"
	ActSetup   ActionKind = "setup"
)

var phases = []ActionKind{ActMkdir, ActPrune, ActAdd, ActExclude, ActLink, ActCopy, ActState, ActSetup}

// Action is one change a plan makes.
type Action struct {
	Kind   ActionKind `json:"kind"`
	Repo   string     `json:"repo,omitempty"`
	Path   string     `json:"path"`
	Detail string     `json:"detail"`

	source    string   // link target or copy source
	args      []string // git worktree add arguments, or the setup command
	newBranch bool     // worktree add creates the branch
}

// Problem is a reason the plan cannot run. Nothing changes while a plan has one.
type Problem struct {
	Repo    string `json:"repo,omitempty"`
	Path    string `json:"path"`
	Message string `json:"message"`
	// Forceable marks a problem of ws rm that --force overrides.
	Forceable bool `json:"forceable,omitempty"`
	// Kind sorts the problems of ws rm: "changes" and "unknown" are files
	// removal deletes, "unpushed" commits stay on their branch, "unreadable"
	// is a worktree whose state is unknown. In ws up, ws check offers a fix
	// for "missing-clone" (no main checkout), "unborn" (a repository without
	// commits) and "unregistered" (a worktree git does not list, such as one
	// moved by hand). Empty for the rest.
	Kind string `json:"kind,omitempty"`
	// Files names the files a "changes" or "unknown" problem is about; at
	// most MaxProblemFiles of them.
	Files []string `json:"files,omitempty"`
}

// Kinds of ws up problems that ws check can fix.
const (
	KindMissingClone = "missing-clone"
	KindUnborn       = "unborn"
	KindUnregistered = "unregistered"
)

// MaxProblemFiles bounds Problem.Files.
const MaxProblemFiles = 10

// Plan is what Apply does to create or complete a task root.
type Plan struct {
	Task     string    `json:"task"`
	Dir      string    `json:"dir"`
	New      bool      `json:"new"`
	Actions  []Action  `json:"actions"`
	Problems []Problem `json:"problems"`

	project      *project.Project
	state        State
	stateChanged bool
}

// Prepare fetches what it needs and inspects the task root of name. It only
// reads the task root; a plan with problems must not be applied.
func Prepare(ctx context.Context, p *project.Project, name string, opts UpOptions) (*Plan, error) {
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	if opts.Fetch {
		if err := fetchMissing(ctx, p, filepath.Join(p.TasksDir(), name)); err != nil {
			return nil, err
		}
	}
	return Inspect(ctx, p, name, opts)
}

func fetchMissing(ctx context.Context, p *project.Project, dir string) error {
	var targets []ops.Target
	for _, repo := range p.Repos {
		if exists(p.TaskRepoDir(dir, repo)) || !exists(p.RepoDir(repo)) {
			continue
		}
		url, err := gitx.OriginURL(ctx, p.RepoDir(repo))
		if err != nil {
			return err
		}
		if url != "" { // a local repository has nothing to fetch
			targets = append(targets, ops.Target{Repo: repo, Dir: p.RepoDir(repo)})
		}
	}
	var errs []error
	for _, o := range ops.Fetch(ctx, targets) {
		if o.Err != nil {
			errs = append(errs, fmt.Errorf("fetch %s: %w", o.Repo, o.Err))
		}
	}
	return errors.Join(errs...)
}

// Inspect compares the task root of name with what it must hold and plans
// the missing parts. It changes nothing.
func Inspect(ctx context.Context, p *project.Project, name string, opts UpOptions) (*Plan, error) {
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	pl := &Plan{Task: name, Dir: filepath.Join(p.TasksDir(), name), Actions: []Action{}, Problems: []Problem{}, project: p}
	if ok, err := pl.inspectRoot(); err != nil || !ok {
		return pl, err
	}
	pl.inspectProjectFiles()
	for _, repo := range p.Repos {
		if err := pl.inspectRepo(ctx, repo, opts); err != nil {
			return nil, err
		}
	}
	if p.Mono() && len(pl.Problems) == 0 {
		if err := pl.planExclude(ctx); err != nil {
			return nil, err
		}
	}
	if pl.stateChanged {
		pl.add(Action{Kind: ActState, Path: filepath.Join(pl.Dir, StateFile), Detail: "record the task state"})
	}
	slices.SortStableFunc(pl.Actions, func(a, b Action) int {
		return cmp.Compare(slices.Index(phases, a.Kind), slices.Index(phases, b.Kind))
	})
	return pl, nil
}

func (pl *Plan) add(a Action) { pl.Actions = append(pl.Actions, a) }

func (pl *Plan) problem(repo, path, msg string) {
	pl.Problems = append(pl.Problems, Problem{Repo: repo, Path: path, Message: msg})
}

func (pl *Plan) problemOf(kind, repo, path, msg string) {
	pl.Problems = append(pl.Problems, Problem{Repo: repo, Path: path, Message: msg, Kind: kind})
}

func (pl *Plan) of(kind ActionKind) []Action {
	var out []Action
	for _, a := range pl.Actions {
		if a.Kind == kind {
			out = append(out, a)
		}
	}
	return out
}

// inspectRoot checks the task root itself; false means stop inspecting.
func (pl *Plan) inspectRoot() (bool, error) {
	info, err := os.Lstat(pl.Dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		pl.New = true
		pl.state = State{
			Version:     stateVersion,
			Task:        pl.Task,
			ProjectRoot: pl.project.Root,
			CreatedAt:   time.Now().UTC().Truncate(time.Second),
			Repos:       map[string]RepoState{},
		}
		pl.stateChanged = true
		switch tasks := pl.project.TasksDir(); {
		case !pl.project.Mono():
			pl.add(Action{Kind: ActMkdir, Path: pl.Dir, Detail: "create the task root"})
		case !exists(tasks):
			// git worktree add makes the task root: the worktree.
			pl.add(Action{Kind: ActMkdir, Path: tasks, Detail: "create the tasks folder"})
		}
		return true, nil
	case err != nil:
		return false, fmt.Errorf("inspect task root: %w", err)
	case !info.IsDir():
		pl.problem("", pl.Dir, "exists and is not a folder")
		return false, nil
	}
	st, err := readState(pl.Dir)
	if err != nil {
		pl.problem("", pl.Dir, err.Error())
		return false, nil
	}
	if msg := st.mismatch(pl.project, pl.Task); msg != "" {
		pl.problem("", pl.Dir, msg)
		return false, nil
	}
	if st.Repos == nil {
		st.Repos = map[string]RepoState{}
	}
	pl.state = st
	return true, nil
}

func (pl *Plan) inspectProjectFiles() {
	root := pl.project.Root
	for _, name := range pl.project.Config.Link {
		src, dst := filepath.Join(root, name), filepath.Join(pl.Dir, name)
		if !exists(src) {
			pl.problem("", src, "link source is missing (see link in "+project.ConfigFile+")")
			continue
		}
		pl.checkLink(src, dst)
	}
	for _, name := range pl.project.Config.Copy {
		pl.checkCopy("", filepath.Join(root, name), filepath.Join(pl.Dir, name))
	}
}

func (pl *Plan) checkLink(src, dst string) {
	info, err := os.Lstat(dst)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		pl.add(Action{Kind: ActLink, Path: dst, Detail: "link to " + src, source: src})
	case err != nil:
		pl.problem("", dst, err.Error())
	case info.Mode()&fs.ModeSymlink == 0:
		pl.problem("", dst, "exists and is not a link to "+src)
	default:
		target, err := os.Readlink(dst)
		switch {
		case err != nil:
			pl.problem("", dst, err.Error())
		case target != src:
			pl.problem("", dst, fmt.Sprintf("links to %s, want %s", target, src))
		}
	}
}

// checkCopy plans a copy when dst is missing. An existing copy is the task's
// own and stays as it is.
func (pl *Plan) checkCopy(repo, src, dst string) {
	info, err := os.Stat(src)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		pl.problem(repo, src, "copy source is missing (see copy in "+project.ConfigFile+")")
		return
	case err != nil:
		pl.problem(repo, src, err.Error())
		return
	case !info.Mode().IsRegular():
		pl.problem(repo, src, "copy source is not a regular file")
		return
	}
	_, err = os.Lstat(dst)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		pl.add(Action{Kind: ActCopy, Repo: repo, Path: dst, Detail: "copy of " + src, source: src})
	case err != nil:
		pl.problem(repo, dst, err.Error())
	}
}

func (pl *Plan) inspectRepo(ctx context.Context, repo string, opts UpOptions) error {
	path := pl.project.TaskRepoDir(pl.Dir, repo)
	if main := pl.project.RepoDir(repo); !exists(main) {
		pl.problemOf(KindMissingClone, repo, main, "the main checkout is missing; ws check offers a fix")
		return nil
	}
	worktrees, err := gitx.Worktrees(ctx, pl.project.RepoDir(repo))
	if err != nil {
		return err
	}
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return pl.planWorktree(ctx, repo, path, worktrees, opts)
	case err != nil:
		return fmt.Errorf("inspect %s: %w", path, err)
	case !info.IsDir():
		pl.problem(repo, path, "exists and is not a folder")
		return nil
	}
	return pl.inspectWorktree(ctx, repo, path, worktrees, opts)
}

// inspectWorktree checks an existing folder: it must be a worktree of repo on
// the task's branch.
func (pl *Plan) inspectWorktree(ctx context.Context, repo, path string, worktrees []gitx.Worktree, opts UpOptions) error {
	main := pl.project.RepoDir(repo)
	want, err := gitx.CommonDir(ctx, main)
	if err != nil {
		return err
	}
	got, ok, err := gitx.RepoCommonDir(ctx, path)
	if err != nil {
		return err
	}
	if !ok {
		pl.problem(repo, path, "is not a git worktree")
		return nil
	}
	if !pathx.Same(got, want) {
		pl.problem(repo, path, "is a checkout of another repository ("+got+")")
		return nil
	}
	wt, listed := findWorktree(worktrees, path)
	switch {
	case !listed:
		pl.problemOf(KindUnregistered, repo, path, "is not in the worktree list of "+main)
		return nil
	case wt.Detached:
		pl.problem(repo, path, "HEAD is detached, want branch "+pl.Task)
		return nil
	case wt.Branch != "refs/heads/"+pl.Task:
		pl.problem(repo, path, fmt.Sprintf("is on branch %s, want %s", strings.TrimPrefix(wt.Branch, "refs/heads/"), pl.Task))
		return nil
	}
	if _, ok := pl.state.Repos[repo]; !ok {
		// A run stopped after making the worktree and before recording it.
		if err := pl.recordBase(ctx, repo, opts.Base); err != nil {
			return err
		}
	}
	pl.planRepoFiles(repo, path)
	if opts.Setup == SetupAll {
		pl.planSetup(repo, path)
	}
	return nil
}

// planWorktree plans a worktree of repo at the missing path.
func (pl *Plan) planWorktree(ctx context.Context, repo, path string, worktrees []gitx.Worktree, opts UpOptions) error {
	main := pl.project.RepoDir(repo)
	if born, err := gitx.HasCommits(ctx, main); err != nil {
		return err
	} else if !born {
		// A branch needs a commit to start from; orphan branches of parallel
		// tasks would share no history.
		pl.problemOf(KindUnborn, repo, main, "has no commits yet: tasks branch from a commit; commit your files, or run ws repo first-commit "+repo+" for an empty one")
		return nil
	}
	if wt, ok := findWorktree(worktrees, path); ok {
		if wt.Locked {
			pl.problem(repo, path, fmt.Sprintf("git keeps a locked record of this missing worktree: run git -C %s worktree unlock %s", main, path))
			return nil
		}
		pl.add(Action{Kind: ActPrune, Repo: repo, Path: main, Detail: "drop the stale worktree record of " + path})
	}
	base, err := pl.resolveBase(ctx, repo, opts.Base)
	if err != nil || base == "" {
		return err
	}
	branch := pl.Task
	_, local, err := gitx.Commit(ctx, main, "refs/heads/"+branch)
	if err != nil {
		return err
	}
	_, remote, err := gitx.Commit(ctx, main, "refs/remotes/origin/"+branch)
	if err != nil {
		return err
	}
	a := Action{Kind: ActAdd, Repo: repo, Path: path}
	switch {
	case local:
		if other, ok := checkedOut(worktrees, branch, path); ok {
			pl.problem(repo, path, fmt.Sprintf("branch %s is checked out at %s", branch, other))
			return nil
		}
		a.args, a.Detail = []string{path, branch}, "existing branch "+branch
	case remote:
		a.args, a.newBranch = []string{"--track", "-b", branch, path, "origin/" + branch}, true
		a.Detail = fmt.Sprintf("branch %s from origin/%s", branch, branch)
	default:
		a.args, a.newBranch = []string{"--no-track", "-b", branch, path, base}, true
		a.Detail = fmt.Sprintf("new branch %s from %s", branch, base)
	}
	pl.add(a)
	if pl.state.Repos[repo].Base != base {
		pl.state.Repos[repo] = RepoState{Base: base}
		pl.stateChanged = true
	}
	pl.planRepoFiles(repo, path)
	if opts.Setup != SetupNone {
		pl.planSetup(repo, path)
	}
	return nil
}

// resolveBase returns the recorded base of repo, else override, else origin's
// default branch. It records a problem and returns "" when the base does not exist.
func (pl *Plan) resolveBase(ctx context.Context, repo, override string) (string, error) {
	main := pl.project.RepoDir(repo)
	base := pl.state.Repos[repo].Base
	if base == "" {
		base = override
	}
	if base == "" {
		b, err := gitx.DefaultBase(ctx, main)
		if err != nil {
			pl.problem(repo, main, err.Error())
			return "", nil
		}
		base = b
	}
	_, ok, err := gitx.Commit(ctx, main, base)
	if err != nil {
		return "", err
	}
	if !ok {
		pl.problem(repo, main, "base "+base+" does not exist")
		return "", nil
	}
	return base, nil
}

func (pl *Plan) recordBase(ctx context.Context, repo, override string) error {
	base, err := pl.resolveBase(ctx, repo, override)
	if err != nil || base == "" {
		return err
	}
	pl.state.Repos[repo] = RepoState{Base: base}
	pl.stateChanged = true
	return nil
}

// planExclude keeps the task state out of git status in a monorepo, where
// it lies in the worktree.
func (pl *Plan) planExclude(ctx context.Context) error {
	main := pl.project.Root
	missing, err := gitx.MissingExcludes(ctx, main, project.ExcludePatterns)
	if err != nil || len(missing) == 0 {
		return err
	}
	pl.add(Action{Kind: ActExclude, Path: main, Detail: "keep " + strings.Join(missing, ", ") + " out of git status (.git/info/exclude)"})
	return nil
}

func (pl *Plan) planRepoFiles(repo, path string) {
	for _, rel := range pl.project.Repo(repo).Copy {
		pl.checkCopy(repo, filepath.Join(pl.project.RepoDir(repo), rel), filepath.Join(path, rel))
	}
}

func (pl *Plan) planSetup(repo, path string) {
	argv := pl.project.Repo(repo).Setup
	if len(argv) == 0 {
		return
	}
	pl.add(Action{Kind: ActSetup, Repo: repo, Path: path, Detail: strings.Join(argv, " "), args: argv})
}

func findWorktree(list []gitx.Worktree, path string) (gitx.Worktree, bool) {
	for _, wt := range list {
		if pathx.Same(wt.Path, path) {
			return wt, true
		}
	}
	return gitx.Worktree{}, false
}

// checkedOut returns where branch is checked out, other than at path.
func checkedOut(list []gitx.Worktree, branch, path string) (string, bool) {
	for _, wt := range list {
		if wt.Branch == "refs/heads/"+branch && !pathx.Same(wt.Path, path) {
			return wt.Path, true
		}
	}
	return "", false
}

// Apply carries out a plan that has no problems. Everything before setup is
// all or nothing: on failure Apply undoes what this run made and leaves the
// rest of the task root as it was. A failed setup keeps the worktrees.
func Apply(ctx context.Context, pl *Plan, out io.Writer) error {
	if len(pl.Problems) > 0 {
		return errors.New("the plan has problems; nothing was changed")
	}
	var j journal
	if err := pl.change(ctx, &j); err != nil {
		uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
		if uerr := j.undo(uctx); uerr != nil {
			return fmt.Errorf("%w\nundo is incomplete, check by hand: %w", err, uerr)
		}
		return fmt.Errorf("%w\nundone: this run left nothing behind", err)
	}
	return pl.setup(ctx, out)
}

func (pl *Plan) change(ctx context.Context, j *journal) error {
	for _, a := range pl.of(ActMkdir) {
		if err := mkdirRecorded(filepath.Dir(a.Path), j); err != nil {
			return err
		}
		if err := mkdirRecorded(a.Path, j); err != nil {
			return err
		}
	}
	for _, a := range pl.of(ActPrune) {
		if _, err := gitx.Run(ctx, a.Path, "worktree", "prune"); err != nil {
			return err
		}
	}
	if err := pl.addWorktrees(ctx, j); err != nil {
		return err
	}
	// The added lines stay on undo: they only hide ws files.
	for _, a := range pl.of(ActExclude) {
		if err := gitx.Exclude(ctx, a.Path, project.ExcludePatterns); err != nil {
			return err
		}
	}
	for _, a := range pl.of(ActLink) {
		if err := os.Symlink(a.source, a.Path); err != nil {
			return fmt.Errorf("link %s: %w", a.Path, err)
		}
		j.push(removeFile(a.Path))
	}
	for _, a := range pl.of(ActCopy) {
		if err := copyFile(a.source, a.Path); err != nil {
			return err
		}
		j.push(removeFile(a.Path))
	}
	if len(pl.of(ActState)) > 0 {
		return writeState(pl.Dir, pl.state)
	}
	return nil
}

func (pl *Plan) addWorktrees(ctx context.Context, j *journal) error {
	adds := pl.of(ActAdd)
	res := fanout.Map(ctx, adds, fanout.Limit, func(ctx context.Context, a Action) (struct{}, error) {
		args := append([]string{"worktree", "add", "--quiet"}, a.args...)
		_, err := gitx.Run(ctx, pl.project.RepoDir(a.Repo), args...)
		return struct{}{}, err
	})
	var errs []error
	for i, r := range res {
		a := adds[i]
		// A failed add may still leave a folder or a branch behind.
		j.push(removeWorktree(pl.project.RepoDir(a.Repo), a.Path, pl.Task, a.newBranch))
		if r.Err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", a.Repo, r.Err))
		}
	}
	return errors.Join(errs...)
}

func (pl *Plan) setup(ctx context.Context, out io.Writer) error {
	var failed []string
	ran := false
	for _, a := range pl.of(ActSetup) {
		_, _ = fmt.Fprintf(out, "==> %s: %s\n", a.Repo, a.Detail)
		if err := runSetup(ctx, a.Path, a.args, out); err != nil {
			failed = append(failed, fmt.Sprintf("%s (%v)", a.Repo, err))
			continue
		}
		rs := pl.state.Repos[a.Repo]
		rs.Setup = slices.Clone(a.args)
		pl.state.Repos[a.Repo] = rs
		ran = true
	}
	if ran {
		if err := writeState(pl.Dir, pl.state); err != nil {
			return err
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("setup failed in %s; the worktrees are in place, rerun it with: ws up %s --setup",
			strings.Join(failed, ", "), pl.Task)
	}
	return nil
}

// runSetup runs argv in dir with its output on out.
func runSetup(ctx context.Context, dir string, argv []string, out io.Writer) error {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = out, out
	return cmd.Run()
}

// journal records how to undo each change of a run.
type journal struct {
	mu    sync.Mutex
	undos []func(context.Context) error
}

func (j *journal) push(f func(context.Context) error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.undos = append(j.undos, f)
}

// undo reverts the recorded changes, newest first, and reports every failure.
func (j *journal) undo(ctx context.Context) error {
	var errs []error
	for i := len(j.undos) - 1; i >= 0; i-- {
		if err := j.undos[i](ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func mkdirRecorded(dir string, j *journal) error {
	if exists(dir) {
		return nil
	}
	if err := os.Mkdir(dir, 0o750); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	j.push(removeFile(dir))
	return nil
}

func removeFile(path string) func(context.Context) error {
	return func(context.Context) error {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", path, err)
		}
		return nil
	}
}

func removeWorktree(main, path, branch string, newBranch bool) func(context.Context) error {
	return func(ctx context.Context) error {
		var errs []error
		if exists(path) {
			if _, err := gitx.Run(ctx, main, "worktree", "remove", "--force", path); err != nil {
				errs = append(errs, err)
			}
		}
		if _, err := gitx.Run(ctx, main, "worktree", "prune"); err != nil {
			errs = append(errs, err)
		}
		if newBranch {
			_, ok, err := gitx.Commit(ctx, main, "refs/heads/"+branch)
			switch {
			case err != nil:
				errs = append(errs, err)
			case ok:
				if _, err := gitx.Run(ctx, main, "branch", "--quiet", "-D", branch); err != nil {
					errs = append(errs, err)
				}
			}
		}
		return errors.Join(errs...)
	}
}

// copyFile copies src to the new file dst with src's permissions.
func copyFile(src, dst string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("copy %s: %w", src, err)
	}
	defer func() { _ = in.Close() }()
	info, err := in.Stat()
	if err != nil {
		return fmt.Errorf("copy %s: %w", src, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return fmt.Errorf("copy to %s: %w", dst, err)
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("copy to %s: the file already exists; if git tracks it, drop it from copy in %s", dst, project.ConfigFile)
	}
	if err != nil {
		return fmt.Errorf("copy to %s: %w", dst, err)
	}
	_, cerr := io.Copy(out, in)
	if err := errors.Join(cerr, out.Close()); err != nil {
		_ = os.Remove(dst)
		return fmt.Errorf("copy to %s: %w", dst, err)
	}
	return nil
}
