// Package scan looks at a folder before a space opens there: is it a ws
// project or task already, a git checkout that can become a monorepo
// project, or a folder of clones that can become a multi-repo project; and
// what the config of such a project could be. It also makes new projects.
package scan

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/pathx"
	"herdr-tools/ws/internal/project"
	"herdr-tools/ws/internal/task"
)

// Kind is what a folder is to ws.
type Kind string

// Kinds of folders.
const (
	KindProject Kind = "project" // inside a ws project or task
	KindRepo    Kind = "repo"    // inside a git checkout: Mono says whether it can become a monorepo project
	KindRepos   Kind = "repos"   // holds git clones and no .ws.json: can become a project
	KindFolder  Kind = "folder"  // none of these
	KindMissing Kind = "missing" // no such folder: ws init -create makes it
)

// Report is what Scan found.
type Report struct {
	Dir  string `json:"dir"` // canonical
	Kind Kind   `json:"kind"`
	// For KindProject: where ws resolves the folder.
	Project string `json:"project,omitempty"`
	Root    string `json:"root,omitempty"`
	Task    string `json:"task,omitempty"`
	// For KindRepos: the clones and the root entries a config could name.
	Repos []Repo   `json:"repos"`
	Link  []string `json:"link"`
	Copy  []string `json:"copy"`
	// For KindRepo: the repository when dir is the top of a main checkout,
	// which can become a monorepo project; else Note says why it cannot.
	Mono *Repo  `json:"mono,omitempty"`
	Note string `json:"note,omitempty"`
}

// Repo is a clone found in the folder.
type Repo struct {
	Name  string   `json:"name"`
	URL   string   `json:"url"`
	Setup []string `json:"setup,omitempty"` // suggested from a lock file
	Hint  string   `json:"hint,omitempty"`  // the lock file the suggestion comes from
	// Copy suggests the ignored files a worktree needs, such as .env files.
	Copy []string `json:"copy"`
}

// Root entries shared by every task: agent instructions and skills.
var linkCandidates = []string{"AGENTS.md", "CLAUDE.md", ".claude", ".agents", ".codex", ".cursor", ".mcp.json"}

// Root files tools change per task, so each task gets its own copy.
var copyCandidates = []string{"go.work", "go.work.sum"}

// Lock files and the command that installs exactly what they pin.
var setups = []struct {
	file string
	argv []string
}{
	{"package-lock.json", []string{"npm", "ci"}},
	{"pnpm-lock.yaml", []string{"pnpm", "install", "--frozen-lockfile"}},
	{"yarn.lock", []string{"yarn", "install", "--frozen-lockfile"}},
	{"bun.lock", []string{"bun", "install", "--frozen-lockfile"}},
	{"uv.lock", []string{"uv", "sync", "--frozen"}},
}

// Scan reports what dir is. It changes nothing.
func Scan(ctx context.Context, dir string) (*Report, error) {
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return nil, err
		}
		return &Report{Dir: abs, Kind: KindMissing, Repos: []Repo{}, Link: []string{}, Copy: []string{}}, nil
	}
	dir, err := pathx.Canonical(dir)
	if err != nil {
		return nil, err
	}
	r := &Report{Dir: dir, Repos: []Repo{}, Link: []string{}, Copy: []string{}}
	p, t, err := task.Resolve(dir)
	switch {
	case err == nil:
		r.Kind, r.Project, r.Root = KindProject, p.Name(), p.Root
		if t != nil {
			r.Task = t.Name
		}
		return r, nil
	case !errors.Is(err, task.ErrOutside):
		return nil, err
	}
	if _, ok, err := gitx.RepoCommonDir(ctx, dir); err != nil {
		return nil, err
	} else if ok {
		r.Kind = KindRepo
		if r.Note, err = monoNote(ctx, dir); err != nil || r.Note != "" {
			return r, err
		}
		repo, err := inspect(ctx, dir)
		if err != nil {
			return nil, err
		}
		repo.Name = filepath.Base(dir)
		r.Mono = &repo
		return r, nil
	}
	names, err := project.Detect(dir)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		r.Kind = KindFolder
		return r, nil
	}
	r.Kind = KindRepos
	for _, name := range names {
		repo, err := inspect(ctx, filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		repo.Name = name
		r.Repos = append(r.Repos, repo)
	}
	r.Link = present(dir, linkCandidates)
	r.Copy = present(dir, copyCandidates)
	return r, nil
}

// monoNote says why the checkout dir cannot become a monorepo project, or
// returns "" when it can: dir is the top of the main checkout, not a linked
// worktree or a submodule.
func monoNote(ctx context.Context, dir string) (string, error) {
	out, err := gitx.Run(ctx, dir, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-dir", "--git-common-dir", "--show-superproject-working-tree")
	if err != nil {
		return "", err
	}
	f := strings.Split(out, "\n")
	switch {
	case len(f) < 3:
		return "", fmt.Errorf("unexpected rev-parse output %q", out)
	case !pathx.Same(f[0], dir):
		return "it is a folder inside the git checkout " + f[0] + "; open the checkout itself", nil
	case !pathx.Same(f[1], f[2]):
		return "it is a linked worktree; open its main checkout", nil
	case len(f) > 3 && f[3] != "":
		return "it is a submodule of " + f[3], nil
	}
	return "", nil
}

func inspect(ctx context.Context, dir string) (Repo, error) {
	url, err := gitx.OriginURL(ctx, dir)
	if err != nil {
		return Repo{}, err
	}
	r := Repo{URL: url}
	for _, s := range setups {
		if exists(filepath.Join(dir, s.file)) {
			r.Setup, r.Hint = slices.Clone(s.argv), s.file
			break
		}
	}
	if r.Copy, err = envFiles(ctx, dir); err != nil {
		return Repo{}, err
	}
	return r, nil
}

// envFiles lists the ignored env files of the checkout dir, in any folder
// that is not ignored itself: git does not put them in a new worktree.
func envFiles(ctx context.Context, dir string) ([]string, error) {
	ignored, err := gitx.IgnoredFiles(ctx, dir)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, rel := range ignored {
		name := path.Base(rel)
		if !strings.HasSuffix(rel, "/") && (name == ".env" || name == ".envrc" || strings.HasPrefix(name, ".env.")) {
			out = append(out, filepath.FromSlash(rel))
		}
	}
	slices.Sort(out)
	return out, nil
}

func present(dir string, names []string) []string {
	out := []string{}
	for _, n := range names {
		if exists(filepath.Join(dir, n)) {
			out = append(out, n)
		}
	}
	return out
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// Suggested is the config of everything r found: for a folder of clones,
// every clone with its suggested settings and every link and copy
// candidate; for a checkout, a monorepo with its suggested settings.
func (r *Report) Suggested() project.Config {
	if r.Mono != nil {
		return project.Config{Root: &project.RepoConfig{URL: r.Mono.URL, Setup: r.Mono.Setup, Copy: r.Mono.Copy}}
	}
	cfg := project.Config{Link: r.Link, Copy: r.Copy, Repos: map[string]project.RepoConfig{}}
	for _, repo := range r.Repos {
		cfg.Repos[repo.Name] = project.RepoConfig{URL: repo.URL, Setup: repo.Setup, Copy: repo.Copy}
	}
	return cfg
}

// Init makes dir a project with cfg. A folder of clones without a config
// becomes a multi-repo project: every repository cfg lists must be one of
// its clones. The top of a main checkout becomes a monorepo project: cfg
// sets root, and the ws files are kept out of git status. A repository
// without a URL in cfg gets its origin's.
func Init(ctx context.Context, dir string, cfg project.Config) (*project.Project, error) {
	r, err := Scan(ctx, dir)
	if err != nil {
		return nil, err
	}
	switch {
	case r.Kind == KindRepos && cfg.Root != nil:
		return nil, fmt.Errorf("%s holds git clones: it becomes a multi-repo project, set repos instead of root", r.Dir)
	case r.Kind == KindRepos:
		return initMulti(r, cfg)
	case r.Kind == KindRepo && r.Mono != nil && cfg.Root == nil:
		return nil, fmt.Errorf("%s is a git checkout: it becomes a monorepo project, set root instead of repos", r.Dir)
	case r.Kind == KindRepo && r.Mono != nil:
		if cfg.Root.URL == "" {
			root := *cfg.Root
			root.URL = r.Mono.URL
			cfg.Root = &root
		}
		if _, err := project.New(r.Dir, cfg); err != nil {
			return nil, err
		}
		if err := gitx.Exclude(ctx, r.Dir, project.ExcludePatterns); err != nil {
			return nil, err
		}
		return project.Create(r.Dir, cfg)
	}
	return nil, fmt.Errorf("%s cannot become a ws project: it is a %s", r.Dir, describe(r))
}

func initMulti(r *Report, cfg project.Config) (*project.Project, error) {
	for name, rc := range cfg.Repos {
		i := slices.IndexFunc(r.Repos, func(f Repo) bool { return f.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("repos.%s: no git clone of that name in %s", name, r.Dir)
		}
		if rc.URL == "" {
			rc.URL = r.Repos[i].URL
			cfg.Repos[name] = rc
		}
	}
	return project.Create(r.Dir, cfg)
}

func describe(r *Report) string {
	switch r.Kind {
	case KindProject:
		return "ws project already (" + r.Root + ")"
	case KindRepo:
		return "git checkout that cannot be a project: " + r.Note
	case KindMissing:
		return "folder that does not exist"
	default:
		return "folder without git clones"
	}
}
