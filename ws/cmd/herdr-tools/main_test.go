package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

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
	for _, args := range [][]string{{"doctor"}, {"uninstall"}, {"lsp", "ls"}, {"lsp", "ensure"}} {
		code, _, errs := cliRun(t, args...)
		if code != 1 || errs == "" {
			t.Errorf("%v: exit %d %q, want 1 with a reason", args, code, errs)
		}
	}
}
