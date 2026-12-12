package limits

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAccountKeyTellsAccountsApartWithoutTheirIDs(t *testing.T) {
	a, b := AccountKey("claude", "uuid-1"), AccountKey("claude", "uuid-2")
	if a == "" || a == b || a != AccountKey("claude", "uuid-1") {
		t.Fatalf("%q %q", a, b)
	}
	if AccountKey("codex", "uuid-1") == a {
		t.Fatal("one id under two providers is two accounts")
	}
	if AccountKey("claude", "") != "" {
		t.Fatal("no id, no account")
	}
	if len(a) != 16 {
		t.Fatalf("a short hash: %q", a)
	}
}

func TestClaudeAccountComesFromItsSettingsFile(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude")
	_ = os.MkdirAll(dir, 0o755)
	if got := claudeAccount(dir, false); got != "" {
		t.Fatalf("no settings file, no account: %q", got)
	}
	_ = os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"oauthAccount":{"accountUuid":"u-1","emailAddress":"x"}}`), 0o600)
	if got := claudeAccount(dir, false); got != "u-1" {
		t.Fatalf("~/.claude.json: %q", got)
	}
	custom := t.TempDir()
	_ = os.WriteFile(filepath.Join(custom, ".claude.json"), []byte(`{"oauthAccount":{"accountUuid":"u-2"}}`), 0o600)
	if got := claudeAccount(custom, true); got != "u-2" {
		t.Fatalf("CLAUDE_CONFIG_DIR/.claude.json: %q", got)
	}
	_ = os.WriteFile(filepath.Join(custom, ".claude.json"), []byte(`not json`), 0o600)
	if got := claudeAccount(custom, true); got != "" {
		t.Fatalf("an unreadable file names no account: %q", got)
	}
}
