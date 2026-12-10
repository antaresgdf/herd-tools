package pathx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCanonicalResolvesSymlinks(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "Real")
	if err := os.Mkdir(real, 0o750); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Canonical(link)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestCanonicalRestoresStoredCase(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	stored := filepath.Join(base, "Work", "DRAIK")
	if err := os.MkdirAll(stored, 0o750); err != nil {
		t.Fatal(err)
	}
	typed := filepath.Join(base, "work", "draik")
	if _, err := os.Stat(typed); err != nil {
		t.Skip("file system is case-sensitive")
	}
	got, err := Canonical(typed)
	if err != nil {
		t.Fatal(err)
	}
	// The temp dir itself may be spelled differently by the OS; compare our part.
	if !strings.HasSuffix(got, filepath.Join("Work", "DRAIK")) {
		t.Fatalf("got %s, want suffix Work/DRAIK", got)
	}
}

func TestCanonicalMissingPath(t *testing.T) {
	if _, err := Canonical(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("want error")
	}
}

func TestSame(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "d")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "l")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if !Same(dir, link) {
		t.Fatal("dir and its symlink must be the same file")
	}
	if Same(dir, filepath.Join(base, "missing")) {
		t.Fatal("missing path must differ")
	}
	if !Same(filepath.Join(base, "x", ".."), base) {
		t.Fatal("cleaned paths must match")
	}
}

func TestWithin(t *testing.T) {
	cases := map[[2]string]bool{
		{"/a/b/c", "/a/b"}: true,
		{"/a/b", "/a/b"}:   true,
		{"/a/bc", "/a/b"}:  false,
		{"/a", "/a/b"}:     false,
		{"/x/b", "/a/b"}:   false,
	}
	for c, want := range cases {
		if got := Within(c[0], c[1]); got != want {
			t.Errorf("Within(%s, %s) = %v", c[0], c[1], got)
		}
	}
}
