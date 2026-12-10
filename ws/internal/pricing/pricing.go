// Package pricing estimates what tokens would cost at API list prices, from
// LiteLLM's public price table (the table ccusage and similar tools use). The
// table is kept for a day; it is never guessed: a model it lacks has no cost,
// and neither has a request whose kind of tokens the table does not price.
package pricing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// URL is LiteLLM's model price table.
const URL = "https://raw.githubusercontent.com/BerriAI/litellm/main/model_prices_and_context_window.json"

// MaxAge is how long a fetched table is used before it is fetched again.
const MaxAge = 24 * time.Hour

// Rates are US dollars per token. CacheWrite1h is nil when the table has no
// price for one-hour cache writes.
type Rates struct {
	Input        float64  `json:"input"`
	Output       float64  `json:"output"`
	CacheRead    float64  `json:"cache_read"`
	CacheWrite   float64  `json:"cache_write"` // five-minute cache writes
	CacheWrite1h *float64 `json:"cache_write_1h"`
}

// Price is a model's rates, and the rates of requests whose prompt is longer
// than Above tokens when the model prices those higher.
type Price struct {
	Rates
	Above int64  `json:"above,omitempty"`
	Long  *Rates `json:"long,omitempty"`
}

// Usage is the tokens of one request, or of requests of the same prompt size.
type Usage struct {
	Input        int64 // not read from or written to the cache
	Output       int64
	CacheRead    int64
	CacheWrite   int64 // every cache write, the one-hour ones included
	CacheWrite1h int64
	Prompt       int64 // the request's prompt: input, cache reads and cache writes
}

// Cost is the price of the usage, or false when the table can't price it.
func (p Price) Cost(u Usage) (float64, bool) {
	r := p.Rates
	if p.Long != nil && u.Prompt > p.Above {
		r = *p.Long
	}
	cost := float64(u.Input)*r.Input + float64(u.Output)*r.Output + float64(u.CacheRead)*r.CacheRead +
		float64(u.CacheWrite-u.CacheWrite1h)*r.CacheWrite
	if u.CacheWrite1h > 0 {
		if r.CacheWrite1h == nil {
			return 0, false
		}
		cost += float64(u.CacheWrite1h) * *r.CacheWrite1h
	}
	return cost, true
}

// Table is prices by model name.
type Table map[string]Price

var dated = regexp.MustCompile(`-\d{8}$`)

// Lookup finds a model's price: by its name, then without a -YYYYMMDD release date.
func (t Table) Lookup(model string) (Price, bool) {
	if p, ok := t[model]; ok {
		return p, true
	}
	p, ok := t[dated.ReplaceAllString(model, "")]
	return p, ok
}

var tierKey = regexp.MustCompile(`^input_cost_per_token_above_(\d+)k_tokens$`)

// entry reads one model of LiteLLM's table.
func entry(fields map[string]json.RawMessage) (Price, bool) {
	num := func(key string) *float64 {
		raw, ok := fields[key]
		if !ok {
			return nil
		}
		var v float64
		if json.Unmarshal(raw, &v) != nil {
			return nil
		}
		return &v
	}
	rates := func(suffix string, base *Rates) (Rates, bool) {
		in, out := num("input_cost_per_token"+suffix), num("output_cost_per_token"+suffix)
		if base == nil && (in == nil || out == nil) {
			return Rates{}, false
		}
		r := Rates{}
		if base != nil {
			r = *base // a long-prompt rate the table leaves out is the usual rate
		}
		set := func(dst *float64, v *float64) {
			if v != nil {
				*dst = *v
			}
		}
		set(&r.Input, in)
		set(&r.Output, out)
		set(&r.CacheRead, num("cache_read_input_token_cost"+suffix))
		set(&r.CacheWrite, num("cache_creation_input_token_cost"+suffix))
		if v := num("cache_creation_input_token_cost_above_1hr" + suffix); v != nil {
			r.CacheWrite1h = v
		}
		return r, true
	}
	base, ok := rates("", nil)
	if !ok {
		return Price{}, false
	}
	p := Price{Rates: base}
	var tiers []int64
	for key := range fields {
		if m := tierKey.FindStringSubmatch(key); m != nil {
			k, _ := strconv.ParseInt(m[1], 10, 64)
			tiers = append(tiers, k)
		}
	}
	if len(tiers) > 0 {
		k := slices.Min(tiers)
		long, _ := rates(fmt.Sprintf("_above_%dk_tokens", k), &base)
		p.Above, p.Long = k*1000, &long
	}
	return p, true
}

// Parse reads LiteLLM's table, keeping models with both token prices.
func Parse(r io.Reader) (Table, error) {
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(r).Decode(&raw); err != nil {
		return nil, fmt.Errorf("read the price table: %w", err)
	}
	t := Table{}
	for name, doc := range raw {
		var fields map[string]json.RawMessage
		if json.Unmarshal(doc, &fields) != nil {
			continue
		}
		if p, ok := entry(fields); ok {
			t[name] = p
		}
	}
	if len(t) == 0 {
		return nil, fmt.Errorf("the price table lists no models")
	}
	return t, nil
}

// Loader keeps the table in a cache file.
type Loader struct {
	Client *http.Client
	URL    string
	Cache  string
	Now    func() time.Time
}

type cached struct {
	FetchedAt time.Time `json:"fetched_at"`
	Prices    Table     `json:"prices"`
}

// Load returns the cached table while it is younger than MaxAge, else fetches it.
func (l *Loader) Load(ctx context.Context) (Table, error) {
	if doc, err := os.ReadFile(l.Cache); err == nil {
		var c cached
		if json.Unmarshal(doc, &c) == nil && len(c.Prices) > 0 && l.Now().Sub(c.FetchedAt) < MaxAge {
			return c.Prices, nil
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.URL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := l.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch the price table: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch the price table: %s", resp.Status)
	}
	t, err := Parse(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	doc, err := json.Marshal(cached{FetchedAt: l.Now(), Prices: t})
	if err != nil {
		return nil, err
	}
	if err := writeAtomic(l.Cache, doc); err != nil {
		return nil, err
	}
	return t, nil
}

// writeAtomic replaces a file through a temporary one of its own, so two
// writers at once never mix their files.
func writeAtomic(path string, doc []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".prices-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(doc)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
