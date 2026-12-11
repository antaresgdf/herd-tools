package limits

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // OpenCode keeps its sign-ins in SQLite
)

// OpenCode keeps a sign-in for every provider it uses. Two kinds of them
// have plan limits: OpenCode's own Go plan, and z.ai's GLM Coding Plan (and
// the same plan of BigModel, z.ai's mainland China service).

// Where the plans report their usage.
const (
	OpenCodeGoURL = "https://opencode.ai/zen/go/v1/usage"
	ZaiURL        = "https://api.z.ai/api/monitor/usage/quota/limit"
	BigModelURL   = "https://open.bigmodel.cn/api/monitor/usage/quota/limit"
)

// OpenCodeCred is one of OpenCode's sign-ins.
type OpenCodeCred struct {
	Integration string    // OpenCode's provider id: "opencode-go", "zai-coding-plan", ...
	Token       string    // an API key or an OAuth access token
	ExpiresAt   time.Time // zero for API keys
}

// openCodePlan is a plan OpenCode can be signed in to.
type openCodePlan struct {
	id           string   // the key of its URL in OpenCode.URLs
	label        string   // the plan's name for people
	integrations []string // OpenCode's provider ids that carry it, preferred first
	read         func(ctx context.Context, o *OpenCode, url, token string, now time.Time) planResult
}

var openCodePlans = []openCodePlan{
	{id: "go", label: "OpenCode Go", integrations: []string{"opencode-go", "opencode"}, read: readOpenCodeGo},
	{id: "zai", label: "GLM Coding Plan", integrations: []string{"zai-coding-plan"}, read: readZai},
	{id: "bigmodel", label: "GLM Coding Plan", integrations: []string{"zhipuai-coding-plan"}, read: readZai},
}

// planResult is one plan's windows, or why there are none. none: the
// sign-in has no such plan (an OpenCode login without a Go subscription).
type planResult struct {
	plan    string
	windows []Window
	failure *Report
	none    bool
}

// OpenCode reads the plan limits of OpenCode's sign-ins.
type OpenCode struct {
	Client *http.Client
	URLs   map[string]string // plan id -> usage URL
	Creds  func(ctx context.Context) ([]OpenCodeCred, error)
	Now    func() time.Time
}

// NewOpenCode reads the sign-ins from OpenCode's database (opencode.db), or
// from auth.json where OpenCode is older.
func NewOpenCode(client *http.Client) *OpenCode {
	return &OpenCode{Client: client, URLs: map[string]string{"go": OpenCodeGoURL, "zai": ZaiURL, "bigmodel": BigModelURL},
		Creds: ReadOpenCodeCreds, Now: time.Now}
}

func (o *OpenCode) Name() string { return "opencode" }

// SignedIn: OpenCode keeps a sign-in for one of the plans.
func (o *OpenCode) SignedIn(ctx context.Context) bool {
	creds, err := o.Creds(ctx)
	return err == nil && len(o.signIns(creds)) > 0
}

type planSignIn struct {
	plan openCodePlan
	cred OpenCodeCred
}

// signIns pairs each plan with the sign-in that carries it.
func (o *OpenCode) signIns(creds []OpenCodeCred) []planSignIn {
	var out []planSignIn
	for _, p := range openCodePlans {
		for _, id := range p.integrations {
			if i := indexOfIntegration(creds, id); i >= 0 {
				out = append(out, planSignIn{p, creds[i]})
				break
			}
		}
	}
	return out
}

func indexOfIntegration(creds []OpenCodeCred, id string) int {
	for i, c := range creds {
		if c.Integration == id {
			return i
		}
	}
	return -1
}

func (o *OpenCode) Fetch(ctx context.Context) Report {
	now := o.Now()
	creds, err := o.Creds(ctx)
	if err != nil {
		return failure("opencode", now, CodeSignedOut, err)
	}
	signIns := o.signIns(creds)
	if len(signIns) == 0 {
		return failure("opencode", now, CodeSignedOut, errors.New("OpenCode has no sign-in with plan limits here: run opencode auth login"))
	}
	results := make([]planResult, len(signIns))
	done := make(chan struct{}, len(signIns))
	for i, s := range signIns {
		go func() {
			results[i] = o.readPlan(ctx, s, now)
			done <- struct{}{}
		}()
	}
	for range signIns {
		<-done
	}
	return combine(results, now)
}

func (o *OpenCode) readPlan(ctx context.Context, s planSignIn, now time.Time) planResult {
	if !s.cred.ExpiresAt.IsZero() && !s.cred.ExpiresAt.After(now) {
		r := failure("opencode", now, CodeExpired, fmt.Errorf("the OpenCode sign-in for %s expired: it renews when opencode runs", s.plan.label))
		return planResult{plan: s.plan.label, failure: &r}
	}
	res := s.plan.read(ctx, o, o.URLs[s.plan.id], s.cred.Token, now)
	if res.plan == "" {
		res.plan = s.plan.label
	}
	return res
}

// combine makes one report of the plans. With more than one plan, each
// window names its plan. A failure shows only when no plan has windows.
func combine(results []planResult, now time.Time) Report {
	var shown []planResult
	var failed *Report
	for _, r := range results {
		switch {
		case r.failure != nil:
			if failed == nil {
				failed = r.failure
			}
		case !r.none && len(r.windows) > 0:
			shown = append(shown, r)
		}
	}
	if len(shown) == 0 {
		if failed != nil {
			return *failed
		}
		return failure("opencode", now, CodeUnsupported, errors.New("OpenCode's sign-ins have no plan with limits"))
	}
	report := Report{Provider: "opencode", Windows: []Window{}, FetchedAt: now}
	var plans []string
	for _, r := range shown {
		plans = append(plans, r.plan)
		for _, w := range r.windows {
			if len(shown) > 1 {
				w.Scope = r.plan
				w.Name += " " + r.plan
			}
			report.Windows = append(report.Windows, w)
		}
	}
	report.Plan = strings.Join(plans, ", ")
	return report
}

// OpenCode Go ---------------------------------------------------------------

type openCodeGoUsage struct {
	Usage *struct {
		Rolling *openCodeGoWindow `json:"rolling"`
		Weekly  *openCodeGoWindow `json:"weekly"`
		Monthly *openCodeGoWindow `json:"monthly"`
	} `json:"usage"`
}

type openCodeGoWindow struct {
	Percent    *float64 `json:"percent"` // 0-100
	ResetsAt   string   `json:"resetsAt"`
	ResetInSec *float64 `json:"resetInSec"` // older answers
}

// placeholderSlack: an unused rolling window reports a reset of now plus its
// length, worked out anew on every ask. That is not a real reset.
const placeholderSlack = time.Minute

func readOpenCodeGo(ctx context.Context, o *OpenCode, url, token string, now time.Time) planResult {
	a, bad := send(ctx, o.Client, "opencode", url, map[string]string{"Authorization": "Bearer " + token}, now)
	if bad != nil {
		return planResult{failure: bad}
	}
	if a.status == http.StatusForbidden && errorType(a.body) == "EntitlementError" {
		return planResult{none: true} // an OpenCode login without a Go subscription
	}
	if a.status != http.StatusOK {
		r := a.failure("opencode", now)
		return planResult{failure: &r}
	}
	var u openCodeGoUsage
	if bad := a.decode("opencode", now, &u); bad != nil {
		return planResult{failure: bad}
	}
	if u.Usage == nil {
		r := failure("opencode", now, CodeFormat, errors.New("OpenCode Go's answer has no usage"))
		return planResult{failure: &r}
	}
	var windows []Window
	add := func(w *openCodeGoWindow, name, group string, minutes int) {
		if w == nil || w.Percent == nil {
			return
		}
		win := Window{Name: name, Group: group, UsedPercent: clampPercent(*w.Percent), WindowMinutes: minutes, ResetsAt: w.reset(now)}
		if minutes > 0 && win.UsedPercent == 0 && win.ResetsAt != nil &&
			(win.ResetsAt.Sub(now)-time.Duration(minutes)*time.Minute).Abs() <= placeholderSlack {
			win.ResetsAt = nil
		}
		windows = append(windows, win)
	}
	add(u.Usage.Rolling, "5h", GroupSession, 300)
	add(u.Usage.Weekly, "7d", GroupWeekly, 7*24*60)
	add(u.Usage.Monthly, "Month", GroupOther, 0)
	if len(windows) == 0 {
		r := failure("opencode", now, CodeFormat, errors.New("OpenCode Go reported no limits"))
		return planResult{failure: &r}
	}
	return planResult{windows: windows}
}

func (w *openCodeGoWindow) reset(now time.Time) *time.Time {
	if t, err := time.Parse(time.RFC3339Nano, w.ResetsAt); err == nil {
		return &t
	}
	if w.ResetInSec != nil && *w.ResetInSec > 0 {
		t := now.Add(time.Duration(*w.ResetInSec * float64(time.Second))).UTC()
		return &t
	}
	return nil
}

// errorType is the type of an answer's error: {"error":{"type":"..."}}.
func errorType(body []byte) string {
	var v struct {
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &v)
	return v.Error.Type
}

func clampPercent(p float64) float64 { return math.Max(0, math.Min(100, p)) }

// GLM Coding Plan (z.ai, BigModel) ------------------------------------------

type zaiAnswer struct {
	Success bool   `json:"success"`
	Code    int    `json:"code"`
	Msg     string `json:"msg"`
	Data    *struct {
		PlanName string     `json:"planName"`
		Limits   []zaiLimit `json:"limits"`
	} `json:"data"`
}

type zaiLimit struct {
	Type          string `json:"type"` // TOKENS_LIMIT, CREDIT_LIMIT, TIME_LIMIT (MCP calls)
	Unit          int    `json:"unit"` // of number: 1 day, 3 hour, 5 minute, 6 week
	Number        int    `json:"number"`
	Percentage    *int   `json:"percentage"`
	Usage         *int64 `json:"usage"` // the limit
	CurrentValue  *int64 `json:"currentValue"`
	Remaining     *int64 `json:"remaining"`
	NextResetTime int64  `json:"nextResetTime"` // epoch milliseconds
}

var zaiUnitMinutes = map[int]int{1: 24 * 60, 3: 60, 5: 1, 6: 7 * 24 * 60}

func readZai(ctx context.Context, o *OpenCode, url, token string, now time.Time) planResult {
	var u zaiAnswer
	if bad := get(ctx, o.Client, "opencode", url, map[string]string{"Authorization": "Bearer " + token}, now, &u); bad != nil {
		return planResult{failure: bad}
	}
	if !u.Success || u.Data == nil {
		code := CodeHTTP
		if u.Code >= 1000 && u.Code <= 1004 { // z.ai's codes of a missing, wrong or expired key
			code = CodeAuth
		}
		r := failure("opencode", now, code, fmt.Errorf("the GLM Coding Plan answered %d: %s", u.Code, u.Msg))
		return planResult{failure: &r}
	}
	var windows []Window
	for _, l := range u.Data.Limits {
		if w, ok := zaiWindow(l); ok {
			windows = append(windows, w)
		}
	}
	if len(windows) == 0 {
		r := failure("opencode", now, CodeFormat, errors.New("the GLM Coding Plan reported no limits"))
		return planResult{failure: &r}
	}
	return planResult{plan: u.Data.PlanName, windows: windows}
}

// zaiWindow turns one limit into a window: "5h" and "7d" for tokens or
// credits, "MCP" for the monthly MCP calls.
func zaiWindow(l zaiLimit) (Window, bool) {
	if l.Percentage == nil {
		return Window{}, false
	}
	used := float64(*l.Percentage)
	if l.Usage != nil && *l.Usage > 0 {
		switch {
		case l.Remaining != nil:
			used = float64(*l.Usage-*l.Remaining) / float64(*l.Usage) * 100
		case l.CurrentValue != nil:
			used = float64(*l.CurrentValue) / float64(*l.Usage) * 100
		}
	}
	minutes := l.Number * zaiUnitMinutes[l.Unit]
	w := Window{UsedPercent: clampPercent(used), WindowMinutes: minutes}
	switch l.Type {
	case "TOKENS_LIMIT", "CREDIT_LIMIT":
		w.Name, w.Group = windowName(minutes), groupOf(minutes)
	case "TIME_LIMIT":
		w.Name, w.Group, w.WindowMinutes = "MCP", GroupOther, 0
	default:
		return Window{}, false
	}
	if l.NextResetTime > 0 {
		t := time.UnixMilli(l.NextResetTime).UTC()
		w.ResetsAt = &t
	}
	return w, true
}

// OpenCode's sign-ins --------------------------------------------------------

// OpenCodeData is OpenCode's data folder and database: $XDG_DATA_HOME/opencode
// (~/.local/share/opencode) and opencode.db there, or $OPENCODE_DB. db is ""
// when OpenCode keeps its database in memory.
func OpenCodeData() (dir, db string, err error) {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", err
		}
		data = filepath.Join(home, ".local", "share")
	}
	dir = filepath.Join(data, "opencode")
	switch name := os.Getenv("OPENCODE_DB"); {
	case name == ":memory:":
		return dir, "", nil
	case name == "":
		return dir, filepath.Join(dir, "opencode.db"), nil
	case filepath.IsAbs(name):
		return dir, name, nil
	default:
		return dir, filepath.Join(dir, name), nil
	}
}

// ReadOpenCodeCreds reads OpenCode's active sign-ins: the credential table of
// its database, or auth.json where the database has none.
func ReadOpenCodeCreds(ctx context.Context) ([]OpenCodeCred, error) {
	dir, db, err := OpenCodeData()
	if err != nil {
		return nil, err
	}
	if db != "" {
		if _, err := os.Stat(db); err == nil {
			creds, found, err := readOpenCodeDB(ctx, db)
			if err != nil || found {
				return creds, err
			}
		}
	}
	doc, err := os.ReadFile(filepath.Join(dir, "auth.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseOpenCodeAuth(doc)
}

// readOpenCodeDB reads the credential table, opened read-only. found is false
// when the database has no such table: OpenCode older than its version 2.
func readOpenCodeDB(ctx context.Context, path string) (creds []OpenCodeCred, found bool, err error) {
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=busy_timeout(2000)"}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = db.Close() }()
	var tables int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'credential'`).Scan(&tables); err != nil {
		return nil, false, fmt.Errorf("cannot read OpenCode's database: %w", err)
	}
	if tables == 0 {
		return nil, false, nil
	}
	// The newest sign-in of an integration comes first: OpenCode keeps one active.
	rows, err := db.QueryContext(ctx, `SELECT integration_id, value FROM credential WHERE active = 1 ORDER BY time_updated DESC`)
	if err != nil {
		return nil, true, fmt.Errorf("cannot read OpenCode's sign-ins: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, value sql.NullString
		if err := rows.Scan(&id, &value); err != nil {
			return nil, true, fmt.Errorf("cannot read OpenCode's sign-ins: %w", err)
		}
		if !id.Valid || indexOfIntegration(creds, id.String) >= 0 {
			continue
		}
		if c, ok := parseOpenCodeCred(id.String, []byte(value.String)); ok {
			creds = append(creds, c)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, true, fmt.Errorf("cannot read OpenCode's sign-ins: %w", err)
	}
	return creds, true, nil
}

// ParseOpenCodeAuth reads auth.json of an older OpenCode: provider id -> sign-in.
func ParseOpenCodeAuth(doc []byte) ([]OpenCodeCred, error) {
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(doc, &entries); err != nil {
		return nil, fmt.Errorf("cannot read OpenCode's auth.json: %w", err)
	}
	var creds []OpenCodeCred
	for _, p := range openCodePlans {
		for _, id := range p.integrations {
			if raw, ok := entries[id]; ok {
				if c, ok := parseOpenCodeCred(id, raw); ok {
					creds = append(creds, c)
				}
			}
		}
	}
	return creds, nil
}

// parseOpenCodeCred reads one sign-in: {"type":"api"|"key","key":...} or
// {"type":"oauth","access":...,"expires":ms}.
func parseOpenCodeCred(id string, value []byte) (OpenCodeCred, bool) {
	var v struct {
		Type    string  `json:"type"`
		Key     string  `json:"key"`
		Access  string  `json:"access"`
		Expires float64 `json:"expires"`
	}
	if json.Unmarshal(value, &v) != nil {
		return OpenCodeCred{}, false
	}
	switch v.Type {
	case "api", "key":
		return OpenCodeCred{Integration: id, Token: v.Key}, v.Key != ""
	case "oauth":
		c := OpenCodeCred{Integration: id, Token: v.Access}
		if v.Expires > 0 {
			c.ExpiresAt = time.UnixMilli(int64(v.Expires))
		}
		return c, v.Access != ""
	default:
		return OpenCodeCred{}, false
	}
}
