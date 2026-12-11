package ops_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/ops"
	"herdr-tools/ws/internal/testutil"
)

func TestLocalAndUnbornRepositories(t *testing.T) {
	ctx := context.Background()
	f := testutil.NewProject(t, `{}`)
	dir := f.InitRepo(t, "local")
	target := ops.Target{Repo: "local", Dir: dir, Base: "master"}

	s := ops.Status(ctx, []ops.Target{target})[0]
	if s.Error != "" || !s.Unborn || s.Branch != "master" {
		t.Fatalf("unborn status %+v", s)
	}
	if o := ops.Push(ctx, []ops.Target{target}, ops.PushOptions{})[0]; o.Err != nil || !o.Skipped {
		t.Fatalf("push before the first commit %+v", o)
	}

	testutil.WriteFile(t, filepath.Join(dir, "a.txt"), "a\n")
	testutil.Commit(t, dir, "first")
	s = ops.Status(ctx, []ops.Target{target})[0]
	if s.Error != "" || s.Unborn || !s.Local || s.Unpushed != 0 {
		t.Fatalf("local status %+v", s)
	}
	for _, o := range append(ops.Fetch(ctx, []ops.Target{target}), ops.Push(ctx, []ops.Target{target}, ops.PushOptions{})...) {
		if o.Err != nil || !o.Skipped || o.Message != "no origin" {
			t.Fatalf("without origin %+v", o)
		}
	}

	// An empty origin: every commit is pending, and the first push sets the upstream.
	remote := filepath.Join(f.Base, "remotes", "local.git")
	testutil.Git(t, f.Base, "init", "--quiet", "--bare", remote)
	testutil.Git(t, dir, "remote", "add", "origin", remote)
	if p, err := ops.PendingOf(ctx, target); err != nil || p.Commits != 1 || p.Upstream != "" {
		t.Fatalf("pending to an empty origin %+v %v", p, err)
	}
	if o := ops.Push(ctx, []ops.Target{target}, ops.PushOptions{})[0]; o.Err != nil || o.Skipped {
		t.Fatalf("first push %+v", o)
	}
	if up, err := gitx.Upstream(ctx, dir, "master"); err != nil || up != "origin/master" {
		t.Fatalf("upstream %q %v", up, err)
	}
	// The pushed branch is the default branch of origin now: tasks branch from it.
	if base, err := gitx.DefaultBase(ctx, dir); err != nil || base != "origin/master" {
		t.Fatalf("base after the first push %q %v", base, err)
	}
}

func TestFirstPushOfAnotherBranchLeavesNoBase(t *testing.T) {
	ctx := context.Background()
	f := testutil.NewProject(t, `{}`)
	dir := f.InitRepo(t, "local")
	testutil.WriteFile(t, filepath.Join(dir, "a.txt"), "a\n")
	testutil.Commit(t, dir, "first")
	testutil.Git(t, dir, "switch", "--quiet", "-c", "feature")
	remote := filepath.Join(f.Base, "remotes", "local.git")
	testutil.Git(t, f.Base, "init", "--quiet", "--bare", remote)
	testutil.Git(t, dir, "remote", "add", "origin", remote)

	// origin's HEAD names master, which nobody pushed: it has no default branch.
	o := ops.Push(ctx, []ops.Target{{Repo: "local", Dir: dir, Base: "master"}}, ops.PushOptions{})[0]
	if o.Err != nil || !strings.Contains(o.Message, "origin has no default branch yet") {
		t.Fatalf("push %+v", o)
	}
	if _, err := gitx.DefaultBase(ctx, dir); err == nil {
		t.Fatal("want no base while origin has no default branch")
	}
}
