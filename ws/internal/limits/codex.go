package limits

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// CodexURL is where Codex reads the plan's usage.
const CodexURL = "https://chatgpt.com/backend-api/wham/usage"

// CodexCreds is the part of Codex's sign-in this client uses.
type CodexCreds struct {
	AccessToken string
	AccountID   string
}

// errAPIKey means Codex signed in with an API key, which has no plan limits.
var errAPIKey = errors.New("Codex uses an API key: API keys have no plan limits")

// Codex reads Codex's plan usage.
type Codex struct {
	Client *http.Client
	URL    string
	Creds  func() (CodexCreds, error)
	Now    func() time.Time
}

// NewCodex reads the sign-in from $CODEX_HOME/auth.json (~/.codex by default).
func NewCodex(client *http.Client) *Codex {
	return &Codex{Client: client, URL: CodexURL, Creds: ReadCodexCreds, Now: time.Now}
}

func (c *Codex) Name() string { return "codex" }

// SignedIn: auth.json holds a ChatGPT sign-in. An API key has no plan limits.
func (c *Codex) SignedIn(context.Context) bool {
	_, err := c.Creds()
	return err == nil
}

type codexUsage struct {
	PlanType  string `json:"plan_type"`
	RateLimit *struct {
		Primary   *codexWindow `json:"primary_window"`
		Secondary *codexWindow `json:"secondary_window"`
	} `json:"rate_limit"`
}

type codexWindow struct {
	UsedPercent   float64 `json:"used_percent"`
	WindowSeconds int     `json:"limit_window_seconds"`
	ResetAt       int64   `json:"reset_at"` // epoch seconds
}

func (c *Codex) Fetch(ctx context.Context) Report {
	now := c.Now()
	creds, err := c.Creds()
	switch {
	case errors.Is(err, errSignedOut):
		return failure("codex", now, CodeSignedOut, errors.New("Codex is not signed in here: run codex login"))
	case errors.Is(err, errAPIKey):
		return failure("codex", now, CodeUnsupported, err)
	case err != nil:
		return failure("codex", now, CodeSignedOut, err)
	}
	var u codexUsage
	headers := map[string]string{"Authorization": "Bearer " + creds.AccessToken, "ChatGPT-Account-Id": creds.AccountID}
	if bad := get(ctx, c.Client, "codex", c.URL, headers, now, &u); bad != nil {
		bad.Account = AccountKey("codex", creds.AccountID) // a refusal is still of this account
		return *bad
	}
	r := Report{Provider: "codex", Plan: u.PlanType, Account: AccountKey("codex", creds.AccountID), Windows: []Window{}, FetchedAt: now}
	if u.RateLimit != nil {
		for _, w := range []*codexWindow{u.RateLimit.Primary, u.RateLimit.Secondary} {
			if w == nil {
				continue
			}
			minutes := w.WindowSeconds / 60
			win := Window{Name: windowName(minutes), Group: groupOf(minutes), UsedPercent: w.UsedPercent, WindowMinutes: minutes}
			if w.ResetAt > 0 {
				t := time.Unix(w.ResetAt, 0).UTC()
				win.ResetsAt = &t
			}
			r.Windows = append(r.Windows, win)
		}
	}
	if len(r.Windows) == 0 {
		return failure("codex", now, CodeFormat, errors.New("Codex reported no limits for this plan"))
	}
	return r
}

type codexAuth struct {
	Tokens *struct {
		AccessToken string `json:"access_token"`
		AccountID   string `json:"account_id"`
	} `json:"tokens"`
	APIKey *string `json:"OPENAI_API_KEY"`
}

// ParseCodexCreds reads Codex's auth.json.
func ParseCodexCreds(doc []byte) (CodexCreds, error) {
	var a codexAuth
	if err := json.Unmarshal(doc, &a); err != nil {
		return CodexCreds{}, fmt.Errorf("cannot read the Codex sign-in: %w", err)
	}
	if a.Tokens == nil || a.Tokens.AccessToken == "" {
		if a.APIKey != nil && *a.APIKey != "" {
			return CodexCreds{}, errAPIKey
		}
		return CodexCreds{}, errSignedOut
	}
	return CodexCreds{AccessToken: a.Tokens.AccessToken, AccountID: a.Tokens.AccountID}, nil
}

// CodexHome is $CODEX_HOME, or ~/.codex.
func CodexHome() (string, error) {
	if d := os.Getenv("CODEX_HOME"); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".codex"), nil
}

// ReadCodexCreds reads $CODEX_HOME/auth.json.
func ReadCodexCreds() (CodexCreds, error) {
	dir, err := CodexHome()
	if err != nil {
		return CodexCreds{}, err
	}
	doc, err := os.ReadFile(filepath.Join(dir, "auth.json"))
	if errors.Is(err, os.ErrNotExist) {
		return CodexCreds{}, errSignedOut
	}
	if err != nil {
		return CodexCreds{}, err
	}
	return ParseCodexCreds(doc)
}
