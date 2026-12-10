package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// testPaths is a Herdr home as Herdr leaves it after its first start: keys.json and installed.json.
func testPaths(t *testing.T) Paths {
	base := t.TempDir()
	p := Paths{Data: filepath.Join(base, "data", "herdr-tools"), State: filepath.Join(base, "state", "herdr-tools"),
		HerdrHome: filepath.Join(base, "herdr"), BinDir: filepath.Join(base, "bin")}
	write(t, p.keysFile(), `{"global": {"cmd-q": "app.quit"}}`, 0o644)
	write(t, filepath.Join(p.HerdrHome, "installed.json"), `{}`, 0o644)
	return p
}

// release makes a release folder with mods, a layout and keys.
func release(t *testing.T, version string, mods ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "herdr-tools-"+version)
	rel := Release{Version: version, OS: runtime.GOOS, Arch: runtime.GOARCH, API: 1, Herdr: []string{"0.1.21"},
		LSP: LSPIndex{Node: "node", Packages: map[string]Package{"node": {ID: "node-1", File: "node.tar.gz"}}}}
	data, _ := json.Marshal(rel)
	write(t, filepath.Join(dir, "release.json"), string(data), 0o644)
	for _, cli := range []string{"ws", "herdr-agents", "herdr-tools", "rg"} {
		write(t, filepath.Join(dir, "bin", cli), "#!/bin/sh\necho "+cli+" "+version+"\n", 0o755)
	}
	for _, m := range mods {
		write(t, filepath.Join(dir, "herdr", "mods", m, "main.js"), "// "+m+" "+version+"\n", 0o644)
	}
	write(t, filepath.Join(dir, "herdr", "layouts", "ws.json"), `{"title":"`+version+`"}`, 0o644)
	write(t, filepath.Join(dir, "herdr", "keys.json"), `{"global": {"cmd-1": "code.one"}}`, 0o644)
	return dir
}

func opts(p Paths, from string) Options {
	return Options{From: from, Source: "/dist", Paths: p,
		HerdrVersion: func(context.Context) (string, error) { return "0.1.21", nil },
		StopDaemon:   func(context.Context) error { return nil }}
}

func TestInstallPutsEverythingInPlaceAndRecordsIt(t *testing.T) {
	p := testPaths(t)
	write(t, p.keysFile(), `{"global": {"cmd-q": "app.quit"}}`, 0o644)
	if err := Install(context.Background(), opts(p, release(t, "1.0.0", "a", "b"))); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(p.mods(), "a", "main.js")); got != "// a 1.0.0\n" {
		t.Fatalf("mod a: %q", got)
	}
	if mk, ok := readMarker(filepath.Join(p.mods(), "b")); !ok || mk.Version != "1.0.0" {
		t.Fatal("mod b has no marker")
	}
	if got := read(t, filepath.Join(p.layouts(), "ws.json")); !strings.Contains(got, "1.0.0") {
		t.Fatalf("layout: %q", got)
	}
	if got := read(t, p.keysFile()); !strings.Contains(got, `"cmd-q": "app.quit"`) || !strings.Contains(got, `"cmd-1": "code.one"`) {
		t.Fatalf("keys: %s", got)
	}
	if got := read(t, filepath.Join(p.BinDir, "ws")); got != "#!/bin/sh\necho ws 1.0.0\n" {
		t.Fatalf("ws link: %q", got)
	}
	st, err := ReadState(p)
	if err != nil || st.Version != "1.0.0" || st.Source != "/dist" || len(st.Mods) != 2 || st.Keys["global"]["cmd-1"] != `"code.one"` {
		t.Fatalf("state: %+v %v", st, err)
	}
	if _, err := os.Stat(p.herdrStaging()); !os.IsNotExist(err) {
		t.Fatal("the staging folder in Herdr's home must go")
	}
}

func TestUpgradeKeepsThePreviousReleaseAndDropsGoneMods(t *testing.T) {
	p := testPaths(t)
	ctx := context.Background()
	for _, v := range []string{"1.0.0", "1.1.0", "1.2.0"} {
		mods := []string{"a", "b"}
		if v == "1.2.0" {
			mods = []string{"a"}
		}
		if err := Install(ctx, opts(p, release(t, v, mods...))); err != nil {
			t.Fatal(v, err)
		}
	}
	entries, _ := os.ReadDir(p.versions())
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if strings.Join(names, ",") != "1.1.0,1.2.0" {
		t.Fatalf("kept versions: %v", names)
	}
	if _, err := os.Stat(filepath.Join(p.mods(), "b")); !os.IsNotExist(err) {
		t.Fatal("a mod the new release dropped must go")
	}
	st, _ := ReadState(p)
	if st.Previous != "1.1.0" || st.Version != "1.2.0" {
		t.Fatalf("state: %+v", st)
	}
	// The same version again (a rebuilt development release) replaces it.
	if err := Install(ctx, opts(p, release(t, "1.2.0", "a"))); err != nil {
		t.Fatal(err)
	}
	if st, _ := ReadState(p); st.Previous != "1.1.0" {
		t.Fatalf("a reinstall must keep the previous release: %+v", st)
	}
}

func TestInstallRefusesNamesThatAreNotItsOwnAndChangesNothing(t *testing.T) {
	p := testPaths(t)
	write(t, filepath.Join(p.mods(), "a", "main.js"), "// someone else's\n", 0o644)
	write(t, filepath.Join(p.layouts(), "ws.json"), `{"mine": true}`, 0o644)
	if err := os.MkdirAll(p.BinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(p.BinDir, "ws"), "an old binary", 0o755)
	err := Install(context.Background(), opts(p, release(t, "1.0.0", "a")))
	if err == nil {
		t.Fatal("install must refuse")
	}
	for _, want := range []string{"mods/a not herdr-tools'", "ws.json exists", "bin/ws exists"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
	if _, err := os.Stat(p.Data); !os.IsNotExist(err) {
		t.Fatal("a refused install must not create the data folder")
	}
	if read(t, filepath.Join(p.mods(), "a", "main.js")) != "// someone else's\n" {
		t.Fatal("the person's mod changed")
	}
}

func TestInstallAdoptsAnIdenticalLayout(t *testing.T) {
	p := testPaths(t)
	rel := release(t, "1.0.0")
	write(t, filepath.Join(p.layouts(), "ws.json"), read(t, filepath.Join(rel, "herdr", "layouts", "ws.json")), 0o644)
	if err := Install(context.Background(), opts(p, rel)); err != nil {
		t.Fatal(err)
	}
}

func TestInstallRefusesAnotherHerdrVersion(t *testing.T) {
	p := testPaths(t)
	o := opts(p, release(t, "1.0.0", "a"))
	o.HerdrVersion = func(context.Context) (string, error) { return "0.2.0", nil }
	if err := Install(context.Background(), o); err == nil || !strings.Contains(err.Error(), "made for Herdr 0.1.21") {
		t.Fatalf("err = %v", err)
	}
	o.BinOnly = true // a machine without Herdr gets the CLIs whatever its Herdr
	if err := Install(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.mods(), "a")); !os.IsNotExist(err) {
		t.Fatal("-bin-only must not install mods")
	}
}

func TestUninstallTakesAwayOnlyWhatIsStillItsOwn(t *testing.T) {
	p := testPaths(t)
	write(t, p.keysFile(), `{"global": {"cmd-q": "app.quit"}}`, 0o644)
	if err := Install(context.Background(), opts(p, release(t, "1.0.0", "a", "b"))); err != nil {
		t.Fatal(err)
	}
	// The person took mod b over.
	if err := os.Remove(filepath.Join(p.mods(), "b", marker)); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Uninstall(context.Background(), p, &out, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.mods(), "a")); !os.IsNotExist(err) {
		t.Fatal("mod a must go")
	}
	if _, err := os.Stat(filepath.Join(p.mods(), "b")); err != nil {
		t.Fatal("mod b is the person's now and must stay")
	}
	if got := read(t, p.keysFile()); strings.Contains(got, "code.one") || !strings.Contains(got, "app.quit") {
		t.Fatalf("keys: %s", got)
	}
	for _, gone := range []string{p.Data, filepath.Join(p.BinDir, "ws"), filepath.Join(p.layouts(), "ws.json")} {
		if _, err := os.Lstat(gone); !os.IsNotExist(err) {
			t.Errorf("%s must go", gone)
		}
	}
	if !strings.Contains(out.String(), "kept "+filepath.Join(p.mods(), "b")) {
		t.Fatalf("output: %s", out.String())
	}
}

// tarGz builds an archive of name -> text (names ending in "@" + target are links).
func tarGz(t *testing.T, path string, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, text := range files {
		if i := strings.Index(name, "@"); i > 0 {
			_ = tw.WriteHeader(&tar.Header{Name: name[:i], Typeflag: tar.TypeSymlink, Linkname: name[i+1:]})
			continue
		}
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(text)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(text))
	}
	_ = tw.Close()
	_ = gz.Close()
	write(t, path, buf.String(), 0o644)
	sum, err := fileSHA256(path)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

func TestLSPPackagesInstallFromTheSourceAndAreChecked(t *testing.T) {
	p := testPaths(t)
	dist := t.TempDir()
	rel := release(t, "1.0.0")
	nodeSum := tarGz(t, filepath.Join(dist, "node.tar.gz"), map[string]string{"bin/node": "#!/bin/sh\n"})
	srvSum := tarGz(t, filepath.Join(dist, "srv.tar.gz"), map[string]string{"srv": "x", "bin/srv@../srv": ""})
	var r Release
	_ = json.Unmarshal([]byte(read(t, filepath.Join(rel, "release.json"))), &r)
	r.LSP.Packages = map[string]Package{
		"node": {ID: "node-1", File: "node.tar.gz", SHA256: nodeSum},
		"srv":  {ID: "srv-2", File: "srv.tar.gz", SHA256: srvSum},
		"bad":  {ID: "bad-1", File: "srv.tar.gz", SHA256: "0000"},
	}
	data, _ := json.Marshal(r)
	write(t, filepath.Join(rel, "release.json"), string(data), 0o644)
	o := opts(p, rel)
	o.Source = dist
	if err := Install(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if err := InstallPackages(context.Background(), p, []string{"srv"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(filepath.Join(p.LSP(), "srv-2", "bin", "srv")); err != nil || target != "../srv" {
		t.Fatalf("link in package: %q %v", target, err)
	}
	if _, err := os.Stat(filepath.Join(p.LSP(), "node-1", "bin", "node")); err != nil {
		t.Fatal("node must come with the first package")
	}
	if err := InstallPackages(context.Background(), p, []string{"bad"}, io.Discard); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("a wrong checksum must be refused: %v", err)
	}
	if err := InstallPackages(context.Background(), p, []string{"nope"}, io.Discard); err == nil {
		t.Fatal("an unknown package must be refused")
	}
	pkgs, err := ListPackages(p)
	if err != nil || len(pkgs) != 3 || !pkgs[1].Installed || pkgs[0].Installed {
		t.Fatalf("ls: %+v %v", pkgs, err)
	}
}

func TestNodeMissingIsNotInstalled(t *testing.T) {
	p := testPaths(t)
	if err := Install(context.Background(), opts(p, release(t, "1.0.0"))); err != nil {
		t.Fatal(err)
	}
	err := RunDaemonCLI(context.Background(), p, "ensure", io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("err = %v", err)
	}
	if !isNotInstalled(err) {
		t.Fatal("the error must be ErrNotInstalled")
	}
}

func isNotInstalled(err error) bool { return errors.Is(err, ErrNotInstalled) }

func TestExtractRefusesEntriesThatLeaveTheFolder(t *testing.T) {
	dir := t.TempDir()
	for name, files := range map[string]map[string]string{
		"up.tar.gz":   {"../evil": "x"},
		"link.tar.gz": {"a@../../etc/passwd": ""},
		"abs.tar.gz":  {"a@/etc/passwd": ""},
	} {
		archive := filepath.Join(dir, name)
		tarGz(t, archive, files)
		if err := extractTarGz(archive, filepath.Join(dir, "out-"+name)); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
}

func TestPlatformNames(t *testing.T) {
	for uname, want := range map[string]string{"Darwin arm64": "darwin/arm64", "Linux x86_64": "linux/amd64", "Linux aarch64": "linux/arm64"} {
		goos, goarch, err := platform(uname)
		if err != nil || goos+"/"+goarch != want {
			t.Errorf("%s: %s/%s %v", uname, goos, goarch, err)
		}
	}
	if _, _, err := platform("FreeBSD amd64"); err == nil {
		t.Error("FreeBSD must be refused")
	}
}

func TestInstallOnSendsTheArchiveInChunksAndChecksIt(t *testing.T) {
	dist := t.TempDir()
	name := ArchiveName("1.0.0", "linux", "amd64")
	payload := bytes.Repeat([]byte("x"), chunk+10)
	write(t, filepath.Join(dist, name), string(payload), 0o644)
	sum, _ := fileSHA256(filepath.Join(dist, name))
	write(t, filepath.Join(dist, "SHA256SUMS"), fmt.Sprintf("%s  %s\n", sum, name), 0o644)
	var sent []int
	var last []string
	run := func(_ context.Context, machine string, stdin io.Reader, argv ...string) (string, error) {
		if machine != "vps" {
			t.Fatalf("machine %q", machine)
		}
		if argv[0] == "uname" {
			return "Linux x86_64\n", nil
		}
		if stdin != nil {
			b, _ := io.ReadAll(stdin)
			sent = append(sent, len(b))
		}
		last = argv
		return "", nil
	}
	if err := InstallOn(context.Background(), run, "vps", dist, "1.0.0", io.Discard); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || sent[0] != chunk || sent[1] != 10 {
		t.Fatalf("chunks: %v", sent)
	}
	if last[len(last)-3] != name || last[len(last)-2] != sum || last[len(last)-1] != "herdr-tools-1.0.0-linux-amd64" {
		t.Fatalf("install script args: %v", last[len(last)-3:])
	}
	write(t, filepath.Join(dist, "SHA256SUMS"), "deadbeef  "+name+"\n", 0o644)
	if err := InstallOn(context.Background(), run, "vps", dist, "1.0.0", io.Discard); err == nil {
		t.Fatal("an archive that does not match SHA256SUMS must not be sent")
	}
}

type entry struct{ name, text, link string }

// tarGzOrdered builds an archive whose entries keep the given order.
func tarGzOrdered(t *testing.T, path string, entries []entry) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		if e.link != "" {
			_ = tw.WriteHeader(&tar.Header{Name: e.name, Typeflag: tar.TypeSymlink, Linkname: e.link})
			continue
		}
		_ = tw.WriteHeader(&tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.text)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(e.text))
	}
	_ = tw.Close()
	_ = gz.Close()
	write(t, path, buf.String(), 0o644)
}

func goos() string   { return runtime.GOOS }
func goarch() string { return runtime.GOARCH }
