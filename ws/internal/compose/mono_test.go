package compose

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/ws/internal/agent"
	"herdr-tools/ws/internal/project"
	"herdr-tools/ws/internal/testutil"
)

func TestNewRepository(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	p, err := New(ctx, load(t, f.Root), "lib", project.RepoConfig{Setup: []string{"make"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(p.Repos, ",") != "api,lib" || strings.Join(p.Repo("lib").Setup, " ") != "make" {
		t.Fatalf("project %+v", p)
	}
	if got := testutil.Git(t, p.RepoDir("lib"), "rev-list", "--count", "HEAD"); got != "1" {
		t.Fatalf("commits %s", got)
	}
	if _, err := New(ctx, p, "api", project.RepoConfig{}, false); err == nil {
		t.Fatal("a listed repository must be refused")
	}
	// Bad settings are refused before the folder is made.
	if _, err := New(ctx, p, "bad", project.RepoConfig{Copy: []string{"../x"}}, false); err == nil {
		t.Fatal("want a settings error")
	}
	if l, err := List(ctx, load(t, f.Root)); err != nil || len(l.Unlisted) != 0 {
		t.Fatalf("nothing may be left behind: %+v %v", l, err)
	}
}

func TestMonorepoComposition(t *testing.T) {
	f := testutil.NewMono(t)
	testutil.WriteFile(t, filepath.Join(f.Root, ".ws.json"), `{"root":{"url":"u"}}`)
	// A nested checkout of the monorepo is its own business, not a clone to add.
	testutil.Git(t, f.Root, "init", "--quiet", filepath.Join(f.Root, "vendor", "x"))
	p := load(t, f.Root)
	l, err := List(ctx, p)
	if err != nil || !l.Mono || len(l.Repos) != 1 || l.Repos[0].Name != "Proj" || l.Repos[0].URL != "u" || len(l.Unlisted) != 0 {
		t.Fatalf("listing %+v %v", l, err)
	}
	for name, err := range map[string]error{
		"add":   func() error { _, err := Add(ctx, f.Root, "x", project.RepoConfig{}); return err }(),
		"clone": func() error { _, err := Clone(ctx, p, "u", "x", project.RepoConfig{}); return err }(),
		"new":   func() error { _, err := New(ctx, p, "x", project.RepoConfig{}, false); return err }(),
		"rm":    func() error { _, err := Remove(ctx, p, "Proj", RemoveOptions{}); return err }(),
	} {
		if !errors.Is(err, project.ErrMono) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	setup := []string{"pnpm", "install"}
	if p, err = Set(f.Root, "Proj", Settings{Setup: &setup}); err != nil || strings.Join(p.Repo("Proj").Setup, " ") != "pnpm install" || p.Repo("Proj").URL != "u" {
		t.Fatalf("set %+v %v", p, err)
	}
	if _, err := Set(f.Root, "other", Settings{Setup: &setup}); err == nil {
		t.Fatal("another name must be refused")
	}
}

func TestFirstCommit(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	dir := f.InitRepo(t, "local")
	testutil.WriteFile(t, filepath.Join(dir, "a.txt"), "a\n")
	testutil.Git(t, dir, "add", "a.txt")
	p := load(t, f.Root)
	l, err := List(ctx, p)
	if err != nil || l.Repos[0].Unborn || !l.Repos[1].Unborn {
		t.Fatalf("listing %+v %v", l, err)
	}
	if err := FirstCommit(ctx, p, "nope"); err == nil {
		t.Fatal("an unlisted repository must be refused")
	}
	if err := FirstCommit(ctx, p, "local"); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Git(t, dir, "status", "--porcelain"); got != "A  a.txt" {
		t.Fatalf("the index must stay: %q", got)
	}
	if err := FirstCommit(ctx, p, "local"); err == nil {
		t.Fatal("a repository with commits must be refused")
	}
}

func TestSetAgents(t *testing.T) {
	f := testutil.NewMono(t)
	testutil.WriteFile(t, filepath.Join(f.Root, ".ws.json"), `{"root":{}}`)
	task := &agent.Profile{Agent: "claude", Model: "opus", Effort: "high"}
	p, err := SetAgents(f.Root, AgentChange{Task: task})
	if err != nil || *p.Config.Agents.Task != *task || p.Config.Agents.Commit != nil {
		t.Fatalf("%+v %v", p.Config.Agents, err)
	}
	if _, err := SetAgents(f.Root, AgentChange{Commit: &agent.Profile{Agent: "claude", Model: "--x"}}); err == nil {
		t.Fatal("a bad profile must be refused")
	}
	if p, err = SetAgents(f.Root, AgentChange{ClearTask: true}); err != nil || p.Config.Agents != nil {
		t.Fatalf("clearing every profile drops agents: %+v %v", p.Config.Agents, err)
	}
	data, _ := os.ReadFile(filepath.Join(f.Root, ".ws.json"))
	if strings.Contains(string(data), "agents") {
		t.Fatalf("config %s", data)
	}
}
