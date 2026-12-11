package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"herdr-tools/ws/internal/change"
	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/ops"
	"herdr-tools/ws/internal/refs"
)

// repoFlags are the flags every one-repository command takes.
type repoFlags struct {
	fs     *flag.FlagSet
	task   *string
	repo   *string
	asJSON *bool
}

func (c *cli) repoFlags(name, args string) repoFlags {
	fs := c.flags(name, "-r REPO [flags] "+args)
	return repoFlags{
		fs:     fs,
		task:   fs.String("t", "", "use the worktrees of `task`"),
		repo:   fs.String("r", "", "the `repo`"),
		asJSON: fs.Bool("json", false, "print JSON"),
	}
}

// target parses args and returns the repository named by -r.
func (c *cli) target(f repoFlags, args []string) (ops.Target, error) {
	if err := c.parse(f.fs, args); err != nil {
		return ops.Target{}, err
	}
	c.monoRepo(f.repo)
	if *f.repo == "" {
		return ops.Target{}, c.usageError(f.fs, "name a repository with -r")
	}
	return c.repoTarget(*f.task, *f.repo)
}

// changesReport is the JSON of ws changes.
type changesReport struct {
	Repo   string        `json:"repo"`
	Path   string        `json:"path"`
	Branch string        `json:"branch,omitempty"` // "" on a detached HEAD
	Files  []change.File `json:"files"`
}

func (c *cli) changes(args []string) error {
	f := c.repoFlags("changes", "")
	t, err := c.target(f, args)
	if err != nil {
		return err
	}
	files, err := change.List(c.ctx, t.Dir)
	if err != nil {
		return err
	}
	if *f.asJSON {
		branch, _, err := gitx.CurrentBranch(c.ctx, t.Dir)
		if err != nil {
			return err
		}
		return c.printJSON(changesReport{Repo: t.Repo, Path: t.Dir, Branch: branch, Files: files})
	}
	for _, file := range files {
		index, worktree := file.Index, file.Worktree
		if index == "" {
			index = " "
		}
		if worktree == "" {
			worktree = " "
		}
		path := file.Path
		if file.OldPath != "" {
			path = file.OldPath + " -> " + file.Path
		}
		_, _ = fmt.Fprintf(c.stdout, "%s%s %s\n", index, worktree, path)
	}
	return nil
}

func (c *cli) stage(args []string) error {
	return c.pathsCommand("stage", args, true, change.Stage)
}

func (c *cli) unstage(args []string) error {
	return c.pathsCommand("unstage", args, true, change.Unstage)
}

func (c *cli) discard(args []string) error {
	return c.pathsCommand("discard", args, false, change.Discard)
}

// pathsCommand runs op on the paths given, or on every change with -all
// when allowAll.
func (c *cli) pathsCommand(name string, args []string, allowAll bool, op func(ctx context.Context, dir string, paths []string) error) error {
	f := c.repoFlags(name, "PATH...")
	all := new(bool)
	if allowAll {
		all = f.fs.Bool("all", false, "every change")
	}
	t, err := c.target(f, args)
	if err != nil {
		return err
	}
	paths := f.fs.Args()
	switch {
	case *all && len(paths) > 0:
		return c.usageError(f.fs, "-all takes no paths")
	case !*all && len(paths) == 0:
		return c.usageError(f.fs, "name the paths")
	}
	return op(c.ctx, t.Dir, paths)
}

func (c *cli) commit(args []string) error {
	f := c.repoFlags("commit", "-m MESSAGE")
	message := f.fs.String("m", "", "the commit `message`")
	t, err := c.target(f, args)
	if err != nil {
		return err
	}
	if f.fs.NArg() > 0 {
		return c.usageError(f.fs, "commit takes no arguments")
	}
	hash, err := change.Commit(c.ctx, t.Dir, *message)
	if err != nil {
		return err
	}
	if *f.asJSON {
		return c.printJSON(map[string]string{"repo": t.Repo, "commit": hash})
	}
	_, _ = fmt.Fprintf(c.stdout, "%s: committed %.10s\n", t.Repo, hash)
	return nil
}

// branchesReport is the JSON of ws branches.
type branchesReport struct {
	Repo     string        `json:"repo"`
	Origin   string        `json:"origin"` // "" when the repository has none
	Branches []refs.Branch `json:"branches"`
}

func (c *cli) branches(args []string) error {
	f := c.repoFlags("branches", "")
	t, err := c.target(f, args)
	if err != nil {
		return err
	}
	list, err := refs.Branches(c.ctx, t.Dir)
	if err != nil {
		return err
	}
	origin, err := gitx.OriginURL(c.ctx, t.Dir)
	if err != nil {
		return err
	}
	if *f.asJSON {
		return c.printJSON(branchesReport{Repo: t.Repo, Origin: origin, Branches: list})
	}
	_, _ = fmt.Fprintf(c.stdout, "origin: %s\n", cmp.Or(origin, "none"))
	tw := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
	for _, b := range list {
		mark := " "
		if b.Current {
			mark = "*"
		}
		track := b.Upstream
		if b.Gone {
			track += " (gone)"
		} else if b.Ahead+b.Behind > 0 {
			track += fmt.Sprintf(" +%d/-%d", b.Ahead, b.Behind)
		}
		_, _ = fmt.Fprintf(tw, "%s %s\t%s\t%s\t%s\n", mark, b.Name, track, time.Unix(b.Time, 0).Format("2006-01-02"), b.Subject)
	}
	return tw.Flush()
}

// errTaskBranch refuses to switch a task worktree: a task is one branch in every repository.
var errTaskBranch = errors.New("a task worktree stays on the task's branch: switch branches in the project's main checkouts")

func (c *cli) switchBranch(args []string) error {
	f := c.repoFlags("switch", "BRANCH")
	if err := c.parse(f.fs, args); err != nil {
		return err
	}
	c.monoRepo(f.repo)
	if *f.repo == "" || f.fs.NArg() != 1 {
		return c.usageError(f.fs, "name a repository with -r and one branch")
	}
	sc, err := c.scope(*f.task)
	if err != nil {
		return err
	}
	if sc.task != nil {
		return errTaskBranch
	}
	t, err := pick(sc.targets, *f.repo)
	if err != nil {
		return err
	}
	branch, err := refs.Switch(c.ctx, t.Dir, f.fs.Arg(0))
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(c.stdout, "%s: on %s\n", t.Repo, branch)
	return nil
}

func (c *cli) tags(args []string) error {
	f := c.repoFlags("tags", "")
	t, err := c.target(f, args)
	if err != nil {
		return err
	}
	list, err := refs.Tags(c.ctx, t.Dir)
	if err != nil {
		return err
	}
	if *f.asJSON {
		return c.printJSON(list)
	}
	tw := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
	for _, tg := range list {
		_, _ = fmt.Fprintf(tw, "%s\t%.10s\t%s\t%s\n", tg.Name, tg.Commit, time.Unix(tg.Time, 0).Format("2006-01-02"), tg.Subject)
	}
	return tw.Flush()
}

func (c *cli) tag(args []string) error {
	f := c.repoFlags("tag", "(NAME [COMMIT] | -d NAME | -push NAME)")
	message := f.fs.String("m", "", "the tag's `message` (needed to make a tag)")
	del := f.fs.Bool("d", false, "delete the tag")
	remote := f.fs.Bool("remote", false, "with -d, delete it on origin too")
	push := f.fs.Bool("push", false, "push the tag to origin")
	t, err := c.target(f, args)
	if err != nil {
		return err
	}
	n := f.fs.NArg()
	name := f.fs.Arg(0)
	switch {
	case *del && *push:
		return c.usageError(f.fs, "-d and -push exclude each other")
	case *remote && !*del:
		return c.usageError(f.fs, "-remote goes with -d")
	case *del || *push:
		if n != 1 {
			return c.usageError(f.fs, "name one tag")
		}
		if *push {
			return refs.PushTag(c.ctx, t.Dir, name)
		}
		return refs.DeleteTag(c.ctx, t.Dir, name, *remote)
	case n < 1 || n > 2:
		return c.usageError(f.fs, "name a tag and, optionally, a commit")
	case strings.TrimSpace(*message) == "":
		return c.usageError(f.fs, "an annotated tag needs a message: -m")
	}
	rev := "HEAD"
	if n == 2 {
		rev = f.fs.Arg(1)
	}
	return refs.CreateTag(c.ctx, t.Dir, name, rev, *message)
}
