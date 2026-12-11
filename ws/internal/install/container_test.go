package install

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestInstallOnALinuxContainer installs a release on a Linux container the
// way herdr-tools install -on does on a machine of hc machine ls, with docker
// exec in place of hc exec, then runs the CLIs, the LSP packages and the mods'
// command (shared/tools.js) there. It needs docker and a dist folder with
// Linux archives: HERDR_TOOLS_DIST=$PWD/dist go test -run Container ./internal/install
func TestInstallOnALinuxContainer(t *testing.T) {
	dist := os.Getenv("HERDR_TOOLS_DIST")
	if dist == "" {
		t.Skip("set HERDR_TOOLS_DIST to a dist folder with Linux archives")
	}
	version := strings.TrimSpace(readFileT(t, dist+"/../VERSION"))
	for _, platform := range []string{"linux/arm64", "linux/amd64"} {
		t.Run(platform, func(t *testing.T) { containerRun(t, dist, version, platform) })
	}
}

func readFileT(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func containerRun(t *testing.T, dist, version, platform string) {
	ctx := context.Background()
	var stderr bytes.Buffer
	// --init: an init reaps exited processes, as on a real machine, so the daemon is seen gone.
	starter := exec.CommandContext(ctx, "docker", "run", "-d", "--rm", "--init", "--platform", platform,
		"-v", dist+":/dist:ro", "debian:stable-slim", "sleep", "1800")
	starter.Stderr = &stderr
	out, err := starter.Output()
	if err != nil {
		t.Skipf("cannot start a %s container: %v %s", platform, err, stderr.String())
	}
	lines := strings.Fields(string(out)) // docker may print warnings before the id
	id := lines[len(lines)-1]
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", id).Run() })

	run := func(ctx context.Context, _ string, stdin io.Reader, argv ...string) (string, error) {
		args := []string{"exec"}
		if stdin != nil {
			args = append(args, "-i")
		}
		cmd := exec.CommandContext(ctx, "docker", append(append(args, id), argv...)...)
		cmd.Stdin = stdin
		var o, e bytes.Buffer
		cmd.Stdout, cmd.Stderr = &o, &e
		if err := cmd.Run(); err != nil {
			return o.String(), fmt.Errorf("%s: %w: %s%s", strings.Join(argv, " "), err, e.String(), o.String())
		}
		return o.String(), nil
	}
	sh := func(script string) string {
		t.Helper()
		got, err := run(ctx, "", nil, "sh", "-c", script)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	// The remote install, as herdr-tools install -on runs it: this computer's
	// release in use, checked against SHA256SUMS, from the dist folder.
	here := testPaths(t)
	if err := os.MkdirAll(here.Current(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(here.Current(), SumsFile), []byte(readFileT(t, filepath.Join(dist, SumsFile))), 0o644); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	if err := InstallOn(ctx, run, "container", here, State{Version: version, Source: dist}, &log); err != nil {
		t.Fatalf("install on %s: %v\n%s", platform, err, log.String())
	}
	if got := sh(`$HOME/.local/bin/ws version -json`); !strings.Contains(got, `"version": "`+version+`"`) {
		t.Fatalf("ws on %s: %s", platform, got)
	}
	// git is the system's on Linux, and this image has none: every other check must pass.
	got, _ := run(ctx, "", nil, "sh", "-c", `$HOME/.local/bin/herdr-tools doctor`)
	for _, line := range strings.Split(got, "\n") {
		if strings.HasPrefix(line, "FAIL") && !strings.HasPrefix(line, "FAIL git ") {
			t.Fatalf("doctor on %s:\n%s", platform, got)
		}
	}
	// The login shell (dash reads ~/.profile) has ~/.local/bin now.
	if got := sh(`sh -lc 'echo "$PATH"'`); !strings.Contains(got, "/.local/bin") {
		t.Fatalf("login PATH on %s: %q", platform, got)
	}

	// The mods' command, under Debian's /bin/sh (dash): a missing CLI is 127, an installed one runs.
	tools := readFileT(t, "../../../shared/tools.js")
	start := strings.Index(tools, "export const SCRIPT = `") + len("export const SCRIPT = `")
	script := tools[start : start+strings.Index(tools[start:], "`;")]
	script = strings.ReplaceAll(strings.ReplaceAll(script, `\${`, "${"), "${NOT_FOUND}", "127")
	if got, err := run(ctx, "", nil, "sh", "-c", script, "ws", "version", "-json"); err != nil || !strings.Contains(got, version) {
		t.Fatalf("the mods' command on %s: %q %v", platform, got, err)
	}
	if _, err := run(ctx, "", nil, "sh", "-c", script, "nope"); err == nil || !strings.Contains(err.Error(), "exit status 127") {
		t.Fatalf("a missing CLI on %s: %v", platform, err)
	}
	if got := sh(`cd /tmp && echo needle > f.txt && $HOME/.local/share/herdr-tools/current/bin/rg -l needle`); !strings.Contains(got, "f.txt") {
		t.Fatalf("rg on %s: %q", platform, got)
	}

	// The Linux LSP packages: Node, the daemon on it, the native TypeScript and an npm server.
	sh(`d=$(ls -d $HOME/.local/share/herdr-tools/versions/*) && $HOME/.local/bin/herdr-tools install -from "$d" -source /dist`)
	sh(`$HOME/.local/bin/herdr-tools lsp install typescript bash-language-server`)
	if got := sh(`$HOME/.local/bin/herdr-tools lsp ensure`); !strings.Contains(got, `"port"`) {
		t.Fatalf("lsp ensure on %s: %q", platform, got)
	}
	if got := sh(`$HOME/.local/share/herdr-tools/lsp/typescript-*/tsc --version`); !strings.Contains(got, "Version 7") {
		t.Fatalf("native tsc on %s: %q", platform, got)
	}
	if got := sh(`cd $HOME/.local/share/herdr-tools/lsp/node-* && LD_LIBRARY_PATH=$PWD/lib ./bin/node ../bash-language-server-*/node_modules/.bin/bash-language-server --version`); strings.TrimSpace(got) == "" {
		t.Fatalf("bash-language-server on %s printed nothing", platform)
	}
	sh(`$HOME/.local/bin/herdr-tools lsp stop`)
}
