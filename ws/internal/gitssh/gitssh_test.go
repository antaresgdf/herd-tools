package gitssh

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The test binary is ws for the git that TestGitFails... starts.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == Command {
		os.Exit(Run(context.Background(), os.Args[2:], 300*time.Millisecond, os.Stdin, os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

// fakeSSH puts an ssh with this body first in PATH; "$dir" in it is the folder returned.
func fakeSSH(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte("#!/bin/sh\ndir='"+dir+"'\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("GIT_SSH", "")
	t.Setenv("GIT_SSH_COMMAND", "")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "gitconfig"))
	return dir
}

const locked = `echo 'OpenSSH_9.2p1 Debian' >&2
echo 'debug1: Server accepts key: /home/me/.ssh/id_rsa RSA SHA256:abc agent' >&2
exec sleep 20
`

func runSSH(limit time.Duration) (int, string, string, time.Duration) {
	var out, errb bytes.Buffer
	start := time.Now()
	code := Run(context.Background(), []string{"git@host", "git-upload-pack 'x'"}, limit, strings.NewReader(""), &out, &errb)
	return code, out.String(), errb.String(), time.Since(start)
}

func TestAKeyItsAgentDoesNotUnlockEndsTheRun(t *testing.T) {
	fakeSSH(t, locked)
	code, _, stderr, took := runSSH(200 * time.Millisecond)
	if code != 255 || took > 5*time.Second {
		t.Fatalf("exit %d after %s", code, took)
	}
	if want := "the SSH key /home/me/.ssh/id_rsa was not unlocked within 200ms"; !strings.HasPrefix(stderr, want) {
		t.Fatalf("%q, want %q first", stderr, want)
	}
}

func TestARunThatSignedInTakesItsTimeAndPrintsWhatSSHDoes(t *testing.T) {
	dir := fakeSSH(t, `printf '%s\n' "$@" > "$dir/args"
echo 'debug1: Server accepts key: /home/me/.ssh/id_rsa RSA SHA256:abc agent' >&2
echo 'Authenticated to host ([10.0.0.1]:22) using "publickey".' >&2
sleep 0.6
echo data
printf 'debug1: Exit status 3\r\nremote: over quota\nTransferred: sent 1, received 2 bytes\nlast' >&2
exit 3
`)
	code, stdout, stderr, _ := runSSH(200 * time.Millisecond)
	if code != 3 || stdout != "data\n" || stderr != "remote: over quota\nlast" {
		t.Fatalf("exit %d, %q, %q", code, stdout, stderr)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if string(args) != "-v\n-o\nBatchMode=yes\ngit@host\ngit-upload-pack 'x'\n" {
		t.Fatalf("args: %q", args)
	}
}

func TestThePersonsOwnSSHCommandIsTheOneRun(t *testing.T) {
	dir := fakeSSH(t, `printf '%s ' "$@" >> "$dir/args"`)
	ask := func() string {
		_ = os.Remove(filepath.Join(dir, "args"))
		_, _, _, _ = runSSH(time.Second)
		args, _ := os.ReadFile(filepath.Join(dir, "args"))
		return string(args)
	}
	const rest = "-v -o BatchMode=yes git@host git-upload-pack 'x' "
	if err := os.WriteFile(filepath.Join(dir, "gitconfig"), []byte("[core]\n\tsshCommand = ssh -i '/a key'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ask(); got != "-i /a key "+rest {
		t.Fatalf("core.sshCommand: %q", got)
	}
	t.Setenv(given, "ssh -p 2222")
	if got := ask(); got != "-p 2222 "+rest {
		t.Fatalf("GIT_SSH_COMMAND comes first: %q", got)
	}
}

func TestOnlyUnattendedRunsAreGuarded(t *testing.T) {
	t.Setenv(Unattended, "")
	if env := Env(); env != nil {
		t.Fatalf("a person here may answer: %v", env)
	}
	t.Setenv(Unattended, "1")
	t.Setenv("GIT_SSH_COMMAND", "ssh -i k")
	env := strings.Join(Env(), "\n")
	if !strings.Contains(env, "GIT_ASKPASS=\n") || !strings.Contains(env, given+"=ssh -i k\n") || !strings.HasSuffix(env, "' "+Command) {
		t.Fatalf("%s", env)
	}
	// ws started by a hook of that git: not itself again as the person's own command.
	t.Setenv(given, "")
	if env := Env(); len(env) != 1 {
		t.Fatalf("%v", env)
	}
}

// git itself, with the environment ws gives it.
func TestGitFailsWithTheReasonWhenAKeyIsLocked(t *testing.T) {
	fakeSSH(t, locked)
	t.Setenv(Unattended, "1")
	os.Unsetenv(given)
	cmd := exec.Command("git", "ls-remote", "git@host:group/repo.git")
	cmd.Env = append(os.Environ(), Env()...)
	cmd.Dir = t.TempDir()
	start := time.Now()
	out, err := cmd.CombinedOutput()
	if err == nil || time.Since(start) > 10*time.Second {
		t.Fatalf("%v after %s", err, time.Since(start))
	}
	if !strings.HasPrefix(string(out), "the SSH key /home/me/.ssh/id_rsa was not unlocked within 300ms") {
		t.Fatalf("%q", out)
	}
}
