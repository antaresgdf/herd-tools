package unlock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The test binary is the askpass program of the ssh-add that Key starts.
func TestMain(m *testing.M) {
	if os.Getenv(AskpassEnv) != "" {
		os.Exit(Answer(os.Stdin, os.Stdout))
	}
	os.Exit(m.Run())
}

func sh(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return string(out)
}

// agent starts an ssh-agent of the test's own and makes a key with a passphrase.
func agent(t *testing.T, passphrase string) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "hta") // a socket's path must be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	cmd := exec.Command("ssh-agent", "-D", "-a", sock)
	if err := cmd.Start(); err != nil {
		t.Skip("no ssh-agent here: ", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	for i := 0; ; i++ {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		if i > 200 {
			t.Fatal("ssh-agent does not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Setenv("SSH_AUTH_SOCK", sock)
	key := filepath.Join(dir, "id")
	sh(t, "ssh-keygen", "-q", "-t", "ed25519", "-N", passphrase, "-C", "test key", "-f", key)
	return key
}

// stdin is a pipe with text in it, closed behind it.
func stdin(t *testing.T, text string) *os.File {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	_, _ = io.WriteString(w, text)
	_ = w.Close()
	return r
}

func TestThePassphraseOnStdinUnlocksTheKeyForTheAgent(t *testing.T) {
	const passphrase = `пароль "with" $signs \ and spaces`
	key := agent(t, passphrase)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, wrong := range []string{"not it\n", "\n", ""} {
		if err := Key(ctx, key, stdin(t, wrong)); err == nil || err.Error() != "the passphrase is wrong" {
			t.Fatalf("%q: %v", wrong, err)
		}
	}
	if err := Key(ctx, key+"-none", stdin(t, "x\n")); err == nil || !strings.Contains(err.Error(), "No such file") {
		t.Fatalf("a key that is not there: %v", err)
	}
	if err := Key(ctx, key, stdin(t, passphrase+"\n")); err != nil {
		t.Fatal(err)
	}
	if list := sh(t, "ssh-add", "-l"); !strings.Contains(list, "test key") {
		t.Fatalf("the agent has: %s", list)
	}
}

func dial(t *testing.T, o Offer, lines string) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", o.Port))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, lines); err != nil {
		t.Fatal(err)
	}
	return conn
}

func TestOnlyTheConnectionWithTheTokenIsHeardAndOnce(t *testing.T) {
	for _, fails := range []bool{false, true} {
		ln, offer, err := Listen()
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		done := make(chan error, 1)
		go func() {
			done <- Take(context.Background(), ln, offer.Token, 10*time.Second, func(_ context.Context, p []byte) error {
				got = append(got, string(p))
				if fails {
					return errors.New("the passphrase is wrong")
				}
				return nil
			})
		}()
		_ = dial(t, offer, "guess\nevil\n")
		_ = dial(t, offer, "\n\n").Close()
		conn := dial(t, offer, offer.Token+"\nsecret words\n")
		var reply Reply
		if err := json.NewDecoder(conn).Decode(&reply); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if want := (Reply{OK: !fails}); reply.OK != want.OK || fails != (reply.Error == "the passphrase is wrong") {
			t.Fatalf("%+v", reply)
		}
		if len(got) != 1 || got[0] != "secret words" {
			t.Fatalf("%q", got)
		}
		if _, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", offer.Port)); err == nil {
			t.Fatal("the offer is for one passphrase")
		}
	}
}

func TestAnOfferNobodyTakesEnds(t *testing.T) {
	ln, offer, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	if err := Take(context.Background(), ln, offer.Token, 50*time.Millisecond, nil); err == nil {
		t.Fatal("want an error")
	}
}
