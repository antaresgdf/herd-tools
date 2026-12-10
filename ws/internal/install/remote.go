package install

import (
	"bufio"
	"bytes"
	"context"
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

// readSums reads a SHA256SUMS file: "<hex>  <name>" per line.
func readSums(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sums := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 {
			sums[strings.TrimPrefix(fields[1], "*")] = fields[0]
		}
	}
	return sums, sc.Err()
}

// InstallOn installs the CLIs of the release (version) from a dist folder on
// another machine: it sends the archive for that machine's platform, checks it
// there, unpacks it and runs its herdr-tools install --bin-only.
func InstallOn(ctx context.Context, run Runner, machine, dist, version string, out io.Writer) error {
	if strings.HasPrefix(dist, "http://") || strings.HasPrefix(dist, "https://") {
		return fmt.Errorf("installing on a machine needs a dist folder here, not %s", dist)
	}
	uname, err := run(ctx, machine, nil, "uname", "-sm")
	if err != nil {
		return err
	}
	goos, goarch, err := platform(strings.TrimSpace(uname))
	if err != nil {
		return fmt.Errorf("%s: %w", machine, err)
	}
	name := ArchiveName(version, goos, goarch)
	sums, err := readSums(filepath.Join(dist, "SHA256SUMS"))
	if err != nil {
		return err
	}
	want, ok := sums[name]
	if !ok {
		return fmt.Errorf("%s has no %s", dist, name)
	}
	local := filepath.Join(dist, name)
	if got, err := fileSHA256(local); err != nil || got != want {
		return fmt.Errorf("%s does not match SHA256SUMS", local)
	}
	f, err := os.Open(local)
	if err != nil {
		return err
	}
	defer f.Close()

	// The machine's own shell expands $HOME there.
	const dir = `"$HOME/.cache/herdr-tools-install"`
	if _, err := run(ctx, machine, nil, "sh", "-c", "rm -rf "+dir+" && mkdir -p "+dir); err != nil {
		return err
	}
	buf := make([]byte, chunk)
	for {
		n, err := io.ReadFull(f, buf)
		if n > 0 {
			if _, rerr := run(ctx, machine, bytes.NewReader(buf[:n]), "sh", "-c", `cat >> "$HOME/.cache/herdr-tools-install/$0"`, name); rerr != nil {
				return rerr
			}
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			break
		}
		if err != nil {
			return err
		}
	}
	script := `set -e
d="$HOME/.cache/herdr-tools-install"
cd "$d"
if command -v sha256sum >/dev/null 2>&1; then got=$(sha256sum "$0" | cut -d' ' -f1); else got=$(shasum -a 256 "$0" | cut -d' ' -f1); fi
[ "$got" = "$1" ] || { echo "$0: SHA-256 is $got, want $1" >&2; exit 1; }
data="${XDG_DATA_HOME:-$HOME/.local/share}/herdr-tools"
mkdir -p "$data/staging"
x=$(mktemp -d "$data/staging/unpack-XXXXXX")
tar -xzf "$0" -C "$x"
"$x/$2/bin/herdr-tools" install --bin-only --from "$x/$2"
rm -rf "$x" "$d"`
	top := strings.TrimSuffix(name, ".tar.gz")
	res, err := run(ctx, machine, nil, "sh", "-c", script, name, want, top)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprint(out, res)
	return nil
}
