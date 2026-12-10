package change_test

import (
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/ws/internal/change"
	"herdr-tools/ws/internal/testutil"
)

func TestChangesBeforeTheFirstCommit(t *testing.T) {
	f := testutil.NewProject(t, `{}`)
	dir := f.InitRepo(t, "local")
	testutil.WriteFile(t, filepath.Join(dir, "a.txt"), "a\n")
	testutil.WriteFile(t, filepath.Join(dir, "b.txt"), "b\n")
	if err := change.Stage(ctx, dir, nil); err != nil {
		t.Fatal(err)
	}
	p, err := change.Diff(ctx, dir, "a.txt", true)
	if err != nil || !strings.Contains(strings.Join(p.Lines, "\n"), "+a") {
		t.Fatalf("staged diff %+v %v", p, err)
	}
	if err := change.Unstage(ctx, dir, []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Git(t, dir, "status", "--porcelain"); got != "A  b.txt\n?? a.txt" {
		t.Fatalf("after unstaging a.txt: %q", got)
	}
	if err := change.Unstage(ctx, dir, nil); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Git(t, dir, "status", "--porcelain"); got != "?? a.txt\n?? b.txt" {
		t.Fatalf("after unstaging all: %q", got)
	}
	if err := change.Unstage(ctx, dir, nil); err != nil {
		t.Fatalf("nothing staged: %v", err)
	}
	if err := change.Stage(ctx, dir, []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	if _, err := change.Commit(ctx, dir, "first"); err != nil {
		t.Fatalf("the first commit: %v", err)
	}
}
