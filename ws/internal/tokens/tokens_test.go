package tokens

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func init() { time.Local = time.UTC }

func write(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appendTo(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
	// Make sure the size or time differs from the cached state.
	later := time.Now().Add(time.Second)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
}

func claudeAnswer(id, req, ts, cwd, model string, in, out, cr, cw int) string {
	return `{"type":"assistant","timestamp":"` + ts + `","cwd":"` + cwd + `","requestId":"` + req +
		`","message":{"id":"` + id + `","model":"` + model + `","usage":{"input_tokens":` + itoa(in) +
		`,"output_tokens":` + itoa(out) + `,"cache_read_input_tokens":` + itoa(cr) +
		`,"cache_creation_input_tokens":` + itoa(cw) + `}}}`
}

func codexTotal(ts string, in, cached, out, reasoning int) string {
	u := `{"input_tokens":` + itoa(in) + `,"cached_input_tokens":` + itoa(cached) + `,"output_tokens":` + itoa(out) +
		`,"reasoning_output_tokens":` + itoa(reasoning) + `}`
	return `{"timestamp":"` + ts + `","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":` + u +
		`,"last_token_usage":` + u + `}}}`
}

func itoa(n int) string { return strconv.Itoa(n) }

func find(rows []Row, k Key) (Counts, bool) {
	for _, r := range rows {
		if r.Key == k {
			return r.Counts, true
		}
	}
	return Counts{}, false
}

func TestClaudeAnswersCountOnceAcrossTranscripts(t *testing.T) {
	dir := t.TempDir()
	a := claudeAnswer("m1", "r1", "2026-12-09T10:00:00Z", "/p/app", "claude-opus-5-5", 10, 20, 300, 40)
	b := claudeAnswer("m2", "r2", "2026-12-10T10:00:00Z", "/p/app", "claude-opus-5-5", 1, 2, 3, 4)
	write(t, filepath.Join(dir, "claude", "p1", "s1.jsonl"),
		`{"type":"user","message":{"content":"hi"}}`, a,
		`{"type":"assistant","message":{"model":"<synthetic>","usage":{"input_tokens":5}},"timestamp":"2026-12-09T10:00:00Z"}`)
	// A resumed session copies the earlier answer into a new transcript.
	write(t, filepath.Join(dir, "claude", "p1", "s2.jsonl"), a, b)
	s := &Scanner{Sources: []Source{{"claude", filepath.Join(dir, "claude")}}}
	res, err := s.Scan(context.Background(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := find(res.Rows, Key{"2026-12-09", "claude", "claude-opus-5-5", "/p/app"})
	if !ok || got != (Counts{Input: 10, Output: 20, CacheRead: 300, CacheWrite: 40, Turns: 1}) {
		t.Fatalf("day 1 = %+v (%v); rows %+v", got, ok, res.Rows)
	}
	if res.Files != 2 || len(res.Rows) != 2 {
		t.Fatalf("files %d rows %+v", res.Files, res.Rows)
	}
	res, _ = s.Scan(context.Background(), "2026-12-10", nil)
	if len(res.Rows) != 1 || res.Rows[0].Day != "2026-12-10" {
		t.Fatalf("since filter rows = %+v", res.Rows)
	}
}

func TestCodexCountsGrowthOfTheRunningTotal(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "codex", "2026", "12", "10", "rollout-1.jsonl"),
		`{"timestamp":"2026-12-10T09:00:00Z","type":"session_meta","payload":{"id":"x","cwd":"/p/api"}}`,
		`{"timestamp":"2026-12-10T09:00:01Z","type":"turn_context","payload":{"model":"gpt-6","cwd":"/p/api"}}`,
		codexTotal("2026-12-10T09:01:00Z", 1000, 400, 50, 10),
		codexTotal("2026-12-10T09:01:01Z", 1000, 400, 50, 10), // repeated: nothing new
		codexTotal("2026-12-10T09:02:00Z", 1500, 600, 80, 20),
		`{"timestamp":"2026-12-10T09:03:00Z","type":"event_msg","payload":{"type":"token_count","info":null}}`,
	)
	s := &Scanner{Sources: []Source{{"codex", filepath.Join(dir, "codex")}}}
	res, err := s.Scan(context.Background(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := find(res.Rows, Key{"2026-12-10", "codex", "gpt-6", "/p/api"})
	want := Counts{Input: 900, CacheRead: 600, Output: 80, Reasoning: 20, Turns: 2}
	if !ok || got != want {
		t.Fatalf("codex = %+v, want %+v; rows %+v", got, want, res.Rows)
	}
}

func TestCodexTotalThatStartsOverUsesTheLastAnswer(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "codex", "r.jsonl"),
		`{"timestamp":"2026-12-10T09:00:01Z","type":"turn_context","payload":{"model":"gpt-6"}}`,
		codexTotal("2026-12-10T09:01:00Z", 1000, 0, 100, 0),
		codexTotal("2026-12-10T09:02:00Z", 300, 0, 30, 0), // compacted: total restarts
	)
	s := &Scanner{Sources: []Source{{"codex", filepath.Join(dir, "codex")}}}
	res, err := s.Scan(context.Background(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := find(res.Rows, Key{"2026-12-10", "codex", "gpt-6", ""})
	if got.Input != 1300 || got.Output != 130 || got.Turns != 2 {
		t.Fatalf("codex = %+v", got)
	}
}

func TestCacheReadsOnlyAppendedLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "claude", "p", "s.jsonl")
	write(t, path, claudeAnswer("m1", "r1", "2026-12-10T10:00:00Z", "/p", "claude-x", 1, 1, 0, 0))
	s := &Scanner{Sources: []Source{{"claude", filepath.Join(dir, "claude")}}, Cache: filepath.Join(dir, "cache", "tokens.gob")}
	first, err := s.Scan(context.Background(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.Scan(context.Background(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if again.ReadBytes != 0 || len(again.Rows) != 1 {
		t.Fatalf("unchanged scan read %d bytes, rows %+v", again.ReadBytes, again.Rows)
	}
	// A line still being written is left for the next scan.
	next := claudeAnswer("m2", "r2", "2026-12-10T11:00:00Z", "/p", "claude-x", 2, 2, 0, 0)
	appendTo(t, path, next[:20])
	partial, err := s.Scan(context.Background(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := find(partial.Rows, Key{"2026-12-10", "claude", "claude-x", "/p"}); c.Turns != 1 {
		t.Fatalf("partial line counted: %+v", c)
	}
	appendTo(t, path, next[20:]+"\n")
	last, err := s.Scan(context.Background(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := find(last.Rows, Key{"2026-12-10", "claude", "claude-x", "/p"})
	if c.Turns != 2 || c.Input != 3 {
		t.Fatalf("after append = %+v", c)
	}
	if last.ReadBytes >= first.ReadBytes+int64(len(next))+1 {
		t.Errorf("read %d bytes again: the cache was not used", last.ReadBytes)
	}
}

func TestRewrittenTranscriptIsReadAgain(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "claude", "s.jsonl")
	write(t, path,
		claudeAnswer("m1", "r1", "2026-12-10T10:00:00Z", "/p", "claude-x", 1, 1, 0, 0),
		claudeAnswer("m2", "r2", "2026-12-10T10:00:00Z", "/p", "claude-x", 1, 1, 0, 0))
	s := &Scanner{Sources: []Source{{"claude", filepath.Join(dir, "claude")}}, Cache: filepath.Join(dir, "c.gob")}
	if _, err := s.Scan(context.Background(), "", nil); err != nil {
		t.Fatal(err)
	}
	write(t, path, claudeAnswer("m3", "r3", "2026-12-10T10:00:00Z", "/p", "claude-x", 5, 5, 0, 0))
	res, err := s.Scan(context.Background(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := find(res.Rows, Key{"2026-12-10", "claude", "claude-x", "/p"})
	if c.Turns != 1 || c.Input != 5 {
		t.Fatalf("rewritten = %+v", c)
	}
}

func TestMissingSourceIsEmpty(t *testing.T) {
	s := &Scanner{Sources: []Source{{"codex", filepath.Join(t.TempDir(), "none")}}}
	res, err := s.Scan(context.Background(), "", nil)
	if err != nil || len(res.Rows) != 0 {
		t.Fatalf("res %+v err %v", res, err)
	}
}

func TestClaudeOneHourCacheWritesAndPromptSize(t *testing.T) {
	dir := t.TempDir()
	line := `{"type":"assistant","timestamp":"2026-12-10T10:00:00Z","cwd":"/p","requestId":"r1","message":{"id":"m1","model":"claude-x",` +
		`"usage":{"input_tokens":3,"output_tokens":7,"cache_read_input_tokens":100,"cache_creation_input_tokens":50,` +
		`"cache_creation":{"ephemeral_1h_input_tokens":40,"ephemeral_5m_input_tokens":10}}}}`
	write(t, filepath.Join(dir, "claude", "s.jsonl"), line)
	s := &Scanner{Sources: []Source{{"claude", filepath.Join(dir, "claude")}}}
	var prompts []int64
	res, err := s.Scan(context.Background(), "", func(r Record) (float64, bool) {
		prompts = append(prompts, r.Prompt)
		return float64(r.CacheWrite1h), true
	})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := find(res.Rows, Key{"2026-12-10", "claude", "claude-x", "/p"})
	if c.CacheWrite != 50 || c.CacheWrite1h != 40 {
		t.Fatalf("counts = %+v", c)
	}
	if len(prompts) != 1 || prompts[0] != 153 {
		t.Fatalf("prompts = %v", prompts)
	}
	if res.Rows[0].Cost == nil || *res.Rows[0].Cost != 40 {
		t.Fatalf("cost = %v", res.Rows[0].Cost)
	}
}

func TestRowWithAnUnpricedAnswerHasNoCost(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "claude", "s.jsonl"),
		claudeAnswer("m1", "r1", "2026-12-10T10:00:00Z", "/p", "claude-x", 1, 1, 0, 0),
		claudeAnswer("m2", "r2", "2026-12-10T10:00:01Z", "/p", "claude-x", 1, 1, 0, 9))
	s := &Scanner{Sources: []Source{{"claude", filepath.Join(dir, "claude")}}}
	res, err := s.Scan(context.Background(), "", func(r Record) (float64, bool) { return 1, r.CacheWrite == 0 })
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows[0].Cost != nil {
		t.Fatalf("cost = %v, want none", *res.Rows[0].Cost)
	}
	res, _ = s.Scan(context.Background(), "", nil)
	if res.Rows[0].Cost != nil {
		t.Fatal("cost without prices")
	}
}

func TestCodexAnswerCopiedToAnotherTranscriptCountsOnce(t *testing.T) {
	dir := t.TempDir()
	head := `{"timestamp":"2026-12-10T09:00:01Z","type":"turn_context","payload":{"model":"gpt-6"}}`
	answer := codexTotal("2026-12-10T09:01:00Z", 1000, 400, 50, 10)
	write(t, filepath.Join(dir, "codex", "a.jsonl"), head, answer)
	write(t, filepath.Join(dir, "codex", "b.jsonl"), head, answer, codexTotal("2026-12-10T09:05:00Z", 1500, 400, 80, 10))
	s := &Scanner{Sources: []Source{{"codex", filepath.Join(dir, "codex")}}}
	res, err := s.Scan(context.Background(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := find(res.Rows, Key{"2026-12-10", "codex", "gpt-6", ""})
	if c.Turns != 2 || c.Input+c.CacheRead != 1500 || c.Output != 80 {
		t.Fatalf("codex = %+v", c)
	}
}

func TestTranscriptWrittenAnewAndLongerIsReadAgain(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "claude", "s.jsonl")
	write(t, path, claudeAnswer("m1", "r1", "2026-12-10T10:00:00Z", "/p", "claude-x", 1, 1, 0, 0))
	s := &Scanner{Sources: []Source{{"claude", filepath.Join(dir, "claude")}}, Cache: filepath.Join(dir, "c.gob")}
	if _, err := s.Scan(context.Background(), "", nil); err != nil {
		t.Fatal(err)
	}
	// Replaced by a longer transcript with other answers: an append would keep m1.
	write(t, path,
		claudeAnswer("m7", "r7", "2026-12-10T10:00:00Z", "/p", "claude-x", 5, 5, 0, 0),
		claudeAnswer("m8", "r8", "2026-12-10T10:00:00Z", "/p", "claude-x", 5, 5, 0, 0))
	later := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	res, err := s.Scan(context.Background(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := find(res.Rows, Key{"2026-12-10", "claude", "claude-x", "/p"})
	if c.Turns != 2 || c.Input != 10 {
		t.Fatalf("rewritten = %+v", c)
	}
}
