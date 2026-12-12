package install

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// chunk stays under the 8 MB hc exec takes on stdin.
const chunk = 7 << 20

// Runner runs a command on a machine through hc; tests replace it.
type Runner func(ctx context.Context, machine string, stdin io.Reader, argv ...string) (string, error)

// HC runs argv on machine with `hc exec`.
func HC(ctx context.Context, machine string, stdin io.Reader, argv ...string) (string, error) {
	args := []string{"exec", "--on", machine, "--timeout", "600"}
	if stdin != nil {
		args = append(args, "-i")
	}
	cmd := exec.CommandContext(ctx, "hc", append(append(args, "--"), argv...)...)
	cmd.Stdin = stdin
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("on %s: %s: %w: %s", machine, strings.Join(argv, " "), err, strings.TrimSpace(errb.String()+out.String()))
	}
	return out.String(), nil
}

// platform maps `uname -sm` to Go's names.
func platform(uname string) (string, string, error) {
	f := strings.Fields(uname)
	if len(f) != 2 {
		return "", "", fmt.Errorf("unexpected uname output %q", uname)
	}
	var goos, goarch string
	switch f[0] {
	case "Darwin":
		goos = "darwin"
	case "Linux":
		goos = "linux"
	default:
		return "", "", fmt.Errorf("%s is not supported", f[0])
	}
	switch f[1] {
	case "arm64", "aarch64":
		goarch = "arm64"
	case "x86_64", "amd64":
		goarch = "amd64"
	default:
		return "", "", fmt.Errorf("%s is not supported", f[1])
	}
	return goos, goarch, nil
}

// ArchiveName is the release archive for a platform.
func ArchiveName(version, goos, goarch string) string {
	return fmt.Sprintf("herdr-tools-%s-%s-%s.tar.gz", version, goos, goarch)
}

// parseSums reads a SHA256SUMS file: "<hex>  <name>" per line, to name -> hex.
func parseSums(text []byte) map[string]string {
	sums := map[string]string{}
	for line := range strings.Lines(string(text)) {
		fields := strings.Fields(line)
		if len(fields) == 2 {
			sums[strings.TrimPrefix(fields[1], "*")] = fields[0]
		}
	}
	return sums
}

// InstallOn installs the CLIs of the release in use on another machine: it
// brings the archive for that machine's platform from the source the release
// came from, checks it against the SHA256SUMS this release was checked
// against, sends it there, checks it again, unpacks it and runs its
// herdr-tools install. An https source is recorded there too, for its LSP packages.
//
// Other computers may use the machine with other releases: this one goes in
// beside theirs, a newer one stays in use there (install -keep-newer), and a
// release the machine has already is not sent again. Each install sends into
// a folder of its own, removed however it ends.
func InstallOn(ctx context.Context, run Runner, machine string, p Paths, st State, out io.Writer) error {
	if st.Version == "" || st.Source == "" {
		return fmt.Errorf("install herdr-tools here first")
	}
	uname, err := run(ctx, machine, nil, "uname", "-sm")
	if err != nil {
		return err
	}
	goos, goarch, err := platform(strings.TrimSpace(uname))
	if err != nil {
		return fmt.Errorf("%s: %w", machine, err)
	}
	name := ArchiveName(st.Version, goos, goarch)
	sumsFile, err := os.ReadFile(filepath.Join(p.Current(), SumsFile))
	if err != nil {
		return fmt.Errorf("the release in use has no %s to check other machines' archives with: install it again: %w", SumsFile, err)
	}
	want, ok := parseSums(sumsFile)[name]
	if !ok {
		return fmt.Errorf("herdr-tools %s has no archive for %s/%s", st.Version, goos, goarch)
	}
	// The mods of every copy here may ask at once: one sends, the others then find it there.
	unlock, err := machineLock(p, machine)
	if err != nil {
		return err
	}
	defer unlock()
	have, err := run(ctx, machine, nil, "sh", "-c", hasRelease, st.Version, want)
	if err != nil {
		return err
	}
	if strings.TrimSpace(have) == "yes" {
		_, _ = fmt.Fprintf(out, "herdr-tools %s is on %s already\n", st.Version, machine)
		return nil
	}
	tmp, err := newRunDir(p)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	local, err := fetch(ctx, st.Source, name, tmp)
	if err != nil {
		return err
	}
	if got, err := fileSHA256(local); err != nil || got != want {
		return fmt.Errorf("%s does not match %s", name, SumsFile)
	}
	f, err := os.Open(local)
	if err != nil {
		return err
	}
	defer f.Close()
	source := ""
	if strings.HasPrefix(st.Source, "https://") {
		source = st.Source
	}

	dir, remove, err := uploadDir(ctx, run, machine)
	if err != nil {
		return err
	}
	// The install script removes the folder when it ends; this removes it
	// when the script never started (a send failed, or hc did).
	defer remove()
	if err := sendFile(ctx, run, machine, f, dir, name); err != nil {
		return err
	}
	top := strings.TrimSuffix(name, ".tar.gz")
	res, err := run(ctx, machine, bytes.NewReader(sumsFile), "sh", "-c", installUpload, name, want, top, source, dir)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprint(out, res)
	return nil
}

// machineLock is this computer's lock for sending to machine: the mods of
// every copy here may ask at once.
func machineLock(p Paths, machine string) (func(), error) {
	return lockFile(filepath.Join(filepath.Dir(p.Data), ".herdr-tools-on-"+lockName(machine)+".lock"))
}

// sendFile sends f to dir/name on machine in pieces hc exec takes on stdin.
func sendFile(ctx context.Context, run Runner, machine string, f io.Reader, dir, name string) error {
	buf := make([]byte, chunk)
	for {
		n, err := io.ReadFull(f, buf)
		if n > 0 {
			if _, rerr := run(ctx, machine, bytes.NewReader(buf[:n]), "sh", "-c", `cat >> "$0/$1"`, dir, name); rerr != nil {
				return rerr
			}
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// uploadDir makes a folder of its own on machine for files sent there
// (newUploadDir) and returns it with what removes it.
func uploadDir(ctx context.Context, run Runner, machine string) (string, func(), error) {
	made, err := run(ctx, machine, nil, "sh", "-c", newUploadDir)
	if err != nil {
		return "", nil, err
	}
	dir := strings.TrimSpace(made)
	if !strings.HasPrefix(dir, "/") || strings.ContainsAny(dir, "\n") {
		return "", nil, fmt.Errorf("%s: mktemp printed %q", machine, made)
	}
	return dir, func() { _, _ = run(context.WithoutCancel(ctx), machine, nil, "rm", "-rf", dir) }, nil
}

// ArchiveFile in a release folder on another machine: the SHA-256 of the
// archive it came from. A release rebuilt under the same version (a
// development build) has another, and is sent again.
const ArchiveFile = ".archive-sha256"

// hasRelease prints yes when the machine has release $0 from the archive with
// SHA-256 $1, all its CLIs there too (a folder half removed is sent again), and
// marks it used: pruning there keeps it.
const hasRelease = `d="${XDG_DATA_HOME:-$HOME/.local/share}/herdr-tools/versions/$0"
for c in ` + releaseCLIs + `; do [ -x "$d/bin/$c" ] || { echo no; exit 0; }; done
if [ -f "$d/release.json" ] && [ "$(cat "$d/` + ArchiveFile + `" 2>/dev/null)" = "$1" ]; then touch "$d/` + UsedFile + `" 2>/dev/null; echo yes; else echo no; fi`

// newUploadDir makes this install's own folder for the archive and prints
// it, after removing the folders of installs that were killed a day ago or
// more (hc's timeout, a lost connection) before they could remove theirs.
// They are all in a folder that holds nothing else.
const newUploadDir = `set -e
uploads="$HOME/.cache/herdr-tools/uploads"
mkdir -p "$uploads"
find "$uploads" -mindepth 1 -maxdepth 1 -mmin +1440 -exec rm -rf {} + 2>/dev/null || true
staging="${XDG_DATA_HOME:-$HOME/.local/share}/herdr-tools/staging"
[ ! -d "$staging" ] || find "$staging" -maxdepth 1 -name 'unpack-*' -mmin +1440 -exec rm -rf {} + 2>/dev/null || true
mktemp -d "$uploads/XXXXXX"`

// installUpload checks archive $0 in folder $4 against SHA-256 $1, unpacks
// it and installs its release (folder $2 in it) beside the machine's others,
// which records $1 in it; $3 is an https source to record, or empty. stdin is
// the SHA256SUMS the archive was checked with, kept in the release as any
// install keeps it: that machine can then install it on others. The
// folders go away when the script ends; newUploadDir removes those of a
// killed one.
const installUpload = `set -e
d=$4 x=
trap 'rm -rf "$x" "$d"' EXIT
cd "$d"
if command -v sha256sum >/dev/null 2>&1; then got=$(sha256sum "$0" | cut -d' ' -f1); else got=$(shasum -a 256 "$0" | cut -d' ' -f1); fi
[ "$got" = "$1" ] || { echo "$0: SHA-256 is $got, want $1" >&2; exit 1; }
data="${XDG_DATA_HOME:-$HOME/.local/share}/herdr-tools"
mkdir -p "$data/staging"
x=$(mktemp -d "$data/staging/unpack-XXXXXX")
tar -xzf "$0" -C "$x"
cat > "$x/$2/` + SumsFile + `"
if [ -n "$3" ]; then "$x/$2/bin/herdr-tools" install -keep-newer -archive-sha256 "$1" -from "$x/$2" -source "$3"; else "$x/$2/bin/herdr-tools" install -keep-newer -archive-sha256 "$1" -from "$x/$2"; fi`

// releaseCLI runs the machine's release $0 ("current": the one in use there)
// with the arguments after $1 ($1: the machine's name, for the message when
// that release is not there).
const releaseCLI = `f="${XDG_DATA_HOME:-$HOME/.local/share}/herdr-tools/$0/bin/herdr-tools"
if [ ! -x "$f" ]; then
  if [ "$0" = current ]; then echo "herdr-tools is not installed on this machine" >&2; else echo "herdr-tools ${0#versions/} is not on this machine: run herdr-tools install -on $1 first" >&2; fi
  exit 97
fi
shift
exec "$f" "$@"`

// releaseMissing is releaseCLI's exit code for a release the machine does not have.
const releaseMissing = 97

// ThereArgv is the hc command that runs herdr-tools args on machine: with
// release version (the one in use here, which the mods run there), or with
// the release in use there when version is "" (any release uninstalls).
func ThereArgv(machine, version string, args ...string) []string {
	release := "current"
	if version != "" {
		release = "versions/" + version
	}
	return append([]string{"exec", "--on", machine, "--timeout", "600", "--", "sh", "-c", releaseCLI, release, machine}, args...)
}

// lockName keeps a machine's name to characters safe in a file name, in
// lower case (macOS's file system ignores case); a name that had others gets a
// hash of itself, so "a b" and "a_b", "Box" and "box" stay apart.
func lockName(machine string) string {
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 'a' - 'A'
		}
		return '_'
	}, machine)
	if safe == machine {
		return safe
	}
	sum := sha256.Sum256([]byte(machine))
	return safe + "-" + hex.EncodeToString(sum[:4])
}
