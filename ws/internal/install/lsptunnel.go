package install

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Language servers on another machine. The code mod's daemon (lspd) runs
// there and the mod reaches it through a port forwarded from here:
//
//   - a process hc exec starts ends with it, so the daemon runs in a terminal
//     of hc there (hc run --on M --bg … lsp serve), with the release in use
//     here (the one the mods run there);
//   - hc has no port forwarding of its own, but it reaches a machine through
//     an ssh connection it keeps open (a ControlMaster socket in its state
//     folder): ssh -S SOCKET -O forward adds 127.0.0.1:LOCAL → the daemon's
//     port to that connection, with no sign-in of its own. Which socket is the
//     machine's shows by asking /id through the forward: the daemon answers a
//     SHA-256 prefix of its token, so the token goes to no other machine. A machine reached
//     with --via has no socket, and no language servers.
//
// RemoteLSP gives the mod the local port and the daemon's token, reusing a
// daemon and a forward that are up.

// Cmd runs a program here and gives its output and exit code; tests replace it.
type Cmd func(ctx context.Context, program string, args ...string) (out string, code int, err error)

// HCCmd runs hc here with args.
type HCCmd func(ctx context.Context, args ...string) (out string, code int, err error)

// Prober tells whether the daemon with this token answers at a local port (ProbeID); nil: it does.
type Prober func(port int, token string) error

// ErrNoSSH: the machine is reached with a command (--via) or hc keeps no ssh
// connection here: nothing to forward a port on, so no language servers. Asking
// again does not help: the mod stops asking (herdr-tools exit code NoSSHCode).
var ErrNoSSH = errors.New("no ssh connection of hc to forward a port on")

// NoSSHCode is herdr-tools' exit code for ErrNoSSH.
const NoSSHCode = 5

// ErrReleaseGone: the release in use here is not on the machine (pruned, or
// the machine rebuilt). The mod installs it there again (exit code ReleaseGoneCode).
var ErrReleaseGone = errors.New("the release in use here is not on the machine")

// ReleaseGoneCode is herdr-tools' exit code for ErrReleaseGone.
const ReleaseGoneCode = 6

// RemoteLSPInfo is what the mod connects to: ws://127.0.0.1:Port/?token=Token.
type RemoteLSPInfo struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
}

// daemonName is the name of a release's daemon terminal on the machine: hc
// takes 1-32 of a-z 0-9 - _, and each release keeps its own daemon there.
func daemonName(version string) string {
	name := "herdr-lspd-" + strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 'a' - 'A'
		}
		return '-'
	}, version)
	if len(name) > 32 {
		// Two long versions alike at the start still get names of their own.
		sum := sha256.Sum256([]byte(version))
		name = name[:23] + "-" + hex.EncodeToString(sum[:4])
	}
	return name
}

// remoteWait is how long the daemon gets to come up.
var remoteWait = 15 * time.Second

// pollEvery is the pause between looks while it comes up.
var pollEvery = 300 * time.Millisecond

type daemonAnswer struct {
	Running bool   `json:"running"`
	Port    int    `json:"port"`
	Token   string `json:"token"`
}

// forwardState is what this computer remembers of a machine's forward.
type forwardState struct {
	Local  int    `json:"local"`  // the port here
	Remote int    `json:"remote"` // the daemon's port there
	Socket string `json:"socket"` // hc's ssh connection socket the forward rides on
}

// RemoteLSP makes sure the daemon runs on machine and a forward reaches it,
// and returns where to connect. sockets are hc's ssh connection sockets (HCSockets).
func RemoteLSP(ctx context.Context, run Cmd, probe Prober, p Paths, sockets []string, version, machine string) (RemoteLSPInfo, error) {
	hc := func(ctx context.Context, args ...string) (string, int, error) { return run(ctx, "hc", args...) }
	// Before anything starts there: a machine without an ssh connection gets no daemon it could not use.
	if err := sshReached(ctx, hc, sockets, machine); err != nil {
		return RemoteLSPInfo{}, err
	}
	daemon, err := remoteDaemon(ctx, hc, version, machine)
	if err != nil {
		return RemoteLSPInfo{}, err
	}
	local, err := remoteForward(ctx, run, probe, p, sockets, machine, daemon)
	if err != nil {
		return RemoteLSPInfo{}, err
	}
	return RemoteLSPInfo{Port: local, Token: daemon.Token}, nil
}

// remoteDaemon asks the machine for its daemon, and starts one in a terminal of hc there when none runs.
func remoteDaemon(ctx context.Context, hc HCCmd, version, machine string) (daemonAnswer, error) {
	ask := func() (daemonAnswer, error) {
		out, code, err := hc(ctx, ThereArgv(machine, version, "lsp", "connect")...)
		if err != nil {
			return daemonAnswer{}, err
		}
		if code == releaseMissing {
			return daemonAnswer{}, fmt.Errorf("%w: %s (herdr-tools install -on %s)", ErrReleaseGone, machine, machine)
		}
		// hc's own failures (an unknown machine) print {"error":{"kind":…}} and may exit 3 too.
		if code == NotInstalledCode && !strings.Contains(out, `"kind":`) {
			return daemonAnswer{}, fmt.Errorf("%w on %s: install the language servers there", ErrNotInstalled, machine)
		}
		if code != 0 {
			return daemonAnswer{}, fmt.Errorf("herdr-tools lsp connect on %s: exit code %d: %s", machine, code, strings.TrimSpace(out))
		}
		var a daemonAnswer
		if err := json.Unmarshal([]byte(out), &a); err != nil {
			return daemonAnswer{}, fmt.Errorf("herdr-tools lsp connect on %s printed %q", machine, strings.TrimSpace(out))
		}
		return a, nil
	}
	a, err := ask()
	if err != nil || a.Running {
		return a, err
	}
	// Another computer may start it at the same moment: its name is taken
	// then, and the daemon it starts is the one asked for below.
	run := append([]string{"run", "--on", machine, "--bg", "--name", daemonName(version), "--no-parent", "--no-notify", "--rm", "--"},
		ThereArgv(machine, version, "lsp", "serve")[6:]...)
	started, code, err := hc(ctx, run...)
	if err == nil && code != 0 {
		started = strings.TrimSpace(started) // said when no daemon comes; a taken name means another start, looked for below
	} else {
		started = ""
	}
	deadline := time.Now().Add(remoteWait)
	for time.Now().Before(deadline) {
		if err := sleep(ctx, pollEvery); err != nil {
			return daemonAnswer{}, err
		}
		if a, err = ask(); err != nil || a.Running {
			return a, err
		}
	}
	why := ""
	if started != "" {
		why = " (hc run: " + started + ")"
	}
	return daemonAnswer{}, fmt.Errorf("the language-server daemon did not start on %s%s: see its log there, ~/.local/state/herdr-tools/lspd-%s.log", machine, why, version)
}

// remoteForward gives a local port that reaches the daemon on machine,
// reusing the forward of an earlier call while the daemon answers through it.
func remoteForward(ctx context.Context, run Cmd, probe Prober, p Paths, sockets []string, machine string, d daemonAnswer) (int, error) {
	dir := filepath.Join(p.State, "tunnels")
	unlock, err := lockFile(filepath.Join(dir, lockName(machine)+".lock"))
	if err != nil {
		return 0, err
	}
	defer unlock()
	statePath := filepath.Join(dir, lockName(machine)+".json")
	var old forwardState
	if data, err := os.ReadFile(statePath); err == nil {
		_ = json.Unmarshal(data, &old)
	}
	if old.Remote == d.Port && old.Local > 0 && probe(old.Local, d.Token) == nil {
		return old.Local, nil
	}
	if old.Socket != "" && old.Local > 0 {
		cancelForward(ctx, run, old)
	}
	local, err := freePort()
	if err != nil {
		return 0, err
	}
	for _, sock := range sockets {
		f := forwardState{Local: local, Remote: d.Port, Socket: sock}
		if _, code, err := run(ctx, "ssh", "-S", sock, "-O", "forward", "-L", f.spec(), "localhost"); err != nil || code != 0 {
			continue // a connection hc closed, or one that refuses
		}
		if probe(local, d.Token) == nil {
			data, _ := json.Marshal(f)
			if err := writeFileAtomic(statePath, data, 0o600); err != nil {
				return 0, err
			}
			return local, nil
		}
		cancelForward(ctx, run, f) // another machine's connection
	}
	return 0, fmt.Errorf("none of hc's ssh connections reaches the language-server daemon on %s: is it connected (hc machine ls)?", machine)
}

// sshReached refuses a machine hc reaches with a command (--via), and any
// machine while hc keeps no ssh connection here.
func sshReached(ctx context.Context, hc HCCmd, sockets []string, machine string) error {
	out, code, err := hc(ctx, "machine", "ls", "--json")
	if err != nil || code != 0 {
		return fmt.Errorf("hc machine ls: %v %s", err, strings.TrimSpace(out))
	}
	var ls struct {
		Machines []struct {
			Name string `json:"name"`
			Via  bool   `json:"via"`
		} `json:"machines"`
	}
	if err := json.Unmarshal([]byte(out), &ls); err != nil {
		return fmt.Errorf("hc machine ls printed %q", strings.TrimSpace(out))
	}
	for _, m := range ls.Machines {
		if m.Name == machine && m.Via {
			return fmt.Errorf("%w: %s is reached with a command (--via)", ErrNoSSH, machine)
		}
	}
	// No socket yet (hc reconnecting, Herdr starting) may pass: an error to retry, not ErrNoSSH.
	if len(sockets) == 0 {
		return fmt.Errorf("hc keeps no ssh connection here yet: language servers on %s need one", machine)
	}
	return nil
}

func (f forwardState) spec() string {
	return fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", f.Local, f.Remote)
}

func cancelForward(ctx context.Context, run Cmd, f forwardState) {
	// The host is not used with -O, but ssh wants a valid one.
	_, _, _ = run(ctx, "ssh", "-S", f.Socket, "-O", "cancel", "-L", f.spec(), "localhost")
}

// HCSockets are the ssh connection sockets hc keeps in its state folder:
// ${XDG_STATE_HOME:-~/.local/state}/herdr-core/<session>/ssh-*.
func HCSockets(home string) []string {
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	found, _ := filepath.Glob(filepath.Join(state, "herdr-core", "*", "ssh-*"))
	var out []string
	for _, f := range found {
		if info, err := os.Stat(f); err == nil && info.Mode()&os.ModeSocket != 0 {
			out = append(out, f)
		}
	}
	return out
}

// ProbeID is the Prober of the CLI: the daemon's /id, the SHA-256 prefix of
// its token, matched against the token's. The token itself goes to no port
// that may be another machine's.
func ProbeID(port int, token string) error {
	client := http.Client{Timeout: 3 * time.Second}
	res, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/id", port))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var got struct {
		ID string `json:"id"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&got) != nil {
		return fmt.Errorf("not a language-server daemon (HTTP %d)", res.StatusCode)
	}
	if got.ID != TokenID(token) {
		return fmt.Errorf("another daemon answers")
	}
	return nil
}

// TokenID is what a daemon's /id answers for its token.
func TokenID(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])[:16]
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
