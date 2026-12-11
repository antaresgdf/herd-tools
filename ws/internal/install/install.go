package install

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Options say what to install and how.
type Options struct {
	From   string // the release folder: release.json, bin/, lspd/, git/ on macOS, SHA256SUMS
	Source string // the dist folder or URL it came from; empty keeps the recorded one
	Paths  Paths
	Out    io.Writer
	// HasGit says whether the computer has a git of its own; nil asks HasGit.
	HasGit func() bool
	// Login reads the login shell's PATH; nil asks ReadLogin.
	Login func(ctx context.Context) (Login, error)
	// StopDaemon stops the language-server daemon of the release in use; nil stops it
	// through that release's Node runtime.
	StopDaemon func(ctx context.Context) error
}

// Install puts the release in opts.From in place. It works out everything
// first and changes nothing when any check fails.
func Install(ctx context.Context, opts Options) error {
	p := opts.Paths
	unlock, err := lock(p)
	if err != nil {
		return err
	}
	defer unlock()

	rel, err := ReadRelease(opts.From)
	if err != nil {
		return err
	}
	st, err := ReadState(p)
	if err != nil {
		return err
	}
	hasGit := opts.HasGit
	if hasGit == nil {
		hasGit = func() bool { return HasGit(p) }
	}
	// git goes in only where the release has one (macOS) and the computer has none.
	_, err = os.Stat(filepath.Join(opts.From, "bin", "git"))
	linkGit := err == nil && !hasGit()
	links := append([]string{}, LinkedCLIs...)
	if linkGit {
		links = append(links, "git")
	}
	if err := validRelease(rel); err != nil {
		return fmt.Errorf("nothing was changed: %w", err)
	}
	var taken []string
	for _, name := range links {
		link := filepath.Join(p.BinDir, name)
		if _, err := os.Lstat(link); err == nil && !p.ours(link) {
			taken = append(taken, fmt.Sprintf("%s exists and is not herdr-tools' link: move it away first", link))
		}
	}
	if len(taken) > 0 {
		return fmt.Errorf("nothing was changed:\n  %s", strings.Join(taken, "\n  "))
	}

	// The daemon of the release in use runs from its folder: stop it before that folder changes.
	stop := opts.StopDaemon
	if stop == nil {
		stop = func(ctx context.Context) error { return StopDaemon(ctx, p) }
	}
	if err := stop(ctx); err != nil {
		return fmt.Errorf("stop the language-server daemon: %w", err)
	}

	run, err := newRunDir(p)
	if err != nil {
		return err
	}
	defer os.RemoveAll(run)

	source := opts.Source
	if source == "" {
		source = st.Source
	}
	next := State{Version: rel.Version, Source: source, Previous: st.Previous, Profile: st.Profile}
	if st.Version != "" && st.Version != rel.Version {
		next.Previous = st.Version
	}
	for _, name := range links {
		next.Links = append(next.Links, filepath.Join(p.BinDir, name))
	}

	if err := placeRelease(p, run, rel.Version, opts.From); err != nil {
		return err
	}
	if err := switchLink(filepath.Join("versions", rel.Version), p.Current()); err != nil {
		return err
	}
	// Until the links are made, the state names the old ones too, so a failure
	// half way leaves nothing uninstall would not find.
	if err := writeState(p, State{Version: next.Version, Source: next.Source, Previous: next.Previous,
		Profile: next.Profile, Links: union(st.Links, next.Links)}); err != nil {
		return err
	}
	if err := os.MkdirAll(p.BinDir, 0o755); err != nil {
		return err
	}
	for _, link := range next.Links {
		if err := switchLink(filepath.Join(p.Current(), "bin", filepath.Base(link)), link); err != nil {
			return err
		}
	}
	out := opts.Out
	if out == nil {
		out = io.Discard
	}
	// A link of an earlier install that this one does not make: git, once the computer has its own.
	for _, link := range st.Links {
		if !contains(next.Links, link) && p.ours(link) {
			if err := os.Remove(link); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(out, "removed %s: this computer has its own now\n", link)
		}
	}
	if linkGit {
		_, _ = fmt.Fprintf(out, "git: this computer has none, so %s runs the git of herdr-tools\n", filepath.Join(p.BinDir, "git"))
	}
	if err := ensureLoginPath(ctx, p, opts.Login, linkGit, &next, out); err != nil {
		return err
	}
	if err := writeState(p, next); err != nil {
		return err
	}
	if err := pruneVersions(p, next); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "herdr-tools %s installed in %s\n", rel.Version, p.Data)
	return nil
}

// ensureLoginPath puts BinDir in the login shell's PATH when it lacks it, or
// ahead of /usr/bin when git is linked there, so Herdr, its agents and
// terminals find ws and git. A shell herdr-tools does not edit gets a note.
func ensureLoginPath(ctx context.Context, p Paths, read func(context.Context) (Login, error), gitLinked bool, next *State, out io.Writer) error {
	if read == nil {
		read = ReadLogin
	}
	login, err := read(ctx)
	if err != nil {
		_, _ = fmt.Fprintf(out, "note: %v; check that %s is in PATH\n", err, p.BinDir)
		return nil
	}
	file := profileFile(login.Shell, p.Home)
	if file == "" {
		_, _ = fmt.Fprintf(out, "note: add %s to PATH in your shell's configuration (fish: fish_add_path %s)\n", p.BinDir, p.BinDir)
		return nil
	}
	if !needsPath(login.Path, p.BinDir, gitLinked) {
		return nil
	}
	if err := addProfileBlock(file, profileBlock(p.BinDir, p.Home)); err != nil {
		return err
	}
	next.Profile = file
	_, _ = fmt.Fprintf(out, "added %s to PATH in %s: restart Herdr and open new terminals to use it\n", p.BinDir, file)
	return nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func union(a, b []string) []string {
	out := append([]string{}, a...)
	for _, x := range b {
		if !contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// newRunDir is this run's own staging folder, on the data folder's disk.
func newRunDir(p Paths) (string, error) {
	if err := os.MkdirAll(p.staging(), 0o755); err != nil {
		return "", err
	}
	return os.MkdirTemp(p.staging(), "run-")
}

// validRelease refuses names that would not be one file or folder.
func validRelease(rel Release) error {
	if !plainName(rel.Version) {
		return fmt.Errorf("release.json: version %q is not a plain name", rel.Version)
	}
	for name, pkg := range rel.LSP.Packages {
		if !plainName(pkg.ID) || !plainName(pkg.File) {
			return fmt.Errorf("release.json: package %s has a bad id or file name", name)
		}
	}
	return nil
}

// placeRelease puts the release folder at versions/<version>, replacing a
// folder of the same version (a rebuilt development release).
func placeRelease(p Paths, run, version, from string) error {
	staged := filepath.Join(run, "release")
	abs, err := filepath.Abs(from)
	if err != nil {
		return err
	}
	// A folder inside the staging area (the mods' install script unpacks there) moves; any other is copied.
	if strings.HasPrefix(abs, p.staging()+string(filepath.Separator)) {
		err = os.Rename(abs, staged)
	} else {
		err = copyTree(abs, staged)
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(p.versions(), 0o755); err != nil {
		return err
	}
	return replaceDir(staged, p.version(version), filepath.Join(run, "aside"))
}

// pruneVersions keeps the release in use and the one before it, and the LSP
// packages they name.
func pruneVersions(p Paths, st State) error {
	entries, err := os.ReadDir(p.versions())
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() == st.Version || e.Name() == st.Previous {
			continue
		}
		if err := os.RemoveAll(filepath.Join(p.versions(), e.Name())); err != nil {
			return err
		}
	}
	return pruneLSP(p, st.Version, st.Previous)
}
