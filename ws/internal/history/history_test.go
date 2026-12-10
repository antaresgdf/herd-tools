package history_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"herdr-tools/ws/internal/history"
	"herdr-tools/ws/internal/ops"
	"herdr-tools/ws/internal/patch"
	"herdr-tools/ws/internal/project"
	"herdr-tools/ws/internal/task"
	"herdr-tools/ws/internal/testutil"
)

var ctx = context.Background()

func newTask(t *testing.T) (*testutil.Fixture, *task.Task) {
	t.Helper()
	f := testutil.NewProject(t, `{}`, "api", "web")
	p, err := project.Load(f.Root)
	if err != nil {
		t.Fatal(err)
	}
	pl, err := task.Prepare(ctx, p, "T-1", task.UpOptions{Fetch: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := task.Apply(ctx, pl, io.Discard); err != nil {
		t.Fatal(err)
	}
	tk, err := task.Open(p, "T-1")
	if err != nil {
		t.Fatal(err)
	}
	return f, tk
}

// commitAt commits file in dir with both dates at unix time sec.
func commitAt(t *testing.T, dir, file string, sec int64) {
	t.Helper()
	date := fmt.Sprintf("%d +0000", sec)
	t.Setenv("GIT_AUTHOR_DATE", date)
	t.Setenv("GIT_COMMITTER_DATE", date)
	testutil.WriteFile(t, filepath.Join(dir, file), file+"\n")
	testutil.Commit(t, dir, "add "+file)
	_ = os.Unsetenv("GIT_AUTHOR_DATE")
	_ = os.Unsetenv("GIT_COMMITTER_DATE")
}

func commit(t *testing.T, dir, file string) {
	t.Helper()
	testutil.WriteFile(t, filepath.Join(dir, file), file+"\n")
	testutil.Commit(t, dir, "add "+file)
}

func target(tk *task.Task, repo string) ops.Target {
	for _, tg := range tk.Targets() {
		if tg.Repo == repo {
			return tg
		}
	}
	panic("no repo " + repo)
}

func subjects(p history.Page) []string {
	var out []string
	for _, c := range p.Commits {
		mark := ""
		if c.Unpushed {
			mark = "*"
		}
		out = append(out, c.Repo+":"+c.Subject+mark)
	}
	return out
}

func mustLog(t *testing.T, targets []ops.Target, opts history.LogOptions) history.Page {
	t.Helper()
	p, err := history.Log(ctx, targets, opts)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func noErrors(t *testing.T, p history.Page) {
	t.Helper()
	if len(p.Errors) > 0 {
		t.Fatalf("errors: %+v", p.Errors)
	}
}

func TestLogTaskRangeMarksUnpushedCommits(t *testing.T) {
	_, tk := newTask(t)
	api := target(tk, "api")
	commit(t, api.Dir, "a.txt")
	if o := ops.Push(ctx, []ops.Target{api}, ops.PushOptions{}); o[0].Err != nil {
		t.Fatal(o[0].Err)
	}
	commit(t, api.Dir, "b.txt")

	p := mustLog(t, []ops.Target{api}, history.LogOptions{Range: history.RangeTask, Limit: 100})
	noErrors(t, p)
	if got, want := subjects(p), []string{"api:add b.txt*", "api:add a.txt"}; !slices.Equal(got, want) || p.More {
		t.Fatalf("task range: %q more=%v, want %q", got, p.More, want)
	}
	c := p.Commits[0]
	if len(c.Hash) != 40 || len(c.Parents) != 1 || c.AuthorName != "Test" || c.AuthorEmail != "test@example.com" || c.AuthorTime == 0 || c.CommitTime == 0 {
		t.Fatalf("commit fields: %+v", c)
	}

	all := mustLog(t, []ops.Target{api}, history.LogOptions{Range: history.RangeAll, Limit: 100})
	if got := subjects(all); len(got) != 3 || got[2] != "api:initial" {
		t.Fatalf("all range: %q", got)
	}
}

func TestLogWithoutUpstreamMarksCommitsBeyondBase(t *testing.T) {
	_, tk := newTask(t)
	api := target(tk, "api")
	commit(t, api.Dir, "a.txt")

	p := mustLog(t, []ops.Target{api}, history.LogOptions{Range: history.RangeAll, Limit: 100})
	noErrors(t, p)
	if got, want := subjects(p), []string{"api:add a.txt*", "api:initial"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestLogLimitReportsMore(t *testing.T) {
	_, tk := newTask(t)
	api := target(tk, "api")
	commit(t, api.Dir, "a.txt")

	p := mustLog(t, []ops.Target{api}, history.LogOptions{Range: history.RangeAll, Limit: 1})
	if got := subjects(p); len(got) != 1 || !p.More {
		t.Fatalf("got %q more=%v", got, p.More)
	}
	if p = mustLog(t, []ops.Target{api}, history.LogOptions{Range: history.RangeAll, Limit: 2}); p.More {
		t.Fatal("two commits fit a limit of two")
	}
}

func TestLogMergesRepositoriesByCommitTime(t *testing.T) {
	_, tk := newTask(t)
	// Far in the future, so the initial commits come last.
	const day = 86400
	future := int64(4_000_000_000)
	commitAt(t, target(tk, "api").Dir, "a1.txt", future+1*day)
	commitAt(t, target(tk, "web").Dir, "w1.txt", future+2*day)
	commitAt(t, target(tk, "api").Dir, "a2.txt", future+3*day)

	p := mustLog(t, tk.Targets(), history.LogOptions{Range: history.RangeTask, Limit: 100})
	noErrors(t, p)
	want := []string{"api:add a2.txt*", "web:add w1.txt*", "api:add a1.txt*"}
	if got := subjects(p); !slices.Equal(got, want) || p.More {
		t.Fatalf("got %q more=%v, want %q", got, p.More, want)
	}
	if p = mustLog(t, tk.Targets(), history.LogOptions{Range: history.RangeTask, Limit: 2}); !slices.Equal(subjects(p), want[:2]) || !p.More {
		t.Fatalf("limit 2: %q more=%v", subjects(p), p.More)
	}
}

func TestLogIncomingListsUpstreamAndBaseCommits(t *testing.T) {
	f, tk := newTask(t)
	api := target(tk, "api")
	commit(t, api.Dir, "a.txt")
	if o := ops.Push(ctx, []ops.Target{api}, ops.PushOptions{}); o[0].Err != nil {
		t.Fatal(o[0].Err)
	}
	f.PushFromOther(t, "api", "T-1", "teammate.txt")
	f.PushFromOther(t, "api", "master", "main.txt")
	if o := ops.Fetch(ctx, []ops.Target{api}); o[0].Err != nil {
		t.Fatal(o[0].Err)
	}

	p := mustLog(t, []ops.Target{api}, history.LogOptions{Range: history.RangeIncoming, Limit: 100})
	noErrors(t, p)
	got := subjects(p)
	slices.Sort(got)
	if want := []string{"api:add main.txt", "api:add teammate.txt"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestLogReportsUnreadableRepositoriesAndListsTheRest(t *testing.T) {
	_, tk := newTask(t)
	targets := tk.Targets()
	if err := os.RemoveAll(target(tk, "web").Dir); err != nil {
		t.Fatal(err)
	}

	p := mustLog(t, targets, history.LogOptions{Range: history.RangeAll, Limit: 100})
	if len(p.Errors) != 1 || p.Errors[0].Repo != "web" {
		t.Fatalf("errors: %+v", p.Errors)
	}
	if got := subjects(p); !slices.Equal(got, []string{"api:initial"}) {
		t.Fatalf("got %q", got)
	}
}

func TestParseRange(t *testing.T) {
	for _, s := range []string{"all", "task", "incoming"} {
		if r, err := history.ParseRange(s); err != nil || string(r) != s {
			t.Fatalf("%s: %v", s, err)
		}
	}
	if _, err := history.ParseRange("mine"); err == nil {
		t.Fatal("want error")
	}
}

func TestShowRenameBinaryAndMessage(t *testing.T) {
	_, tk := newTask(t)
	dir := target(tk, "api").Dir
	testutil.WriteFile(t, filepath.Join(dir, "старый файл.txt"), "one\ntwo\nthree\nfour\n")
	testutil.Commit(t, dir, "add old")
	testutil.Git(t, dir, "mv", "старый файл.txt", "new.txt")
	testutil.WriteFile(t, filepath.Join(dir, "new.txt"), "one\ntwo\nthree\nfour\nfive\n")
	testutil.WriteFile(t, filepath.Join(dir, "logo.bin"), "\x00\x01\x02")
	testutil.WriteFile(t, filepath.Join(dir, ":colon"), "x\n")
	testutil.Git(t, dir, "add", "-A")
	testutil.Git(t, dir, "commit", "--quiet", "-m", "rename\x1f it\n\nBody line 1\nBody line 2")

	d, err := history.Show(ctx, "api", dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if d.Repo != "api" || d.Subject != "rename\x1f it" || d.Message != "rename\x1f it\n\nBody line 1\nBody line 2" || d.Parent != d.Parents[0] {
		t.Fatalf("detail: %+v", d)
	}
	want := []history.File{
		{Path: ":colon", Status: "A", Added: 1},
		{Path: "logo.bin", Status: "A", Binary: true},
		{Path: "new.txt", OldPath: "старый файл.txt", Status: "R", Added: 1},
	}
	if !slices.Equal(d.Files, want) {
		t.Fatalf("files:\n%+v\nwant\n%+v", d.Files, want)
	}
}

func TestShowRootAndMergeCommits(t *testing.T) {
	_, tk := newTask(t)
	dir := target(tk, "api").Dir

	root, err := history.Show(ctx, "api", dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if root.Parent != "" || !slices.Equal(root.Files, []history.File{{Path: "README.md", Status: "A", Added: 1}}) {
		t.Fatalf("root: %+v", root)
	}

	testutil.Git(t, dir, "switch", "--quiet", "-c", "side")
	commit(t, dir, "side.txt")
	testutil.Git(t, dir, "switch", "--quiet", "T-1")
	commit(t, dir, "main.txt")
	testutil.Git(t, dir, "merge", "--quiet", "--no-ff", "-m", "merge side", "side")

	m, err := history.Show(ctx, "api", dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Parents) != 2 || m.Parent != m.Parents[0] || !slices.Equal(m.Files, []history.File{{Path: "side.txt", Status: "A", Added: 1}}) {
		t.Fatalf("merge: %+v", m)
	}
}

func TestShowRejectsWhatIsNotACommit(t *testing.T) {
	_, tk := newTask(t)
	for _, rev := range []string{"nope", "--output=/tmp/x", "HEAD^{tree}"} {
		if _, err := history.Show(ctx, "api", target(tk, "api").Dir, rev); err == nil {
			t.Fatalf("%s: want error", rev)
		}
	}
}

func TestDiff(t *testing.T) {
	_, tk := newTask(t)
	dir := target(tk, "api").Dir
	testutil.WriteFile(t, filepath.Join(dir, "README.md"), "api\nmore\n")
	testutil.WriteFile(t, filepath.Join(dir, "logo.bin"), "\x00\x01")
	testutil.Commit(t, dir, "edit")

	d, err := history.Diff(ctx, "api", dir, "HEAD", "README.md")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"@@ -1 +1,2 @@", " api", "+more"}; !slices.Equal(d.Lines, want) || d.Truncated || d.File.Status != "M" || d.File.Added != 1 {
		t.Fatalf("diff: %+v", d)
	}

	if d, err = history.Diff(ctx, "api", dir, "HEAD", "logo.bin"); err != nil || !d.Binary || len(d.Lines) != 0 {
		t.Fatalf("binary: %+v %v", d, err)
	}
	if _, err = history.Diff(ctx, "api", dir, "HEAD", "other.txt"); err == nil {
		t.Fatal("a file the commit does not change: want error")
	}

	if d, err = history.Diff(ctx, "api", dir, "HEAD~1", "README.md"); err != nil || !slices.Equal(d.Lines, []string{"@@ -0,0 +1 @@", "+api"}) {
		t.Fatalf("root commit: %+v %v", d, err)
	}
}

func TestDiffOfARenameShowsOnlyTheEdit(t *testing.T) {
	_, tk := newTask(t)
	dir := target(tk, "api").Dir
	testutil.WriteFile(t, filepath.Join(dir, "a.txt"), "1\n2\n3\n4\n5\n")
	testutil.Commit(t, dir, "add")
	testutil.Git(t, dir, "mv", "a.txt", "b.txt")
	testutil.WriteFile(t, filepath.Join(dir, "b.txt"), "1\n2\n3\n4\n5\n6\n")
	testutil.Commit(t, dir, "move")

	d, err := history.Diff(ctx, "api", dir, "HEAD", "b.txt")
	if err != nil {
		t.Fatal(err)
	}
	if d.File.OldPath != "a.txt" || d.File.Status != "R" || !slices.Contains(d.Lines, "+6") || slices.Contains(d.Lines, "-1") {
		t.Fatalf("rename: %+v", d)
	}
}

func TestDiffIsLimited(t *testing.T) {
	_, tk := newTask(t)
	dir := target(tk, "api").Dir
	var b strings.Builder
	for i := range patch.MaxLines + 100 {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	testutil.WriteFile(t, filepath.Join(dir, "long.txt"), b.String())
	testutil.WriteFile(t, filepath.Join(dir, "wide.txt"), strings.Repeat("ж", patch.MaxLineBytes)+"\n")
	testutil.Commit(t, dir, "big")

	d, err := history.Diff(ctx, "api", dir, "HEAD", "long.txt")
	if err != nil || len(d.Lines) != patch.MaxLines || !d.Truncated {
		t.Fatalf("long: %d lines truncated=%v err=%v", len(d.Lines), d.Truncated, err)
	}
	d, err = history.Diff(ctx, "api", dir, "HEAD", "wide.txt")
	if err != nil || len(d.Lines) != 2 || !d.Truncated || len(d.Lines[1]) > patch.MaxLineBytes {
		t.Fatalf("wide: %d lines truncated=%v err=%v", len(d.Lines), d.Truncated, err)
	}
}

func TestLogRefsAllBranchesAndGraph(t *testing.T) {
	_, tk := newTask(t)
	dir := target(tk, "api").Dir
	testutil.Git(t, dir, "tag", "-a", "-m", "release", "v1.0")
	testutil.Git(t, dir, "switch", "--quiet", "-c", "side")
	commit(t, dir, "side.txt")
	testutil.Git(t, dir, "switch", "--quiet", "T-1")
	commit(t, dir, "main.txt")

	api := []ops.Target{target(tk, "api")}
	head := mustLog(t, api, history.LogOptions{Range: history.RangeAll, Limit: 100})
	if got := subjects(head); len(got) != 2 || head.Commits[0].Graph != nil {
		t.Fatalf("HEAD only: %q", got)
	}
	if r := head.Commits[0].Refs; len(r) != 1 || r[0] != (history.Ref{Name: "T-1", Kind: history.RefBranch, Head: true}) {
		t.Fatalf("refs of HEAD: %+v", r)
	}
	initial := head.Commits[1].Refs
	if !slices.Contains(initial, history.Ref{Name: "v1.0", Kind: history.RefTag}) || !slices.Contains(initial, history.Ref{Name: "origin/master", Kind: history.RefRemote}) {
		t.Fatalf("refs of the initial commit: %+v", initial)
	}

	all := mustLog(t, api, history.LogOptions{Range: history.RangeAll, Limit: 100, AllRefs: true, Graph: true})
	if got := subjects(all); len(got) != 3 || !slices.Contains(got, "api:add side.txt") {
		t.Fatalf("all branches: %q", got)
	}
	// side branches off lane 0 and joins it again at the initial commit.
	side := all.Commits[1]
	if side.Subject != "add side.txt" || side.Graph == nil || side.Graph.Lane != 1 || !slices.Contains(side.Graph.Lines, [4]int{1, 1, 0, 2}) {
		t.Fatalf("graph of side: %+v", side.Graph)
	}

	if _, err := history.Log(ctx, tk.Targets(), history.LogOptions{Range: history.RangeAll, Limit: 1, Graph: true}); err == nil {
		t.Fatal("a graph of two repositories: want error")
	}
	if _, err := history.Log(ctx, api, history.LogOptions{Range: history.RangeTask, Limit: 1, AllRefs: true}); err == nil {
		t.Fatal("all refs with the task range: want error")
	}
}
