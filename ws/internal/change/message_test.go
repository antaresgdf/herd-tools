package change_test

import (
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/ws/internal/change"
	"herdr-tools/ws/internal/testutil"
)

// A message longer than the system allows in one argument (about 1 MB on
// macOS) commits whole, with a summary of any length.
func TestCommitLongMessage(t *testing.T) {
	dir := repo(t)
	testutil.WriteFile(t, filepath.Join(dir, "a.txt"), "a\n")
	if err := change.Stage(ctx, dir, []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	subject := strings.Repeat("s", 300)
	body := strings.Repeat("line of the body\n", 2<<20/17)
	message := subject + "\n\n" + body
	if _, err := change.Commit(ctx, dir, message); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Git(t, dir, "log", "-1", "--format=%s"); got != subject {
		t.Fatalf("subject %d bytes, want %d", len(got), len(subject))
	}
	if got := testutil.Git(t, dir, "log", "-1", "--format=%B"); strings.TrimRight(got, "\n") != strings.TrimRight(message, "\n") {
		t.Fatalf("message %d bytes, want %d", len(got), len(message))
	}
}
