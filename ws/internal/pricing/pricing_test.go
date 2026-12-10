package pricing

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const table = `{
 "sample_spec": {"input_cost_per_token": "x"},
 "claude-opus-5-5": {"input_cost_per_token": 4e-06, "output_cost_per_token": 2e-05, "cache_read_input_token_cost": 2e-07,
   "cache_creation_input_token_cost": 5e-06, "cache_creation_input_token_cost_above_1hr": 8e-06},
 "claude-haiku-5-5": {"input_cost_per_token": 2.5e-07, "output_cost_per_token": 1.25e-06, "cache_read_input_token_cost": 2.5e-08,
   "cache_creation_input_token_cost": 3e-07, "cache_creation_input_token_cost_above_1hr": 5e-07,
   "input_cost_per_token_above_100k_tokens": 5e-07, "output_cost_per_token_above_100k_tokens": 2.5e-06,
   "cache_read_input_token_cost_above_100k_tokens": 5e-08, "cache_creation_input_token_cost_above_1hr_above_100k_tokens": 1e-06,
   "input_cost_per_token_above_100k_tokens_batches": 1},
 "gpt-6-astra": {"input_cost_per_token": 1e-06, "output_cost_per_token": 8e-06, "cache_read_input_token_cost": 1e-07,
   "input_cost_per_token_above_272k_tokens": 2e-06},
 "dall-e": {"output_cost_per_pixel": 1}
}`

func near(a, b float64) bool { return math.Abs(a-b) < 1e-12 }

func parsed(t *testing.T) Table {
	t.Helper()
	tab, err := Parse(strings.NewReader(table))
	if err != nil {
		t.Fatal(err)
	}
	return tab
}

func TestParseAndLookup(t *testing.T) {
	tab := parsed(t)
	if len(tab) != 3 {
		t.Fatalf("table = %v", tab)
	}
	if _, ok := tab.Lookup("claude-opus-5-5-20261101"); !ok {
		t.Fatal("dated lookup failed")
	}
	if _, ok := tab.Lookup("unknown-model"); ok {
		t.Error("unknown model found")
	}
}

func TestOneHourCacheWritesHaveTheirOwnPrice(t *testing.T) {
	opus := parsed(t)["claude-opus-5-5"]
	got, ok := opus.Cost(Usage{Input: 10, Output: 100, CacheRead: 1000, CacheWrite: 300, CacheWrite1h: 200, Prompt: 1310})
	want := 10*4e-06 + 100*2e-05 + 1000*2e-07 + 100*5e-06 + 200*8e-06
	if !ok || !near(got, want) {
		t.Fatalf("cost = %v, %v; want %v", got, ok, want)
	}
	// A model without a one-hour price can't price one-hour writes.
	if _, ok := parsed(t)["gpt-6-astra"].Cost(Usage{CacheWrite: 5, CacheWrite1h: 5}); ok {
		t.Error("priced one-hour writes without a price")
	}
}

func TestLongPromptsUseTheirTier(t *testing.T) {
	haiku := parsed(t)["claude-haiku-5-5"]
	if haiku.Above != 100_000 || haiku.Long == nil {
		t.Fatalf("tier = %d %+v", haiku.Above, haiku.Long)
	}
	short, _ := haiku.Cost(Usage{Input: 1000, Output: 10, Prompt: 1000})
	if want := 1000*2.5e-07 + 10*1.25e-06; !near(short, want) {
		t.Errorf("short = %v, want %v", short, want)
	}
	long, _ := haiku.Cost(Usage{Input: 1000, Output: 10, CacheRead: 150_000, CacheWrite: 10, CacheWrite1h: 10, Prompt: 151_010})
	// The tier leaves out the five-minute write price: it keeps the usual one.
	if want := 1000*5e-07 + 10*2.5e-06 + 150_000*5e-08 + 10*1e-06; !near(long, want) {
		t.Errorf("long = %v, want %v", long, want)
	}
	gpt := parsed(t)["gpt-6-astra"]
	if gpt.Above != 272_000 || gpt.Long.Output != 8e-06 || gpt.Long.Input != 2e-06 {
		t.Errorf("gpt tier = %d %+v", gpt.Above, gpt.Long)
	}
}

func TestLoaderKeepsTheTableForADay(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(table))
	}))
	defer srv.Close()
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	l := &Loader{Client: srv.Client(), URL: srv.URL, Cache: filepath.Join(t.TempDir(), "p.json"), Now: func() time.Time { return now }}
	for range 2 {
		tab, err := l.Load(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if p := tab["claude-opus-5-5"]; p.CacheWrite1h == nil || *p.CacheWrite1h != 8e-06 {
			t.Fatalf("cached price = %+v", p)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("fetched %d times within a day", hits.Load())
	}
	now = now.Add(MaxAge + time.Minute)
	if _, err := l.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 {
		t.Fatalf("stale table was not fetched again")
	}
}

func TestLoaderReportsFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }))
	defer srv.Close()
	l := &Loader{Client: srv.Client(), URL: srv.URL, Cache: filepath.Join(t.TempDir(), "p.json"), Now: time.Now}
	if _, err := l.Load(context.Background()); err == nil {
		t.Fatal("no error for a failed fetch")
	}
}
