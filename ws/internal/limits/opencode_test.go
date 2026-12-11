package limits

import (
	"context"
	"database/sql"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openCodeAt(urls map[string]string, creds []OpenCodeCred) *OpenCode {
	return &OpenCode{Client: http.DefaultClient, URLs: urls, Now: func() time.Time { return now },
		Creds: func(context.Context) ([]OpenCodeCred, error) { return creds, nil }}
}

func names(windows []Window) string {
	var out []string
	for _, w := range windows {
		out = append(out, w.Name)
	}
	return strings.Join(out, ",")
}

func TestOpenCodeGoReadsWindows(t *testing.T) {
	placeholder := now.Add(5 * time.Hour).Format(time.RFC3339)
	body := `{"usage":{"rolling":{"status":"ok","percent":0,"resetsAt":"` + placeholder + `"},
	"weekly":{"status":"ok","percent":42.5,"resetsAt":"2026-12-14T00:00:00Z"},
	"monthly":{"status":"ok","percent":130,"resetInSec":3600}}}`
	url := serve(t, func(r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer go-key" {
			t.Errorf("Authorization = %q", got)
		}
	}, 200, nil, body)
	r := openCodeAt(map[string]string{"go": url}, []OpenCodeCred{{Integration: "opencode-go", Token: "go-key"}}).Fetch(context.Background())
	if r.Code != "" || r.Provider != "opencode" || r.Plan != "OpenCode Go" {
		t.Fatalf("report = %+v", r)
	}
	if got := names(r.Windows); got != "5h,7d,Month" {
		t.Fatalf("windows = %s", got)
	}
	if s := r.Windows[0]; s.Group != GroupSession || s.ResetsAt != nil {
		t.Errorf("an unused rolling window has no real reset: %+v", s)
	}
	if w := r.Windows[1]; w.Group != GroupWeekly || w.UsedPercent != 42.5 || w.ResetsAt == nil || w.ResetsAt.Day() != 14 {
		t.Errorf("weekly = %+v", w)
	}
	if m := r.Windows[2]; m.UsedPercent != 100 || m.ResetsAt == nil || !m.ResetsAt.Equal(now.Add(time.Hour)) {
		t.Errorf("monthly = %+v", m)
	}
}

func TestOpenCodeLoginWithoutGoHasNoPlan(t *testing.T) {
	url := serve(t, nil, 403, nil, `{"error":{"type":"EntitlementError","message":"no subscription"}}`)
	r := openCodeAt(map[string]string{"go": url}, []OpenCodeCred{{Integration: "opencode", Token: "t"}}).Fetch(context.Background())
	if r.Code != CodeUnsupported || len(r.Windows) != 0 {
		t.Fatalf("report = %+v", r)
	}
}

func TestOpenCodePrefersTheGoKey(t *testing.T) {
	url := serve(t, func(r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer go-key" {
			t.Errorf("Authorization = %q", got)
		}
	}, 200, nil, `{"usage":{"rolling":{"percent":3,"resetsAt":"2026-12-10T13:00:00Z"}}}`)
	creds := []OpenCodeCred{{Integration: "opencode", Token: "login"}, {Integration: "opencode-go", Token: "go-key"}}
	if r := openCodeAt(map[string]string{"go": url}, creds).Fetch(context.Background()); r.Code != "" {
		t.Fatalf("report = %+v", r)
	}
}

const zaiBody = `{"code":200,"msg":"ok","success":true,"data":{"planName":"GLM Coding Pro","limits":[
{"type":"TOKENS_LIMIT","unit":3,"number":5,"percentage":12,"nextResetTime":1797512400000},
{"type":"TOKENS_LIMIT","unit":6,"number":1,"percentage":40,"usage":1000,"remaining":550,"nextResetTime":1797900000000},
{"type":"TIME_LIMIT","unit":5,"number":1,"percentage":3,"usage":1000,"currentValue":30},
{"type":"SOMETHING_NEW","unit":3,"number":5,"percentage":99}]}}`

func TestZaiReadsWindows(t *testing.T) {
	url := serve(t, func(r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer zai-key" {
			t.Errorf("Authorization = %q", got)
		}
	}, 200, nil, zaiBody)
	r := openCodeAt(map[string]string{"zai": url}, []OpenCodeCred{{Integration: "zai-coding-plan", Token: "zai-key"}}).Fetch(context.Background())
	if r.Code != "" || r.Plan != "GLM Coding Pro" {
		t.Fatalf("report = %+v", r)
	}
	if got := names(r.Windows); got != "5h,7d,MCP" {
		t.Fatalf("windows = %s", got)
	}
	s, w, m := r.Windows[0], r.Windows[1], r.Windows[2]
	if s.Group != GroupSession || s.UsedPercent != 12 || s.WindowMinutes != 300 || s.ResetsAt == nil || s.ResetsAt.UnixMilli() != 1797512400000 {
		t.Errorf("session = %+v", s)
	}
	if w.Group != GroupWeekly || w.UsedPercent != 45 {
		t.Errorf("weekly: used is the limit less what remains: %+v", w)
	}
	if m.Group != GroupOther || m.UsedPercent != 3 || m.ResetsAt != nil {
		t.Errorf("mcp = %+v", m)
	}
}

func TestZaiRefusedKey(t *testing.T) {
	url := serve(t, nil, 200, nil, `{"code":1000,"msg":"身份验证失败。","success":false}`)
	r := openCodeAt(map[string]string{"zai": url}, []OpenCodeCred{{Integration: "zai-coding-plan", Token: "bad"}}).Fetch(context.Background())
	if r.Code != CodeAuth || !strings.Contains(r.Error, "1000") {
		t.Fatalf("report = %+v", r)
	}
}

func TestOpenCodeTwoPlansNameTheirWindows(t *testing.T) {
	goURL := serve(t, nil, 200, nil, `{"usage":{"rolling":{"percent":5,"resetsAt":"2026-12-10T13:00:00Z"}}}`)
	zaiURL := serve(t, nil, 500, nil, `{"error":"down"}`)
	bigURL := serve(t, nil, 200, nil, zaiBody)
	creds := []OpenCodeCred{{Integration: "opencode-go", Token: "a"}, {Integration: "zai-coding-plan", Token: "b"}, {Integration: "zhipuai-coding-plan", Token: "c"}}
	r := openCodeAt(map[string]string{"go": goURL, "zai": zaiURL, "bigmodel": bigURL}, creds).Fetch(context.Background())
	if r.Code != "" || r.Plan != "OpenCode Go, GLM Coding Pro" {
		t.Fatalf("a plan that failed leaves the others: %+v", r)
	}
	if got := names(r.Windows); got != "5h OpenCode Go,5h GLM Coding Pro,7d GLM Coding Pro,MCP GLM Coding Pro" {
		t.Fatalf("windows = %s", got)
	}
	if r.Windows[0].Scope != "OpenCode Go" {
		t.Errorf("scope = %q", r.Windows[0].Scope)
	}
}

func TestOpenCodeExpiredLoginIsNotSent(t *testing.T) {
	url := serve(t, func(*http.Request) { t.Error("an expired token must not be sent") }, 200, nil, "{}")
	creds := []OpenCodeCred{{Integration: "opencode", Token: "t", ExpiresAt: now.Add(-time.Minute)}}
	if r := openCodeAt(map[string]string{"go": url}, creds).Fetch(context.Background()); r.Code != CodeExpired {
		t.Fatalf("report = %+v", r)
	}
}

func TestOpenCodeSignedIn(t *testing.T) {
	if !openCodeAt(nil, []OpenCodeCred{{Integration: "zai-coding-plan", Token: "k"}}).SignedIn(context.Background()) {
		t.Error("a GLM Coding Plan key is a sign-in with limits")
	}
	if openCodeAt(nil, []OpenCodeCred{{Integration: "anthropic", Token: "k"}}).SignedIn(context.Background()) {
		t.Error("a sign-in without a known plan is not")
	}
	r := openCodeAt(nil, nil).Fetch(context.Background())
	if r.Code != CodeSignedOut {
		t.Errorf("no sign-in: %+v", r)
	}
}

// openCodeDB makes a database with OpenCode's credential table.
func openCodeDB(t *testing.T, path string, rows ...[3]any) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`CREATE TABLE credential (id TEXT PRIMARY KEY, integration_id TEXT, label TEXT NOT NULL,
		value TEXT NOT NULL, connector_id TEXT, method_id TEXT, active INTEGER, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for i, r := range rows {
		if _, err := db.Exec(`INSERT INTO credential VALUES (?, ?, '', ?, NULL, NULL, ?, 0, ?)`, i, r[0], r[1], r[2], i); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReadOpenCodeCredsFromTheDatabase(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data with space")
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("OPENCODE_DB", "")
	if err := os.MkdirAll(filepath.Join(data, "opencode"), 0o755); err != nil {
		t.Fatal(err)
	}
	openCodeDB(t, filepath.Join(data, "opencode", "opencode.db"),
		[3]any{"zai-coding-plan", `{"type":"key","key":"old"}`, 1},
		[3]any{"zai-coding-plan", `{"type":"key","key":"new"}`, 1},
		[3]any{"opencode-go", `{"type":"key","key":"off"}`, 0},
		[3]any{"opencode", `{"type":"oauth","access":"acc","expires":1797503270000}`, 1},
		[3]any{"anthropic", `{"type":"unknown"}`, 1},
	)
	// auth.json is not read while the database has the table.
	if err := os.WriteFile(filepath.Join(data, "opencode", "auth.json"), []byte(`{"opencode-go":{"type":"api","key":"legacy"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	creds, err := ReadOpenCodeCreds(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]OpenCodeCred{}
	for _, c := range creds {
		got[c.Integration] = c
	}
	if len(creds) != 2 || got["zai-coding-plan"].Token != "new" || got["opencode"].Token != "acc" ||
		got["opencode"].ExpiresAt.UnixMilli() != 1797503270000 {
		t.Fatalf("creds = %+v", creds)
	}
}

func TestReadOpenCodeCredsFromAuthJSON(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("OPENCODE_DB", "")
	dir := filepath.Join(data, "opencode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// A database of an older OpenCode, without the credential table.
	db, err := sql.Open("sqlite", filepath.Join(dir, "opencode.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE session (id TEXT)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{"opencode-go":{"type":"api","key":"legacy"},"openai":{"type":"api","key":"x"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	creds, err := ReadOpenCodeCreds(context.Background())
	if err != nil || len(creds) != 1 || creds[0].Integration != "opencode-go" || creds[0].Token != "legacy" {
		t.Fatalf("creds = %+v, %v", creds, err)
	}
}

func TestReadOpenCodeCredsWithoutOpenCode(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("OPENCODE_DB", "")
	creds, err := ReadOpenCodeCreds(context.Background())
	if err != nil || len(creds) != 0 {
		t.Fatalf("creds = %+v, %v", creds, err)
	}
}

func TestOpenCodeData(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/data")
	for name, want := range map[string]string{"": "/data/opencode/opencode.db", "other.db": "/data/opencode/other.db", "/abs/x.db": "/abs/x.db", ":memory:": ""} {
		t.Setenv("OPENCODE_DB", name)
		if _, db, err := OpenCodeData(); err != nil || db != want {
			t.Errorf("OPENCODE_DB=%q: %q, %v; want %q", name, db, err, want)
		}
	}
	t.Setenv("XDG_DATA_HOME", "relative")
	t.Setenv("OPENCODE_DB", "")
	t.Setenv("HOME", "/home/me")
	if dir, _, _ := OpenCodeData(); dir != "/home/me/.local/share/opencode" {
		t.Errorf("a relative XDG_DATA_HOME is ignored: %q", dir)
	}
}
