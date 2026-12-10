package project

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func makeRoot(t *testing.T, cfg string, repos ...string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "Proj")
	for _, r := range repos {
		if err := os.MkdirAll(filepath.Join(root, r, ".git"), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "notes"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ConfigFile), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestLoad(t *testing.T) {
	root := makeRoot(t, `{"link":["AGENTS.md"],"copy":["go.work"],"repos":{"web":{"url":"git@x:web.git","copy":[".env"],"setup":["npm","ci"]},"lib":{}}}`, "web", "api")
	p, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	// The listed repositories only: api is a clone the config does not list,
	// lib is listed and missing on disk.
	if !reflect.DeepEqual(p.Repos, []string{"lib", "web"}) {
		t.Fatalf("repos %v", p.Repos)
	}
	if p.Repo("web").URL != "git@x:web.git" {
		t.Fatalf("url %q", p.Repo("web").URL)
	}
	want, _ := filepath.EvalSymlinks(filepath.Dir(root))
	if p.TasksDir() != filepath.Join(want, "Proj.tasks") {
		t.Fatalf("tasks dir %s", p.TasksDir())
	}
	if got := p.Repo("web").Setup; !reflect.DeepEqual(got, []string{"npm", "ci"}) {
		t.Fatalf("setup %v", got)
	}
}

func TestLoadRejects(t *testing.T) {
	cases := map[string]string{
		"unknown field": `{"linkz":[],"repos":{"api":{}}}`,
		"nested link":   `{"link":["a/b"],"repos":{"api":{}}}`,
		"reserved":      `{"copy":[".ws.json"],"repos":{"api":{}}}`,
		"repo name":     `{"link":["api"],"repos":{"api":{}}}`,
		"duplicate":     `{"link":["x"],"copy":["x"],"repos":{"api":{}}}`,
		"nested repo":   `{"repos":{"a/b":{}}}`,
		"reserved repo": `{"repos":{".git":{}}}`,
		"escaping copy": `{"repos":{"api":{"copy":["../x"]}}}`,
		"git copy":      `{"repos":{"api":{"copy":[".git/config"]}}}`,
		"empty setup":   `{"repos":{"api":{"setup":[]}}}`,
		"absolute copy": `{"repos":{"api":{"copy":["/etc/hosts"]}}}`,
		"wrong type":    `{"link":[1],"repos":{"api":{}}}`,
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(makeRoot(t, cfg, "api")); err == nil {
				t.Fatal("want error")
			}
		})
	}
}

func TestLoadNeedsRepos(t *testing.T) {
	_, err := Load(makeRoot(t, `{}`, "api"))
	if err == nil || !strings.Contains(err.Error(), "lists no repository") {
		t.Fatalf("got %v", err)
	}
}

func TestDetect(t *testing.T) {
	root := makeRoot(t, `{"repos":{"web":{}}}`, "web", "api")
	got, err := Detect(root)
	if err != nil || !reflect.DeepEqual(got, []string{"api", "web"}) {
		t.Fatalf("detect %v %v", got, err)
	}
}

func TestCreateNeverReplaces(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Proj")
	if err := os.MkdirAll(filepath.Join(root, "api", ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Repos: map[string]RepoConfig{"api": {URL: "u"}}}
	if _, err := Create(root, cfg); err != nil {
		t.Fatal(err)
	}
	p, err := Load(root)
	if err != nil || p.Repo("api").URL != "u" {
		t.Fatalf("load after create: %v", err)
	}
	if _, err := Create(root, Config{Repos: map[string]RepoConfig{"api": {}}}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("second create: %v", err)
	}
	if p, _ := Load(root); p.Repo("api").URL != "u" {
		t.Fatal("create replaced the config")
	}
	if _, err := Create(root, Config{}); err == nil {
		t.Fatal("create must refuse an empty project")
	}
}

func TestUpdate(t *testing.T) {
	root := makeRoot(t, `{"repos":{"api":{}}}`, "api", "web")
	p, err := Update(root, func(c *Config) error {
		c.Repos["web"] = RepoConfig{Setup: []string{"npm", "ci"}}
		return nil
	})
	if err != nil || !reflect.DeepEqual(p.Repos, []string{"api", "web"}) {
		t.Fatalf("update: %v %v", p, err)
	}
	if p, _ := Load(root); !reflect.DeepEqual(p.Repo("web").Setup, []string{"npm", "ci"}) {
		t.Fatal("update was not written")
	}
	// An invalid result is not written.
	before, _ := os.ReadFile(filepath.Join(root, ConfigFile))
	if _, err := Update(root, func(c *Config) error { c.Repos = map[string]RepoConfig{}; return nil }); err == nil {
		t.Fatal("want error")
	}
	after, _ := os.ReadFile(filepath.Join(root, ConfigFile))
	if string(before) != string(after) {
		t.Fatal("invalid update changed the file")
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ConfigFile+".") {
			t.Fatalf("temporary file left: %s", e.Name())
		}
	}
}

func TestUpdateSerializesEdits(t *testing.T) {
	names := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	root := makeRoot(t, `{"repos":{"api":{}}}`, append(names, "api")...)
	var wg sync.WaitGroup
	for _, n := range names {
		wg.Go(func() {
			if _, err := Update(root, func(c *Config) error { c.Repos[n] = RepoConfig{}; return nil }); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	p, err := Load(root)
	if err != nil || len(p.Repos) != len(names)+1 {
		t.Fatalf("lost an edit: %v %v", p.Repos, err)
	}
}

func TestMonorepoConfig(t *testing.T) {
	root := makeRoot(t, `{"root":{"url":"u","copy":[".env"],"setup":["npm","ci"]}}`)
	p, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Mono() || !reflect.DeepEqual(p.Repos, []string{"Proj"}) || p.RepoDir("Proj") != p.Root || p.Repo("Proj").URL != "u" {
		t.Fatalf("project %+v", p)
	}
	if got := p.TaskRepoDir("/t/T-1", "Proj"); got != "/t/T-1" {
		t.Fatalf("task worktree %s", got)
	}
	for name, cfg := range map[string]string{
		"root and repos": `{"root":{},"repos":{"api":{}}}`,
		"root and link":  `{"root":{},"link":["AGENTS.md"]}`,
		"state copy":     `{"root":{"copy":[".ws-task.json"]}}`,
		"empty setup":    `{"root":{"setup":[]}}`,
	} {
		if _, err := Load(makeRoot(t, cfg)); err == nil {
			t.Fatalf("%s: want error", name)
		}
	}
}

func TestAgentsConfig(t *testing.T) {
	p, err := Load(makeRoot(t, `{"repos":{"api":{}},"agents":{"task":{"agent":"claude","model":"opus","effort":"high"},"commit":{"agent":"codex"}}}`, "api"))
	if err != nil || p.Config.Agents.Task.Model != "opus" || p.Config.Agents.Commit.Agent != "codex" {
		t.Fatalf("%+v %v", p, err)
	}
	for name, cfg := range map[string]string{
		"flag as model":    `{"repos":{"api":{}},"agents":{"task":{"agent":"claude","model":"-x"}}}`,
		"unknown field":    `{"repos":{"api":{}},"agents":{"task":{"agent":"claude","temp":1}}}`,
		"model of unknown": `{"repos":{"api":{}},"agents":{"commit":{"agent":"gemini","model":"x"}}}`,
		"no agent":         `{"repos":{"api":{}},"agents":{"task":{}}}`,
	} {
		if _, err := Load(makeRoot(t, cfg, "api")); err == nil {
			t.Fatalf("%s: want error", name)
		}
	}
}
