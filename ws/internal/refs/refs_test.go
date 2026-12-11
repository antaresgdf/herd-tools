package refs_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/refs"
	"herdr-tools/ws/internal/testutil"
)

var ctx = context.Background()

func find[T any](list []T, match func(T) bool) (T, bool) {
	for _, v := range list {
		if match(v) {
			return v, true
		}
	}
	var zero T
	return zero, false
}

func TestBranchesAndSwitch(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	dir := filepath.Join(f.Root, "api")
	f.PushFromOther(t, "api", "feature", "f.txt")
	testutil.Git(t, dir, "fetch", "--quiet", "origin")
	testutil.WriteFile(t, filepath.Join(dir, "mine.txt"), "x\n")
	testutil.Commit(t, dir, "mine")

	list, err := refs.Branches(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	master, ok := find(list, func(b refs.Branch) bool { return b.Name == "master" })
	if !ok || !master.Current || master.Upstream != "origin/master" || master.Ahead != 1 || master.Remote {
		t.Fatalf("master: %+v", master)
	}
	if _, ok := find(list, func(b refs.Branch) bool { return strings.HasSuffix(b.Name, "/HEAD") }); ok {
		t.Fatal("origin/HEAD must be left out")
	}
	if b, ok := find(list, func(b refs.Branch) bool { return b.Name == "origin/feature" }); !ok || !b.Remote {
		t.Fatalf("origin/feature: %+v", list)
	}
	if list[0].Remote {
		t.Fatal("local branches come first")
	}

	// A remote branch makes a tracking local branch.
	if name, err := refs.Switch(ctx, dir, "origin/feature"); err != nil || name != "feature" {
		t.Fatalf("switch to origin/feature: %q %v", name, err)
	}
	if b, _, _ := gitx.CurrentBranch(ctx, dir); b != "feature" {
		t.Fatalf("on %q", b)
	}
	if _, err := refs.Switch(ctx, dir, "origin/feature"); err == nil || !strings.Contains(err.Error(), "exists already") {
		t.Fatalf("second switch to origin/feature: %v", err)
	}

	// Changes to tracked files block a switch; untracked files do not.
	testutil.WriteFile(t, filepath.Join(dir, "README.md"), "changed\n")
	if _, err := refs.Switch(ctx, dir, "master"); err == nil {
		t.Fatal("switch with changes: want error")
	}
	testutil.Git(t, dir, "checkout", "--", "README.md")
	testutil.WriteFile(t, filepath.Join(dir, "untracked.txt"), "x\n")
	if _, err := refs.Switch(ctx, dir, "master"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"nope", "-x", "origin/nope"} {
		if _, err := refs.Switch(ctx, dir, bad); err == nil {
			t.Fatalf("%s: want error", bad)
		}
	}
}

func TestTags(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	dir := filepath.Join(f.Root, "api")
	testutil.Git(t, dir, "tag", "light")
	if err := refs.CreateTag(ctx, dir, "v1.0", "HEAD", "Release 1.0"); err != nil {
		t.Fatal(err)
	}
	head := testutil.Git(t, dir, "rev-parse", "HEAD")

	list, err := refs.Tags(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	v1, ok := find(list, func(tg refs.Tag) bool { return tg.Name == "v1.0" })
	if !ok || !v1.Annotated || v1.Commit != head || v1.Subject != "Release 1.0" {
		t.Fatalf("v1.0: %+v", v1)
	}
	if l, ok := find(list, func(tg refs.Tag) bool { return tg.Name == "light" }); !ok || l.Annotated || l.Commit != head {
		t.Fatalf("light: %+v", l)
	}

	for _, c := range []struct{ name, rev, msg string }{{"v1.0", "HEAD", "again"}, {"-x", "HEAD", "m"}, {"a..b", "HEAD", "m"}, {"v2", "nope", "m"}, {"v2", "HEAD", " "}} {
		if err := refs.CreateTag(ctx, dir, c.name, c.rev, c.msg); err == nil {
			t.Fatalf("%+v: want error", c)
		}
	}

	if err := refs.PushTag(ctx, dir, "v1.0"); err != nil {
		t.Fatal(err)
	}
	remote := f.Remote("api")
	if out := testutil.Git(t, remote, "tag", "--list"); out != "v1.0" {
		t.Fatalf("remote tags %q: only the pushed tag goes", out)
	}
	if err := refs.DeleteTag(ctx, dir, "v1.0", true); err != nil {
		t.Fatal(err)
	}
	if out := testutil.Git(t, remote, "tag", "--list"); out != "" {
		t.Fatalf("remote tags after delete: %q", out)
	}
	if err := refs.DeleteTag(ctx, dir, "v1.0", false); err == nil {
		t.Fatal("deleting a missing tag: want error")
	}
	// Whether origin refuses to delete a tag it lacks depends on the server
	// (GitLab does, a plain bare repository does not); here it does not.
	if err := refs.DeleteTag(ctx, dir, "light", true); err != nil {
		t.Fatal(err)
	}
	if out := testutil.Git(t, dir, "tag", "--list", "light"); out != "" {
		t.Fatal("the local tag must go")
	}
}

// A tag message longer than one argument may be (about 1 MB on macOS) is kept whole.
func TestTagLongMessage(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	dir := filepath.Join(f.Root, "api")
	message := "Release 2.0\n\n" + strings.Repeat("a note of the release\n", 2<<20/22)
	if err := refs.CreateTag(ctx, dir, "v2.0", "HEAD", message); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Git(t, dir, "tag", "-l", "--format=%(contents)", "v2.0"); strings.TrimRight(got, "\n") != strings.TrimRight(message, "\n") {
		t.Fatalf("message %d bytes, want %d", len(got), len(message))
	}
}
