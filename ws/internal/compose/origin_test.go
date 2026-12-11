package compose

import (
	"path/filepath"
	"testing"

	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/testutil"
)

func origin(t *testing.T, dir string) string {
	t.Helper()
	url, err := gitx.OriginURL(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	return url
}

func TestSetOrigin(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	dir := filepath.Join(f.Root, "api")
	empty := filepath.Join(f.Base, "remotes", "empty.git")
	testutil.Git(t, f.Base, "init", "--quiet", "--bare", empty)
	moved := filepath.Join(f.Base, "remotes", "moved.git")
	testutil.Git(t, f.Base, "clone", "--quiet", "--bare", f.Remote("api"), moved)

	// An unreachable URL changes nothing.
	if _, err := SetOrigin(ctx, load(t, f.Root), "api", filepath.Join(f.Base, "nowhere.git")); err == nil {
		t.Fatal("want an error for an unreachable URL")
	}
	if p := load(t, f.Root); origin(t, dir) != f.Remote("api") || p.Repo("api").URL != f.Remote("api") {
		t.Fatalf("origin %q, url %q", origin(t, dir), p.Repo("api").URL)
	}
	if _, err := SetOrigin(ctx, load(t, f.Root), "web", moved); err == nil {
		t.Fatal("want an error for an unlisted repository")
	}

	// A moved repository: its branches are fetched and origin/HEAD is set.
	p, err := SetOrigin(ctx, load(t, f.Root), "api", moved)
	if err != nil {
		t.Fatal(err)
	}
	if origin(t, dir) != moved || p.Repo("api").URL != moved {
		t.Fatalf("origin %q, url %q", origin(t, dir), p.Repo("api").URL)
	}
	if base, err := gitx.DefaultBase(ctx, dir); err != nil || base != "origin/master" {
		t.Fatalf("base %q %v", base, err)
	}

	// An empty origin: the old origin's branches go, the checkout's branch is the base.
	if _, err := SetOrigin(ctx, load(t, f.Root), "api", empty); err != nil {
		t.Fatal(err)
	}
	if has, err := gitx.OriginHasBranches(ctx, dir); err != nil || has {
		t.Fatalf("branches of the old origin are left: %v %v", has, err)
	}
	if base, err := gitx.DefaultBase(ctx, dir); err != nil || base != "master" {
		t.Fatalf("base %q %v", base, err)
	}
	l, err := List(ctx, load(t, f.Root))
	if err != nil || l.Repos[0].Origin != empty || l.Repos[0].URL != empty {
		t.Fatalf("listing %+v %v", l, err)
	}
}

func TestSetOriginAddsOne(t *testing.T) {
	f := testutil.NewProject(t, `{}`)
	dir := f.InitRepo(t, "local")
	remote := filepath.Join(f.Base, "remotes", "local.git")
	testutil.Git(t, f.Base, "init", "--quiet", "--bare", remote)
	p, err := SetOrigin(ctx, load(t, f.Root), "local", remote)
	if err != nil {
		t.Fatal(err)
	}
	if origin(t, dir) != remote || p.Repo("local").URL != remote {
		t.Fatalf("origin %q, url %q", origin(t, dir), p.Repo("local").URL)
	}
}

func TestSetOriginOfMonorepo(t *testing.T) {
	f := testutil.NewMono(t)
	testutil.WriteFile(t, filepath.Join(f.Root, ".ws.json"), `{"root":{}}`)
	moved := filepath.Join(f.Base, "remotes", "moved.git")
	testutil.Git(t, f.Base, "clone", "--quiet", "--bare", f.Remote("Proj"), moved)
	p, err := SetOrigin(ctx, load(t, f.Root), "Proj", moved)
	if err != nil {
		t.Fatal(err)
	}
	if origin(t, f.Root) != moved || p.Config.Root.URL != moved {
		t.Fatalf("origin %q, root %+v", origin(t, f.Root), p.Config.Root)
	}
}
