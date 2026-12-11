package check

import (
	"path/filepath"
	"testing"

	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/testutil"
)

func TestOriginChangedByHand(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	moved := filepath.Join(f.Base, "remotes", "moved.git")
	testutil.Git(t, filepath.Join(f.Root, "api"), "remote", "set-url", "origin", moved)
	fd := only(t, check(t, f.Root), KindOrigin)
	if fd.Repo != "api" || fd.Fix == nil || fd.Fix.Label != "Record "+moved+" in .ws.json" {
		t.Fatalf("finding %+v %+v", fd, fd.Fix)
	}
	fix(t, f.Root, fd)
	if url := load(t, f.Root).Repo("api").URL; url != moved {
		t.Fatalf("url %q", url)
	}
}

func TestOriginMissing(t *testing.T) {
	f := testutil.NewProject(t, `{}`)
	dir := f.InitRepo(t, "local")
	remote := filepath.Join(f.Base, "remotes", "local.git")
	testutil.Git(t, f.Base, "init", "--quiet", "--bare", remote)
	if r := check(t, f.Root); len(r.Findings) > 0 {
		t.Fatalf("a local repository with no URL is fine: %+v", r.Findings)
	}
	testutil.WriteFile(t, filepath.Join(f.Root, ".ws.json"), `{"repos":{"local":{"url":"`+remote+`"}}}`)
	fd := only(t, check(t, f.Root), KindOrigin)
	if fd.Fix == nil || fd.Fix.Label != "Set origin to "+remote {
		t.Fatalf("finding %+v", fd)
	}
	fix(t, f.Root, fd)
	if url, err := gitx.OriginURL(ctx, dir); err != nil || url != remote {
		t.Fatalf("origin %q %v", url, err)
	}
}

func TestOriginWithOtherSpelling(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	testutil.Git(t, filepath.Join(f.Root, "api"), "remote", "set-url", "origin", f.Remote("api")+"/")
	if r := check(t, f.Root); len(r.Findings) > 0 {
		t.Fatalf("a trailing slash is the same URL: %+v", r.Findings)
	}
}
