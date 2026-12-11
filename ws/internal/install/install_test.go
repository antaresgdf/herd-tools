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

// testPaths are folders in a temporary home.
func testPaths(t *testing.T) Paths {
	base := t.TempDir()
	return Paths{Home: filepath.Join(base, "home"), Data: filepath.Join(base, "data", "herdr-tools"),
		State: filepath.Join(base, "state", "herdr-tools"), BinDir: filepath.Join(base, "home", ".local", "bin")}
}

// release makes a release folder; withGit gives it the bin/git of a macOS release.
func release(t *testing.T, version string, withGit bool) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "herdr-tools-"+version)
	rel := Release{Version: version, OS: runtime.GOOS, Arch: runtime.GOARCH, API: 1,
		LSP: LSPIndex{Node: "node", Packages: map[string]Package{"node": {ID: "node-1", File: "node.tar.gz"}}}}
	data, _ := json.Marshal(rel)
	write(t, filepath.Join(dir, "release.json"), string(data), 0o644)
	clis := []string{"ws", "herdr-agents", "herdr-tools", "rg"}
	if withGit {
		clis = append(clis, "git")
	}
	for _, cli := range clis {
		write(t, filepath.Join(dir, "bin", cli), "#!/bin/sh\necho "+cli+" "+version+"\n", 0o755)
	}
	return dir
}

// login is a zsh whose login PATH is path.
func login(path string) func(context.Context) (Login, error) {
	return func(context.Context) (Login, error) { return Login{Shell: "/bin/zsh", Path: path}, nil }
}

func opts(p Paths, from string) Options {
	return Options{From: from, Source: "/dist", Paths: p,
		HasGit:     func() bool { return true },
		Login:      login(p.BinDir + ":/usr/bin:/bin"),
		StopDaemon: func(context.Context) error { return nil }}
}

func TestInstallPutsTheReleaseInPlaceAndRecordsIt(t *testing.T) {
	p := testPaths(t)
	if err := Install(context.Background(), opts(p, release(t, "1.0.0", false))); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(p.BinDir, "ws")); got != "#!/bin/sh\necho ws 1.0.0\n" {
		t.Fatalf("ws link: %q", got)
	}
	st, err := ReadState(p)
	if err != nil || st.Version != "1.0.0" || st.Source != "/dist" || len(st.Links) != 2 || st.Profile != "" {
		t.Fatalf("state: %+v %v", st, err)
	}
	if _, err := os.Stat(filepath.Join(p.Home, ".zprofile")); !os.IsNotExist(err) {
		t.Fatal("a login PATH that has the bin folder needs no profile line")
	}
}

func TestUpgradeKeepsThePreviousRelease(t *testing.T) {
	p := testPaths(t)
	ctx := context.Background()
	for _, v := range []string{"1.0.0", "1.1.0", "1.2.0"} {
		if err := Install(ctx, opts(p, release(t, v, false))); err != nil {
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
	if st, _ := ReadState(p); st.Previous != "1.1.0" || st.Version != "1.2.0" {
		t.Fatalf("state: %+v", st)
	}
	// The same version again (a rebuilt development release) replaces it.
	if err := Install(ctx, opts(p, release(t, "1.2.0", false))); err != nil {
		t.Fatal(err)
	}
	if st, _ := ReadState(p); st.Previous != "1.1.0" {
		t.Fatalf("a reinstall must keep the previous release: %+v", st)
	}
}

func TestInstallRefusesALinkNameThatIsNotItsOwnAndChangesNothing(t *testing.T) {
	p := testPaths(t)
	write(t, filepath.Join(p.BinDir, "ws"), "an old binary", 0o755)
	err := Install(context.Background(), opts(p, release(t, "1.0.0", false)))
	if err == nil || !strings.Contains(err.Error(), "bin/ws exists") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(p.Data); !os.IsNotExist(err) {
		t.Fatal("a refused install must not create the data folder")
	}
}

func TestGitIsLinkedOnlyWhereTheComputerHasNoneAndGoesWhenItGetsOne(t *testing.T) {
	p := testPaths(t)
	ctx := context.Background()
	git := filepath.Join(p.BinDir, "git")
	o := opts(p, release(t, "1.0.0", true))
	if err := Install(ctx, o); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(git); !os.IsNotExist(err) {
		t.Fatal("a computer with its own git must keep using it")
	}
	o = opts(p, release(t, "1.1.0", true))
	o.HasGit = func() bool { return false }
	if err := Install(ctx, o); err != nil {
		t.Fatal(err)
	}
	if got := read(t, git); got != "#!/bin/sh\necho git 1.1.0\n" {
		t.Fatalf("git link: %q", got)
	}
	// Apple's Command Line Tools came: the next install takes its link away.
	var out bytes.Buffer
	o = opts(p, release(t, "1.2.0", true))
	o.Out = &out
	if err := Install(ctx, o); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(git); !os.IsNotExist(err) {
		t.Fatal("the git link must go once the computer has a git")
	}
	if !strings.Contains(out.String(), "removed "+git) {
		t.Fatalf("output: %s", out.String())
	}
	// A release without git (Linux) never links one.
	o = opts(p, release(t, "1.3.0", false))
	o.HasGit = func() bool { return false }
	if err := Install(ctx, o); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(git); !os.IsNotExist(err) {
		t.Fatal("a release without git links none")
	}
}

func TestTheProfileGetsTheBinFolderWhenTheLoginPathLacksItAndLosesItOnUninstall(t *testing.T) {
	p := testPaths(t)
	ctx := context.Background()
	profile := filepath.Join(p.Home, ".zprofile")
	write(t, profile, "export EDITOR=vi", 0o600)
	o := opts(p, release(t, "1.0.0", true))
	o.HasGit = func() bool { return false }
	o.Login = login("/usr/bin:/bin:" + p.BinDir) // git linked, but /usr/bin/git comes first
	if err := Install(ctx, o); err != nil {
		t.Fatal(err)
	}
	want := "export EDITOR=vi\n\n" + profileStart + "\nexport PATH=\"$HOME/.local/bin\":\"$PATH\"\n" + profileEnd + "\n"
	if got := read(t, profile); got != want {
		t.Fatalf("profile:\n%s", got)
	}
	if info, _ := os.Stat(profile); info.Mode().Perm() != 0o600 {
		t.Fatalf("the profile's mode changed: %v", info.Mode())
	}
	// Installing again adds nothing.
	o = opts(p, release(t, "1.1.0", true))
	o.HasGit = func() bool { return false }
	o.Login = login("/usr/bin:/bin")
	if err := Install(ctx, o); err != nil {
		t.Fatal(err)
	}
	if got := read(t, profile); got != want {
		t.Fatalf("a second install changed the profile:\n%s", got)
	}
	if st, _ := ReadState(p); st.Profile != profile {
		t.Fatalf("state: %+v", st)
	}
	if err := Uninstall(ctx, p, io.Discard, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got := read(t, profile); got != "export EDITOR=vi\n" {
		t.Fatalf("uninstall left the profile as:\n%q", got)
	}
}

func TestFishGetsANoteNotAnEdit(t *testing.T) {
	p := testPaths(t)
	var out bytes.Buffer
	o := opts(p, release(t, "1.0.0", false))
	o.Login = func(context.Context) (Login, error) { return Login{Shell: "/opt/homebrew/bin/fish"}, nil }
	o.Out = &out
	if err := Install(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "fish_add_path "+p.BinDir) {
		t.Fatalf("output: %s", out.String())
	}
}

func TestUninstallTakesAwayItsLinksAndLeavesOthers(t *testing.T) {
	p := testPaths(t)
	if err := Install(context.Background(), opts(p, release(t, "1.0.0", false))); err != nil {
		t.Fatal(err)
	}
	// The person pointed herdr-tools at their own build.
	link := filepath.Join(p.BinDir, "herdr-tools")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/opt/mine/herdr-tools", link); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Uninstall(context.Background(), p, &out, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{p.Data, filepath.Join(p.BinDir, "ws")} {
		if _, err := os.Lstat(gone); !os.IsNotExist(err) {
			t.Errorf("%s must go", gone)
		}
	}
	if _, err := os.Lstat(link); err != nil || !strings.Contains(out.String(), "kept "+link) {
		t.Fatalf("the person's link must stay: %v %s", err, out.String())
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
	rel := release(t, "1.0.0", false)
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
	if err := Install(context.Background(), opts(p, release(t, "1.0.0", false))); err != nil {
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

func TestInstallOnSendsTheArchiveFromTheSourceInChunksAndChecksIt(t *testing.T) {
	p := testPaths(t)
	dist := t.TempDir()
	name := ArchiveName("1.0.0", "linux", "amd64")
	payload := bytes.Repeat([]byte("x"), chunk+10)
	write(t, filepath.Join(dist, name), string(payload), 0o644)
	sum, _ := fileSHA256(filepath.Join(dist, name))
	rel := release(t, "1.0.0", false)
	write(t, filepath.Join(rel, SumsFile), fmt.Sprintf("%s  %s\n", sum, name), 0o644)
	if err := Install(context.Background(), opts(p, rel)); err != nil {
		t.Fatal(err)
	}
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
	st := State{Version: "1.0.0", Source: dist}
	if err := InstallOn(context.Background(), run, "vps", p, st, io.Discard); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || sent[0] != chunk || sent[1] != 10 {
		t.Fatalf("chunks: %v", sent)
	}
	if got := strings.Join(last[len(last)-4:], " "); got != name+" "+sum+" herdr-tools-1.0.0-linux-amd64 " {
		t.Fatalf("install script args: %q (a folder source stays here)", got)
	}
	write(t, filepath.Join(dist, name), "changed", 0o644)
	if err := InstallOn(context.Background(), run, "vps", p, st, io.Discard); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("an archive that does not match SHA256SUMS must not be sent: %v", err)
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
