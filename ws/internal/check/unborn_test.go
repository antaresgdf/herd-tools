package check

import (
	"path/filepath"
	"testing"

	"herdr-tools/ws/internal/task"
	"herdr-tools/ws/internal/testutil"
)

// A repository without commits is a state, not a difference to fix: ws up
// refuses new tasks until its first commit, and ws check reports nothing.
func TestUnbornRepoIsNoFinding(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	dir := f.InitRepo(t, "local")

	pl, err := task.Prepare(ctx, load(t, f.Root), "T-1", task.UpOptions{Setup: task.SetupNone})
	if err != nil {
		t.Fatal(err)
	}
	if len(pl.Problems) != 1 || pl.Problems[0].Kind != task.KindUnborn || pl.Problems[0].Repo != "local" {
		t.Fatalf("problems %+v", pl.Problems)
	}
	if r := check(t, f.Root); len(r.Findings) > 0 {
		t.Fatalf("findings %+v", r.Findings)
	}
	testutil.WriteFile(t, filepath.Join(dir, "a.txt"), "a\n")
	testutil.Commit(t, dir, "first")
	// The local repository has no origin: its task branch starts from master.
	tk := up(t, f.Root, "T-1")
	if base := tk.State.Repos["local"].Base; base != "master" {
		t.Fatalf("base %q", base)
	}
	if r := check(t, f.Root); len(r.Findings) > 0 {
		t.Fatalf("findings %+v", r.Findings)
	}
}

func TestMonorepoCheck(t *testing.T) {
	f := testutil.NewMono(t)
	testutil.WriteFile(t, filepath.Join(f.Root, ".ws.json"), `{"root":{"url":"`+f.Remote("Proj")+`"}}`)
	up(t, f.Root, "T-1")
	if r := check(t, f.Root); len(r.Findings) > 0 {
		t.Fatalf("findings %+v", r.Findings)
	}
}
