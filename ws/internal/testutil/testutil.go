// Package testutil builds real git projects for tests: bare remotes and
// clones in a temporary folder, isolated from the user's git config.
package testutil

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/pathx"
)

// Fixture is a project root with one clone per repository.
type Fixture struct {
	Base string // canonical temp folder holding everything
	Root string // project root
}

// Isolate points git at an empty config with a fixed identity.
func Isolate(t *testing.T) {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	content := "[init]\n\tdefaultBranch = master\n[user]\n\tname = Test\n\temail = test@example.com\n[advice]\n\tdetachedHead = false\n"
	if err := os.WriteFile(cfg, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// Git runs git in dir and fails the test on error.
func Git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := gitx.Run(context.Background(), dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// NewProject creates a project root named Proj with a clone of a fresh
// remote for every repo and writes config as its .ws.json, listing every
// repo that config does not list yet.
func NewProject(t *testing.T, config string, repos ...string) *Fixture {
	t.Helper()
	Isolate(t)
	base, err := pathx.Canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &Fixture{Base: base, Root: filepath.Join(base, "Proj")}
	if err := os.MkdirAll(f.Root, 0o750); err != nil {
		t.Fatal(err)
	}
	WriteFile(t, filepath.Join(f.Root, ".ws.json"), config)
	for _, r := range repos {
		f.AddRepo(t, r)
	}
	return f
}

// AddRepo clones a new repository into the root and lists it in .ws.json
// with its remote as URL.
func (f *Fixture) AddRepo(t *testing.T, name string) {
	t.Helper()
	f.CloneRepo(t, name)
	f.list(t, name, f.Remote(name))
}

// InitRepo makes name in the root a new repository without origin and
// without commits, and lists it in .ws.json.
func (f *Fixture) InitRepo(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(f.Root, name)
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	Git(t, dir, "init", "--quiet")
	f.list(t, name, "")
	return dir
}

// list adds name to the repos of .ws.json, with url unless it is empty or
// the config names one.
func (f *Fixture) list(t *testing.T, name, url string) {
	t.Helper()
	path := filepath.Join(f.Root, ".ws.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	repos, _ := cfg["repos"].(map[string]any)
	if repos == nil {
		repos = map[string]any{}
	}
	rc, _ := repos[name].(map[string]any)
	if rc == nil {
		rc = map[string]any{}
	}
	if _, ok := rc["url"]; !ok && url != "" {
		rc["url"] = url
	}
	repos[name] = rc
	cfg["repos"] = repos
	out, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	WriteFile(t, path, string(out))
}

// CloneRepo creates a remote with one commit on master and clones it into the
// root without listing it in .ws.json.
func (f *Fixture) CloneRepo(t *testing.T, name string) {
	t.Helper()
	remote := f.Remote(name)
	Git(t, f.Base, "init", "--quiet", "--bare", remote)
	seed := filepath.Join(f.Base, "seed", name)
	Git(t, f.Base, "clone", "--quiet", remote, seed)
	WriteFile(t, filepath.Join(seed, "README.md"), name+"\n")
	Commit(t, seed, "initial")
	Git(t, seed, "push", "--quiet", "origin", "HEAD:refs/heads/master")
	Git(t, f.Base, "clone", "--quiet", remote, filepath.Join(f.Root, name))
}

// Remote is the bare remote of repo.
func (f *Fixture) Remote(repo string) string {
	return filepath.Join(f.Base, "remotes", repo+".git")
}

// Commit stages everything in dir and commits it.
func Commit(t *testing.T, dir, msg string) {
	t.Helper()
	Git(t, dir, "add", "-A")
	Git(t, dir, "commit", "--quiet", "-m", msg)
}

// WriteFile writes content to path, creating its folder.
func WriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// PushFromOther commits a file to branch of repo's remote from a separate clone.
func (f *Fixture) PushFromOther(t *testing.T, repo, branch, file string) {
	t.Helper()
	dir := filepath.Join(f.Base, "other", repo)
	if _, err := os.Stat(dir); err != nil {
		Git(t, f.Base, "clone", "--quiet", f.Remote(repo), dir)
	}
	Git(t, dir, "fetch", "--quiet", "origin")
	if _, ok, _ := gitx.Commit(context.Background(), dir, "origin/"+branch); ok {
		Git(t, dir, "switch", "--quiet", "-C", branch, "origin/"+branch)
	} else {
		Git(t, dir, "switch", "--quiet", "-C", branch, "origin/master")
	}
	WriteFile(t, filepath.Join(dir, file), file+"\n")
	Commit(t, dir, "add "+file)
	Git(t, dir, "push", "--quiet", "origin", "HEAD:refs/heads/"+branch)
}

// NewMono creates a remote with one commit on master and clones it as the
// folder Proj, which has no .ws.json yet: a monorepo before ws init.
func NewMono(t *testing.T) *Fixture {
	t.Helper()
	Isolate(t)
	base, err := pathx.Canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &Fixture{Base: base, Root: filepath.Join(base, "Proj")}
	remote := f.Remote("Proj")
	Git(t, base, "init", "--quiet", "--bare", remote)
	seed := filepath.Join(base, "seed", "Proj")
	Git(t, base, "clone", "--quiet", remote, seed)
	WriteFile(t, filepath.Join(seed, "README.md"), "mono\n")
	WriteFile(t, filepath.Join(seed, ".gitignore"), ".env\nnode_modules/\n")
	WriteFile(t, filepath.Join(seed, "apps", "web", ".gitignore"), ".env.local\n")
	Commit(t, seed, "initial")
	Git(t, seed, "push", "--quiet", "origin", "HEAD:refs/heads/master")
	Git(t, base, "clone", "--quiet", remote, f.Root)
	return f
}
