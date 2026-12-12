package install

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The review's cases: each one a way an install could touch what is not its own.

func TestExtractRefusesAChainOfLinksThatLeavesTheFolder(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "chain.tar.gz")
	tarGzOrdered(t, archive, []entry{
		{name: "d/s", link: "."},
		{name: "d/s/s/s/esc", link: "../../.."},
		{name: "d/esc/PWNED", text: "x"},
	})
	out := filepath.Join(dir, "out", "pkg")
	if err := extractTarGz(archive, out); err == nil {
		t.Fatal("the chain must be refused")
	}
	if _, err := os.Stat(filepath.Join(dir, "PWNED")); !os.IsNotExist(err) {
		t.Fatal("a file was written outside the folder")
	}
	if _, err := os.Stat(filepath.Join(dir, "out", "PWNED")); !os.IsNotExist(err) {
		t.Fatal("a file was written outside the folder")
	}
}

func TestReleaseNamesMustBePlain(t *testing.T) {
	p := testPaths(t)
	rel := release(t, "1.0.0", false)
	write(t, filepath.Join(rel, "release.json"), `{"version":"../x","os":"`+goos()+`","arch":"`+goarch()+`","api":1}`, 0o644)
	if err := Install(context.Background(), opts(p, rel)); err == nil || !strings.Contains(err.Error(), "plain name") {
		t.Fatalf("err = %v", err)
	}
}

func TestUninstallTakesTheDaemonStateAndLockToo(t *testing.T) {
	p := testPaths(t)
	if err := Install(context.Background(), opts(p, release(t, "1.0.0", false))); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(p.State, "lspd.log"), "x", 0o644)
	unlock, err := LockWrites(p)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	if err := Uninstall(context.Background(), p, io.Discard, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{p.State, p.lockPath(), p.writesLockPath()} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("%s must go", gone)
		}
	}
}

func TestALockedRunWaitsForTheOneBefore(t *testing.T) {
	p := testPaths(t)
	unlock, err := lock(p)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- Install(context.Background(), opts(p, release(t, "1.0.0", false))) }()
	select {
	case err := <-done:
		t.Fatalf("install ran while another run held the lock: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestFetchCopiesALocalPackageSoTheCheckedFileIsTheUnpackedOne(t *testing.T) {
	src, run := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "p.tar.gz"), "one", 0o644)
	got, err := fetch(context.Background(), src, "p.tar.gz", run)
	if err != nil || filepath.Dir(got) != run {
		t.Fatalf("fetch: %q %v", got, err)
	}
	write(t, filepath.Join(src, "p.tar.gz"), "two", 0o644)
	if read(t, got) != "one" {
		t.Fatal("a change at the source reached the copy")
	}
	if _, err := fetch(context.Background(), "http://example.com", "p.tar.gz", run); err == nil {
		t.Fatal("plain http must be refused")
	}
}
