package scan

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"herdr-tools/ws/internal/compose"
	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/project"
)

// Layout is the shape of a new project.
type Layout string

// Layouts of a new project.
const (
	LayoutMono  Layout = "mono"  // the folder is the checkout of the only repository
	LayoutMulti Layout = "multi" // the folder holds one checkout per repository
)

// CreateOptions describes a new project.
type CreateOptions struct {
	Layout Layout
	// Clone names the URLs to clone: at most one for a monorepo, which is
	// cloned into the folder itself; a monorepo without one gets git init.
	Clone []string
	// New names the empty repositories a multi-repo project starts with.
	New []string
	// FirstCommit gives every new repository without commits an empty first
	// commit, so task branches have one to start from.
	FirstCommit bool
}

// Create makes a project in dir, which must be no project, checkout or
// folder of clones yet; dir is made when it is missing. It is all or
// nothing: on failure it removes what it made.
func Create(ctx context.Context, dir string, opts CreateOptions) (p *project.Project, err error) {
	if err := opts.check(); err != nil {
		return nil, err
	}
	var undo []string // paths this run made, removed on failure
	defer func() {
		if err == nil {
			return
		}
		for _, path := range slices.Backward(undo) {
			if rerr := os.RemoveAll(path); rerr != nil {
				err = fmt.Errorf("%w\nundo is incomplete, remove %s by hand: %w", err, path, rerr)
			}
		}
	}()
	if _, serr := os.Lstat(dir); errors.Is(serr, fs.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("create %s: %w", dir, err)
		}
		undo = append(undo, dir)
	}
	r, err := Scan(ctx, dir)
	if err != nil {
		return nil, err
	}
	if r.Kind != KindFolder {
		return nil, fmt.Errorf("%s cannot get a new project: it is a %s; use ws init", r.Dir, describe(r))
	}
	repos, made, err := opts.make(ctx, r.Dir)
	undo = append(undo, made...)
	if err != nil {
		return nil, err
	}
	if opts.FirstCommit {
		for _, repo := range repos {
			if born, err := gitx.HasCommits(ctx, repo); err != nil {
				return nil, err
			} else if !born {
				if _, err := gitx.FirstCommit(ctx, repo); err != nil {
					return nil, err
				}
			}
		}
	}
	if r, err = Scan(ctx, r.Dir); err != nil {
		return nil, err
	}
	return Init(ctx, r.Dir, r.Suggested())
}

func (o CreateOptions) check() error {
	switch o.Layout {
	case LayoutMono:
		if len(o.Clone) > 1 || len(o.New) > 0 {
			return errors.New("a monorepo has one repository: give at most one URL to clone and no new repositories")
		}
	case LayoutMulti:
		if len(o.Clone)+len(o.New) == 0 {
			return errors.New("a multi-repo project needs a repository: give a URL to clone or a new repository's name")
		}
		names := []string{}
		for _, url := range o.Clone {
			names = append(names, compose.CloneName(url))
		}
		names = append(names, o.New...)
		for _, name := range names {
			if err := project.ValidName(name); err != nil {
				return fmt.Errorf("repository name %w", err)
			}
		}
		if dup := firstDuplicate(names); dup != "" {
			return fmt.Errorf("two repositories would be named %s", dup)
		}
	default:
		return fmt.Errorf("unknown layout %q: want mono or multi", o.Layout)
	}
	return nil
}

func firstDuplicate(names []string) string {
	seen := map[string]bool{}
	for _, n := range names {
		if seen[n] {
			return n
		}
		seen[n] = true
	}
	return ""
}

// make clones and initializes the repositories in dir. It returns their
// checkouts and the paths it made, also on failure.
func (o CreateOptions) make(ctx context.Context, dir string) (repos, made []string, err error) {
	if o.Layout == LayoutMono {
		if len(o.Clone) == 0 {
			made = append(made, filepath.Join(dir, ".git"))
			return []string{dir}, made, gitx.Init(ctx, dir)
		}
		before, err := entries(dir)
		if err != nil {
			return nil, nil, err
		}
		_, err = gitx.Run(ctx, dir, "clone", "--quiet", "--", o.Clone[0], ".")
		after, lerr := entries(dir)
		for _, name := range after {
			if !slices.Contains(before, name) {
				made = append(made, filepath.Join(dir, name))
			}
		}
		return []string{dir}, made, errors.Join(err, lerr)
	}
	for _, url := range o.Clone {
		name := compose.CloneName(url)
		path := filepath.Join(dir, name)
		if _, err := os.Lstat(path); err == nil {
			return nil, made, fmt.Errorf("%s already exists", path)
		}
		made = append(made, path)
		if _, err := gitx.Run(ctx, dir, "clone", "--quiet", "--", url, name); err != nil {
			return nil, made, err
		}
		repos = append(repos, path)
	}
	for _, name := range o.New {
		path := filepath.Join(dir, name)
		if err := os.Mkdir(path, 0o750); err != nil {
			return nil, made, fmt.Errorf("create %s: %w", path, err)
		}
		made = append(made, path)
		if err := gitx.Init(ctx, path); err != nil {
			return nil, made, err
		}
		repos = append(repos, path)
	}
	return repos, made, nil
}

func entries(dir string) ([]string, error) {
	list, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	names := make([]string, 0, len(list))
	for _, e := range list {
		names = append(names, e.Name())
	}
	return names, nil
}
