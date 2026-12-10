package change_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"herdr-tools/ws/internal/change"
	"herdr-tools/ws/internal/testutil"
)

var ctx = context.Background()

// repo is a clone with a committed README.md.
func repo(t *testing.T) string {
	t.Helper()
	f := testutil.NewProject(t, `{}`, "api")
	return filepath.Join(f.Root, "api")
}

func list(t *testing.T, dir string) map[string]change.File {
	t.Helper()
	files, err := change.List(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]change.File{}
	for _, f := range files {
		m[f.Path] = f
	}
	return m
}

func TestStageUnstageAndCommit(t *testing.T) {
	dir := repo(t)
	testutil.WriteFile(t, filepath.Join(dir, "README.md"), "edited\n")
	testutil.WriteFile(t, filepath.Join(dir, "*.go"), "star\n")
	testutil.WriteFile(t, filepath.Join(dir, "x.go"), "x\n")

	// "*.go" is a file name, not a pattern: x.go stays unstaged.
	if err := change.Stage(ctx, dir, []string{"*.go", "README.md"}); err != nil {
		t.Fatal(err)
	}
	m := list(t, dir)
	if !m["*.go"].Staged() || !m["README.md"].Staged() || m["x.go"].Staged() || m["x.go"].Worktree != "?" {
		t.Fatalf("after stage: %+v", m)
	}

	if err := change.Unstage(ctx, dir, []string{"README.md"}); err != nil {
		t.Fatal(err)
	}
	if m = list(t, dir); m["README.md"].Staged() || m["README.md"].Worktree != "M" {
		t.Fatalf("after unstage: %+v", m["README.md"])
	}
	if err := change.Unstage(ctx, dir, []string{"x.go"}); err == nil {
		t.Fatal("unstage of an unstaged file: want error")
	}

	hash, err := change.Commit(ctx, dir, "add star")
	if err != nil || len(hash) != 40 {
		t.Fatalf("commit: %q %v", hash, err)
	}
	if m = list(t, dir); len(m) != 2 || m["*.go"].Path != "" {
		t.Fatalf("after commit only the unstaged files stay: %+v", m)
	}
	if _, err := change.Commit(ctx, dir, "again"); err == nil {
		t.Fatal("commit with nothing staged: want error")
	}
	if _, err := change.Commit(ctx, dir, "  \n"); err == nil {
		t.Fatal("empty message: want error")
	}

	if err := change.Stage(ctx, dir, nil); err != nil {
		t.Fatal(err)
	}
	if m = list(t, dir); !m["x.go"].Staged() || !m["README.md"].Staged() {
		t.Fatalf("stage all: %+v", m)
	}
	if err := change.Unstage(ctx, dir, nil); err != nil {
		t.Fatal(err)
	}
	if m = list(t, dir); m["x.go"].Staged() || m["README.md"].Staged() {
		t.Fatalf("unstage all: %+v", m)
	}
}

func TestUnstageRenameWhole(t *testing.T) {
	dir := repo(t)
	testutil.Git(t, dir, "mv", "README.md", "DOC.md")
	m := list(t, dir)
	if m["DOC.md"].Index != "R" || m["DOC.md"].OldPath != "README.md" {
		t.Fatalf("rename: %+v", m)
	}
	if err := change.Unstage(ctx, dir, []string{"DOC.md"}); err != nil {
		t.Fatal(err)
	}
	m = list(t, dir)
	if m["README.md"].Worktree != "D" || m["README.md"].Staged() || m["DOC.md"].Worktree != "?" {
		t.Fatalf("after unstage: %+v", m)
	}
}

func TestDiscardKeepsStagedChanges(t *testing.T) {
	dir := repo(t)
	readme := filepath.Join(dir, "README.md")
	testutil.WriteFile(t, readme, "staged\n")
	testutil.Git(t, dir, "add", "README.md")
	testutil.WriteFile(t, readme, "staged\nunstaged\n")
	testutil.WriteFile(t, filepath.Join(dir, "new.txt"), "new\n")

	if err := change.Discard(ctx, dir, []string{"README.md", "new.txt"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(readme); string(b) != "staged\n" {
		t.Fatalf("README.md: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.txt")); !os.IsNotExist(err) {
		t.Fatal("the untracked file must be deleted")
	}
	if err := change.Discard(ctx, dir, []string{"README.md"}); err == nil {
		t.Fatal("a file with only staged changes: want error")
	}
	if err := change.Discard(ctx, dir, []string{"nope.txt"}); err == nil {
		t.Fatal("a path with no changes: want error")
	}
}

func TestDiff(t *testing.T) {
	dir := repo(t)
	readme := filepath.Join(dir, "README.md")
	testutil.WriteFile(t, readme, "api\nstaged\n")
	testutil.Git(t, dir, "add", "README.md")
	testutil.WriteFile(t, readme, "api\nstaged\nunstaged\n")
	testutil.WriteFile(t, filepath.Join(dir, "new.txt"), "one\ntwo\n")
	testutil.WriteFile(t, filepath.Join(dir, "blob"), "\x00\x01")

	p, err := change.Diff(ctx, dir, "README.md", true)
	if err != nil || !slices.Contains(p.Lines, "+staged") || slices.Contains(p.Lines, "+unstaged") {
		t.Fatalf("staged: %+v %v", p, err)
	}
	if p, err = change.Diff(ctx, dir, "README.md", false); err != nil || !slices.Equal(p.Lines[1:], []string{" api", " staged", "+unstaged"}) {
		t.Fatalf("unstaged: %+v %v", p, err)
	}
	if p, err = change.Diff(ctx, dir, "new.txt", false); err != nil || !slices.Equal(p.Lines, []string{"@@ -0,0 +1,2 @@", "+one", "+two"}) {
		t.Fatalf("untracked: %+v %v", p, err)
	}
	if p, err = change.Diff(ctx, dir, "blob", false); err != nil || !p.Binary {
		t.Fatalf("binary: %+v %v", p, err)
	}
	if _, err = change.Diff(ctx, dir, "new.txt", true); err == nil {
		t.Fatal("staged diff of an unstaged file: want error")
	}
}
