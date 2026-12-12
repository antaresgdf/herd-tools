package fsops

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestReadSaysWhatThePathIsAndPrintsTextWithItsStamp(t *testing.T) {
	dir := t.TempDir()
	text := filepath.Join(dir, "a.txt")
	_ = os.WriteFile(text, []byte("hello\n"), 0o644)
	bin := filepath.Join(dir, "b.bin")
	_ = os.WriteFile(bin, []byte("ab\x00cd"), 0o644)
	big := filepath.Join(dir, "big.txt")
	_ = os.WriteFile(big, bytes.Repeat([]byte("x"), 100), 0o644)
	for path, want := range map[string]string{
		text:                         "text 6 ",
		bin:                          "binary 5 ",
		big:                          "large 100 ",
		dir:                          "dir ",
		filepath.Join(dir, "absent"): "missing 0 -",
	} {
		var out bytes.Buffer
		if err := Read(path, 50, &out); err != nil {
			t.Fatal(path, err)
		}
		if !strings.HasPrefix(out.String(), want) {
			t.Errorf("%s: %q, want prefix %q", path, out.String(), want)
		}
	}
	var out bytes.Buffer
	_ = Read(text, 50, &out)
	header, body, _ := strings.Cut(out.String(), "\n")
	st, _ := StatAll([]string{text})
	if body != "hello\n" || header != "text 6 "+st[0].Stamp {
		t.Fatalf("%q %q, stat %+v", header, body, st[0])
	}
}

func TestWriteReplacesOnlyTheFileLastReadKeepingItsMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "run.sh")
	_ = os.WriteFile(path, []byte("old\n"), 0o750)
	st, _ := StatAll([]string{path})
	read := st[0].Stamp

	got, err := Write(path, read, -1, strings.NewReader("new\n"), free)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "new\n" {
		t.Fatalf("content %q", data)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o750 {
		t.Fatalf("mode %v", info.Mode().Perm())
	}
	if got.Size != 4 || got.Stamp == read {
		t.Fatalf("the new stat: %+v", got)
	}
	// An agent wrote the file after the editor read it: the editor's write is refused.
	time.Sleep(2 * time.Millisecond)
	_ = os.WriteFile(path, []byte("agent\n"), 0o750)
	now, err := Write(path, got.Stamp, -1, strings.NewReader("mine\n"), free)
	if !errors.Is(err, ErrConflict) || now.Size != 6 {
		t.Fatalf("want a conflict with the current stat: %+v %v", now, err)
	}
	if data, _ := os.ReadFile(path); string(data) != "agent\n" {
		t.Fatalf("the agent's text must stay: %q", data)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("no temporary file stays: %v", entries)
	}
}

func TestWriteNewRefusesAFileThatAppearedAndFollowsLinks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "new.txt")
	if _, err := Write(path, "", -1, strings.NewReader("a"), free); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(path, "", -1, strings.NewReader("b"), free); !errors.Is(err, ErrConflict) {
		t.Fatalf("a file that exists is not new: %v", err)
	}
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	st, _ := StatAll([]string{path})
	if _, err := Write(link, st[0].Stamp, -1, strings.NewReader("via link"), free); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link stays a link")
	}
	if data, _ := os.ReadFile(path); string(data) != "via link" {
		t.Fatalf("the file the link names is written: %q", data)
	}
	if _, err := Write(dir, "x", -1, strings.NewReader(""), free); err == nil {
		t.Fatal("a folder is not written")
	}
}

func TestStatAllGivesKindsAndStamps(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "f")
	_ = os.WriteFile(f, []byte("abc"), 0o644)
	st, err := StatAll([]string{f, dir, filepath.Join(dir, "none")})
	if err != nil {
		t.Fatal(err)
	}
	if st[0].Kind != "file" || st[0].Size != 3 || st[0].Stamp == "" || st[1].Kind != Dir || st[2].Kind != Missing || st[2].Stamp != "" {
		t.Fatalf("%+v", st)
	}
}

func TestListGivesSubFoldersMarkedAndHiddenOnesLast(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{"b-repo/.git", "a-proj", ".cache", "plain"} {
		_ = os.MkdirAll(filepath.Join(home, d), 0o755)
	}
	_ = os.WriteFile(filepath.Join(home, "a-proj", ".ws.json"), []byte("{}"), 0o644)
	_ = os.WriteFile(filepath.Join(home, "file.txt"), nil, 0o644)
	_ = os.Symlink(filepath.Join(home, "plain"), filepath.Join(home, "link"))
	l, err := List("~", home)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range l.Folders {
		got = append(got, fmt.Sprintf("%s git=%v ws=%v", f.Name, f.Git, f.WS))
	}
	want := "a-proj git=false ws=true|b-repo git=true ws=false|link git=false ws=false|plain git=false ws=false|.cache git=false ws=false"
	if strings.Join(got, "|") != want {
		t.Fatalf("%s", strings.Join(got, "|"))
	}
	if l.Dir != home || l.Parent != filepath.Dir(home) {
		t.Fatalf("dir %s parent %s", l.Dir, l.Parent)
	}
	if sub, _ := List("~/b-repo", home); sub.Dir != filepath.Join(home, "b-repo") {
		t.Fatalf("~/ counts from home: %s", sub.Dir)
	}
	if _, err := List(filepath.Join(home, "none"), home); err == nil {
		t.Fatal("a missing folder is an error")
	}
	if root, _ := List("/", home); root.Parent != "" {
		t.Fatal("the root has no parent")
	}
}

func TestAFileWrittenAgainWithTheSameSizeAndTimeGetsAnotherStamp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	_ = os.WriteFile(path, []byte("aaaa"), 0o644)
	before, _ := StatAll([]string{path})
	info, _ := os.Stat(path)
	// An agent replaces the file: same size, and the modification time set back.
	_ = os.WriteFile(path+".new", []byte("bbbb"), 0o644)
	_ = os.Chtimes(path+".new", info.ModTime(), info.ModTime())
	_ = os.Rename(path+".new", path)
	after, _ := StatAll([]string{path})
	if before[0].Stamp == after[0].Stamp {
		t.Fatalf("a replaced file must not keep its stamp: %s", after[0].Stamp)
	}
	if _, err := Write(path, before[0].Stamp, -1, strings.NewReader("mine"), free); !errors.Is(err, ErrConflict) {
		t.Fatalf("the editor must not write over it: %v", err)
	}
}

func TestWriteNewThroughALinkToNoFileMakesTheFileItNames(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "link.txt")
	_ = os.Symlink("target.txt", link)
	if _, err := Write(link, "", -1, strings.NewReader("made"), free); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link stays a link")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "target.txt")); string(data) != "made" {
		t.Fatalf("target: %q", data)
	}
}

func TestWriteKeepsTheSpecialModeBits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool")
	_ = os.WriteFile(path, []byte("x"), 0o755)
	want := os.FileMode(0o755) | os.ModeSetgid
	if err := os.Chmod(path, want); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Mode()&(os.ModePerm|os.ModeSetgid) != want {
		t.Skipf("this file system does not keep setgid for this user: %v", info.Mode())
	}
	st, _ := StatAll([]string{path})
	if _, err := Write(path, st[0].Stamp, -1, strings.NewReader("y"), free); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Mode()&(os.ModePerm|os.ModeSetgid) != want {
		t.Fatalf("mode after the write: %v, want %v", info.Mode(), want)
	}
}

func TestReadSendsAHeaderWhoseSizeIsTheBytesThatFollow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	_ = os.WriteFile(path, []byte("abc\ndef\n"), 0o644)
	var out bytes.Buffer
	if err := Read(path, 100, &out); err != nil {
		t.Fatal(err)
	}
	header, body, _ := strings.Cut(out.String(), "\n")
	if !strings.HasPrefix(header, fmt.Sprintf("text %d ", len(body))) || body != "abc\ndef\n" {
		t.Fatalf("%q", out.String())
	}
	out.Reset()
	if err := Read(path, 2, &out); err != nil || !strings.HasPrefix(out.String(), "large 8 ") {
		t.Fatalf("%q %v", out.String(), err)
	}
}

func TestARelativeLinkInALinkedFolderIsWrittenWhereTheKernelFollowsIt(t *testing.T) {
	root := t.TempDir()
	// /root/data/x/linkdir/a.txt -> ../../conf/a.txt is /root/data/conf/a.txt,
	// whether it is reached through /root/p/linkdir -> /root/data/x/linkdir or not.
	for _, d := range []string{"data/x/linkdir", "data/conf", "p", "p/conf"} {
		_ = os.MkdirAll(filepath.Join(root, d), 0o755)
	}
	_ = os.WriteFile(filepath.Join(root, "data/conf/a.txt"), []byte("real"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "p/conf/a.txt"), []byte("decoy"), 0o644)
	_ = os.Symlink("../../conf/a.txt", filepath.Join(root, "data/x/linkdir/a.txt"))
	_ = os.Symlink(filepath.Join(root, "data/x/linkdir"), filepath.Join(root, "p/linkdir"))
	path := filepath.Join(root, "p/linkdir/a.txt")
	var out bytes.Buffer
	_ = Read(path, 100, &out)
	header, body, _ := strings.Cut(out.String(), "\n")
	if body != "real" {
		t.Fatalf("the kernel reads %q", body)
	}
	stamp := strings.Fields(header)[2]
	if _, err := Write(path, stamp, -1, strings.NewReader("saved"), free); err != nil {
		t.Fatalf("the stamp fs read gave must let the write through: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "data/conf/a.txt")); string(data) != "saved" {
		t.Fatalf("real file: %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "p/conf/a.txt")); string(data) != "decoy" {
		t.Fatalf("the decoy must stay: %q", data)
	}
}

func TestWriteRefusesAReadOnlyFileAsWritingItWould(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may write any file")
	}
	path := filepath.Join(t.TempDir(), "ro.txt")
	_ = os.WriteFile(path, []byte("keep"), 0o444)
	st, _ := StatAll([]string{path})
	if _, err := Write(path, st[0].Stamp, -1, strings.NewReader("mine"), free); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("want a refusal: %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "keep" {
		t.Fatalf("%q", data)
	}
}

func TestWriteRefusesAStreamThatEndedEarly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	_ = os.WriteFile(path, []byte("whole file\n"), 0o644)
	st, _ := StatAll([]string{path})
	if _, err := Write(path, st[0].Stamp, 20, strings.NewReader("half"), free); err == nil || !strings.Contains(err.Error(), "4 of 20 bytes") {
		t.Fatalf("want a refusal: %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "whole file\n" {
		t.Fatalf("the file stays: %q", data)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("no temporary file stays: %v", entries)
	}
	if _, err := Write(path, st[0].Stamp, 4, strings.NewReader("full"), free); err != nil {
		t.Fatal(err)
	}
}

// free is the lock of a test where nothing else writes.
func free() (func(), error) { return func() {}, nil }

// during is what stdin brings while something else happens: the text comes after act ran.
type during struct {
	act  func()
	text io.Reader
}

func (d *during) Read(p []byte) (int, error) {
	if d.act != nil {
		d.act()
		d.act = nil
	}
	return d.text.Read(p)
}

func TestWriteIsAConflictWhenTheFileChangedWhileTheTextArrived(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	_ = os.WriteFile(path, []byte("old"), 0o644)
	st, _ := StatAll([]string{path})
	agent := func() { _ = os.WriteFile(path, []byte("the agent's"), 0o644) }
	now, err := Write(path, st[0].Stamp, -1, &during{act: agent, text: strings.NewReader("mine")}, free)
	if !errors.Is(err, ErrConflict) || now.Size != 11 {
		t.Fatalf("want a conflict with the new stat: %+v %v", now, err)
	}
	if data, _ := os.ReadFile(path); string(data) != "the agent's" {
		t.Fatalf("the agent's text must stay: %q", data)
	}

	fresh := filepath.Join(dir, "new.txt")
	agent = func() { _ = os.WriteFile(fresh, []byte("the agent's"), 0o644) }
	if _, err := Write(fresh, "", -1, &during{act: agent, text: strings.NewReader("mine")}, free); !errors.Is(err, ErrConflict) {
		t.Fatalf("a file that appeared is not new: %v", err)
	}
	for _, p := range []string{fresh, path} {
		if data, _ := os.ReadFile(p); string(data) != "the agent's" {
			t.Fatalf("%s: the agent's text must stay: %q", p, data)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("no temporary file stays: %v", entries)
	}
}

func TestANewFileNeverTakesThePlaceOfOneThatAppeared(t *testing.T) {
	dir := t.TempDir()
	tmp, target := filepath.Join(dir, "tmp"), filepath.Join(dir, "a.txt")
	_ = os.WriteFile(tmp, []byte("mine"), 0o644)
	_ = os.WriteFile(target, []byte("the agent's"), 0o644)
	if err := place(tmp, target, true); !errors.Is(err, ErrConflict) {
		t.Fatalf("want a conflict even after the last check: %v", err)
	}
	if data, _ := os.ReadFile(target); string(data) != "the agent's" {
		t.Fatalf("the agent's text must stay: %q", data)
	}
}

func TestWriteChecksTheStampOnceItHoldsTheLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	_ = os.WriteFile(path, []byte("old"), 0o644)
	st, _ := StatAll([]string{path})
	unlocked := false
	lock := func() (func(), error) { // another write ended while this one waited
		_ = os.WriteFile(path, []byte("the other's"), 0o644)
		return func() { unlocked = true }, nil
	}
	if _, err := Write(path, st[0].Stamp, -1, strings.NewReader("mine"), lock); !errors.Is(err, ErrConflict) {
		t.Fatalf("want a conflict: %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "the other's" || !unlocked {
		t.Fatalf("file %q, unlocked %v", data, unlocked)
	}
}

func TestOfManyWritesOverOneStampOneWins(t *testing.T) {
	for _, existing := range []bool{true, false} {
		path := filepath.Join(t.TempDir(), "a.txt")
		stamp := ""
		if existing {
			_ = os.WriteFile(path, []byte("old"), 0o644)
			st, _ := StatAll([]string{path})
			stamp = st[0].Stamp
		}
		var mu sync.Mutex
		lock := func() (func(), error) { mu.Lock(); return mu.Unlock, nil }
		const n = 16
		// Every text is held back until all the writers passed the first check.
		var ready sync.WaitGroup
		ready.Add(n)
		errs := make([]error, n)
		var done sync.WaitGroup
		for i := range n {
			done.Go(func() {
				_, errs[i] = Write(path, stamp, -1, &during{act: func() { ready.Done(); ready.Wait() }, text: strings.NewReader(fmt.Sprintf("writer %02d", i))}, lock)
			})
		}
		done.Wait()
		won := -1
		for i, err := range errs {
			switch {
			case err == nil && won < 0:
				won = i
			case err == nil:
				t.Fatalf("writers %d and %d both won", won, i)
			case !errors.Is(err, ErrConflict):
				t.Fatal(err)
			}
		}
		if data, _ := os.ReadFile(path); won < 0 || string(data) != fmt.Sprintf("writer %02d", won) {
			t.Fatalf("winner %d, file %q", won, data)
		}
	}
}

func TestWriteGivesTheStampTheNextStatSees(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	for _, expect := range []string{"", "read"} {
		if expect != "" {
			st, _ := StatAll([]string{path})
			expect = st[0].Stamp
		}
		got, err := Write(path, expect, -1, strings.NewReader("text"), free)
		st, _ := StatAll([]string{path})
		if err != nil || got.Stamp != st[0].Stamp {
			t.Fatalf("stamp %q, then %q (%v)", got.Stamp, st[0].Stamp, err)
		}
	}
}

func TestANewFileHasTheModeTheUmaskLeaves(t *testing.T) {
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	dir := t.TempDir()
	path := filepath.Join(dir, "secret.txt")
	got, err := Write(path, "", -1, strings.NewReader("a"), free)
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("a new file: mode %v", info.Mode().Perm())
	}
	// A file that exists keeps its own, whatever the umask.
	_ = os.Chmod(path, 0o664)
	st, _ := StatAll([]string{path})
	if st[0].Stamp == got.Stamp {
		t.Fatal("a change of the mode changes the stamp")
	}
	if _, err := Write(path, st[0].Stamp, -1, strings.NewReader("b"), free); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o664 {
		t.Fatalf("a file that existed: mode %v", info.Mode().Perm())
	}
}

func TestWriteIsAConflictWhenItsLinkNamesAnotherFileByTheEnd(t *testing.T) {
	for _, create := range []bool{false, true} {
		dir := t.TempDir()
		a, b, link := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt"), filepath.Join(dir, "link")
		stamp := ""
		if !create {
			_ = os.WriteFile(a, []byte("a's"), 0o644)
			_ = os.WriteFile(b, []byte("b's"), 0o644)
			st, _ := StatAll([]string{a})
			stamp = st[0].Stamp
		}
		_ = os.Symlink(a, link)
		turn := func() { _ = os.Remove(link); _ = os.Symlink(b, link) }
		now, err := Write(link, stamp, -1, &during{act: turn, text: strings.NewReader("mine")}, free)
		st, _ := StatAll([]string{b})
		if !errors.Is(err, ErrConflict) || now.Stamp != st[0].Stamp {
			t.Fatalf("create %v: want a conflict with the file the link names now: %+v %v", create, now, err)
		}
		for path, want := range map[string]string{a: "a's", b: "b's"} {
			data, err := os.ReadFile(path)
			if create && !os.IsNotExist(err) || !create && string(data) != want {
				t.Fatalf("create %v: %s is written: %q %v", create, path, data, err)
			}
		}
	}
}

// The folder of the file turns to another one: the same, though the path has no link at its end.
func TestWriteIsAConflictWhenAFolderLinkTurnsMeanwhile(t *testing.T) {
	dir := t.TempDir()
	one, two, link := filepath.Join(dir, "one"), filepath.Join(dir, "two"), filepath.Join(dir, "now")
	for _, d := range []string{one, two} {
		_ = os.Mkdir(d, 0o755)
	}
	_ = os.Symlink(one, link)
	turn := func() { _ = os.Remove(link); _ = os.Symlink(two, link) }
	if _, err := Write(link+"/a.txt", "", -1, &during{act: turn, text: strings.NewReader("mine")}, free); !errors.Is(err, ErrConflict) {
		t.Fatalf("want a conflict: %v", err)
	}
	for _, d := range []string{one, two} {
		if entries, _ := os.ReadDir(d); len(entries) != 0 {
			t.Fatalf("%s: %v", d, entries)
		}
	}
}

func TestWriteFollowsDotsInALinkAsTheKernelDoes(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "real", "nested"), 0o755)
	_ = os.Symlink(filepath.Join("real", "nested"), filepath.Join(dir, "dirlink"))
	link := filepath.Join(dir, "link")
	_ = os.Symlink("dirlink/../file", link) // real/file, not file
	if _, err := Write(link, "", -1, strings.NewReader("mine"), free); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "real", "file")); string(data) != "mine" {
		t.Fatalf("real/file: %q", data)
	}
	if data, err := os.ReadFile(link); err != nil || string(data) != "mine" {
		t.Fatalf("the link reads what was written: %q %v", data, err)
	}
	// The path itself too.
	if _, err := Write(dir+"/dirlink/../other", "", -1, strings.NewReader("mine"), free); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "real", "other")); err != nil {
		t.Fatal(err)
	}
}

func TestANewFileIsWholeForWhoeverOpensIt(t *testing.T) {
	dir := t.TempDir()
	text := strings.Repeat("x", 1<<16)
	for i := range 50 {
		path := filepath.Join(dir, fmt.Sprintf("%d.txt", i))
		seen := make(chan int)
		go func() {
			for {
				if data, err := os.ReadFile(path); err == nil {
					seen <- len(data)
					return
				}
			}
		}()
		if _, err := Write(path, "", -1, strings.NewReader(text), free); err != nil {
			t.Fatal(err)
		}
		if n := <-seen; n != len(text) {
			t.Fatalf("a reader found %d of %d bytes", n, len(text))
		}
	}
}

func TestWithoutHardLinksANewFileIsStillOnlyNew(t *testing.T) {
	dir := t.TempDir()
	tmp, target := filepath.Join(dir, "tmp"), filepath.Join(dir, "a.txt")
	_ = os.WriteFile(tmp, []byte("mine"), 0o644)
	if err := claim(tmp, target); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(target); string(data) != "mine" {
		t.Fatalf("%q", data)
	}
	_ = os.WriteFile(tmp, []byte("again"), 0o644)
	if err := claim(tmp, target); !errors.Is(err, ErrConflict) {
		t.Fatalf("want a conflict: %v", err)
	}
	link = func(_, _ string) error { return &os.LinkError{Op: "link", Err: syscall.ENOTSUP} }
	defer func() { link = os.Link }()
	path := filepath.Join(dir, "written.txt")
	if _, err := Write(path, "", -1, strings.NewReader("mine"), free); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "mine" {
		t.Fatalf("%q", data)
	}
	if !noHardLinks(&os.LinkError{Op: "link", Err: syscall.EPERM}) || noHardLinks(&os.LinkError{Op: "link", Err: syscall.ENOSPC}) {
		t.Fatal("only a file system without hard links takes the other way")
	}
}
