package task

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/project"
	"herdr-tools/ws/internal/testutil"
)

const config = `{
  "link": ["AGENTS.md"],
  "copy": ["go.work"],
  "repos": {"web": {"copy": [".env"], "setup": ["sh", "-c", "echo ok > setup.out"]}}
}`

// newFixture makes a project with repos api and web, root files and an
// ignored .env in web, as in a real project.
func newFixture(t *testing.T, repos ...string) *testutil.Fixture {
	t.Helper()
	if len(repos) == 0 {
		repos = []string{"api", "web"}
	}
	f := testutil.NewProject(t, config, repos...)
	testutil.WriteFile(t, filepath.Join(f.Root, "AGENTS.md"), "rules\n")
	testutil.WriteFile(t, filepath.Join(f.Root, "go.work"), "go 1.27\n")
	for _, r := range repos {
		dir := filepath.Join(f.Root, r)
		testutil.WriteFile(t, filepath.Join(dir, ".gitignore"), ".env\nsetup.out\n")
		testutil.Commit(t, dir, "ignore local files")
		testutil.Git(t, dir, "push", "--quiet", "origin", "HEAD:master")
	}
	testutil.WriteFile(t, filepath.Join(f.Root, "web", ".env"), "SECRET=1\n")
	return f
}

func load(t *testing.T, f *testutil.Fixture) *project.Project {
	t.Helper()
	p, err := project.Load(f.Root)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func plan(t *testing.T, p *project.Project, name string, opts UpOptions) *Plan {
	t.Helper()
	pl, err := Prepare(context.Background(), p, name, opts)
	if err != nil {
		t.Fatal(err)
	}
	return pl
}

func up(t *testing.T, p *project.Project, name string) *Task {
	t.Helper()
	pl := plan(t, p, name, UpOptions{Fetch: true})
	if len(pl.Problems) > 0 {
		t.Fatalf("problems: %+v", pl.Problems)
	}
	if err := Apply(context.Background(), pl, io.Discard); err != nil {
		t.Fatal(err)
	}
	tk, err := Open(p, name)
	if err != nil {
		t.Fatal(err)
	}
	return tk
}

func assertComplete(t *testing.T, p *project.Project, name string) {
	t.Helper()
	pl := plan(t, p, name, UpOptions{})
	if len(pl.Problems) > 0 || len(pl.Actions) > 0 {
		t.Fatalf("task is not complete: actions %+v problems %+v", pl.Actions, pl.Problems)
	}
}

func branchOf(t *testing.T, dir string) string {
	t.Helper()
	b, ok, err := gitx.CurrentBranch(context.Background(), dir)
	if err != nil || !ok {
		t.Fatalf("branch of %s: ok=%v err=%v", dir, ok, err)
	}
	return b
}

func hasBranch(t *testing.T, dir string) bool {
	t.Helper()
	_, ok, err := gitx.Commit(context.Background(), dir, "refs/heads/T-1")
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func problemsText(pl *Plan) string {
	var b strings.Builder
	for _, pr := range pl.Problems {
		b.WriteString(pr.Message + "\n")
	}
	return b.String()
}

func TestUpCreatesTask(t *testing.T) {
	f := newFixture(t)
	p := load(t, f)
	tk := up(t, p, "T-1")

	if want := filepath.Join(f.Base, "Proj.tasks", "T-1"); tk.Dir != want {
		t.Fatalf("task dir %s, want %s", tk.Dir, want)
	}
	for _, r := range []string{"api", "web"} {
		dir := tk.RepoDir(r)
		if b := branchOf(t, dir); b != "T-1" {
			t.Fatalf("%s on %s", r, b)
		}
		if up, err := gitx.Upstream(context.Background(), dir, "T-1"); err != nil || up != "" {
			t.Fatalf("%s: new branch must not track anything, upstream %q err %v", r, up, err)
		}
		if got := tk.State.Repos[r].Base; got != "origin/master" {
			t.Fatalf("%s base %q", r, got)
		}
	}
	target, err := os.Readlink(filepath.Join(tk.Dir, "AGENTS.md"))
	if err != nil || target != filepath.Join(f.Root, "AGENTS.md") {
		t.Fatalf("AGENTS.md link %q err %v", target, err)
	}
	if info, err := os.Lstat(filepath.Join(tk.Dir, "go.work")); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("go.work must be a copy: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(tk.RepoDir("web"), ".env")); err != nil || string(data) != "SECRET=1\n" {
		t.Fatalf(".env %q err %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(tk.RepoDir("web"), "setup.out")); err != nil {
		t.Fatalf("setup did not run: %v", err)
	}
	assertComplete(t, p, "T-1")
}

func TestUpUsesExistingBranches(t *testing.T) {
	f := newFixture(t)
	testutil.Git(t, filepath.Join(f.Root, "api"), "branch", "T-1")
	f.PushFromOther(t, "web", "T-1", "remote.txt")
	tk := up(t, load(t, f), "T-1")

	if up, _ := gitx.Upstream(context.Background(), tk.RepoDir("web"), "T-1"); up != "origin/T-1" {
		t.Fatalf("web must track origin/T-1, got %q", up)
	}
	if _, err := os.Stat(filepath.Join(tk.RepoDir("web"), "remote.txt")); err != nil {
		t.Fatalf("web must have the remote branch's commit: %v", err)
	}
	if b := branchOf(t, tk.RepoDir("api")); b != "T-1" {
		t.Fatalf("api on %s", b)
	}
}

func TestUpRestoresDeletedWorktree(t *testing.T) {
	f := newFixture(t)
	p := load(t, f)
	tk := up(t, p, "T-1")
	testutil.WriteFile(t, filepath.Join(tk.RepoDir("api"), "work.txt"), "x\n")
	testutil.Commit(t, tk.RepoDir("api"), "work")
	if err := os.RemoveAll(tk.RepoDir("api")); err != nil {
		t.Fatal(err)
	}

	pl := plan(t, p, "T-1", UpOptions{})
	kinds := map[ActionKind]bool{}
	for _, a := range pl.Actions {
		kinds[a.Kind] = true
	}
	if !kinds[ActPrune] || !kinds[ActAdd] || len(pl.Problems) > 0 {
		t.Fatalf("want prune and worktree, got %+v problems %+v", pl.Actions, pl.Problems)
	}
	if err := Apply(context.Background(), pl, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(tk.RepoDir("api"), "work.txt")); err != nil {
		t.Fatalf("restored worktree must keep the branch's commit: %v", err)
	}
	assertComplete(t, p, "T-1")
}

func TestUpAddsRepoAddedToProject(t *testing.T) {
	f := newFixture(t)
	up(t, load(t, f), "T-1")
	f.AddRepo(t, "lib")
	p := load(t, f)
	tk := up(t, p, "T-1")
	if b := branchOf(t, tk.RepoDir("lib")); b != "T-1" {
		t.Fatalf("lib on %s", b)
	}
	if tk.State.Repos["lib"].Base != "origin/master" {
		t.Fatalf("lib not recorded: %+v", tk.State.Repos)
	}
	assertComplete(t, p, "T-1")
}

func TestUpBaseOverride(t *testing.T) {
	f := newFixture(t)
	f.PushFromOther(t, "api", "release", "rel.txt")
	f.PushFromOther(t, "web", "release", "rel.txt")
	tk := func() *Task {
		p := load(t, f)
		pl := plan(t, p, "T-1", UpOptions{Fetch: true, Base: "origin/release", Setup: SetupNone})
		if err := Apply(context.Background(), pl, io.Discard); err != nil {
			t.Fatal(err)
		}
		tk, err := Open(p, "T-1")
		if err != nil {
			t.Fatal(err)
		}
		return tk
	}()
	if _, err := os.Stat(filepath.Join(tk.RepoDir("api"), "rel.txt")); err != nil {
		t.Fatal("branch must start at origin/release")
	}
	if tk.State.Repos["api"].Base != "origin/release" {
		t.Fatalf("base %+v", tk.State.Repos)
	}
	if _, err := os.Stat(filepath.Join(tk.RepoDir("web"), "setup.out")); err == nil {
		t.Fatal("setup must not run with SetupNone")
	}
}

func TestUpRefusesInvalidTaskRoot(t *testing.T) {
	cases := []struct {
		name    string
		corrupt func(t *testing.T, f *testutil.Fixture, dir string)
		want    string
	}{
		{"folder without state", func(t *testing.T, _ *testutil.Fixture, dir string) {
			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
			testutil.WriteFile(t, filepath.Join(dir, "notes.txt"), "mine\n")
		}, "not a ws task root"},
		{"state of another project", func(t *testing.T, _ *testutil.Fixture, dir string) {
			data, _ := os.ReadFile(filepath.Join(dir, StateFile))
			patched := strings.Replace(string(data), `"project_root": "`, `"project_root": "/elsewhere`, 1)
			testutil.WriteFile(t, filepath.Join(dir, StateFile), patched)
		}, "belongs to project"},
		{"wrong branch", func(t *testing.T, _ *testutil.Fixture, dir string) {
			testutil.Git(t, filepath.Join(dir, "api"), "switch", "--quiet", "-c", "other")
		}, "is on branch other, want T-1"},
		{"detached", func(t *testing.T, _ *testutil.Fixture, dir string) {
			testutil.Git(t, filepath.Join(dir, "api"), "switch", "--quiet", "--detach")
		}, "HEAD is detached"},
		{"foreign repository", func(t *testing.T, f *testutil.Fixture, dir string) {
			api := filepath.Join(dir, "api")
			testutil.Git(t, filepath.Join(f.Root, "api"), "worktree", "remove", "--force", api)
			testutil.Git(t, dir, "init", "--quiet", api)
		}, "is a checkout of another repository"},
		{"plain folder", func(t *testing.T, f *testutil.Fixture, dir string) {
			api := filepath.Join(dir, "api")
			testutil.Git(t, filepath.Join(f.Root, "api"), "worktree", "remove", "--force", api)
			testutil.WriteFile(t, filepath.Join(api, "x"), "x\n")
		}, "is not a git worktree"},
		{"link elsewhere", func(t *testing.T, _ *testutil.Fixture, dir string) {
			link := filepath.Join(dir, "AGENTS.md")
			if err := os.Remove(link); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("/tmp/other", link); err != nil {
				t.Fatal(err)
			}
		}, "links to /tmp/other"},
		{"file instead of link", func(t *testing.T, _ *testutil.Fixture, dir string) {
			link := filepath.Join(dir, "AGENTS.md")
			if err := os.Remove(link); err != nil {
				t.Fatal(err)
			}
			testutil.WriteFile(t, link, "copy\n")
		}, "is not a link to"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			p := load(t, f)
			tk := up(t, p, "T-1")
			tc.corrupt(t, f, tk.Dir)
			pl := plan(t, p, "T-1", UpOptions{})
			if !strings.Contains(problemsText(pl), tc.want) {
				t.Fatalf("want problem %q, got %+v", tc.want, pl.Problems)
			}
			if err := Apply(context.Background(), pl, io.Discard); err == nil {
				t.Fatal("Apply must refuse a plan with problems")
			}
		})
	}
}

func TestUpRefusesBranchCheckedOutElsewhere(t *testing.T) {
	f := newFixture(t)
	testutil.Git(t, filepath.Join(f.Root, "api"), "switch", "--quiet", "-c", "T-1")
	p := load(t, f)
	pl := plan(t, p, "T-1", UpOptions{})
	if !strings.Contains(problemsText(pl), "branch T-1 is checked out at "+filepath.Join(f.Root, "api")) {
		t.Fatalf("problems %+v", pl.Problems)
	}
	if exists(filepath.Join(p.TasksDir(), "T-1")) {
		t.Fatal("inspection must not create the task root")
	}
}

func TestUpRejectsBadNames(t *testing.T) {
	p := load(t, newFixture(t))
	for _, name := range []string{"", "-x", "a/b", "a..b", "x.lock", "a b", "x."} {
		if _, err := Prepare(context.Background(), p, name, UpOptions{}); err == nil {
			t.Fatalf("name %q must be rejected", name)
		}
	}
}

// lockBranch makes git fail to create branch in repo while inspection still passes.
func lockBranch(t *testing.T, f *testutil.Fixture, repo, branch string) {
	t.Helper()
	testutil.WriteFile(t, filepath.Join(f.Root, repo, ".git", "refs", "heads", branch+".lock"), "")
}

func TestApplyUndoesNewTaskOnFailure(t *testing.T) {
	f := newFixture(t, "api", "c", "d", "web")
	lockBranch(t, f, "c", "T-1")
	p := load(t, f)
	pl := plan(t, p, "T-1", UpOptions{Fetch: true})
	err := Apply(context.Background(), pl, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "undone") {
		t.Fatalf("want undone failure, got %v", err)
	}
	if exists(p.TasksDir()) {
		t.Fatal("tasks folder made by the failed run must be gone")
	}
	for _, r := range p.Repos {
		main := p.RepoDir(r)
		if hasBranch(t, main) {
			t.Fatalf("%s keeps branch T-1", r)
		}
		list, err := gitx.Worktrees(context.Background(), main)
		if err != nil || len(list) != 1 {
			t.Fatalf("%s worktrees %+v err %v", r, list, err)
		}
	}
}

func TestApplyUndoesOnlyThisRun(t *testing.T) {
	f := newFixture(t)
	tk := up(t, load(t, f), "T-1")
	before, err := os.ReadFile(filepath.Join(tk.Dir, StateFile))
	if err != nil {
		t.Fatal(err)
	}
	f.AddRepo(t, "lib")
	f.AddRepo(t, "zed")
	lockBranch(t, f, "zed", "T-1")
	p := load(t, f)
	if err := Apply(context.Background(), plan(t, p, "T-1", UpOptions{}), io.Discard); err == nil {
		t.Fatal("want failure")
	}
	if exists(tk.RepoDir("lib")) || hasBranch(t, p.RepoDir("lib")) {
		t.Fatal("lib worktree of the failed run must be gone")
	}
	for _, r := range []string{"api", "web"} {
		if b := branchOf(t, tk.RepoDir(r)); b != "T-1" {
			t.Fatalf("earlier worktree %s must stay, on %s", r, b)
		}
	}
	after, err := os.ReadFile(filepath.Join(tk.Dir, StateFile))
	if err != nil || string(after) != string(before) {
		t.Fatalf("state must not change: %v", err)
	}
}

func TestSetupFailureKeepsWorktrees(t *testing.T) {
	f := newFixture(t)
	testutil.WriteFile(t, filepath.Join(f.Root, ".ws.json"), `{"repos":{"web":{"setup":["sh","-c","exit 3"]}}}`)
	p := load(t, f)
	err := Apply(context.Background(), plan(t, p, "T-1", UpOptions{}), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "setup failed in web") {
		t.Fatalf("got %v", err)
	}
	tk, err := Open(p, "T-1")
	if err != nil {
		t.Fatal(err)
	}
	if b := branchOf(t, tk.RepoDir("web")); b != "T-1" {
		t.Fatalf("web on %s", b)
	}
	// A failed setup is not recorded: ws check offers to run it again.
	if got := tk.State.Repos["web"].Setup; got != nil {
		t.Fatalf("failed setup recorded: %v", got)
	}
}

func TestUpRecordsSetup(t *testing.T) {
	f := newFixture(t)
	p := load(t, f)
	if err := Apply(context.Background(), plan(t, p, "T-1", UpOptions{}), io.Discard); err != nil {
		t.Fatal(err)
	}
	tk, err := Open(p, "T-1")
	if err != nil {
		t.Fatal(err)
	}
	if got := tk.State.Repos["web"].Setup; !slices.Equal(got, []string{"sh", "-c", "echo ok > setup.out"}) {
		t.Fatalf("web setup %v", got)
	}
	if got := tk.State.Repos["api"].Setup; got != nil {
		t.Fatalf("api has no setup, recorded %v", got)
	}
	if SetupDrift(p, tk, "web") || SetupDrift(p, tk, "api") {
		t.Fatal("no drift right after up")
	}
}

func TestRunSetupRecordsTheCurrentSetup(t *testing.T) {
	f := newFixture(t)
	p := load(t, f)
	if err := Apply(context.Background(), plan(t, p, "T-1", UpOptions{Setup: SetupNone}), io.Discard); err != nil {
		t.Fatal(err)
	}
	tk, err := Open(p, "T-1")
	if err != nil {
		t.Fatal(err)
	}
	if !SetupDrift(p, tk, "web") {
		t.Fatal("setup that never ran must drift")
	}
	if err := RunSetup(context.Background(), p, tk, "web", io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(tk.RepoDir("web"), "setup.out")); err != nil {
		t.Fatal("setup did not run")
	}
	tk, _ = Open(p, "T-1")
	if SetupDrift(p, tk, "web") {
		t.Fatal("RunSetup did not record the setup")
	}
}

func TestOpenRefusesOldStateVersion(t *testing.T) {
	f := newFixture(t)
	p := load(t, f)
	if err := Apply(context.Background(), plan(t, p, "T-1", UpOptions{Setup: SetupNone}), io.Discard); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(p.TasksDir(), "T-1", StateFile)
	data, _ := os.ReadFile(path)
	testutil.WriteFile(t, path, strings.Replace(string(data), `"version": 2`, `"version": 1`, 1))
	if _, err := Open(p, "T-1"); err == nil || !strings.Contains(err.Error(), "has version 1, ws knows 2") {
		t.Fatalf("got %v", err)
	}
}

func TestResolve(t *testing.T) {
	f := newFixture(t)
	p := load(t, f)
	tk := up(t, p, "T-1")

	gotP, gotT, err := Resolve(tk.RepoDir("api"))
	if err != nil || gotT == nil || gotT.Name != "T-1" || gotP.Root != p.Root {
		t.Fatalf("inside task: %v %v %v", gotP, gotT, err)
	}
	link := filepath.Join(f.Base, "alias")
	if err := os.Symlink(f.Root, link); err != nil {
		t.Fatal(err)
	}
	gotP, gotT, err = Resolve(filepath.Join(link, "web"))
	if err != nil || gotT != nil || gotP.Root != p.Root {
		t.Fatalf("via symlink: %v %v %v", gotP, gotT, err)
	}
	if _, _, err := Resolve(f.Base); !errors.Is(err, ErrOutside) {
		t.Fatalf("outside any project: %v, want ErrOutside", err)
	}
	testutil.WriteFile(t, filepath.Join(tk.Dir, StateFile), "{")
	if _, _, err := Resolve(tk.Dir); err == nil || errors.Is(err, ErrOutside) {
		t.Fatalf("broken task state: %v, want an error other than ErrOutside", err)
	}
}

func TestList(t *testing.T) {
	f := newFixture(t)
	p := load(t, f)
	up(t, p, "T-1")
	up(t, p, "T-2")
	testutil.WriteFile(t, filepath.Join(p.TasksDir(), "junk", "x"), "x\n")
	tasks, errs := List(p)
	if len(tasks) != 2 || tasks[0].Name != "T-1" || tasks[1].Name != "T-2" {
		t.Fatalf("tasks %+v", tasks)
	}
	if len(errs) != 1 {
		t.Fatalf("want one error for junk, got %v", errs)
	}
}
