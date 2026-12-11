package check

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"herdr-tools/ws/internal/compose"
	"herdr-tools/ws/internal/project"
	"herdr-tools/ws/internal/task"
	"herdr-tools/ws/internal/testutil"
)

var ctx = context.Background()

func load(t *testing.T, root string) *project.Project {
	t.Helper()
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func up(t *testing.T, root, name string) *task.Task {
	t.Helper()
	p := load(t, root)
	pl, err := task.Prepare(ctx, p, name, task.UpOptions{Setup: task.SetupNone})
	if err != nil {
		t.Fatal(err)
	}
	if err := task.Apply(ctx, pl, io.Discard); err != nil {
		t.Fatal(err)
	}
	tk, err := task.Open(p, name)
	if err != nil {
		t.Fatal(err)
	}
	return tk
}

func check(t *testing.T, root string) *Report {
	t.Helper()
	r, err := Check(ctx, load(t, root))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// only returns the single finding of r and checks its kind.
func only(t *testing.T, r *Report, kind string) Finding {
	t.Helper()
	if len(r.Findings) != 1 || r.Findings[0].Kind != kind {
		t.Fatalf("want one %s finding, got %+v", kind, r.Findings)
	}
	return r.Findings[0]
}

// fix applies the fix of f and expects a clean check afterwards.
func fix(t *testing.T, root string, f Finding) {
	t.Helper()
	if f.Fix == nil {
		t.Fatalf("%s has no fix: %s", f.ID, f.Message)
	}
	if _, err := Apply(ctx, root, []string{f.ID}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if r := check(t, root); len(r.Findings) > 0 {
		t.Fatalf("after %s: %+v", f.ID, r.Findings)
	}
}

func branch(t *testing.T, dir string) string {
	t.Helper()
	return testutil.Git(t, dir, "symbolic-ref", "--short", "HEAD")
}

func TestCleanProject(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api", "web")
	up(t, f.Root, "T-1")
	if r := check(t, f.Root); len(r.Findings) != 0 {
		t.Fatalf("findings %+v", r.Findings)
	}
}

func TestRepoAddedToProject(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	tk := up(t, f.Root, "T-1")
	f.AddRepo(t, "web")
	fd := only(t, check(t, f.Root), KindIncomplete)
	if fd.ID != "up:T-1" {
		t.Fatalf("id %s", fd.ID)
	}
	fix(t, f.Root, fd)
	if branch(t, tk.RepoDir("web")) != "T-1" {
		t.Fatal("web worktree is not on the task branch")
	}
}

func TestMissingCloneIsCloned(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api", "web")
	if _, err := project.Update(f.Root, func(c *project.Config) error {
		c.Repos["web"] = project.RepoConfig{URL: f.Remote("web")}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(f.Root, "web")); err != nil {
		t.Fatal(err)
	}
	fix(t, f.Root, only(t, check(t, f.Root), KindMissingClone))
	if _, err := os.Stat(filepath.Join(f.Root, "web", ".git")); err != nil {
		t.Fatal("web was not cloned")
	}
}

func TestMissingCloneWithoutURLHasNoFix(t *testing.T) {
	f := testutil.NewProject(t, `{"repos":{"web":{"url":""}}}`, "api", "web")
	if err := os.RemoveAll(filepath.Join(f.Root, "web")); err != nil {
		t.Fatal(err)
	}
	if fd := only(t, check(t, f.Root), KindMissingClone); fd.Fix != nil {
		t.Fatalf("fix offered without a URL: %+v", fd)
	}
}

func TestRenamedClone(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api", "web")
	if _, err := project.Update(f.Root, func(c *project.Config) error {
		c.Repos["web"] = project.RepoConfig{URL: f.Remote("web")}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	tk := up(t, f.Root, "T-1")
	testutil.WriteFile(t, filepath.Join(tk.RepoDir("web"), "draft.txt"), "keep me")
	if err := os.Rename(filepath.Join(f.Root, "web"), filepath.Join(f.Root, "site")); err != nil {
		t.Fatal(err)
	}
	fd := only(t, check(t, f.Root), KindMissingClone)
	if fd.ID != "rename:web:site" {
		t.Fatalf("id %s", fd.ID)
	}
	fix(t, f.Root, fd)
	p := load(t, f.Root)
	if !slices.Equal(p.Repos, []string{"api", "site"}) {
		t.Fatalf("repos %v", p.Repos)
	}
	moved := filepath.Join(tk.Dir, "site")
	if branch(t, moved) != "T-1" {
		t.Fatal("the worktree is not linked to the renamed clone")
	}
	if data, err := os.ReadFile(filepath.Join(moved, "draft.txt")); err != nil || string(data) != "keep me" {
		t.Fatal("the worktree lost its work")
	}
}

func TestMovedProject(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	up(t, f.Root, "T-1")
	moved := filepath.Join(f.Base, "moved")
	if err := os.Mkdir(moved, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Proj", "Proj.tasks"} {
		if err := os.Rename(filepath.Join(f.Base, name), filepath.Join(moved, name)); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(moved, "Proj")
	fix(t, root, only(t, check(t, root), KindMovedProject))
	if branch(t, filepath.Join(moved, "Proj.tasks", "T-1", "api")) != "T-1" {
		t.Fatal("the worktree is not repaired")
	}
}

func TestUnregisteredWorktree(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	tk := up(t, f.Root, "T-1")
	// Git's record points elsewhere, as after moving the folder by hand.
	record := filepath.Join(f.Root, "api", ".git", "worktrees", "api", "gitdir")
	testutil.WriteFile(t, record, filepath.Join(f.Base, "elsewhere", ".git")+"\n")
	fd := only(t, check(t, f.Root), KindUnregistered)
	fix(t, f.Root, fd)
	if branch(t, tk.RepoDir("api")) != "T-1" {
		t.Fatal("the worktree is not repaired")
	}
}

func TestRetiredRepo(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api", "web")
	tk := up(t, f.Root, "T-1")
	if _, err := compose.Remove(ctx, load(t, f.Root), "web", compose.RemoveOptions{Tasks: compose.TasksKeep}); err != nil {
		t.Fatal(err)
	}
	fix(t, f.Root, only(t, check(t, f.Root), KindRetired))
	if _, err := os.Stat(tk.RepoDir("web")); err == nil {
		t.Fatal("the worktree is still there")
	}
}

func TestRetiredRepoWithWorkHasNoFix(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api", "web")
	tk := up(t, f.Root, "T-1")
	testutil.WriteFile(t, filepath.Join(tk.RepoDir("web"), "draft.txt"), "x")
	if _, err := compose.Remove(ctx, load(t, f.Root), "web", compose.RemoveOptions{Tasks: compose.TasksKeep}); err != nil {
		t.Fatal(err)
	}
	fd := only(t, check(t, f.Root), KindRetired)
	if fd.Fix != nil || !strings.Contains(fd.Message, "uncommitted") {
		t.Fatalf("finding %+v", fd)
	}
	if _, err := Apply(ctx, f.Root, []string{fd.ID}, io.Discard); !errors.Is(err, ErrUnknownFix) {
		t.Fatalf("apply: %v", err)
	}
}

func TestStaleLink(t *testing.T) {
	f := testutil.NewProject(t, `{"link":["AGENTS.md"]}`, "api")
	testutil.WriteFile(t, filepath.Join(f.Root, "AGENTS.md"), "x")
	tk := up(t, f.Root, "T-1")
	if _, err := project.Update(f.Root, func(c *project.Config) error { c.Link = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	fix(t, f.Root, only(t, check(t, f.Root), KindStaleLink))
	if _, err := os.Lstat(filepath.Join(tk.Dir, "AGENTS.md")); err == nil {
		t.Fatal("the link is still there")
	}
	if _, err := os.Stat(filepath.Join(f.Root, "AGENTS.md")); err != nil {
		t.Fatal("the link target must stay")
	}
}

func TestStaleRecord(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	tk := up(t, f.Root, "T-1")
	if err := os.RemoveAll(tk.Dir); err != nil {
		t.Fatal(err)
	}
	fix(t, f.Root, only(t, check(t, f.Root), KindStaleRecord))
}

func TestBranchProblemHasNoFix(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	tk := up(t, f.Root, "T-1")
	testutil.Git(t, tk.RepoDir("api"), "switch", "--quiet", "-c", "other")
	if fd := only(t, check(t, f.Root), KindTaskProblem); fd.Fix != nil {
		t.Fatalf("fix offered: %+v", fd)
	}
}

func TestApplyStopsAtUnknownFix(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	if _, err := Apply(ctx, f.Root, []string{"up:nope"}, io.Discard); !errors.Is(err, ErrUnknownFix) {
		t.Fatalf("got %v", err)
	}
}

func setSetup(t *testing.T, root, repo string, argv []string) {
	t.Helper()
	if _, err := project.Update(root, func(c *project.Config) error {
		rc := c.Repos[repo]
		rc.Setup = argv
		c.Repos[repo] = rc
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSetupChanged(t *testing.T) {
	f := testutil.NewProject(t, `{"repos":{"api":{"setup":["sh","-c","echo one > one.out"]}}}`, "api")
	tk := up(t, f.Root, "T-1") // without setup: it has not run
	fd := only(t, check(t, f.Root), KindSetup)
	if !strings.Contains(fd.Message, "has not run") {
		t.Fatalf("message %q", fd.Message)
	}
	fix(t, f.Root, fd)
	if _, err := os.Stat(filepath.Join(tk.RepoDir("api"), "one.out")); err != nil {
		t.Fatal("the fix did not run the setup")
	}

	setSetup(t, f.Root, "api", []string{"sh", "-c", "echo two > two.out"})
	fd = only(t, check(t, f.Root), KindSetup)
	if !strings.Contains(fd.Message, "is now `sh -c echo two > two.out`") {
		t.Fatalf("message %q", fd.Message)
	}
	fix(t, f.Root, fd)
	if _, err := os.Stat(filepath.Join(tk.RepoDir("api"), "two.out")); err != nil {
		t.Fatal("the fix did not run the new setup")
	}
}

func TestSetupRemoved(t *testing.T) {
	f := testutil.NewProject(t, `{"repos":{"api":{"setup":["sh","-c","echo one > one.out"]}}}`, "api")
	tk := up(t, f.Root, "T-1")
	if err := task.RunSetup(ctx, load(t, f.Root), tk, "api", io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(tk.RepoDir("api"), "one.out")); err != nil {
		t.Fatal(err)
	}
	setSetup(t, f.Root, "api", nil)
	fd := only(t, check(t, f.Root), KindSetup)
	if fd.Fix.Label != "Forget the old setup" {
		t.Fatalf("fix %q", fd.Fix.Label)
	}
	fix(t, f.Root, fd)
	if _, err := os.Stat(filepath.Join(tk.RepoDir("api"), "one.out")); err == nil {
		t.Fatal("forgetting ran a command")
	}
}

func TestSetupOfMissingWorktreeIsIncomplete(t *testing.T) {
	f := testutil.NewProject(t, `{"repos":{"api":{"setup":["true"]}}}`, "api")
	tk := up(t, f.Root, "T-1")
	if err := os.RemoveAll(tk.RepoDir("api")); err != nil {
		t.Fatal(err)
	}
	// ws up re-creates the worktree and runs its setup: one finding, not two.
	only(t, check(t, f.Root), KindIncomplete)
}
