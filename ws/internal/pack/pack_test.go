package pack

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func tree(t *testing.T) string {
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "top", "bin"), 0o700))
	must(os.WriteFile(filepath.Join(dir, "top", "bin", "tool"), []byte("#!/bin/sh\n"), 0o700))
	must(os.WriteFile(filepath.Join(dir, "top", "b.txt"), []byte("b"), 0o600))
	must(os.WriteFile(filepath.Join(dir, "top", "a.txt"), []byte("a"), 0o664))
	must(os.Symlink("bin/tool", filepath.Join(dir, "top", "link")))
	return dir
}

func TestTheSameFilesGiveTheSameBytes(t *testing.T) {
	dir := tree(t)
	one, two := filepath.Join(t.TempDir(), "1.tar.gz"), filepath.Join(t.TempDir(), "2.tar.gz")
	if err := Write(dir, []string{"top"}, one); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(filepath.Join(dir, "top", "a.txt"), time.Now(), time.Now().Add(time.Hour))
	if err := Write(dir, []string{"top"}, two); err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(one)
	b, _ := os.ReadFile(two)
	if !bytes.Equal(a, b) {
		t.Fatal("two packs of the same files differ")
	}
}

func TestEntriesAreSortedOwnedByRootAndNormalized(t *testing.T) {
	dir := tree(t)
	out := filepath.Join(t.TempDir(), "x.tar.gz")
	if err := Write(dir, []string{"top"}, out); err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(out)
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	if !gz.ModTime.IsZero() && gz.ModTime.Unix() != 0 {
		t.Fatalf("gzip header has a date: %v", gz.ModTime)
	}
	tr := tar.NewReader(gz)
	var got []string
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Uid != 0 || h.Gid != 0 || h.Uname != "" || h.Gname != "" || !h.ModTime.Equal(Epoch) {
			t.Fatalf("%s: owner %d:%d %q:%q time %v", h.Name, h.Uid, h.Gid, h.Uname, h.Gname, h.ModTime)
		}
		got = append(got, h.Name+" "+modeOf(h))
	}
	want := []string{"top/ 755", "top/a.txt 644", "top/b.txt 644", "top/bin/ 755", "top/bin/tool 755", "top/link ->bin/tool"}
	if len(got) != len(want) {
		t.Fatalf("entries %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("entries %v, want %v", got, want)
		}
	}
}

func modeOf(h *tar.Header) string {
	if h.Typeflag == tar.TypeSymlink {
		return "->" + h.Linkname
	}
	return map[int64]string{0o755: "755", 0o644: "644"}[h.Mode]
}
