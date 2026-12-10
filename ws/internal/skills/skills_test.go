package skills

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// home is a temporary home whose Trash is a folder, so tests can look in it.
func home(t *testing.T) (Home, string) {
	t.Helper()
	dir := t.TempDir()
	trash := filepath.Join(dir, ".Trash")
	return Home{Dir: dir, Trash: func(_ context.Context, path string) error {
		if err := os.MkdirAll(trash, 0o755); err != nil {
			return err
		}
		return os.Rename(path, filepath.Join(trash, filepath.Base(path)))
	}}, trash
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func states(t *testing.T, h Home, agents ...string) map[string]map[string]string {
	t.Helper()
	r, err := h.Status(agents)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]string{}
	for _, tg := range r.Targets {
		out[tg.ID] = tg.Skills
	}
	return out
}

func TestStatusGroupsAgentsByFolder(t *testing.T) {
	h, _ := home(t)
	r, err := h.Status([]string{"codex", "claude", "gemini", "hermes"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Targets) != 2 || r.Targets[0].ID != CanonicalID || r.Targets[1].ID != "claude" {
		t.Fatalf("targets = %+v", r.Targets)
	}
	if got := strings.Join(r.Targets[0].Agents, ","); got != "codex,gemini" {
		t.Errorf("canonical readers = %s", got)
	}
	if len(r.Unsupported) != 1 || r.Unsupported[0] != "hermes" {
		t.Errorf("unsupported = %v", r.Unsupported)
	}
	if r.Targets[1].Skills["herdr-core"] != Missing {
		t.Errorf("skills = %v", r.Targets[1].Skills)
	}
}

func TestStatusLeavesOutTheSharedFolderNoAgentReads(t *testing.T) {
	h, _ := home(t)
	r, err := h.Status([]string{"claude"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Targets) != 1 || r.Targets[0].ID != "claude" {
		t.Fatalf("targets = %+v", r.Targets)
	}
}

// Installing for Claude used to write the shared copy Codex reads and link to it.
func TestInstallTouchesOnlyItsOwnFolder(t *testing.T) {
	h, _ := home(t)
	core, _ := Find("herdr-core")
	if err := h.Install(context.Background(), "claude", core, false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(h.Dir, ".claude", "skills", "herdr-core")
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		t.Fatalf("not a folder of its own: %v, %v", info, err)
	}
	doc, err := os.ReadFile(filepath.Join(path, "SKILL.md"))
	if err != nil || !strings.Contains(string(doc), "!`hc --skill`") || !strings.HasPrefix(string(doc), "---\nname: herdr-core\n") {
		t.Fatalf("doc = %q, %v", doc, err)
	}
	if _, err := os.Lstat(filepath.Join(h.canonical(), "herdr-core")); !os.IsNotExist(err) {
		t.Fatalf("~/.agents/skills changed: %v", err)
	}
	s := states(t, h, "claude", "codex")
	if s["claude"]["herdr-core"] != Installed || s[CanonicalID]["herdr-core"] != Missing || s["claude"]["herdr-app"] != Missing {
		t.Fatalf("states = %v", s)
	}
}

func TestFoldersAreRemovedOneByOne(t *testing.T) {
	h, trash := home(t)
	core, _ := Find("herdr-core")
	ctx := context.Background()
	for _, id := range []string{"claude", CanonicalID} {
		if err := h.Install(ctx, id, core, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.Remove(ctx, CanonicalID, core); err != nil {
		t.Fatal(err)
	}
	s := states(t, h, "claude", "codex")
	if s[CanonicalID]["herdr-core"] != Missing || s["claude"]["herdr-core"] != Installed {
		t.Fatalf("states = %v", s)
	}
	if _, err := os.Stat(filepath.Join(trash, "herdr-core", "SKILL.md")); err != nil {
		t.Errorf("removed copy not in the Trash: %v", err)
	}
}

func TestInstallReplacesHerdrsOwnStubIntoTheTrash(t *testing.T) {
	h, trash := home(t)
	app, _ := Find("herdr-app")
	put(t, filepath.Join(h.Dir, ".claude", "skills", "herdr-app", "SKILL.md"), app.legacy()[0])
	if got := states(t, h, "claude")["claude"]["herdr-app"]; got != Outdated {
		t.Fatalf("legacy stub = %s", got)
	}
	if err := h.Install(context.Background(), "claude", app, false); err != nil {
		t.Fatal(err)
	}
	if got := states(t, h, "claude")["claude"]["herdr-app"]; got != Installed {
		t.Fatalf("after install = %s", got)
	}
	if _, err := os.Stat(filepath.Join(trash, "herdr-app", "SKILL.md")); err != nil {
		t.Errorf("old stub not in the Trash: %v", err)
	}
}

func TestPersonsOwnSkillNeedsForce(t *testing.T) {
	h, trash := home(t)
	app, _ := Find("herdr-app")
	put(t, filepath.Join(h.Dir, ".cursor", "skills", "herdr-app", "SKILL.md"), "my own notes")
	if got := states(t, h, "cursor")["cursor"]["herdr-app"]; got != Modified {
		t.Fatalf("own skill = %s", got)
	}
	if err := h.Install(context.Background(), "cursor", app, false); err == nil {
		t.Fatal("installed over the person's skill without force")
	}
	if err := h.Remove(context.Background(), "cursor", app); err == nil {
		t.Fatal("removed the person's skill")
	}
	if err := h.Install(context.Background(), "cursor", app, true); err != nil {
		t.Fatal(err)
	}
	if doc, _ := os.ReadFile(filepath.Join(trash, "herdr-app", "SKILL.md")); string(doc) != "my own notes" {
		t.Errorf("trash holds %q", doc)
	}
}

func TestOutdatedCanonicalCopyIsRewritten(t *testing.T) {
	h, _ := home(t)
	core, _ := Find("herdr-core")
	put(t, filepath.Join(h.canonical(), "herdr-core", "SKILL.md"), core.legacy()[0])
	if got := states(t, h, "codex")[CanonicalID]["herdr-core"]; got != Outdated {
		t.Fatalf("canonical legacy = %s", got)
	}
	if err := h.Install(context.Background(), CanonicalID, core, false); err != nil {
		t.Fatal(err)
	}
	if got := states(t, h, "codex")[CanonicalID]["herdr-core"]; got != Installed {
		t.Fatalf("after install = %s", got)
	}
}

func TestLinkIsThePersonsEvenToHerdrsCopy(t *testing.T) {
	h, trash := home(t)
	core, _ := Find("herdr-core")
	ctx := context.Background()
	if err := h.Install(ctx, CanonicalID, core, false); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(h.Dir, ".claude", "skills")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "herdr-core")
	if err := os.Symlink(filepath.Join("..", "..", ".agents", "skills", "herdr-core"), link); err != nil {
		t.Fatal(err)
	}
	if got := states(t, h, "claude")["claude"]["herdr-core"]; got != Modified {
		t.Fatalf("link = %s", got)
	}
	if err := h.Remove(ctx, "claude", core); err == nil {
		t.Fatal("removed the person's link")
	}
	if err := h.Install(ctx, "claude", core, true); err != nil {
		t.Fatal(err)
	}
	if got := states(t, h, "claude", "codex"); got["claude"]["herdr-core"] != Installed || got[CanonicalID]["herdr-core"] != Installed {
		t.Fatalf("after replace = %v", got)
	}
	if info, err := os.Lstat(link); err != nil || !info.IsDir() {
		t.Fatalf("link not replaced by a folder: %v, %v", info, err)
	}
	if _, err := os.Stat(trash); !os.IsNotExist(err) {
		t.Errorf("a link went to the Trash: %v", err)
	}
}

func TestFolderWithoutSkillFileIsModified(t *testing.T) {
	h, _ := home(t)
	if err := os.MkdirAll(filepath.Join(h.canonical(), "herdr-app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := states(t, h, "codex")[CanonicalID]["herdr-app"]; got != Modified {
		t.Fatalf("empty folder = %s", got)
	}
}
