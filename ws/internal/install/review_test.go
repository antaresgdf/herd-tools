package install

import (
	"bytes"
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

func TestABrokenKeysFileStopsTheInstallBeforeAnyChange(t *testing.T) {
	p := testPaths(t)
	write(t, p.keysFile(), `{"global": []}`, 0o644)
	err := Install(context.Background(), opts(p, release(t, "1.0.0", "a")))
	if err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(p.Data); !os.IsNotExist(err) {
		t.Fatal("the data folder must not exist")
	}
	if _, err := os.Stat(filepath.Join(p.mods(), "a")); !os.IsNotExist(err) {
		t.Fatal("no mod may be installed")
	}
}

func TestAnEditedLayoutOrModIsNeitherReplacedNorRemoved(t *testing.T) {
	p := testPaths(t)
	ctx := context.Background()
	if err := Install(ctx, opts(p, release(t, "1.0.0", "a"))); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(p.layouts(), "ws.json"), `{"mine": 1}`, 0o644)
	err := Install(ctx, opts(p, release(t, "1.1.0", "a")))
	if err == nil || !strings.Contains(err.Error(), "ws.json") {
		t.Fatalf("an edited layout must stop the install: %v", err)
	}
	write(t, filepath.Join(p.mods(), "a", "main.js"), "// my change\n", 0o644)
	var out bytes.Buffer
	if err := Uninstall(ctx, p, &out, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(p.layouts(), "ws.json")) != `{"mine": 1}` || read(t, filepath.Join(p.mods(), "a", "main.js")) != "// my change\n" {
		t.Fatal("uninstall removed what the person changed")
	}
	if !strings.Contains(out.String(), "kept") {
		t.Fatalf("output: %s", out.String())
	}
}

func TestHerdrsOwnEditorFilesDoNotMakeAModForeign(t *testing.T) {
	p := testPaths(t)
	ctx := context.Background()
	if err := Install(ctx, opts(p, release(t, "1.0.0", "a"))); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(p.mods(), "a", "jsconfig.json"), "{}", 0o644)
	write(t, filepath.Join(p.mods(), "a", "gpui-kit.d.ts"), "", 0o644)
	if err := Install(ctx, opts(p, release(t, "1.1.0", "a"))); err != nil {
		t.Fatal(err)
	}
}

func TestADroppedLayoutGoesWithTheUpgrade(t *testing.T) {
	p := testPaths(t)
	ctx := context.Background()
	rel := release(t, "1.0.0")
	write(t, filepath.Join(rel, "herdr", "layouts", "old.json"), "{}", 0o644)
	if err := Install(ctx, opts(p, rel)); err != nil {
		t.Fatal(err)
	}
	if err := Install(ctx, opts(p, release(t, "1.1.0"))); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.layouts(), "old.json")); !os.IsNotExist(err) {
		t.Fatal("a layout the new release dropped must go")
	}
}

func TestBinOnlyKeepsWhatAFullInstallPutInHerdr(t *testing.T) {
	p := testPaths(t)
	ctx := context.Background()
	if err := Install(ctx, opts(p, release(t, "1.0.0", "a"))); err != nil {
		t.Fatal(err)
	}
	o := opts(p, release(t, "1.1.0", "a"))
	o.BinOnly = true
	if err := Install(ctx, o); err != nil {
		t.Fatal(err)
	}
	st, _ := ReadState(p)
	if len(st.Mods) != 1 || st.HerdrHome != p.HerdrHome || st.Keys["global"]["cmd-1"] == "" {
		t.Fatalf("state forgot the Herdr part: %+v", st)
	}
	if err := Uninstall(ctx, p, io.Discard, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.mods(), "a")); !os.IsNotExist(err) {
		t.Fatal("uninstall must still remove the mod")
	}
}

func TestAKeysFileThatIsALinkStaysALink(t *testing.T) {
	p := testPaths(t)
	real := filepath.Join(t.TempDir(), "dotfiles", "keys.json")
	write(t, real, `{"global": {"cmd-q": "app.quit"}}`, 0o600)
	if err := os.Remove(p.keysFile()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, p.keysFile()); err != nil {
		t.Fatal(err)
	}
	if err := Install(context.Background(), opts(p, release(t, "1.0.0"))); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(p.keysFile())
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("keys.json must stay a link")
	}
	if got := read(t, real); !strings.Contains(got, "code.one") {
		t.Fatalf("the link's target must get the keys: %s", got)
	}
	if info, _ := os.Stat(real); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode changed to %v", info.Mode().Perm())
	}
}

func TestAnotherHerdrHomeIsRefusedAndUninstallUsesTheRecordedOne(t *testing.T) {
	p := testPaths(t)
	ctx := context.Background()
	if err := Install(ctx, opts(p, release(t, "1.0.0", "a"))); err != nil {
		t.Fatal(err)
	}
	other := p
	other.HerdrHome = filepath.Join(t.TempDir(), "elsewhere")
	if err := Install(ctx, opts(other, release(t, "1.1.0", "a"))); err == nil || !strings.Contains(err.Error(), "installed for the Herdr home") {
		t.Fatalf("err = %v", err)
	}
	if err := Uninstall(ctx, other, io.Discard, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.mods(), "a")); !os.IsNotExist(err) {
		t.Fatal("uninstall must work in the Herdr home it installed into")
	}
}

func TestReleaseNamesMustBePlain(t *testing.T) {
	p := testPaths(t)
	rel := release(t, "1.0.0")
	write(t, filepath.Join(rel, "release.json"), `{"version":"../x","os":"`+goos()+`","arch":"`+goarch()+`","api":1,"herdr":["0.1.21"]}`, 0o644)
	if err := Install(context.Background(), opts(p, rel)); err == nil || !strings.Contains(err.Error(), "plain name") {
		t.Fatalf("err = %v", err)
	}
}

func TestAHerdrHomeHerdrNeverStartedIsRefused(t *testing.T) {
	p := testPaths(t)
	if err := os.Remove(p.keysFile()); err != nil {
		t.Fatal(err)
	}
	err := Install(context.Background(), opts(p, release(t, "1.0.0", "a")))
	if err == nil || !strings.Contains(err.Error(), "start Herdr once") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(p.keysFile()); !os.IsNotExist(err) {
		t.Fatal("no keys.json may be made")
	}
}

func TestUninstallTakesTheDaemonStateAndLockToo(t *testing.T) {
	p := testPaths(t)
	if err := Install(context.Background(), opts(p, release(t, "1.0.0"))); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(p.State, "lspd.log"), "x", 0o644)
	if err := Uninstall(context.Background(), p, io.Discard, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{p.State, p.lockPath()} {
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
	go func() { done <- Install(context.Background(), opts(p, release(t, "1.0.0"))) }()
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
