package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"testing"

	"herdr-tools/ws/internal/install"
	"herdr-tools/ws/internal/version"
)

func cliRun(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HERDR_APP_HOME", "")
	var out, errb bytes.Buffer
	code := run(context.Background(), args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestUsageErrorsExitTwo(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"nope"},
		{"install"},
		{"install", "-on", "vps", "-from", "/x"},
		{"install", "extra"},
		{"lsp"},
		{"lsp", "nope"},
		{"lsp", "install"},
		{"lsp", "ensure", "extra"},
		{"diagram"},
		{"diagram", "a", "b"},
		{"diagram", "-nope", "a"},
		{"diagram", "-region", "0,0,1,1", "a"},
		{"diagram", "-png", "a"},
		{"diagram", "-png", "-out", "/tmp/x.png", "a"},
		{"diagram", "-png", "-out", "/tmp/x.png", "-px", "1x1", "-max", "9", "a"},
		{"diagram", "-png", "-out", "/tmp/x.png", "-px", "big", "a"},
		{"diagram", "-png", "-out", "/tmp/x.png", "-max", "9", "-region", "1,2", "a"},
	} {
		if code, _, _ := cliRun(t, args...); code != 2 {
			t.Errorf("%v exited %d, want 2", args, code)
		}
	}
}

func TestVersionIsJSON(t *testing.T) {
	code, out, _ := cliRun(t, "version")
	var info version.Info
	if err := json.Unmarshal([]byte(out), &info); code != 0 || err != nil || info != version.Get() {
		t.Fatalf("version: %d %q %v", code, out, err)
	}
}

func TestNothingInstalledFailsPlainly(t *testing.T) {
	for _, args := range [][]string{{"doctor"}, {"uninstall"}, {"lsp", "ls"}, {"lsp", "ensure"}, {"diagram", "flowchart LR"}, {"diagram", "-appearance", "dark", "--", "---\ntitle: x\n---\nflowchart LR"}} {
		code, _, errs := cliRun(t, args...)
		if code != 1 || errs == "" {
			t.Errorf("%v: exit %d %q, want 1 with a reason", args, code, errs)
		}
	}
}

func TestARendererFailureExitsOneWhateverItsOwnCode(t *testing.T) {
	for _, script := range []string{"exit 3", "exit 2", "kill -9 $$"} {
		err := exec.Command("sh", "-c", script).Run()
		var exit *exitError
		if !errors.As(rendererExit(err), &exit) || exit.code != 1 {
			t.Errorf("%s: %v, want exit code 1", script, rendererExit(err))
		}
	}
	plain := errors.New("no release")
	if rendererExit(plain) != plain {
		t.Error("an error of herdr-tools' own stays as it is")
	}
}

func TestARegionAndItsPixelsAreRead(t *testing.T) {
	r, err := parseRegion("-50.5, 10,200,100", "1600x900", 0)
	if err != nil || r.Box != (install.Box{X: -50.5, Y: 10, Width: 200, Height: 100}) || r.Width != 1600 || r.Height != 900 {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err := parseRegion("", "", 4096); err != nil || r.Box != (install.Box{}) || r.Max != 4096 {
		t.Fatalf("whole diagram: %+v %v", r, err)
	}
}
