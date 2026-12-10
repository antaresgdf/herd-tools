package gitx_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/testutil"
)

var ctx = context.Background()

func TestDefaultBaseWithoutOriginBranches(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	local := f.InitRepo(t, "local")
	if base, err := gitx.DefaultBase(ctx, filepath.Join(f.Root, "api")); err != nil || base != "origin/master" {
		t.Fatalf("clone: %q %v", base, err)
	}
	// No origin, before the first commit: the branch checked out.
	if base, err := gitx.DefaultBase(ctx, local); err != nil || base != "master" {
		t.Fatalf("local: %q %v", base, err)
	}
	// An empty origin has no branches either.
	empty := filepath.Join(f.Base, "remotes", "empty.git")
	testutil.Git(t, f.Base, "init", "--quiet", "--bare", empty)
	testutil.Git(t, local, "remote", "add", "origin", empty)
	if base, err := gitx.DefaultBase(ctx, local); err != nil || base != "master" {
		t.Fatalf("empty origin: %q %v", base, err)
	}
	// An origin with branches but no origin/HEAD is a setup to fix.
	testutil.Git(t, filepath.Join(f.Root, "api"), "remote", "set-head", "origin", "-d")
	if _, err := gitx.DefaultBase(ctx, filepath.Join(f.Root, "api")); err == nil || !strings.Contains(err.Error(), "set-head") {
		t.Fatalf("missing origin/HEAD: %v", err)
	}
}

func TestFirstCommitKeepsTheIndex(t *testing.T) {
	f := testutil.NewProject(t, `{}`)
	dir := f.InitRepo(t, "local")
	testutil.WriteFile(t, filepath.Join(dir, "a.txt"), "a\n")
	testutil.Git(t, dir, "add", "a.txt")
	if ok, err := gitx.HasCommits(ctx, dir); err != nil || ok {
		t.Fatalf("before: %v %v", ok, err)
	}
	if _, err := gitx.FirstCommit(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Git(t, dir, "log", "--format=%s"); got != gitx.FirstCommitMessage {
		t.Fatalf("log %q", got)
	}
	if got := testutil.Git(t, dir, "status", "--porcelain"); got != "A  a.txt" {
		t.Fatalf("the staged file must stay staged: %q", got)
	}
	if _, err := gitx.FirstCommit(ctx, dir); err == nil {
		t.Fatal("a branch with commits must get no first commit")
	}
}

func TestExcludeOnce(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	dir := filepath.Join(f.Root, "api")
	path := filepath.Join(dir, ".git", "info", "exclude")
	testutil.WriteFile(t, path, "*.log") // no newline at the end
	for range 2 {
		if err := gitx.Exclude(ctx, dir, []string{"/a", "/b"}); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "*.log\n# ws\n/a\n/b\n" {
		t.Fatalf("%q %v", data, err)
	}
	if missing, err := gitx.MissingExcludes(ctx, dir, []string{"/a", "/c"}); err != nil || len(missing) != 1 || missing[0] != "/c" {
		t.Fatalf("missing %v %v", missing, err)
	}
}
