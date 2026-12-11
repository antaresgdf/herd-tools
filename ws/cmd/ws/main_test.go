package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/ws/internal/history"
	"herdr-tools/ws/internal/testutil"
)

func ws(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = run(context.Background(), args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestCLILifecycle(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api", "web")
	taskDir := filepath.Join(f.Base, "Proj.tasks", "T-1")

	if code, out, errs := ws(t, "-C", f.Root, "up", "--dry-run", "T-1"); code != 0 || !strings.Contains(out, "would worktree") {
		t.Fatalf("dry run: %d %q %q", code, out, errs)
	}
	if _, err := os.Stat(taskDir); err == nil {
		t.Fatal("dry run must change nothing")
	}

	code, out, errs := ws(t, "-C", f.Root, "up", "--json", "T-1")
	if code != 0 {
		t.Fatalf("up: %d %q %q", code, out, errs)
	}
	var res struct {
		Task    string `json:"task"`
		New     bool   `json:"new"`
		Applied bool   `json:"applied"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || !res.New || !res.Applied || res.Task != "T-1" {
		t.Fatalf("up json %q: %v", out, err)
	}

	// Inside the task, up without a name checks the current task.
	if code, out, _ := ws(t, "-C", filepath.Join(taskDir, "api"), "up"); code != 0 || !strings.Contains(out, "nothing to do") {
		t.Fatalf("resume: %d %q", code, out)
	}

	code, out, _ = ws(t, "-C", taskDir, "status", "--json")
	var st statusReport
	if err := json.Unmarshal([]byte(out), &st); code != 0 || err != nil || len(st.Repos) != 2 || st.Repos[0].Branch != "T-1" ||
		st.Task != "T-1" || st.Project != "Proj" || st.Dir != taskDir || st.Root != f.Root {
		t.Fatalf("status in task: %d %q %v", code, out, err)
	}
	code, out, _ = ws(t, "-C", f.Root, "status", "--json")
	st = statusReport{}
	if err := json.Unmarshal([]byte(out), &st); code != 0 || err != nil || st.Task != "" || st.Dir != f.Root || st.Repos[0].Branch != "master" {
		t.Fatalf("status in project: %d %q %v", code, out, err)
	}

	if code, out, _ := ws(t, "-C", f.Root, "exec", "-t", "T-1", "--", "git", "branch", "--show-current"); code != 0 || strings.Count(out, "T-1") != 2 {
		t.Fatalf("exec: %d %q", code, out)
	}
	if code, out, _ := ws(t, "-C", f.Root, "ls"); code != 0 || !strings.Contains(out, "T-1") {
		t.Fatalf("ls: %d %q", code, out)
	}
	if code, out, _ := ws(t, "-C", taskDir, "push"); code != 0 || strings.Count(out, "nothing to push") != 2 {
		t.Fatalf("push: %d %q", code, out)
	}
	if code, out, errs := ws(t, "-C", f.Root, "rm", "T-1"); code != 0 {
		t.Fatalf("rm: %d %q %q", code, out, errs)
	}
	if _, err := os.Stat(taskDir); err == nil {
		t.Fatal("rm must remove the task root")
	}
}

func TestCLIWhere(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	if code, out, errs := ws(t, "-C", f.Root, "up", "T-1"); code != 0 {
		t.Fatalf("up: %d %q %q", code, out, errs)
	}
	taskDir := filepath.Join(f.Base, "Proj.tasks", "T-1")
	inProject := whereReport{Project: "Proj", Root: f.Root, Dir: f.Root}
	inTask := whereReport{Project: "Proj", Root: f.Root, Task: "T-1", Dir: taskDir}
	cases := []struct {
		name, dir string
		want      *whereReport
	}{
		{"project root", f.Root, &inProject},
		{"main checkout", filepath.Join(f.Root, "api"), &inProject},
		{"task root", taskDir, &inTask},
		{"task worktree", filepath.Join(taskDir, "api"), &inTask},
		{"outside", f.Base, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errs := ws(t, "-C", tc.dir, "where", "--json")
			if code != 0 {
				t.Fatalf("exit %d: %q %q", code, out, errs)
			}
			var got *whereReport
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatalf("json %q: %v", out, err)
			}
			if (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}

	t.Run("text", func(t *testing.T) {
		if code, out, _ := ws(t, "-C", taskDir, "where"); code != 0 || !strings.Contains(out, "task T-1") {
			t.Fatalf("%d %q", code, out)
		}
		if code, out, _ := ws(t, "-C", f.Base, "where"); code != 0 || !strings.Contains(out, "not in a ws project") {
			t.Fatalf("%d %q", code, out)
		}
	})
	t.Run("broken task state", func(t *testing.T) {
		testutil.WriteFile(t, filepath.Join(taskDir, ".ws-task.json"), "{")
		if code, out, errs := ws(t, "-C", taskDir, "where", "--json"); code != 1 || out != "" || errs == "" {
			t.Fatalf("%d %q %q", code, out, errs)
		}
	})
}

func TestCLIPrintsPlanBeforeSetupOutput(t *testing.T) {
	f := testutil.NewProject(t, `{"repos":{"api":{"setup":["sh","-c","echo SETUP-RAN"]}}}`, "api")
	code, out, errs := ws(t, "-C", f.Root, "up", "T-1")
	plan, setup := strings.Index(out, "task T-1 (new)"), strings.Index(out, "SETUP-RAN")
	if code != 0 || plan < 0 || setup < 0 || plan > setup {
		t.Fatalf("plan must come before setup output: %d %q %q", code, out, errs)
	}
}

func TestCLIProblemsExitNonZero(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	testutil.WriteFile(t, filepath.Join(f.Base, "Proj.tasks", "T-1", "notes.txt"), "mine\n")
	code, out, _ := ws(t, "-C", f.Root, "up", "T-1")
	if code != 1 || !strings.Contains(out, "not a ws task root") {
		t.Fatalf("%d %q", code, out)
	}
}

func TestCLIUsage(t *testing.T) {
	cases := [][]string{
		{}, {"nope"}, {"up", "a", "b"}, {"rm"}, {"up", "-setup", "-no-setup", "x"}, {"exec"},
		{"log", "-range", "mine"}, {"log", "-n", "0"}, {"log", "x"},
		{"show", "HEAD"}, {"show", "-r", "api"}, {"diff", "-r", "api", "HEAD"},
		{"diff", "-r", "api", "-staged", "a", "b"}, {"diff", "-r", "api", "-staged", "-worktree", "a"},
		{"log", "-graph"}, {"log", "-branches", "-range", "task"},
		{"changes"}, {"stage", "-r", "api"}, {"stage", "-r", "api", "-all", "x"}, {"discard", "-r", "api"},
		{"commit", "-r", "api", "x"}, {"switch", "-r", "api"},
		{"tag", "-r", "api", "v1"}, {"tag", "-r", "api", "-remote", "v1"}, {"tag", "-r", "api", "-d", "-push", "v1"},
		{"where", "x"},
	}
	f := testutil.NewProject(t, `{}`, "api")
	for _, args := range cases {
		if code, _, _ := ws(t, append([]string{"-C", f.Root}, args...)...); code != 2 {
			t.Fatalf("%v: exit %d, want 2", args, code)
		}
	}
	if code, _, _ := ws(t, "help"); code != 0 {
		t.Fatal("help must exit 0")
	}
}

func TestCLIHistory(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api", "web")
	taskDir := filepath.Join(f.Base, "Proj.tasks", "T-1")
	if code, out, errs := ws(t, "-C", f.Root, "up", "--no-setup", "T-1"); code != 0 {
		t.Fatalf("up: %d %q %q", code, out, errs)
	}
	api := filepath.Join(taskDir, "api")
	testutil.WriteFile(t, filepath.Join(api, "a.txt"), "a\n")
	testutil.Commit(t, api, "add a.txt")

	code, out, errs := ws(t, "-C", taskDir, "log", "--json", "-range", "task")
	var page history.Page
	if err := json.Unmarshal([]byte(out), &page); code != 0 || err != nil || len(page.Commits) != 1 ||
		page.Commits[0].Repo != "api" || !page.Commits[0].Unpushed || page.Range != history.RangeTask {
		t.Fatalf("log: %d %q %q %v", code, out, errs, err)
	}
	hash := page.Commits[0].Hash

	code, out, _ = ws(t, "-C", f.Root, "log", "-t", "T-1", "-r", "web", "--json")
	page = history.Page{}
	if err := json.Unmarshal([]byte(out), &page); code != 0 || err != nil || len(page.Commits) != 1 || page.Commits[0].Repo != "web" {
		t.Fatalf("log -r: %d %q %v", code, out, err)
	}

	code, out, _ = ws(t, "-C", taskDir, "show", "-r", "api", "--json", hash)
	var d history.Detail
	if err := json.Unmarshal([]byte(out), &d); code != 0 || err != nil || d.Hash != hash || len(d.Files) != 1 || d.Files[0].Path != "a.txt" {
		t.Fatalf("show: %d %q %v", code, out, err)
	}

	if code, out, _ := ws(t, "-C", taskDir, "diff", "-r", "api", hash, "a.txt"); code != 0 || !strings.Contains(out, "+a") {
		t.Fatalf("diff: %d %q", code, out)
	}
	if code, _, errs := ws(t, "-C", taskDir, "show", "-r", "nope", hash); code != 1 || !strings.Contains(errs, `no repository "nope"`) {
		t.Fatalf("unknown repo: %d %q", code, errs)
	}
}

func TestCLIRemoveCheckAndJSON(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	taskDir := filepath.Join(f.Base, "Proj.tasks", "T-1")
	if code, out, errs := ws(t, "-C", f.Root, "up", "T-1"); code != 0 {
		t.Fatalf("up: %d %q %q", code, out, errs)
	}
	testutil.WriteFile(t, filepath.Join(taskDir, "api", "new.txt"), "x\n")

	type result struct {
		Root     string `json:"root"`
		Removed  bool   `json:"removed"`
		Problems []struct {
			Repo      string `json:"repo"`
			Forceable bool   `json:"forceable"`
		} `json:"problems"`
	}
	read := func(out string) result {
		t.Helper()
		var r result
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatalf("%q: %v", out, err)
		}
		return r
	}

	code, out, _ := ws(t, "-C", taskDir, "rm", "--dry-run", "--json", "T-1")
	if r := read(out); code != 1 || r.Removed || r.Root != f.Root || len(r.Problems) != 1 || !r.Problems[0].Forceable {
		t.Fatalf("dry run: %d %q", code, out)
	}
	if code, out, _ := ws(t, "-C", f.Root, "rm", "--json", "T-1"); code != 1 || read(out).Removed {
		t.Fatalf("refused: %d %q", code, out)
	}
	if !exists(taskDir) {
		t.Fatal("a refused rm must change nothing")
	}
	if code, out, _ := ws(t, "-C", f.Root, "rm", "--dry-run", "--force", "T-1"); code != 0 || !strings.Contains(out, "would remove") || !exists(taskDir) {
		t.Fatalf("forced dry run: %d %q", code, out)
	}
	if code, out, _ := ws(t, "-C", f.Root, "rm", "--json", "--force", "T-1"); code != 0 || !read(out).Removed || exists(taskDir) {
		t.Fatalf("forced rm: %d %q", code, out)
	}
}

func TestCLIStageCommitBranchesAndTags(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	taskDir := filepath.Join(f.Base, "Proj.tasks", "T-1")
	if code, out, errs := ws(t, "-C", f.Root, "up", "T-1"); code != 0 {
		t.Fatalf("up: %d %q %q", code, out, errs)
	}
	api := filepath.Join(taskDir, "api")
	testutil.WriteFile(t, filepath.Join(api, "a.txt"), "a\n")

	var ch changesReport
	code, out, _ := ws(t, "-C", taskDir, "changes", "-r", "api", "--json")
	if err := json.Unmarshal([]byte(out), &ch); code != 0 || err != nil || ch.Branch != "T-1" || len(ch.Files) != 1 || ch.Files[0].Worktree != "?" {
		t.Fatalf("changes: %d %q %v", code, out, err)
	}
	if code, out, errs := ws(t, "-C", taskDir, "diff", "-r", "api", "-worktree", "a.txt"); code != 0 || !strings.Contains(out, "+a") {
		t.Fatalf("worktree diff: %d %q %q", code, out, errs)
	}
	if code, _, errs := ws(t, "-C", taskDir, "stage", "-r", "api", "a.txt"); code != 0 {
		t.Fatalf("stage: %d %q", code, errs)
	}
	if code, out, errs := ws(t, "-C", taskDir, "commit", "-r", "api", "-m", "add a"); code != 0 || !strings.Contains(out, "committed") {
		t.Fatalf("commit: %d %q %q", code, out, errs)
	}

	// Tasks keep their branch; the main checkouts switch.
	if code, _, errs := ws(t, "-C", taskDir, "switch", "-r", "api", "master"); code != 1 || !strings.Contains(errs, "task worktree stays") {
		t.Fatalf("switch in a task: %d %q", code, errs)
	}
	testutil.Git(t, filepath.Join(f.Root, "api"), "branch", "other")
	if code, out, errs := ws(t, "-C", f.Root, "switch", "-r", "api", "other"); code != 0 || !strings.Contains(out, "on other") {
		t.Fatalf("switch: %d %q %q", code, out, errs)
	}
	if code, out, _ := ws(t, "-C", f.Root, "branches", "-r", "api"); code != 0 || !strings.Contains(out, "* other") || !strings.Contains(out, "origin: "+f.Remote("api")) {
		t.Fatalf("branches: %d %q", code, out)
	}
	code, out, _ = ws(t, "-C", taskDir, "branches", "--json", "-r", "api")
	var br struct {
		Origin   string `json:"origin"`
		Branches []struct {
			Name string `json:"name"`
		} `json:"branches"`
	}
	if err := json.Unmarshal([]byte(out), &br); code != 0 || err != nil || br.Origin != f.Remote("api") || len(br.Branches) == 0 {
		t.Fatalf("branches --json: %d %q %v", code, out, err)
	}

	if code, _, errs := ws(t, "-C", taskDir, "tag", "-r", "api", "-m", "first", "v1"); code != 0 {
		t.Fatalf("tag: %d %q", code, errs)
	}
	if code, out, _ := ws(t, "-C", taskDir, "tags", "-r", "api"); code != 0 || !strings.Contains(out, "v1") || !strings.Contains(out, "first") {
		t.Fatalf("tags: %d %q", code, out)
	}
	if code, _, errs := ws(t, "-C", taskDir, "tag", "-r", "api", "-d", "v1"); code != 0 {
		t.Fatalf("tag -d: %d %q", code, errs)
	}
}

func TestCLIInit(t *testing.T) {
	f := testutil.NewProject(t, `{}`)
	if err := os.Remove(filepath.Join(f.Root, ".ws.json")); err != nil {
		t.Fatal(err)
	}
	f.CloneRepo(t, "api")
	f.CloneRepo(t, "web")
	code, out, errs := ws(t, "-C", f.Root, "init", "-dry-run", "-json")
	var r struct {
		Kind  string `json:"kind"`
		Repos []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"repos"`
	}
	if err := json.Unmarshal([]byte(out), &r); code != 0 || err != nil || r.Kind != "repos" || len(r.Repos) != 2 || r.Repos[0].URL != f.Remote("api") {
		t.Fatalf("dry run: %d %q %q %v", code, out, errs, err)
	}
	if code, _, errs := ws(t, "-C", f.Root, "init", "-config", `{"repos":{"api":{"setupp":[]}}}`); code != 2 || !strings.Contains(errs, "setupp") {
		t.Fatalf("bad config: %d %q", code, errs)
	}
	code, out, errs = ws(t, "-C", f.Root, "init", "-json", "-config", `{"repos":{"api":{}}}`)
	var l struct {
		Repos    []struct{ Name, URL string } `json:"repos"`
		Unlisted []struct{ Name string }      `json:"unlisted"`
	}
	if err := json.Unmarshal([]byte(out), &l); code != 0 || err != nil || len(l.Repos) != 1 || l.Repos[0].URL != f.Remote("api") || l.Unlisted[0].Name != "web" {
		t.Fatalf("init: %d %q %q %v", code, out, errs, err)
	}
}

func TestCLIRepoRmAsksAboutTasks(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api", "web")
	if code, _, errs := ws(t, "-C", f.Root, "up", "T-1"); code != 0 {
		t.Fatalf("up: %q", errs)
	}
	code, out, _ := ws(t, "-C", f.Root, "repo", "rm", "-json", "web")
	var r struct {
		NeedsChoice bool `json:"needs_choice"`
		Removed     bool `json:"removed"`
		Tasks       []struct {
			Task string `json:"task"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(out), &r); code != 1 || err != nil || !r.NeedsChoice || r.Removed || r.Tasks[0].Task != "T-1" {
		t.Fatalf("rm: %d %q %v", code, out, err)
	}
	if code, _, errs := ws(t, "-C", f.Root, "repo", "rm", "-tasks", "maybe", "web"); code != 2 {
		t.Fatalf("bad choice: %d %q", code, errs)
	}
	if code, out, errs := ws(t, "-C", f.Root, "repo", "rm", "-tasks", "keep", "web"); code != 0 || !strings.Contains(out, "removed web") {
		t.Fatalf("rm keep: %d %q %q", code, out, errs)
	}
}

func TestCLICheckAndFix(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	if code, _, errs := ws(t, "-C", f.Root, "up", "T-1"); code != 0 {
		t.Fatalf("up: %q", errs)
	}
	f.AddRepo(t, "web")
	code, out, _ := ws(t, "-C", f.Root, "check", "-json")
	var r struct {
		Findings []struct {
			ID  string `json:"id"`
			Fix *struct {
				Label string `json:"label"`
			} `json:"fix"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(out), &r); code != 0 || err != nil || len(r.Findings) != 1 || r.Findings[0].ID != "up:T-1" || r.Findings[0].Fix == nil {
		t.Fatalf("check: %d %q %v", code, out, err)
	}
	if code, _, errs := ws(t, "-C", f.Root, "fix"); code != 2 {
		t.Fatalf("fix without ids: %d %q", code, errs)
	}
	code, out, errs := ws(t, "-C", f.Root, "fix", "-json", "-all")
	if code != 0 || !strings.Contains(out, `"ok": true`) {
		t.Fatalf("fix: %d %q %q", code, out, errs)
	}
	if code, out, _ := ws(t, "-C", f.Root, "check"); code != 0 || !strings.Contains(out, "no problems") {
		t.Fatalf("check after fix: %d %q", code, out)
	}
}
