package compose

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"herdr-tools/ws/internal/project"
	"herdr-tools/ws/internal/task"
	"herdr-tools/ws/internal/testutil"
)

var ctx = context.Background()

func load(t *testing.T, root string) *project.Project {
	t.Helper()
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// up creates task name with a worktree of every listed repository.
func up(t *testing.T, root, name string) *task.Task {
	t.Helper()
	p := load(t, root)
	pl, err := task.Prepare(ctx, p, name, task.UpOptions{Setup: task.SetupNone})
	if err != nil {
		t.Fatal(err)
	}
	if err := task.Apply(ctx, pl, io.Discard); err != nil {
		t.Fatal(err)
	}
	tk, err := task.Open(p, name)
	if err != nil {
		t.Fatal(err)
	}
	return tk
}

// trashed replaces the Trash for the test and returns what went there.
func trashed(t *testing.T) *[]string {
	t.Helper()
	var got []string
	prev := moveToTrash
	moveToTrash = func(_ context.Context, path string) error {
		got = append(got, path)
		return nil
	}
	t.Cleanup(func() { moveToTrash = prev })
	return &got
}

func TestList(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api", "web")
	f.CloneRepo(t, "extra")
	// gone is listed and has no clone on disk.
	if _, err := project.Update(f.Root, func(c *project.Config) error {
		c.Repos["gone"] = project.RepoConfig{URL: "u"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	l, err := List(ctx, load(t, f.Root))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, r := range l.Repos {
		names = append(names, r.Name)
	}
	if !reflect.DeepEqual(names, []string{"api", "gone", "web"}) {
		t.Fatalf("repos %v", names)
	}
	if !l.Repos[1].Missing || l.Repos[0].Missing {
		t.Fatalf("missing flags %+v", l.Repos)
	}
	if !reflect.DeepEqual(l.Unlisted, []Unlisted{{Name: "extra", URL: f.Remote("extra")}}) {
		t.Fatalf("unlisted %+v", l.Unlisted)
	}
}

func TestListTasks(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	up(t, f.Root, "T-1")
	l, err := List(ctx, load(t, f.Root))
	if err != nil || !reflect.DeepEqual(l.Repos[0].Tasks, []string{"T-1"}) {
		t.Fatalf("tasks %+v %v", l.Repos, err)
	}
}

func TestAdd(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	f.CloneRepo(t, "web")
	p, err := Add(ctx, f.Root, "web", project.RepoConfig{Setup: []string{"npm", "ci"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(p.Repos, "web") || p.Repo("web").URL != f.Remote("web") {
		t.Fatalf("added %+v", p.Config.Repos)
	}
	if _, err := Add(ctx, f.Root, "web", project.RepoConfig{}); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("second add: %v", err)
	}
	if _, err := Add(ctx, f.Root, "nope", project.RepoConfig{}); err == nil || !strings.Contains(err.Error(), "not a git clone") {
		t.Fatalf("add of a missing clone: %v", err)
	}
}

func TestClone(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	other := testutil.NewProject(t, `{}`, "lib")
	p, err := Clone(ctx, load(t, f.Root), other.Remote("lib"), "", project.RepoConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(p.Repos, "lib") || p.Repo("lib").URL != other.Remote("lib") {
		t.Fatalf("cloned %+v", p.Config.Repos)
	}
	if _, err := os.Stat(filepath.Join(f.Root, "lib", ".git")); err != nil {
		t.Fatal(err)
	}
}

func TestCloneChecksSettingsFirst(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	other := testutil.NewProject(t, `{}`, "lib")
	_, err := Clone(ctx, load(t, f.Root), other.Remote("lib"), "", project.RepoConfig{Copy: []string{"../x"}})
	if err == nil {
		t.Fatal("want error")
	}
	if _, err := os.Stat(filepath.Join(f.Root, "lib")); err == nil {
		t.Fatal("a refused clone left a folder")
	}
}

func TestCloneName(t *testing.T) {
	for url, want := range map[string]string{
		"git@gitlab.race.ru:bdi/bdi_back.git": "bdi_back",
		"https://github.com/a/b.git/":         "b",
		"/srv/git/lib":                        "lib",
	} {
		if got := CloneName(url); got != want {
			t.Errorf("%s: %s, want %s", url, got, want)
		}
	}
}

func TestSet(t *testing.T) {
	f := testutil.NewProject(t, `{"repos":{"api":{"setup":["make"]}}}`, "api")
	setup := []string{"npm", "ci"}
	p, err := Set(f.Root, "api", Settings{Setup: &setup})
	if err != nil || !reflect.DeepEqual(p.Repo("api").Setup, setup) {
		t.Fatalf("set: %v %v", p, err)
	}
	empty := []string{}
	if p, err = Set(f.Root, "api", Settings{Setup: &empty}); err != nil || p.Repo("api").Setup != nil {
		t.Fatalf("clear: %v", err)
	}
	if _, err := Set(f.Root, "nope", Settings{}); err == nil {
		t.Fatal("want error")
	}
}

func TestRemoveWithoutTasksKeepsTheClone(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api", "web")
	if _, err := Remove(ctx, load(t, f.Root), "web", RemoveOptions{}); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(load(t, f.Root).Repos, "web") {
		t.Fatal("web is still listed")
	}
	if _, err := os.Stat(filepath.Join(f.Root, "web", ".git")); err != nil {
		t.Fatal("the clone must stay on disk")
	}
}

func TestRemoveAsksAboutTasks(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api", "web")
	up(t, f.Root, "T-1")
	r, err := Remove(ctx, load(t, f.Root), "web", RemoveOptions{})
	if !errors.Is(err, ErrRefused) || !r.NeedsChoice || len(r.Tasks) != 1 || r.Tasks[0].Task != "T-1" {
		t.Fatalf("remove without a choice: %+v %v", r, err)
	}
	if !slices.Contains(load(t, f.Root).Repos, "web") {
		t.Fatal("a refused removal changed .ws.json")
	}
}

func TestRemoveKeepsTaskWorktrees(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api", "web")
	up(t, f.Root, "T-1")
	if _, err := Remove(ctx, load(t, f.Root), "web", RemoveOptions{Tasks: TasksKeep}); err != nil {
		t.Fatal(err)
	}
	p := load(t, f.Root)
	tk, err := task.Open(p, "T-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := tk.State.Repos["web"]; !ok {
		t.Fatal("the task must keep web")
	}
	if _, err := os.Stat(tk.RepoDir("web")); err != nil {
		t.Fatal("the worktree must stay")
	}
}

func TestRemoveRemovesCleanTaskWorktrees(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api", "web")
	tk := up(t, f.Root, "T-1")
	if _, err := Remove(ctx, load(t, f.Root), "web", RemoveOptions{Tasks: TasksRemove}); err != nil {
		t.Fatal(err)
	}
	tk, err := task.Open(load(t, f.Root), tk.Name)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := tk.State.Repos["web"]; ok {
		t.Fatal("the task still records web")
	}
	if _, err := os.Stat(tk.RepoDir("web")); err == nil {
		t.Fatal("the worktree is still there")
	}
	// The branch stays: its commits are never lost.
	if out := testutil.Git(t, filepath.Join(f.Root, "web"), "branch", "--list", "T-1"); out == "" {
		t.Fatal("branch T-1 was deleted")
	}
}

func TestRemoveRefusesTaskWorktreeWithWork(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api", "web")
	tk := up(t, f.Root, "T-1")
	testutil.WriteFile(t, filepath.Join(tk.RepoDir("web"), "draft.txt"), "x")
	r, err := Remove(ctx, load(t, f.Root), "web", RemoveOptions{Tasks: TasksRemove})
	if !errors.Is(err, ErrRefused) || len(r.Tasks[0].Problems) != 1 || r.Tasks[0].Problems[0].Kind != "changes" {
		t.Fatalf("remove: %+v %v", r, err)
	}
	if !slices.Contains(load(t, f.Root).Repos, "web") {
		t.Fatal("a refused removal changed .ws.json")
	}
	if _, err := os.Stat(filepath.Join(tk.RepoDir("web"), "draft.txt")); err != nil {
		t.Fatal("a refused removal touched the worktree")
	}
}

func TestRemoveTrash(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api", "web")
	got := trashed(t)
	if _, err := Remove(ctx, load(t, f.Root), "web", RemoveOptions{Trash: true}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*got, []string{filepath.Join(f.Root, "web")}) {
		t.Fatalf("trashed %v", *got)
	}
}

func TestTrashRefusals(t *testing.T) {
	cases := map[string]struct {
		prepare func(t *testing.T, f *testutil.Fixture)
		tasks   TasksChoice
		kind    string
	}{
		"kept worktrees": {func(t *testing.T, f *testutil.Fixture) { up(t, f.Root, "T-1") }, TasksKeep, "worktrees"},
		"changes": {func(t *testing.T, f *testutil.Fixture) {
			testutil.WriteFile(t, filepath.Join(f.Root, "web", "x.txt"), "x")
		}, TasksAsk, "changes"},
		"unpushed": {func(t *testing.T, f *testutil.Fixture) {
			web := filepath.Join(f.Root, "web")
			testutil.Git(t, web, "switch", "--quiet", "-c", "local")
			testutil.WriteFile(t, filepath.Join(web, "x.txt"), "x")
			testutil.Commit(t, web, "local work")
		}, TasksAsk, "unpushed"},
		"stash": {func(t *testing.T, f *testutil.Fixture) {
			web := filepath.Join(f.Root, "web")
			testutil.WriteFile(t, filepath.Join(web, "README.md"), "changed")
			testutil.Git(t, web, "stash", "--quiet")
		}, TasksAsk, "stash"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := testutil.NewProject(t, `{}`, "api", "web")
			got := trashed(t)
			c.prepare(t, f)
			r, err := Remove(ctx, load(t, f.Root), "web", RemoveOptions{Tasks: c.tasks, Trash: true})
			if !errors.Is(err, ErrRefused) || !slices.ContainsFunc(r.Problems, func(p task.Problem) bool { return p.Kind == c.kind }) {
				t.Fatalf("remove: %+v %v", r, err)
			}
			if len(*got) > 0 || !slices.Contains(load(t, f.Root).Repos, "web") {
				t.Fatal("a refused removal changed something")
			}
		})
	}
}
