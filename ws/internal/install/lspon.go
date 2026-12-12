package install

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// InstallPackagesOn installs LSP packages on machine for the release in use
// here (the one the mods run there). A release from an https source has the
// machine fetch them from it. A release from a folder (a build installed with
// make install) is not reachable from there: this computer sends the archives
// the machine lacks from that folder, which must hold the machine's platform's
// (node tools/dist.mjs --all), and the machine installs them from where they came.
func InstallPackagesOn(ctx context.Context, there Cmd, send Runner, p Paths, st State, machine string, names []string, out io.Writer) error {
	if st.Version == "" || st.Source == "" {
		return fmt.Errorf("install herdr-tools here first")
	}
	runThere := func(args ...string) (string, error) {
		res, code, err := there(ctx, "hc", ThereArgv(machine, st.Version, args...)...)
		if err != nil {
			return "", err
		}
		if code == releaseMissing {
			return "", fmt.Errorf("%w: %s (herdr-tools install -on %s)", ErrReleaseGone, machine, machine)
		}
		if code != 0 {
			return "", fmt.Errorf("herdr-tools %s on %s: %s", strings.Join(args[:2], " "), machine, failure(res, code))
		}
		return res, nil
	}
	installFrom := func(source string) error {
		res, err := runThere(append([]string{"lsp", "install", "-source", source}, names...)...)
		_, _ = fmt.Fprint(out, res)
		return err
	}
	if strings.HasPrefix(st.Source, "https://") {
		return installFrom(st.Source)
	}
	unlock, err := machineLock(p, machine)
	if err != nil {
		return err
	}
	defer unlock()
	listed, err := runThere(append([]string{"lsp", "install", "-missing"}, names...)...)
	if err != nil {
		return err
	}
	var files []PackageFile
	if err := json.Unmarshal([]byte(listed), &files); err != nil {
		return fmt.Errorf("herdr-tools lsp install -missing on %s printed %q: %w", machine, listed, err)
	}
	if len(files) == 0 {
		return nil
	}
	dir, remove, err := uploadDir(ctx, send, machine)
	if err != nil {
		return err
	}
	defer remove()
	for _, pf := range files {
		if err := sendPackage(ctx, send, machine, st.Source, dir, pf); err != nil {
			return err
		}
	}
	return installFrom(dir)
}

// sendPackage sends one archive from the source folder here, when it is the
// one the machine's release names: the machine checks it again before unpacking.
func sendPackage(ctx context.Context, send Runner, machine, source, dir string, pf PackageFile) error {
	if pf.File == "." || pf.File == ".." || filepath.Base(pf.File) != pf.File {
		return fmt.Errorf("%s: unexpected package file %q", machine, pf.File)
	}
	local := filepath.Join(source, pf.File)
	sum, err := fileSHA256(local)
	if err != nil {
		return fmt.Errorf("%s has no %s for %s: build the release for every platform (node tools/dist.mjs --all) and install it again", source, pf.File, machine)
	}
	if sum != pf.SHA256 {
		return fmt.Errorf("%s in %s is not the one the release on %s names (rebuilt since?): install the release there again (herdr-tools install -on %s)", pf.File, source, machine, machine)
	}
	f, err := os.Open(local)
	if err != nil {
		return err
	}
	defer f.Close()
	return sendFile(ctx, send, machine, f, dir, pf.File)
}

// lastLine is the last line of a command's output: its error, for herdr-tools.
func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimPrefix(lines[len(lines)-1], "herdr-tools: ")
}

// failure says why a run there failed: its last line, or its exit code when it printed nothing.
func failure(out string, code int) string {
	if line := lastLine(out); line != "" {
		return line
	}
	return fmt.Sprintf("exit code %d", code)
}
