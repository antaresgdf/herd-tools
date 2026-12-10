package ops_test

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/ops"
	"herdr-tools/ws/internal/project"
	"herdr-tools/ws/internal/task"
	"herdr-tools/ws/internal/testutil"
)

func newTask(t *testing.T) (*testutil.Fixture, *task.Task) {
	t.Helper()
	f := testutil.NewProject(t, `{}`, "api", "web")
	p, err := project.Load(f.Root)
	if err != nil {
		t.Fatal(err)
	}
	pl, err := task.Prepare(context.Background(), p, "T-1", task.UpOptions{Fetch: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := task.Apply(context.Background(), pl, io.Discard); err != nil {
		t.Fatal(err)
	}
	tk, err := task.Open(p, "T-1")
	if err != nil {
		t.Fatal(err)
	}
	return f, tk
}

// commit adds a.txt to dir in a new commit.
func commit(t *testing.T, dir string) {
	t.Helper()
	testutil.WriteFile(t, filepath.Join(dir, "a.txt"), "a\n")
	testutil.Commit(t, dir, "add a.txt")
}

func byRepo[T any](t *testing.T, items []T, repo func(T) string) map[string]T {
	t.Helper()
	m := map[string]T{}
	for _, it := range items {
		m[repo(it)] = it
	}
	return m
}

func TestPushOnlyReposWithNewCommits(t *testing.T) {
	f, tk := newTask(t)
	commit(t, tk.RepoDir("api"))

	res := byRepo(t, ops.Push(context.Background(), tk.Targets(), ops.PushOptions{}), func(o ops.Outcome) string { return o.Repo })
	if res["api"].Err != nil || res["api"].Skipped {
		t.Fatalf("api: %+v", res["api"])
	}
	if !res["web"].Skipped || res["web"].Err != nil {
		t.Fatalf("web must be skipped: %+v", res["web"])
	}
	if _, ok, _ := gitx.Commit(context.Background(), f.Remote("api"), "refs/heads/T-1"); !ok {
		t.Fatal("remote api must have T-1")
	}
	if _, ok, _ := gitx.Commit(context.Background(), f.Remote("web"), "refs/heads/T-1"); ok {
		t.Fatal("remote web must not get an empty branch")
	}
	if up, _ := gitx.Upstream(context.Background(), tk.RepoDir("api"), "T-1"); up != "origin/T-1" {
		t.Fatalf("first push must set upstream, got %q", up)
	}

	res = byRepo(t, ops.Push(context.Background(), tk.Targets(), ops.PushOptions{}), func(o ops.Outcome) string { return o.Repo })
	if !res["api"].Skipped {
		t.Fatalf("second push must have nothing to do: %+v", res["api"])
	}
}

func TestPushDryRunChangesNothing(t *testing.T) {
	f, tk := newTask(t)
	commit(t, tk.RepoDir("api"))
	res := ops.Push(context.Background(), tk.Targets(), ops.PushOptions{DryRun: true})
	if res[0].Err != nil || !strings.HasPrefix(res[0].Message, "would push") {
		t.Fatalf("%+v", res[0])
	}
	if _, ok, _ := gitx.Commit(context.Background(), f.Remote("api"), "refs/heads/T-1"); ok {
		t.Fatal("dry run must not push")
	}
}

func TestStatus(t *testing.T) {
	_, tk := newTask(t)
	api := tk.RepoDir("api")
	commit(t, api)
	testutil.WriteFile(t, filepath.Join(api, "loose.txt"), "x\n")
	testutil.WriteFile(t, filepath.Join(api, "README.md"), "changed\n")

	st := byRepo(t, ops.Status(context.Background(), tk.Targets()), func(s ops.RepoStatus) string { return s.Repo })
	a := st["api"]
	if a.Error != "" || a.Branch != "T-1" || a.Base != "origin/master" || a.BaseAhead != 1 || a.Unpushed != 1 ||
		a.Changed != 1 || a.Untracked != 1 || a.Upstream != "" || a.Clean() {
		t.Fatalf("api %+v", a)
	}
	if w := st["web"]; !w.Clean() || w.BaseAhead != 0 {
		t.Fatalf("web %+v", w)
	}
}

func TestPullFastForwardsTrackedBranches(t *testing.T) {
	f, tk := newTask(t)
	commit(t, tk.RepoDir("api"))
	ops.Push(context.Background(), tk.Targets(), ops.PushOptions{})
	f.PushFromOther(t, "api", "T-1", "b.txt")

	res := byRepo(t, append(ops.Fetch(context.Background(), tk.Targets()), ops.Pull(context.Background(), tk.Targets())...),
		func(o ops.Outcome) string { return o.Repo })
	if res["api"].Err != nil {
		t.Fatal(res["api"].Err)
	}
	if !res["web"].Skipped || res["web"].Message != "no upstream" {
		t.Fatalf("web: %+v", res["web"])
	}
	if out := testutil.Git(t, tk.RepoDir("api"), "log", "--format=%s", "-1"); out != "add b.txt" {
		t.Fatalf("api must be fast-forwarded, head %q", out)
	}
}

func TestPendingAfterRemoteBranchIsGone(t *testing.T) {
	f, tk := newTask(t)
	api := tk.RepoDir("api")
	commit(t, api)
	ops.Push(context.Background(), tk.Targets(), ops.PushOptions{})
	testutil.Git(t, f.Base, "--git-dir", f.Remote("api"), "branch", "-D", "T-1")
	testutil.Git(t, api, "fetch", "--quiet", "--prune", "origin")

	p, err := ops.PendingOf(context.Background(), tk.Targets()[0])
	if err != nil {
		t.Fatal(err)
	}
	if p.Upstream != "" || p.Commits != 1 {
		t.Fatalf("commits must count against the base once the upstream is gone: %+v", p)
	}
}

func TestExec(t *testing.T) {
	_, tk := newTask(t)
	res := ops.Exec(context.Background(), tk.Targets(), []string{"sh", "-c", "basename \"$PWD\"; [ \"$(basename \"$PWD\")\" = api ]"})
	if res[0].Err != nil || strings.TrimSpace(string(res[0].Output)) != "api" {
		t.Fatalf("api %+v", res[0])
	}
	if res[1].Err == nil || strings.TrimSpace(string(res[1].Output)) != "web" {
		t.Fatalf("web must fail and keep output: %+v", res[1])
	}
}
