package scan

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"herdr-tools/ws/internal/project"
	"herdr-tools/ws/internal/testutil"
)

// clones makes a folder of clones without a config, like a fresh ~/Work/bdi.
func clones(t *testing.T, repos ...string) *testutil.Fixture {
	t.Helper()
	f := testutil.NewProject(t, `{}`)
	if err := os.Remove(filepath.Join(f.Root, project.ConfigFile)); err != nil {
		t.Fatal(err)
	}
	for _, r := range repos {
		f.CloneRepo(t, r)
	}
	return f
}

func TestScanFolderOfClones(t *testing.T) {
	f := clones(t, "back", "front")
	testutil.WriteFile(t, filepath.Join(f.Root, "front", "package-lock.json"), "{}")
	testutil.WriteFile(t, filepath.Join(f.Root, "AGENTS.md"), "x")
	testutil.WriteFile(t, filepath.Join(f.Root, "go.work"), "x")
	if err := os.Mkdir(filepath.Join(f.Root, "notes"), 0o750); err != nil {
		t.Fatal(err)
	}
	r, err := Scan(context.Background(), f.Root)
	if err != nil {
		t.Fatal(err)
	}
	want := []Repo{
		{Name: "back", URL: f.Remote("back"), Copy: []string{}},
		{Name: "front", URL: f.Remote("front"), Setup: []string{"npm", "ci"}, Hint: "package-lock.json", Copy: []string{}},
	}
	if r.Kind != KindRepos || !reflect.DeepEqual(r.Repos, want) {
		t.Fatalf("scan %+v", r)
	}
	if !reflect.DeepEqual(r.Link, []string{"AGENTS.md"}) || !reflect.DeepEqual(r.Copy, []string{"go.work"}) {
		t.Fatalf("link %v copy %v", r.Link, r.Copy)
	}
	if _, err := os.Stat(filepath.Join(f.Root, project.ConfigFile)); err == nil {
		t.Fatal("scan must change nothing")
	}
}

func TestScanKinds(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	cases := map[string]struct {
		dir  string
		kind Kind
	}{
		"project root":   {f.Root, KindProject},
		"inside project": {filepath.Join(f.Root, "api"), KindProject},
		"plain checkout": {filepath.Join(f.Base, "seed", "api"), KindRepo},
		"no clones":      {filepath.Join(f.Base, "remotes"), KindFolder},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r, err := Scan(context.Background(), c.dir)
			if err != nil || r.Kind != c.kind {
				t.Fatalf("kind %v, want %s: %v", r, c.kind, err)
			}
		})
	}
	if r, _ := Scan(context.Background(), f.Root); r.Project != "Proj" || r.Root != f.Root {
		t.Fatalf("project report %+v", r)
	}
}

func TestInit(t *testing.T) {
	f := clones(t, "back", "front", "old")
	cfg := project.Config{Repos: map[string]project.RepoConfig{"back": {}, "front": {Setup: []string{"npm", "ci"}}}}
	p, err := Init(context.Background(), f.Root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	// Only the chosen clones; each gets its origin URL.
	if !reflect.DeepEqual(p.Repos, []string{"back", "front"}) || p.Repo("back").URL != f.Remote("back") {
		t.Fatalf("project %+v", p)
	}
	if _, err := Init(context.Background(), f.Root, cfg); err == nil || !strings.Contains(err.Error(), "ws project already") {
		t.Fatalf("second init: %v", err)
	}
}

func TestInitRefusesUnknownClone(t *testing.T) {
	f := clones(t, "back")
	_, err := Init(context.Background(), f.Root, project.Config{Repos: map[string]project.RepoConfig{"nope": {}}})
	if err == nil || !strings.Contains(err.Error(), "no git clone") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.Root, project.ConfigFile)); err == nil {
		t.Fatal("refused init wrote a config")
	}
}
