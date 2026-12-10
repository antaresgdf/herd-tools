package gitx

import (
	"bufio"
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestParseWorktrees(t *testing.T) {
	out := "worktree /r/main\x00HEAD aaa\x00branch refs/heads/master\x00\x00" +
		"worktree /t/x/main\x00HEAD bbb\x00detached\x00locked reason\x00\x00" +
		"worktree /t/y/main\x00HEAD ccc\x00branch refs/heads/T-1\x00prunable gitdir file points to non-existent location\x00\x00"
	got, err := parseWorktrees(out)
	if err != nil {
		t.Fatal(err)
	}
	want := []Worktree{
		{Path: "/r/main", Head: "aaa", Branch: "refs/heads/master"},
		{Path: "/t/x/main", Head: "bbb", Detached: true, Locked: true},
		{Path: "/t/y/main", Head: "ccc", Branch: "refs/heads/T-1", Prunable: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestParseWorktreesRejectsFieldBeforeWorktree(t *testing.T) {
	if _, err := parseWorktrees("HEAD aaa\x00"); err == nil {
		t.Fatal("want error")
	}
}

func TestParseStatus(t *testing.T) {
	got, err := parseStatus(" M a.go\x00A  b.go\x00?? c.txt\x00R  new name\x00old name\x00MM d\x00")
	if err != nil {
		t.Fatal(err)
	}
	want := []FileStatus{
		{Path: "a.go", Index: ' ', Worktree: 'M'},
		{Path: "b.go", Index: 'A', Worktree: ' '},
		{Path: "c.txt", Index: '?', Worktree: '?'},
		{Path: "new name", OldPath: "old name", Index: 'R', Worktree: ' '},
		{Path: "d", Index: 'M', Worktree: 'M'},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	for _, bad := range []string{"M\x00", "R  new\x00"} {
		if _, err := parseStatus(bad); err == nil {
			t.Fatalf("%q: want error", bad)
		}
	}
}

func TestParseLeftRight(t *testing.T) {
	ahead, behind, err := parseLeftRight("2\t5")
	if err != nil || ahead != 5 || behind != 2 {
		t.Fatalf("ahead=%d behind=%d err=%v", ahead, behind, err)
	}
	if _, _, err := parseLeftRight("x"); err == nil {
		t.Fatal("want error")
	}
}

type line struct {
	text string
	cut  bool
}

func collect(t *testing.T, input string, bufSize, maxLine, stopAfter int) ([]line, bool) {
	t.Helper()
	var got []line
	stopped, err := readLines(bufio.NewReaderSize(strings.NewReader(input), bufSize), maxLine, func(text string, cut bool) bool {
		got = append(got, line{text, cut})
		return len(got) != stopAfter
	})
	if err != nil {
		t.Fatal(err)
	}
	return got, stopped
}

func TestReadLines(t *testing.T) {
	got, stopped := collect(t, "a\n\nbc\nlast", 16, 100, -1)
	want := []line{{"a", false}, {"", false}, {"bc", false}, {"last", false}}
	if stopped || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v stopped=%v", got, stopped)
	}
}

func TestReadLinesCutsLongLinesOnCharacterBoundary(t *testing.T) {
	// The line is longer than the reader's buffer, and byte 5 is inside "ж".
	long := "abcdж" + strings.Repeat("x", 40)
	got, _ := collect(t, long+"\nnext\n", 16, 5, -1)
	want := []line{{"abcd", true}, {"next", false}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestReadLinesStops(t *testing.T) {
	got, stopped := collect(t, "1\n2\n3\n", 16, 100, 2)
	if !stopped || len(got) != 2 {
		t.Fatalf("got %+v stopped=%v", got, stopped)
	}
}

func TestLinesStopsGitEarly(t *testing.T) {
	// git help -a prints many lines; reading only one must still succeed.
	n := 0
	err := Lines(context.Background(), t.TempDir(), 100, func(string, bool) bool { n++; return false }, "help", "-a")
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}
