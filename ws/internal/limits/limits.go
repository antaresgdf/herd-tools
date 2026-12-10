// Package limits reads how much of their plan limits the person has used in
// Claude Code and Codex: the same numbers those agents show, asked of the
// providers with the agents' own sign-in. Tokens are only read, never
// refreshed: refreshing would rotate them under the running agents.
package limits

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// UserAgent names this client to the providers.
const UserAgent = "herdr-agents/1"

// Codes say why a report has no windows; the UI words them.
const (
	CodeSignedOut   = "signed_out"   // no sign-in found
	CodeExpired     = "expired"      // the sign-in expired; the agent renews it when it runs
	CodeUnsupported = "unsupported"  // signed in a way that has no plan limits (an API key)
	CodeAuth        = "unauthorized" // the provider refused the sign-in
	CodeRateLimited = "rate_limited" // asked too often; see RetryAfter
	CodeHTTP        = "http"         // any other provider answer
	CodeNetwork     = "network"      // the provider could not be reached
	CodeFormat      = "format"       // the answer was not what this client knows
)

// Window is one limit: how much of it is used and when it starts over.
type Window struct {
	Name          string     `json:"name"`            // "5h", "7d", "7d Fable", "Extra"
	Group         string     `json:"group"`           // GroupSession, GroupWeekly, GroupExtra or GroupOther
	Scope         string     `json:"scope,omitempty"` // the model a limit is for, e.g. "Fable"
	UsedPercent   float64    `json:"used_percent"`
	WindowMinutes int        `json:"window_minutes"` // 0 when the provider does not say
	ResetsAt      *time.Time `json:"resets_at"`
	Severity      string     `json:"severity,omitempty"` // the provider's own word: "normal", ...
	Active        bool       `json:"active"`             // the provider marks it as the limit in force
}

// Groups of windows.
const (
	GroupSession = "session" // a few hours
	GroupWeekly  = "weekly"
	GroupExtra   = "extra" // paid usage beyond the plan
	GroupOther   = "other"
)

// groupOf groups a window by its length.
func groupOf(minutes int) string {
	switch {
	case minutes > 0 && minutes <= 24*60:
		return GroupSession
	case minutes == 7*24*60:
		return GroupWeekly
	default:
		return GroupOther
	}
}

// Report is one provider's limits, or why there are none.
type Report struct {
	Provider   string    `json:"provider"` // "claude" or "codex"
	Plan       string    `json:"plan,omitempty"`
	Windows    []Window  `json:"windows"`
	Code       string    `json:"code,omitempty"`
	Error      string    `json:"error,omitempty"`
	RetryAfter int       `json:"retry_after,omitempty"` // seconds, with CodeRateLimited
	FetchedAt  time.Time `json:"fetched_at"`
}

// Provider fetches one report. Fetch never fails: a failure is the report's Code.
type Provider interface {
	Name() string
	Fetch(ctx context.Context) Report
}

// Fetch asks every provider at once and returns the reports in the given order.
func Fetch(ctx context.Context, providers []Provider) []Report {
	reports := make([]Report, len(providers))
	done := make(chan struct{}, len(providers))
	for i, p := range providers {
		go func() {
			reports[i] = p.Fetch(ctx)
			done <- struct{}{}
		}()
	}
	for range providers {
		<-done
	}
	return reports
}

// failure is a report without windows.
func failure(provider string, now time.Time, code string, err error) Report {
	return Report{Provider: provider, Windows: []Window{}, Code: code, Error: err.Error(), FetchedAt: now}
}

// httpError turns a provider's answer other than 200 into a report.
func httpError(provider string, now time.Time, resp *http.Response) Report {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	err := fmt.Errorf("%s answered %s: %s", provider, resp.Status, compact(body))
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return failure(provider, now, CodeAuth, err)
	case http.StatusTooManyRequests:
		r := failure(provider, now, CodeRateLimited, err)
		r.RetryAfter = retryAfter(resp.Header.Get("Retry-After"), now)
		return r
	default:
		return failure(provider, now, CodeHTTP, err)
	}
}

// retryAfter reads Retry-After in seconds or as an HTTP date; 0 if absent.
func retryAfter(value string, now time.Time) int {
	if value == "" {
		return 0
	}
	if s, err := strconv.Atoi(value); err == nil && s > 0 {
		return s
	}
	if t, err := http.ParseTime(value); err == nil && t.After(now) {
		return int(t.Sub(now).Seconds())
	}
	return 0
}

// compact is a short, single-line excerpt of an error body.
func compact(body []byte) string {
	var v struct {
		Error any `json:"error"`
	}
	if json.Unmarshal(body, &v) == nil && v.Error != nil {
		if m, ok := v.Error.(map[string]any); ok && m["message"] != nil {
			return fmt.Sprint(m["message"])
		}
		return fmt.Sprint(v.Error)
	}
	s := string(body)
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}

// get sends an authorized GET and decodes a 200 answer into out. A non-nil
// report means the request failed.
func get(ctx context.Context, client *http.Client, provider, url string, headers map[string]string, now time.Time, out any) *Report {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		r := failure(provider, now, CodeNetwork, err)
		return &r
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		r := failure(provider, now, CodeNetwork, fmt.Errorf("cannot reach %s: %w", provider, err))
		return &r
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		r := httpError(provider, now, resp)
		return &r
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
		r := failure(provider, now, CodeFormat, fmt.Errorf("unexpected answer from %s: %w", provider, err))
		return &r
	}
	return nil
}

// windowName names a window by its length: "5h", "7d", "30d", "90m".
func windowName(minutes int) string {
	switch {
	case minutes <= 0:
		return "?"
	case minutes%(24*60) == 0:
		return fmt.Sprintf("%dd", minutes/(24*60))
	case minutes%60 == 0:
		return fmt.Sprintf("%dh", minutes/60)
	default:
		return fmt.Sprintf("%dm", minutes)
	}
}
