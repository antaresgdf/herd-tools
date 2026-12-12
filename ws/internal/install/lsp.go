package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ErrNotInstalled says an LSP package (the Node runtime, a server) is not
// installed. herdr-tools exits with NotInstalledCode for it, so the code mod
// can offer to install it.
var ErrNotInstalled = errors.New("not installed")

// NotInstalledCode is the exit code for ErrNotInstalled.
const NotInstalledCode = 3

// runningRelease reads the release this run uses for the language servers (Paths.InUse).
func runningRelease(p Paths) (Release, error) {
	if _, err := os.Stat(p.InUse()); err != nil {
		return Release{}, fmt.Errorf("herdr-tools is not installed in %s", p.Data)
	}
	return ReadRelease(p.InUse())
}

// currentRelease reads the release in use.
func currentRelease(p Paths) (Release, error) {
	if _, err := os.Stat(p.Current()); err != nil {
		return Release{}, fmt.Errorf("herdr-tools is not installed in %s", p.Data)
	}
	return ReadRelease(p.Current())
}

func packageDir(p Paths, pkg Package) string { return filepath.Join(p.LSP(), pkg.ID) }

func installed(p Paths, pkg Package) bool {
	_, err := os.Stat(packageDir(p, pkg))
	return err == nil
}

// nodeBin is the Node runtime of the release, or ErrNotInstalled.
func nodeBin(p Paths, rel Release) (string, error) {
	pkg, ok := rel.LSP.Packages[rel.LSP.Node]
	if !ok {
		return "", fmt.Errorf("release %s has no Node package", rel.Version)
	}
	if !installed(p, pkg) {
		return "", fmt.Errorf("the Node runtime for language servers is %w: herdr-tools lsp install %s", ErrNotInstalled, rel.LSP.Node)
	}
	return filepath.Join(packageDir(p, pkg), "bin", "node"), nil
}

// RunDaemonCLI runs the daemon's CLI (ensure, stop, status) of the release in
// use on its Node runtime, passing its output through.
func RunDaemonCLI(ctx context.Context, p Paths, command string, stdout, stderr io.Writer) error {
	rel, err := runningRelease(p)
	if err != nil {
		return err
	}
	node, err := nodeBin(p, rel)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, node, filepath.Join(p.InUse(), "lspd", "src", "cli.mjs"), command)
	// Each release keeps its own daemon: releases of two computers on one machine do not share one.
	cmd.Env = append(daemonEnv(os.Environ(), p, filepath.Dir(filepath.Dir(node))), "HERDR_TOOLS_LSPD_NAME=lspd-"+rel.Version)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	return cmd.Run()
}

// daemonEnv is the environment of the daemon and the servers it starts: the
// LSP folder, and on Linux the Node package's lib/ (libatomic.so.1, which
// Node's Linux build needs and minimal systems lack) ahead of the system's.
func daemonEnv(env []string, p Paths, nodePkg string) []string {
	out := append([]string{}, env...)
	out = append(out, "HERDR_TOOLS_LSP_DIR="+p.LSP())
	if runtime.GOOS == "linux" {
		lib := filepath.Join(nodePkg, "lib")
		if old := os.Getenv("LD_LIBRARY_PATH"); old != "" {
			lib += string(os.PathListSeparator) + old
		}
		out = append(out, "LD_LIBRARY_PATH="+lib)
	}
	return out
}

// StopDaemon stops the daemon of the release in use, if one can run.
func StopDaemon(ctx context.Context, p Paths) error {
	rel, err := runningRelease(p)
	if err != nil {
		return nil // nothing installed: no daemon of ours
	}
	if _, err := nodeBin(p, rel); err != nil {
		return nil // no Node runtime: no daemon ran
	}
	var errb strings.Builder
	if err := RunDaemonCLI(ctx, p, "stop", io.Discard, &errb); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(errb.String()))
	}
	return nil
}

// PackageStatus is one LSP package and whether it is installed.
type PackageStatus struct {
	Name      string `json:"name"`
	ID        string `json:"id"`
	Installed bool   `json:"installed"`
}

// ListPackages lists the LSP packages of the release in use.
func ListPackages(p Paths) ([]PackageStatus, error) {
	rel, err := runningRelease(p)
	if err != nil {
		return nil, err
	}
	var out []PackageStatus
	for _, name := range rel.PackageNames() {
		pkg := rel.LSP.Packages[name]
		out = append(out, PackageStatus{Name: name, ID: pkg.ID, Installed: installed(p, pkg)})
	}
	return out, nil
}

// wantedPackages is names with the Node runtime first when a package runs in
// the daemon, which runs on it.
func wantedPackages(rel Release, names []string) ([]string, error) {
	var want []string
	for _, n := range names {
		pkg, ok := rel.LSP.Packages[n]
		if !ok {
			return nil, fmt.Errorf("no LSP package %q in release %s; there are: %s", n, rel.Version, strings.Join(rel.PackageNames(), ", "))
		}
		if !pkg.Standalone && !contains(want, rel.LSP.Node) {
			want = append([]string{rel.LSP.Node}, want...)
		}
		if !contains(want, n) {
			want = append(want, n)
		}
	}
	return want, validRelease(rel)
}

// PackageFile is an archive a package install needs.
type PackageFile struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}

// MissingPackages lists the archives InstallPackages would bring for names:
// another computer sends them when its release came from a folder (lsp install -on).
func MissingPackages(p Paths, names []string) ([]PackageFile, error) {
	rel, err := runningRelease(p)
	if err != nil {
		return nil, err
	}
	want, err := wantedPackages(rel, names)
	if err != nil {
		return nil, err
	}
	files := []PackageFile{}
	for _, n := range want {
		if pkg := rel.LSP.Packages[n]; !installed(p, pkg) {
			files = append(files, PackageFile{File: pkg.File, SHA256: pkg.SHA256})
		}
	}
	return files, nil
}

// InstallPackages installs LSP packages by name (with Node, wantedPackages)
// from source, or from the source recorded for the release when it is "".
func InstallPackages(ctx context.Context, p Paths, names []string, source string, out io.Writer) error {
	unlock, err := lock(p)
	if err != nil {
		return err
	}
	defer unlock()
	rel, err := runningRelease(p)
	if err != nil {
		return err
	}
	st, err := ReadState(p)
	if err != nil {
		return err
	}
	want, err := wantedPackages(rel, names)
	if err != nil {
		return err
	}
	if source == "" {
		source = releaseSource(p, st)
	}
	run, err := newRunDir(p)
	if err != nil {
		return err
	}
	defer os.RemoveAll(run)
	for _, n := range want {
		pkg := rel.LSP.Packages[n]
		if installed(p, pkg) {
			continue
		}
		if source == "" {
			return fmt.Errorf("herdr-tools %s has no package source recorded: install it again from an https source", rel.Version)
		}
		if err := installPackage(ctx, p, run, source, pkg); err != nil {
			return fmt.Errorf("%s: %w", n, err)
		}
		_, _ = fmt.Fprintf(out, "installed %s\n", pkg.ID)
	}
	return nil
}

// installPackage brings the archive into this run's folder (a copy, so the
// file checked is the file unpacked), checks its SHA-256 and unpacks it.
func installPackage(ctx context.Context, p Paths, run, source string, pkg Package) error {
	archive, err := fetch(ctx, source, pkg.File, run)
	if err != nil {
		return err
	}
	sum, err := fileSHA256(archive)
	if err != nil {
		return err
	}
	if sum != pkg.SHA256 {
		return fmt.Errorf("%s: SHA-256 is %s, the release says %s", pkg.File, sum, pkg.SHA256)
	}
	staged := filepath.Join(run, pkg.ID)
	if err := extractTarGz(archive, staged); err != nil {
		return err
	}
	if err := os.MkdirAll(p.LSP(), 0o755); err != nil {
		return err
	}
	return replaceDir(staged, packageDir(p, pkg), filepath.Join(run, "aside"))
}

// fetch copies the source's file into dir: from a dist folder, or a download
// from an https URL.
func fetch(ctx context.Context, source, file, dir string) (string, error) {
	dst := filepath.Join(dir, file)
	if strings.HasPrefix(source, "http://") {
		return "", fmt.Errorf("refusing plain http: %s", source)
	}
	if !strings.HasPrefix(source, "https://") {
		src := filepath.Join(source, file)
		info, err := os.Stat(src)
		if err != nil {
			return "", fmt.Errorf("the package source %s has no %s", source, file)
		}
		return dst, copyFile(src, dst, info.Mode().Perm())
	}
	url := strings.TrimSuffix(source, "/") + "/" + file
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		_ = f.Close()
		return "", err
	}
	return dst, f.Close()
}

// pruneLSP removes package folders no kept release names.
func pruneLSP(p Paths, keep ...string) error {
	ids := map[string]bool{}
	for _, v := range keep {
		if v == "" {
			continue
		}
		rel, err := ReadRelease(p.version(v))
		if err != nil {
			continue // a release folder that is gone keeps nothing
		}
		for _, pkg := range rel.LSP.Packages {
			ids[pkg.ID] = true
		}
	}
	entries, err := os.ReadDir(p.LSP())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !ids[e.Name()] {
			if err := os.RemoveAll(filepath.Join(p.LSP(), e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// SourceFile in a release folder: where that release came from (a dist
// folder or an https URL), for its LSP packages.
const SourceFile = ".source"

// releaseSource is where the LSP packages of the release in use (InUse) come
// from: its SourceFile; a release placed before releases kept one has the
// source state.json records, when it is the one in use.
func releaseSource(p Paths, st State) string {
	if data, err := os.ReadFile(filepath.Join(p.InUse(), SourceFile)); err == nil {
		return strings.TrimSpace(string(data))
	}
	inUse, err1 := filepath.EvalSymlinks(p.InUse())
	current, err2 := filepath.EvalSymlinks(p.Current())
	if err1 == nil && err2 == nil && inUse == current {
		return st.Source
	}
	return ""
}

// stopOne stops one release's daemon in StopAllDaemons; tests replace it.
var stopOne = StopDaemon

// StopAllDaemons stops the daemon of every release in versions/: on a machine
// other computers' releases keep daemons of their own (lspd-<version>), which
// must not run on from folders uninstall removes. A release other than the one
// in use that fails to stop (a broken folder) is said on out and does not
// hold the uninstall up; the one in use failing does.
func StopAllDaemons(ctx context.Context, p Paths, stop func(context.Context, Paths) error, out io.Writer) error {
	current, _ := filepath.EvalSymlinks(p.Current())
	entries, err := os.ReadDir(p.versions())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		one := p
		one.Running = p.version(e.Name())
		if err := stop(ctx, one); err != nil {
			if dir, _ := filepath.EvalSymlinks(one.Running); dir == current {
				return fmt.Errorf("%s: %w", e.Name(), err)
			}
			_, _ = fmt.Fprintf(out, "note: the language-server daemon of %s did not stop: %v\n", e.Name(), err)
		}
	}
	return nil
}
