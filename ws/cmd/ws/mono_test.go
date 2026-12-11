package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/ws/internal/project"
	"herdr-tools/ws/internal/scan"
	"herdr-tools/ws/internal/testutil"
)

// TestCLIMonorepo walks a monorepo through init, a task, a commit and removal.
func TestCLIMonorepo(t *testing.T) {
	f := testutil.NewMono(t)
	testutil.WriteFile(t, filepath.Join(f.Root, ".env"), "SECRET=1\n")
	testutil.WriteFile(t, filepath.Join(f.Root, "apps", "web", ".env.local"), "PORT=1\n")
	testutil.WriteFile(t, filepath.Join(f.Root, "node_modules", "x", ".env"), "not suggested\n")
	testutil.WriteFile(t, filepath.Join(f.Root, "package-lock.json"), "{}")
	testutil.Commit(t, f.Root, "lock")

	code, out, errs := ws(t, "-C", f.Root, "init", "-dry-run", "-json")
	var r scan.Report
	if err := json.Unmarshal([]byte(out), &r); code != 0 || err != nil || r.Kind != scan.KindRepo || r.Mono == nil {
		t.Fatalf("dry run: %d %q %q %v", code, out, errs, err)
	}
	if got := strings.Join(r.Mono.Copy, ","); got != ".env,apps/web/.env.local" || strings.Join(r.Mono.Setup, " ") != "npm ci" {
		t.Fatalf("suggested copy %q setup %v", got, r.Mono.Setup)
	}
	if code, out, errs := ws(t, "-C", f.Root, "init", "-json"); code != 0 || !strings.Contains(out, `"mono": true`) {
		t.Fatalf("init: %d %q %q", code, out, errs)
	}
	p, err := project.Load(f.Root)
	if err != nil || !p.Mono() || p.Repos[0] != "Proj" || p.Config.Root.URL != f.Remote("Proj") {
		t.Fatalf("project %+v %v", p, err)
	}
	if out := testutil.Git(t, f.Root, "status", "--porcelain"); out != "" {
		t.Fatalf("ws files must stay out of git status: %q", out)
	}
	if code, _, errs := ws(t, "-C", f.Root, "repo", "add", "x"); code != 1 || !strings.Contains(errs, "monorepo") {
		t.Fatalf("repo add in a monorepo: %d %q", code, errs)
	}
	if code, _, errs := ws(t, "-C", f.Root, "repo", "set", "-setup", `[]`, "Proj"); code != 0 {
		t.Fatalf("repo set: %d %q", code, errs)
	}

	taskDir := filepath.Join(f.Base, "Proj.tasks", "T-1")
	if code, out, errs := ws(t, "-C", f.Root, "up", "T-1"); code != 0 {
		t.Fatalf("up: %d %q %q", code, out, errs)
	}
	if b := testutil.Git(t, taskDir, "branch", "--show-current"); b != "T-1" {
		t.Fatalf("the task root is the worktree on T-1, got %q", b)
	}
	data, err := os.ReadFile(filepath.Join(taskDir, "apps", "web", ".env.local"))
	if err != nil || string(data) != "PORT=1\n" {
		t.Fatalf("copy into the worktree: %q %v", data, err)
	}
	if out := testutil.Git(t, taskDir, "status", "--porcelain"); out != "" {
		t.Fatalf("the task state must stay out of git status: %q", out)
	}
	code, out, _ = ws(t, "-C", filepath.Join(taskDir, "apps"), "status", "--json")
	var st statusReport
	if err := json.Unmarshal([]byte(out), &st); code != 0 || err != nil || st.Task != "T-1" || len(st.Repos) != 1 || st.Repos[0].Path != taskDir {
		t.Fatalf("status in the task: %d %q %v", code, out, err)
	}

	// -r may be left out in a monorepo.
	testutil.WriteFile(t, filepath.Join(taskDir, "a.txt"), "a\n")
	if code, _, errs := ws(t, "-C", taskDir, "stage", "a.txt"); code != 0 {
		t.Fatalf("stage: %d %q", code, errs)
	}
	if code, _, errs := ws(t, "-C", taskDir, "commit", "-m", "add a"); code != 0 {
		t.Fatalf("commit: %d %q", code, errs)
	}
	if code, _, errs := ws(t, "-C", f.Root, "rm", "T-1"); code != 1 || !strings.Contains(errs, "refused") {
		t.Fatalf("rm with an unpushed commit: %d %q", code, errs)
	}
	if code, _, errs := ws(t, "-C", f.Root, "push", "-t", "T-1"); code != 0 {
		t.Fatalf("push: %d %q", code, errs)
	}
	if code, out, errs := ws(t, "-C", f.Root, "rm", "T-1"); code != 0 {
		t.Fatalf("rm: %d %q %q", code, out, errs)
	}
	if _, err := os.Stat(taskDir); err == nil {
		t.Fatal("the task root must be gone")
	}
}

func TestCLICreateProject(t *testing.T) {
	testutil.Isolate(t)
	dir := filepath.Join(t.TempDir(), "New")
	// The folder does not exist yet: -create makes it.
	if code, out, errs := ws(t, "-C", dir, "init", "-create", "mono", "-first-commit", "-json"); code != 0 || !strings.Contains(out, `"mono": true`) {
		t.Fatalf("create mono: %d %q %q", code, out, errs)
	}
	if code, out, errs := ws(t, "-C", dir, "up", "T-1"); code != 0 {
		t.Fatalf("up after the first commit: %d %q %q", code, out, errs)
	}
	if code, _, _ := ws(t, "-C", dir, "init", "-create", "multi", "-new", "a", "-dry-run"); code != 2 {
		t.Fatal("-create excludes -dry-run")
	}
}

// A repository without origin or commits must not break the project.
func TestCLILocalRepository(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	f.InitRepo(t, "local")
	code, out, errs := ws(t, "-C", f.Root, "status", "--json")
	var st statusReport
	if err := json.Unmarshal([]byte(out), &st); code != 0 || err != nil || len(st.Repos) != 2 || !st.Repos[1].Unborn {
		t.Fatalf("status: %d %q %q %v", code, out, errs, err)
	}
	if code, out, errs := ws(t, "-C", f.Root, "up", "T-1"); code != 1 || !strings.Contains(out, "ws repo first-commit local") {
		t.Fatalf("up before the first commit: %d %q %q", code, out, errs)
	}
	if code, out, _ := ws(t, "-C", f.Root, "check"); code != 0 || strings.Contains(out, "local") {
		t.Fatalf("check: %d %q", code, out)
	}
	if code, out, errs := ws(t, "-C", f.Root, "repo", "first-commit", "local"); code != 0 || strings.Contains(out, "no commits yet") {
		t.Fatalf("first-commit: %d %q %q", code, out, errs)
	}
	// ws up fetches origin where there is one.
	if code, out, errs := ws(t, "-C", f.Root, "up", "T-1"); code != 0 {
		t.Fatalf("up: %d %q %q", code, out, errs)
	}
	if b := testutil.Git(t, filepath.Join(f.Base, "Proj.tasks", "T-1", "local"), "branch", "--show-current"); b != "T-1" {
		t.Fatalf("branch %q", b)
	}
	if code, out, _ := ws(t, "-C", f.Root, "push", "-t", "T-1"); code != 0 || !strings.Contains(out, "local: skipped, no origin") {
		t.Fatalf("push: %d %q", code, out)
	}
	// An origin added later serves the task at once.
	remote := filepath.Join(f.Base, "remotes", "local.git")
	testutil.Git(t, f.Base, "init", "--quiet", "--bare", remote)
	if code, out, errs := ws(t, "-C", f.Root, "repo", "origin", "local"); code != 2 {
		t.Fatalf("origin without a URL: %d %q %q", code, out, errs)
	}
	code, out, errs = ws(t, "-C", f.Root, "repo", "origin", "-json", "local", remote)
	if code != 0 || !strings.Contains(out, `"origin": "`+remote+`"`) || !strings.Contains(out, `"url": "`+remote+`"`) {
		t.Fatalf("repo origin: %d %q %q", code, out, errs)
	}
	if code, out, _ := ws(t, "-C", f.Root, "push", "-t", "T-1"); code != 0 || !strings.Contains(out, "local: pushed 1 commit(s) of T-1") {
		t.Fatalf("push after origin: %d %q", code, out)
	}
}

func TestCLIAgents(t *testing.T) {
	f := testutil.NewProject(t, `{}`, "api")
	if code, out, errs := ws(t, "-C", f.Root, "repo", "agents", "-task", `{"agent":"claude","model":"opus","effort":"high"}`, "-commit", `{"agent":"claude","model":"haiku","effort":"low"}`, "-json"); code != 0 ||
		!strings.Contains(out, `"model": "haiku"`) {
		t.Fatalf("repo agents: %d %q %q", code, out, errs)
	}
	if code, out, _ := ws(t, "-C", f.Root, "repo", "agents"); code != 0 || !strings.Contains(out, "task\tclaude opus high") {
		t.Fatalf("show: %d %q", code, out)
	}
	if code, _, _ := ws(t, "-C", f.Root, "repo", "agents", "-task", `{"agent":"claude","x":1}`); code != 2 {
		t.Fatal("an unknown field is a usage error")
	}
	if code, out, _ := ws(t, "-C", f.Root, "agent", "argv", "-agent", "claude", "-model", "opus", "--", "/bin/claude"); code != 0 ||
		strings.Join(strings.Fields(out), "") != `["/bin/claude","--model","opus"]` {
		t.Fatalf("argv: %d %q", code, out)
	}

	// ws message asks the commit agent: a fake claude here.
	bin := t.TempDir()
	testutil.WriteFile(t, filepath.Join(bin, "claude"), "#!/bin/sh\ncat >/dev/null\nprintf '%s\\n' '{\"result\":\"Add a\"}'\n")
	if err := os.Chmod(filepath.Join(bin, "claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("SHELL", "/bin/sh")
	dir := filepath.Join(f.Root, "api")
	if code, _, errs := ws(t, "-C", dir, "message", "-r", "api"); code != 1 || !strings.Contains(errs, "nothing is staged") {
		t.Fatalf("nothing staged: %d %q", code, errs)
	}
	testutil.WriteFile(t, filepath.Join(dir, "a.txt"), "a\n")
	testutil.Git(t, dir, "add", "a.txt")
	code, out, errs := ws(t, "-C", dir, "message", "-r", "api", "-json")
	if code != 0 || !strings.Contains(out, `"message": "Add a"`) || !strings.Contains(out, `"model": "haiku"`) {
		t.Fatalf("message: %d %q %q", code, out, errs)
	}
}
