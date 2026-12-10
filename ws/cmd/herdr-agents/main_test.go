package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"nope"},
		{"limits", "-providers", "gemini"},
		{"tokens", "-days", "-1"},
		{"skills", "install", "-skill", "herdr-core"},
		{"skills", "status", "extra"},
	} {
		if code, _, _ := runCLI(t, args...); code != 2 {
			t.Errorf("%v exited %d, want 2", args, code)
		}
	}
}

func TestSkillsInstallAndStatus(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if code, _, stderr := runCLI(t, "skills", "install", "-skill", "herdr-core", "-target", "claude"); code != 0 {
		t.Fatalf("install exited %d: %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "herdr-core", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runCLI(t, "skills", "status", "-agents", "claude,codex")
	if code != 0 {
		t.Fatalf("status exited %d: %s", code, stderr)
	}
	var r struct {
		Targets []struct {
			ID     string            `json:"id"`
			Skills map[string]string `json:"skills"`
		} `json:"targets"`
	}
	if err := json.Unmarshal([]byte(stdout), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Targets) != 2 || r.Targets[1].ID != "claude" || r.Targets[1].Skills["herdr-core"] != "installed" {
		t.Fatalf("status = %s", stdout)
	}
	if code, _, _ := runCLI(t, "skills", "install", "-skill", "nope", "-target", "claude"); code != 1 {
		t.Errorf("unknown skill exited %d, want 1", code)
	}
}

func TestTokensWithoutTranscripts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	code, stdout, stderr := runCLI(t, "tokens", "-days", "7", "-cost=false")
	if code != 0 {
		t.Fatalf("tokens exited %d: %s", code, stderr)
	}
	var out struct {
		Since string            `json:"since"`
		Rows  []json.RawMessage `json:"rows"`
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || out.Since == "" || out.Rows == nil {
		t.Fatalf("tokens = %s (%v)", stdout, err)
	}
}

func TestVersion(t *testing.T) {
	code, out, _ := runCLI(t, "version")
	var info struct {
		Version string `json:"version"`
		API     int    `json:"api"`
	}
	if err := json.Unmarshal([]byte(out), &info); code != 0 || err != nil || info.API < 1 || info.Version == "" {
		t.Fatalf("version: %d %q %v", code, out, err)
	}
}
