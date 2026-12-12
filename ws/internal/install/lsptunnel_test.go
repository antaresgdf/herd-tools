package install

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeHere answers hc and ssh like this computer with hc's ssh connections
// in sockets; good is the one that reaches the machine. running says whether
// the daemon runs there.
type fakeHere struct {
	running   bool
	notReady  bool // lsp connect exits 3: no Node there
	starts    int
	good      string
	forwards  []string // "socket spec" of -O forward
	cancels   []string
	startsRun func()
	port      int
}

func (f *fakeHere) run(_ context.Context, program string, args ...string) (string, int, error) {
	joined := strings.Join(args, " ")
	switch {
	case program == "hc" && args[0] == "exec" && strings.HasSuffix(joined, " lsp connect"):
		if f.notReady {
			return "", NotInstalledCode, nil
		}
		if f.running {
			return fmt.Sprintf(`{"running":true,"port":%d,"token":"tok"}`, f.port), 0, nil
		}
		return `{"running":false}`, 0, nil
	case program == "hc" && joined == "machine ls --json":
		return `{"machines":[{"name":"vps","via":false},{"name":"fly","via":true}]}`, 0, nil
	case program == "hc" && args[0] == "run":
		f.starts++
		if f.startsRun != nil {
			f.startsRun()
		}
		return "", 0, nil
	case program == "ssh" && args[2] == "-O" && args[3] == "forward":
		f.forwards = append(f.forwards, args[1]+" "+args[5])
		return "", 0, nil
	case program == "ssh" && args[2] == "-O" && args[3] == "cancel":
		f.cancels = append(f.cancels, args[1]+" "+args[5])
		return "", 0, nil
	}
	return "", 1, fmt.Errorf("unexpected %s %s", program, joined)
}

// probe answers through the last forward on the good socket.
func (f *fakeHere) probe(port int, token string) error {
	for i := len(f.forwards) - 1; i >= 0; i-- {
		sock, spec, _ := strings.Cut(f.forwards[i], " ")
		if strings.HasPrefix(spec, fmt.Sprintf("127.0.0.1:%d:", port)) {
			cancelled := false
			for _, c := range f.cancels {
				cancelled = cancelled || c == f.forwards[i]
			}
			if sock == f.good && !cancelled && token == "tok" && strings.HasSuffix(spec, fmt.Sprintf(":%d", f.port)) {
				return nil
			}
			return errors.New("refused")
		}
	}
	return errors.New("nothing listens")
}

func quickWaits(t *testing.T) {
	w, e := remoteWait, pollEvery
	remoteWait, pollEvery = 200*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { remoteWait, pollEvery = w, e })
}

func TestRemoteLSPStartsTheDaemonThereAndForwardsOnTheMachinesConnection(t *testing.T) {
	quickWaits(t)
	p := testPaths(t)
	f := &fakeHere{good: "/s/ssh-vps", port: 4711}
	f.startsRun = func() { f.running = true }
	sockets := []string{"/s/ssh-box", "/s/ssh-vps"}
	info, err := RemoteLSP(context.Background(), f.run, f.probe, p, sockets, "1.2.3", "vps")
	if err != nil {
		t.Fatal(err)
	}
	if f.starts != 1 || info.Token != "tok" || info.Port == 0 {
		t.Fatalf("starts %d info %+v", f.starts, info)
	}
	want := fmt.Sprintf("127.0.0.1:%d:127.0.0.1:4711", info.Port)
	if strings.Join(f.forwards, ",") != "/s/ssh-box "+want+",/s/ssh-vps "+want {
		t.Fatalf("forwards %v", f.forwards)
	}
	if strings.Join(f.cancels, ",") != "/s/ssh-box "+want {
		t.Fatalf("another machine's connection keeps no forward: %v", f.cancels)
	}
	// Up already: reused, nothing started or forwarded again.
	again, err := RemoteLSP(context.Background(), f.run, f.probe, p, sockets, "1.2.3", "vps")
	if err != nil || again != info || f.starts != 1 || len(f.forwards) != 2 {
		t.Fatalf("%+v %v starts %d forwards %d", again, err, f.starts, len(f.forwards))
	}
	// The daemon there restarted on another port: the old forward goes, a new one comes.
	f.port = 5000
	moved, err := RemoteLSP(context.Background(), f.run, f.probe, p, sockets, "1.2.3", "vps")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(f.cancels, ","), "/s/ssh-vps "+want) {
		t.Fatalf("the old forward is cancelled: %v", f.cancels)
	}
	if !strings.HasSuffix(f.forwards[len(f.forwards)-1], fmt.Sprintf("127.0.0.1:%d:127.0.0.1:5000", moved.Port)) {
		t.Fatalf("forwards %v", f.forwards)
	}
}

func TestRemoteLSPSaysWhatIsMissing(t *testing.T) {
	quickWaits(t)
	p := testPaths(t)
	_, err := RemoteLSP(context.Background(), (&fakeHere{notReady: true}).run, (&fakeHere{}).probe, p, []string{"/s/ssh-vps"}, "1.2.3", "vps")
	if !errors.Is(err, ErrNotInstalled) || !strings.Contains(err.Error(), "on vps") {
		t.Fatalf("no Node there: %v", err)
	}
	f := &fakeHere{running: true, port: 1}
	if _, err := RemoteLSP(context.Background(), f.run, f.probe, p, []string{"/s/ssh-vps"}, "1.2.3", "fly"); !errors.Is(err, ErrNoSSH) || !strings.Contains(err.Error(), "--via") {
		t.Fatalf("a --via machine: %v", err)
	}
	if _, err := RemoteLSP(context.Background(), f.run, f.probe, p, nil, "1.2.3", "fly"); !errors.Is(err, ErrNoSSH) {
		t.Fatalf("a --via machine with no ssh connection at all is refused for good: %v", err)
	}
	if _, err := RemoteLSP(context.Background(), f.run, f.probe, p, nil, "1.2.3", "vps"); err == nil || errors.Is(err, ErrNoSSH) || !strings.Contains(err.Error(), "yet") {
		t.Fatalf("no ssh connection here yet is worth asking again: %v", err)
	}
	if f.starts != 0 {
		t.Fatal("no daemon is started where it could not be reached")
	}
	f = &fakeHere{running: true, port: 1, good: "/s/elsewhere"}
	if _, err := RemoteLSP(context.Background(), f.run, f.probe, p, []string{"/s/ssh-box"}, "1.2.3", "vps"); err == nil || !strings.Contains(err.Error(), "none of hc's ssh connections") {
		t.Fatalf("no connection reaches it: %v", err)
	}
	if len(f.cancels) != 1 {
		t.Fatalf("the tried forward is cancelled: %v", f.cancels)
	}
	if _, err := RemoteLSP(context.Background(), (&fakeHere{}).run, (&fakeHere{}).probe, p, []string{"/s/ssh-vps"}, "1.2.3", "vps"); err == nil || !strings.Contains(err.Error(), "did not start on vps") {
		t.Fatalf("a daemon that does not start: %v", err)
	}
}

func TestHcsOwnExitThreeIsNotAMissingNode(t *testing.T) {
	quickWaits(t)
	p := testPaths(t)
	run := func(_ context.Context, program string, args ...string) (string, int, error) {
		return `{"error":{"kind":"not_found","message":"no machine vps"}}`, 3, nil
	}
	_, err := RemoteLSP(context.Background(), run, func(int, string) error { return nil }, p, []string{"/s/ssh-vps"}, "1.2.3", "vps")
	if err == nil || errors.Is(err, ErrNotInstalled) || !strings.Contains(err.Error(), "no machine vps") {
		t.Fatalf("hc's not_found is an error of its own: %v", err)
	}
}

func TestAReleaseGoneFromTheMachineIsSaidSo(t *testing.T) {
	quickWaits(t)
	p := testPaths(t)
	run := func(_ context.Context, program string, args ...string) (string, int, error) {
		if program == "hc" && strings.Join(args, " ") == "machine ls --json" {
			return `{"machines":[{"name":"vps","via":false}]}`, 0, nil
		}
		return "herdr-tools 1.2.3 is not on this machine", releaseMissing, nil
	}
	_, err := RemoteLSP(context.Background(), run, func(int, string) error { return nil }, p, []string{"/s/ssh-vps"}, "1.2.3", "vps")
	if !errors.Is(err, ErrReleaseGone) {
		t.Fatalf("want ErrReleaseGone: %v", err)
	}
}

func TestEachReleaseKeepsItsOwnDaemonTerminal(t *testing.T) {
	if a, b := daemonName("0.9.0"), daemonName("0.9.1"); a == b || a != "herdr-lspd-0-9-0" {
		t.Fatalf("%q %q", a, b)
	}
	long1, long2 := daemonName("1.0.0-"+strings.Repeat("a", 30)+"1"), daemonName("1.0.0-"+strings.Repeat("a", 30)+"2")
	if len(long1) != 32 || long1 == long2 {
		t.Fatalf("long versions get names of their own, within 32: %q %q", long1, long2)
	}
}

func TestPinRunsTheReleaseTheExecutableIsIn(t *testing.T) {
	p := testPaths(t)
	bin := filepath.Join(p.version("1.2.3"), "bin")
	write(t, filepath.Join(bin, "herdr-tools"), "#!/bin/sh\n", 0o755)
	link := filepath.Join(t.TempDir(), "herdr-tools")
	if err := os.Symlink(filepath.Join(bin, "herdr-tools"), link); err != nil {
		t.Fatal(err)
	}
	p.Pin(link)
	if want, _ := filepath.EvalSymlinks(p.version("1.2.3")); p.Running != want || p.InUse() != want {
		t.Fatalf("running %q", p.Running)
	}
	q := testPaths(t)
	q.Pin(filepath.Join(t.TempDir(), "herdr-tools")) // a build outside the data folder
	if q.Running != "" || q.InUse() != q.Current() {
		t.Fatalf("running %q", q.Running)
	}
}

func TestProbeIDMatchesTheDaemonByItsTokenHash(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("no token goes out: %q", r.URL.RawQuery)
		}
		_, _ = fmt.Fprintf(w, `{"id":%q}`, TokenID("secret"))
	}))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	if err := ProbeID(port, "secret"); err != nil {
		t.Fatal(err)
	}
	if err := ProbeID(port, "another"); err == nil {
		t.Fatal("another daemon must not match")
	}
}
