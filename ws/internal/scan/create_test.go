package scan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/ws/internal/project"
	"herdr-tools/ws/internal/testutil"
)

func TestScanCheckouts(t *testing.T) {
	f := testutil.NewMono(t)
	ctx := context.Background()
	testutil.Git(t, f.Root, "worktree", "add", "--quiet", "-b", "x", filepath.Join(f.Base, "wt"))
	notes := map[string]string{
		f.Root:                        "",
		filepath.Join(f.Root, "apps"): "inside the git checkout",
		filepath.Join(f.Base, "wt"):   "linked worktree",
	}
	for dir, note := range notes {
		r, err := Scan(ctx, dir)
		if err != nil || r.Kind != KindRepo {
			t.Fatalf("%s: %+v %v", dir, r, err)
		}
		if note == "" && (r.Mono == nil || r.Mono.Name != "Proj") || note != "" && (r.Mono != nil || !strings.Contains(r.Note, note)) {
			t.Fatalf("%s: mono %+v note %q", dir, r.Mono, r.Note)
		}
	}
	if _, err := Init(ctx, filepath.Join(f.Root, "apps"), project.Config{Root: &project.RepoConfig{}}); err == nil {
		t.Fatal("a folder inside a checkout must not become a project")
	}
	if _, err := Init(ctx, f.Root, project.Config{Repos: map[string]project.RepoConfig{"x": {}}}); err == nil {
		t.Fatal("a checkout becomes a monorepo, not a multi-repo project")
	}
}

func TestCreateMulti(t *testing.T) {
	f := testutil.NewProject(t, `{}`)
	ctx := context.Background()
	remote := f.Remote("lib")
	testutil.Git(t, f.Base, "init", "--quiet", "--bare", remote)
	dir := filepath.Join(f.Base, "New")
	if r, err := Scan(ctx, dir); err != nil || r.Kind != KindMissing || r.Dir != dir {
		t.Fatalf("scan of a missing folder: %+v %v", r, err)
	}
	p, err := Create(ctx, dir, CreateOptions{Layout: LayoutMulti, Clone: []string{remote}, New: []string{"app"}, FirstCommit: true})
	if err != nil {
		t.Fatal(err)
	}
	if p.Mono() || strings.Join(p.Repos, ",") != "app,lib" || p.Repo("lib").URL != remote || p.Repo("app").URL != "" {
		t.Fatalf("project %+v", p)
	}
	for _, repo := range p.Repos {
		if got := testutil.Git(t, p.RepoDir(repo), "rev-list", "--count", "HEAD"); got != "1" {
			t.Fatalf("%s: commits %s", repo, got)
		}
	}
}

func TestCreateUndoesOnFailure(t *testing.T) {
	f := testutil.NewProject(t, `{}`)
	ctx := context.Background()
	dir := filepath.Join(f.Base, "New")
	_, err := Create(ctx, dir, CreateOptions{Layout: LayoutMulti, New: []string{"app"}, Clone: []string{filepath.Join(f.Base, "nope.git")}})
	if err == nil {
		t.Fatal("want a failed clone")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the new folder must be gone: %v", err)
	}
	// A folder that was there stays, without what the run made.
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, filepath.Join(dir, "notes.txt"), "mine\n")
	if _, err := Create(ctx, dir, CreateOptions{Layout: LayoutMono, Clone: []string{filepath.Join(f.Base, "nope.git")}}); err == nil {
		t.Fatal("want a failed clone")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "notes.txt" {
		t.Fatalf("left %v", entries)
	}
	// A folder with files becomes a monorepo: they are its first files.
	p, err := Create(ctx, dir, CreateOptions{Layout: LayoutMono})
	if err != nil || !p.Mono() {
		t.Fatalf("%+v %v", p, err)
	}
	if got := testutil.Git(t, dir, "status", "--porcelain"); got != "?? notes.txt" {
		t.Fatalf("status %q", got)
	}
}

func TestCreateRefuses(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	ctx := context.Background()
	cases := map[string]CreateOptions{
		"no layout":       {},
		"two mono clones": {Layout: LayoutMono, Clone: []string{"a", "b"}},
		"mono new":        {Layout: LayoutMono, New: []string{"a"}},
		"empty multi":     {Layout: LayoutMulti},
		"same name":       {Layout: LayoutMulti, Clone: []string{"git@x:g/app.git"}, New: []string{"app"}},
		"reserved name":   {Layout: LayoutMulti, New: []string{".git"}},
	}
	for name, opts := range cases {
		if _, err := Create(ctx, filepath.Join(f.Base, "New"), opts); err == nil {
			t.Fatalf("%s: want error", name)
		}
	}
	if _, err := Create(ctx, f.Root, CreateOptions{Layout: LayoutMono}); err == nil || !strings.Contains(err.Error(), "ws init") {
		t.Fatalf("a folder of clones: %v", err)
	}
}
