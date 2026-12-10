package agent

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestInteractive(t *testing.T) {
	cases := []struct {
		p    Profile
		run  []string
		want []string
	}{
		{Profile{Agent: "claude", Model: "opus", Effort: "high"}, []string{"/bin/claude"}, []string{"/bin/claude", "--model", "opus", "--effort", "high"}},
		{Profile{Agent: "claude"}, []string{"claude"}, []string{"claude"}},
		{Profile{Agent: "codex", Model: "gpt-5", Effort: "xhigh"}, []string{"codex"}, []string{"codex", "-m", "gpt-5", "-c", `model_reasoning_effort="xhigh"`}},
		{Profile{Agent: "gemini"}, []string{"gemini", "--yolo"}, []string{"gemini", "--yolo"}},
	}
	for _, c := range cases {
		got, err := Interactive(c.p, c.run)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Fatalf("%+v: %q %v", c.p, got, err)
		}
	}
}

func TestCheck(t *testing.T) {
	bad := []Profile{
		{},
		{Agent: "Claude"},
		{Agent: "claude", Model: "--dangerously"},
		{Agent: "claude", Effort: "High"},
		{Agent: "claude", Model: "a b"},
		{Agent: "gemini", Model: "x"},
	}
	for _, p := range bad {
		if p.Check() == nil {
			t.Fatalf("%+v: want error", p)
		}
	}
	for _, p := range []Profile{{Agent: "claude", Model: "claude-opus-5-5[1m]", Effort: "max"}, {Agent: "codex", Effort: "ultra"}, {Agent: "gemini"}} {
		if err := p.Check(); err != nil {
			t.Fatalf("%+v: %v", p, err)
		}
	}
}

// fakeAgents puts claude and codex scripts on PATH that record their
// arguments and stdin and answer like the real ones.
func fakeAgents(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("claude", `printf '%s\n' "$@" > "$WS_TEST_LOG"; cat > "$WS_TEST_LOG.in"
echo "startup noise from a profile"
printf '%s\n' '{"type":"result","is_error":false,"result":"Add the thing\n\nBecause."}'
`)
	write("codex", `printf '%s\n' "$@" > "$WS_TEST_LOG"; cat > "$WS_TEST_LOG.in"
out=""; prev=""
for a in "$@"; do [ "$prev" = "-o" ] && out="$a"; prev="$a"; done
printf 'Fix it' > "$out"
echo "progress on stdout"
`)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("SHELL", "/bin/sh")
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("WS_TEST_LOG", log)
	return log
}

func TestAsk(t *testing.T) {
	log := fakeAgents(t)
	ctx := context.Background()
	got, err := Ask(ctx, Profile{Agent: "claude", Model: "haiku", Effort: "low"}, t.TempDir(), "the prompt")
	if err != nil || got != "Add the thing\n\nBecause." {
		t.Fatalf("claude: %q %v", got, err)
	}
	args, _ := os.ReadFile(log)
	in, _ := os.ReadFile(log + ".in")
	if want := "-p\n--tools\n\n--no-session-persistence\n--output-format\njson\n--system-prompt\n" + AskSystem + "\n--model\nhaiku\n--effort\nlow\n"; string(args) != want || string(in) != "the prompt" {
		t.Fatalf("claude args %q stdin %q", args, in)
	}
	got, err = Ask(ctx, Profile{Agent: "codex", Effort: "low"}, t.TempDir(), "p")
	if err != nil || got != "Fix it" {
		t.Fatalf("codex: %q %v", got, err)
	}
	args, _ = os.ReadFile(log)
	if !strings.Contains(string(args), "--sandbox\nread-only\n") || !strings.Contains(string(args), "model_reasoning_effort=\"low\"\n-\n") {
		t.Fatalf("codex args %q", args)
	}
	if _, err := Ask(ctx, Profile{Agent: "gemini"}, t.TempDir(), "p"); err == nil {
		t.Fatal("an agent without print flags must be refused")
	}
}

func TestClaudeResultError(t *testing.T) {
	if _, err := claudeResult(`{"is_error":true,"result":"Not logged in"}`); err == nil || err.Error() != "Not logged in" {
		t.Fatalf("%v", err)
	}
	got, err := claudeResult("noise\n" + `[{"type":"system"},{"type":"assistant","result":"x"},{"type":"result","result":"Add y"}]`)
	if err != nil || got != "Add y" {
		t.Fatalf("array: %q %v", got, err)
	}
	if _, err := claudeResult("plain text"); err == nil {
		t.Fatal("want an error without JSON")
	}
}
