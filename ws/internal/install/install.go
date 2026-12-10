package install

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"herdr-tools/ws/internal/keys"
)

// Options say what to install and how.
type Options struct {
	From    string // the release folder: release.json, bin/, lspd/, herdr/
	Source  string // the dist folder or URL it came from; empty keeps the recorded one
	BinOnly bool   // CLIs only, for a machine that runs commands for a Herdr elsewhere
	Paths   Paths
	Out     io.Writer
	// HerdrVersion returns the running Herdr's version ("0.1.21"); nil asks herdr-app.
	HerdrVersion func(ctx context.Context) (string, error)
	// StopDaemon stops the language-server daemon of the release in use; nil stops it
	// through that release's Node runtime.
	StopDaemon func(ctx context.Context) error
}

// HerdrAppVersion asks herdr-app on PATH for its version.
func HerdrAppVersion(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "herdr-app", "--version").Output()
	if err != nil {
		return "", fmt.Errorf("cannot run herdr-app --version: %w; is Herdr installed and herdr-app on PATH?", err)
	}
	v := strings.TrimSpace(string(out))
	return strings.TrimSpace(strings.TrimPrefix(v, "herdr-app")), nil
}

// plan is what an install will do, worked out before anything changes.
type plan struct {
	rel       Release
	mods      []string
	layouts   map[string]string // name -> SHA-256 of the release's file
	keysFile  []byte            // keys.json to write; nil: leave it
	owned     keys.Owned
	skipped   []keys.Skipped
	dropMods  []string // mods an earlier release brought and this one does not
	dropLays  []string // the same for layouts
	keepNotes []string // things of ours the person changed, kept as they are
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
	if !opts.BinOnly && st.HerdrHome != "" && st.HerdrHome != p.HerdrHome {
		return fmt.Errorf("herdr-tools is installed for the Herdr home %s, not %s: run herdr-tools uninstall with HERDR_APP_HOME=%s first",
			st.HerdrHome, p.HerdrHome, st.HerdrHome)
	}
	pl := plan{rel: rel}
	if !opts.BinOnly {
		version := opts.HerdrVersion
		if version == nil {
			version = HerdrAppVersion
		}
		hv, err := version(ctx)
		if err != nil {
			return err
		}
		if !contains(rel.Herdr, hv) {
			return fmt.Errorf("herdr-tools %s is made for Herdr %s; this is Herdr %s. Use a herdr-tools release made for it",
				rel.Version, strings.Join(rel.Herdr, ", "), hv)
		}
	}
	if problems := planInstall(p, st, opts.From, opts.BinOnly, &pl); len(problems) > 0 {
		return fmt.Errorf("nothing was changed:\n  %s", strings.Join(problems, "\n  "))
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
	next := State{Version: rel.Version, Source: source, Previous: st.Previous, HerdrHome: st.HerdrHome,
		Mods: st.Mods, Layouts: st.Layouts, Keys: st.Keys}
	if st.Version != "" && st.Version != rel.Version {
		next.Previous = st.Version
	}
	for _, name := range LinkedCLIs {
		next.Links = append(next.Links, filepath.Join(p.BinDir, name))
	}
	if !opts.BinOnly {
		// Until the end, the state names both what was and what comes, so a failure
		// half way leaves nothing uninstall would not find.
		next.HerdrHome = p.HerdrHome
		next.Mods = union(st.Mods, pl.mods)
		next.Layouts = mergeLayouts(st.Layouts, pl.layouts)
	}

	if err := placeRelease(p, run, rel.Version, opts.From); err != nil {
		return err
	}
	if err := switchLink(filepath.Join("versions", rel.Version), p.Current()); err != nil {
		return err
	}
	if err := writeState(p, next); err != nil {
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
	if !opts.BinOnly {
		if err := applyHerdr(p, pl); err != nil {
			return err
		}
		next.Mods, next.Layouts, next.Keys = pl.mods, pl.layouts, pl.owned
		for _, s := range pl.skipped {
			_, _ = fmt.Fprintf(out, "keys.json: %s %s stays %s (herdr-tools would bind %s)\n", s.Section, s.Key, s.Has, s.Want)
		}
		for _, n := range pl.keepNotes {
			_, _ = fmt.Fprintf(out, "kept %s\n", n)
		}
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

// newRunDir is this run's own staging folder, on the data folder's disk.
func newRunDir(p Paths) (string, error) {
	if err := os.MkdirAll(p.staging(), 0o755); err != nil {
		return "", err
	}
	return os.MkdirTemp(p.staging(), "run-")
}

func mergeLayouts(a, b map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func jsonIndent(v any) ([]byte, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// planInstall checks what the install would change and works out the keys;
// it returns the problems that stop it.
func planInstall(p Paths, st State, from string, binOnly bool, pl *plan) []string {
	var problems []string
	if err := validRelease(pl.rel); err != nil {
		problems = append(problems, err.Error())
	}
	for _, name := range LinkedCLIs {
		link := filepath.Join(p.BinDir, name)
		info, err := os.Lstat(link)
		if err != nil {
			continue
		}
		target, _ := os.Readlink(link)
		if info.Mode()&os.ModeSymlink == 0 || !strings.HasPrefix(target, p.Data+string(filepath.Separator)) {
			problems = append(problems, fmt.Sprintf("%s exists and is not herdr-tools' link: move it away first", link))
		}
	}
	if binOnly {
		return problems
	}
	// Herdr writes keys.json and installed.json when it first starts. Without them,
	// a keys.json made here would hold only herdr-tools' keys and take Herdr's defaults away.
	for _, f := range []string{p.keysFile(), filepath.Join(p.HerdrHome, "installed.json")} {
		if _, err := os.Stat(f); err != nil {
			problems = append(problems, fmt.Sprintf("%s is missing: start Herdr once with this home (%s), then install again", f, p.HerdrHome))
		}
	}
	mods, err := releaseMods(from)
	if err != nil {
		return append(problems, err.Error())
	}
	pl.mods = mods
	for _, m := range mods {
		dir := filepath.Join(p.mods(), m)
		if _, err := os.Lstat(dir); err != nil {
			continue
		}
		if ok, why := modOwned(dir); !ok {
			problems = append(problems, fmt.Sprintf("%s %s: move it away first", dir, why))
		}
	}
	for _, m := range st.Mods {
		if contains(mods, m) {
			continue
		}
		dir := filepath.Join(p.mods(), m)
		if ok, why := modOwned(dir); ok {
			pl.dropMods = append(pl.dropMods, m)
		} else if _, err := os.Lstat(dir); err == nil {
			pl.keepNotes = append(pl.keepNotes, fmt.Sprintf("%s (%s)", dir, why))
		}
	}

	layouts, err := releaseLayouts(from)
	if err != nil {
		return append(problems, err.Error())
	}
	pl.layouts = map[string]string{}
	for _, l := range layouts {
		want, err := fileSHA256(filepath.Join(from, "herdr", "layouts", l))
		if err != nil {
			return append(problems, err.Error())
		}
		pl.layouts[l] = want
		cur, err := fileSHA256(filepath.Join(p.layouts(), l))
		if err != nil || cur == want || cur == st.Layouts[l] {
			continue // absent, already this one, or ours unchanged
		}
		problems = append(problems, fmt.Sprintf("%s exists and is not herdr-tools' (or you changed it): move it away first", filepath.Join(p.layouts(), l)))
	}
	for l, sum := range st.Layouts {
		if _, still := pl.layouts[l]; still {
			continue
		}
		path := filepath.Join(p.layouts(), l)
		if cur, err := fileSHA256(path); err == nil && cur == sum {
			pl.dropLays = append(pl.dropLays, l)
		} else if err == nil {
			pl.keepNotes = append(pl.keepNotes, path+" (you changed it)")
		}
	}

	want, err := os.ReadFile(filepath.Join(from, "herdr", "keys.json"))
	switch {
	case errors.Is(err, os.ErrNotExist):
		pl.owned = keys.Owned{}
	case err != nil:
		problems = append(problems, err.Error())
	default:
		current, err := os.ReadFile(p.keysFile())
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return append(problems, err.Error())
		}
		next, owned, skipped, err := keys.Merge(current, want, st.Keys)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v: fix it first", p.keysFile(), err))
			break
		}
		pl.owned, pl.skipped = owned, skipped
		if !bytes.Equal(next, current) {
			pl.keysFile = next
		}
	}
	return problems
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
	// A folder inside the staging area (install.sh unpacks there) moves; any other is copied.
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

// applyHerdr puts the mods, layouts and keys of the plan into Herdr's home.
func applyHerdr(p Paths, pl plan) error {
	if err := os.MkdirAll(p.mods(), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(p.herdrStaging(), 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(p.herdrStaging())
	aside := filepath.Join(p.herdrStaging(), "aside")
	for _, m := range pl.mods {
		staged := filepath.Join(p.herdrStaging(), m)
		if err := copyTree(filepath.Join(p.Current(), "herdr", "mods", m), staged); err != nil {
			return err
		}
		files, err := modFiles(staged)
		if err != nil {
			return err
		}
		mark, err := jsonIndent(modMarker{Version: pl.rel.Version, Files: files})
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(staged, marker), mark, 0o644); err != nil {
			return err
		}
		if err := replaceDir(staged, filepath.Join(p.mods(), m), aside); err != nil {
			return err
		}
	}
	for _, m := range pl.dropMods {
		if err := os.MkdirAll(aside, 0o755); err != nil {
			return err
		}
		if err := os.Rename(filepath.Join(p.mods(), m), filepath.Join(aside, "drop-"+m)); err != nil {
			return err
		}
	}
	for l := range pl.layouts {
		data, err := os.ReadFile(filepath.Join(p.Current(), "herdr", "layouts", l))
		if err != nil {
			return err
		}
		if err := writeFileAtomic(filepath.Join(p.layouts(), l), data, 0o644); err != nil {
			return err
		}
	}
	for _, l := range pl.dropLays {
		if err := os.Remove(filepath.Join(p.layouts(), l)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if pl.keysFile != nil {
		if err := writeFileAtomic(p.keysFile(), pl.keysFile, 0o644); err != nil {
			return err
		}
	}
	return nil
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
