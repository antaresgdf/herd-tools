package history

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestParseFiles(t *testing.T) {
	out := ":100644 100644 aaa bbb M\x00:odd\x00" +
		":100644 100644 ccc ddd R087\x00old name\x00new name\x00" +
		":000000 100644 000 eee A\x00bin\x00" +
		"3\t1\t:odd\x00" +
		"2\t0\t\x00old name\x00new name\x00" +
		"-\t-\tbin\x00"
	got, err := parseFiles(out)
	if err != nil {
		t.Fatal(err)
	}
	want := []File{
		{Path: ":odd", Status: "M", Added: 3, Deleted: 1},
		{Path: "new name", OldPath: "old name", Status: "R", Added: 2},
		{Path: "bin", Status: "A", Binary: true},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestParseFilesRejectsMismatchedRecords(t *testing.T) {
	for _, out := range []string{
		":100644 100644 aaa bbb M\x00a\x00" + "1\t1\tb\x00",
		":100644 100644 aaa bbb M\x00a\x00",
		":100644 M\x00a\x00" + "1\t1\ta\x00",
		":100644 100644 aaa bbb M\x00a\x00" + "x\t1\ta\x00",
		"1\t1\ta\x00",
	} {
		if _, err := parseFiles(out); err == nil {
			t.Fatalf("%q: want error", out)
		}
	}
}

func TestParseLogRejectsShortRecords(t *testing.T) {
	if _, err := parseLog("abc\x1fdef\x00"); err == nil {
		t.Fatal("want error")
	}
}

func TestMergeKeepsOrderWithinEachList(t *testing.T) {
	e := func(repo string, at int64) Entry { return Entry{Repo: repo, Commit: Commit{CommitTime: at}} }
	// b's clock is skewed: its second commit is newer than its first.
	a := []Entry{e("a", 30), e("a", 10)}
	b := []Entry{e("b", 20), e("b", 25)}
	got := merge([][]Entry{a, b}, 10)
	want := []Entry{e("a", 30), e("b", 20), e("b", 25), e("a", 10)}
	if !slices.EqualFunc(got, want, func(x, y Entry) bool { return x.Repo == y.Repo && x.CommitTime == y.CommitTime }) {
		t.Fatalf("got %+v", got)
	}
	if got := merge([][]Entry{a, b}, 1); len(got) != 1 || got[0].Repo != "a" {
		t.Fatalf("limit: %+v", got)
	}
}

func TestParseRefs(t *testing.T) {
	got := parseRefs("HEAD -> refs/heads/T-1, refs/remotes/origin/T-1, refs/remotes/origin/HEAD, tag: refs/tags/v1.0, refs/stash")
	want := []Ref{
		{Name: "T-1", Kind: RefBranch, Head: true},
		{Name: "origin/T-1", Kind: RefRemote},
		{Name: "v1.0", Kind: RefTag},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v", got)
	}
	if got := parseRefs("HEAD"); !slices.Equal(got, []Ref{{Name: "HEAD", Kind: RefHead}}) {
		t.Fatalf("detached: %+v", got)
	}
	if got := parseRefs(""); len(got) != 0 {
		t.Fatalf("none: %+v", got)
	}
}

func entries(spec ...string) []Entry {
	var out []Entry
	for _, s := range spec {
		f := strings.Fields(s)
		out = append(out, Entry{Commit: Commit{Hash: f[0], Parents: f[1:]}})
	}
	return out
}

func TestLayoutBranchAndMerge(t *testing.T) {
	// M merges B into A; both start from C.
	rows := layout(entries("M A B", "B C", "A C", "C"))
	want := []GraphRow{
		{Lane: 0, Width: 2, Lines: [][4]int{{0, 1, 0, 2}, {0, 1, 1, 2}}},
		{Lane: 1, Width: 2, Lines: [][4]int{{0, 0, 0, 2}, {1, 0, 1, 1}, {1, 1, 1, 2}}},
		{Lane: 0, Width: 2, Lines: [][4]int{{0, 0, 0, 1}, {1, 0, 1, 2}, {0, 1, 1, 2}}},
		{Lane: 1, Width: 2, Lines: [][4]int{{1, 0, 1, 1}}},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", rows, want)
	}
}

func TestLayoutReusesFreedLanes(t *testing.T) {
	// Two branch tips, X and Y, with unrelated histories; then Z, a third tip.
	rows := layout(entries("X X1", "Y Y1", "X1", "Y1", "Z"))
	lanes := []int{}
	for _, r := range rows {
		lanes = append(lanes, r.Lane)
	}
	if !slices.Equal(lanes, []int{0, 1, 0, 1, 0}) {
		t.Fatalf("lanes %v", lanes)
	}
	// Lines of a row meet the next row's: every lane leaving the bottom enters the next top.
	for i := 0; i+1 < len(rows); i++ {
		bottom, top := map[int]bool{}, map[int]bool{}
		for _, l := range rows[i].Lines {
			if l[3] == 2 {
				bottom[l[2]] = true
			}
		}
		for _, l := range rows[i+1].Lines {
			if l[1] == 0 {
				top[l[0]] = true
			}
		}
		if !reflect.DeepEqual(bottom, top) {
			t.Fatalf("rows %d/%d: bottom %v top %v", i, i+1, bottom, top)
		}
	}
}
