package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"

	"herdr-tools/ws/internal/check"
	"herdr-tools/ws/internal/compose"
	"herdr-tools/ws/internal/project"
	"herdr-tools/ws/internal/scan"
	"herdr-tools/ws/internal/task"
)

// argvFlag is a JSON array of strings, such as ["npm","ci"]; it remembers
// whether it was given, so "not given" and "empty" differ.
type argvFlag struct {
	set  bool
	argv []string
}

func (f *argvFlag) String() string { return strings.Join(f.argv, " ") }

func (f *argvFlag) Set(s string) error {
	var argv []string
	if err := json.Unmarshal([]byte(s), &argv); err != nil {
		return fmt.Errorf(`want a JSON array of strings, such as ["npm","ci"]: %w`, err)
	}
	f.set, f.argv = true, argv
	return nil
}

func (f *argvFlag) ptr() *[]string {
	if !f.set {
		return nil
	}
	if f.argv == nil {
		return &[]string{}
	}
	return &f.argv
}

// listFlag collects a flag given more than once, such as -clone URL.
type listFlag []string

func (f *listFlag) String() string { return strings.Join(*f, " ") }

func (f *listFlag) Set(s string) error {
	*f = append(*f, s)
	return nil
}

func (c *cli) initProject(args []string) error {
	fs := c.flags("init", "[flags]")
	dryRun := fs.Bool("dry-run", false, "report what the folder is and what a config could hold; change nothing")
	asJSON := fs.Bool("json", false, "print JSON")
	config := fs.String("config", "", "the `JSON` of .ws.json to write (default: what the folder holds, with suggested settings)")
	create := fs.String("create", "", "make a new project in a folder without git: `layout` mono (git init or -clone here) or multi (-clone and -new below it)")
	var clones, news listFlag
	fs.Var(&clones, "clone", "with -create, clone `URL` (repeatable for multi)")
	fs.Var(&news, "new", "with -create multi, start an empty repository `NAME` (repeatable)")
	firstCommit := fs.Bool("first-commit", false, "with -create, give new repositories an empty first commit to branch tasks from")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	switch {
	case fs.NArg() > 0:
		return c.usageError(fs, "init takes no arguments; use -C dir")
	case *create == "" && (len(clones) > 0 || len(news) > 0 || *firstCommit):
		return c.usageError(fs, "-clone, -new and -first-commit go with -create")
	case *create != "" && (*dryRun || *config != ""):
		return c.usageError(fs, "-create excludes -dry-run and -config")
	}
	if *create != "" {
		p, err := scan.Create(c.ctx, c.dir, scan.CreateOptions{
			Layout: scan.Layout(*create), Clone: clones, New: news, FirstCommit: *firstCommit,
		})
		if err != nil {
			return err
		}
		return c.printListing(p, *asJSON)
	}
	r, err := scan.Scan(c.ctx, c.dir)
	if err != nil {
		return err
	}
	if *dryRun {
		if *asJSON {
			return c.printJSON(r)
		}
		printScan(c, r)
		return nil
	}
	cfg := r.Suggested()
	if *config != "" {
		dec := json.NewDecoder(bytes.NewReader([]byte(*config)))
		dec.DisallowUnknownFields()
		cfg = project.Config{}
		if err := dec.Decode(&cfg); err != nil {
			return c.usageError(fs, "-config: "+err.Error())
		}
	}
	p, err := scan.Init(c.ctx, c.dir, cfg)
	if err != nil {
		return err
	}
	return c.printListing(p, *asJSON)
}

func printScan(c *cli, r *scan.Report) {
	switch r.Kind {
	case scan.KindProject:
		where := "project " + r.Project
		if r.Task != "" {
			where += ", task " + r.Task
		}
		_, _ = fmt.Fprintf(c.stdout, "%s is in ws %s (%s)\n", r.Dir, where, r.Root)
	case scan.KindRepo:
		if r.Mono == nil {
			_, _ = fmt.Fprintf(c.stdout, "%s is in a git checkout and cannot be a project: %s\n", r.Dir, r.Note)
			return
		}
		_, _ = fmt.Fprintf(c.stdout, "%s can become a ws monorepo project with:\n", r.Dir)
		printRepo(c, *r.Mono)
	case scan.KindMissing:
		_, _ = fmt.Fprintf(c.stdout, "%s does not exist; ws init -create mono|multi makes it a new project\n", r.Dir)
	case scan.KindFolder:
		_, _ = fmt.Fprintf(c.stdout, "%s holds no git clones; ws init -create mono|multi makes a new project\n", r.Dir)
	case scan.KindRepos:
		_, _ = fmt.Fprintf(c.stdout, "%s can become a ws project with:\n", r.Dir)
		for _, repo := range r.Repos {
			printRepo(c, repo)
		}
		if len(r.Link) > 0 {
			_, _ = fmt.Fprintf(c.stdout, "  link %s\n", strings.Join(r.Link, ", "))
		}
		if len(r.Copy) > 0 {
			_, _ = fmt.Fprintf(c.stdout, "  copy %s\n", strings.Join(r.Copy, ", "))
		}
	}
}

func printRepo(c *cli, repo scan.Repo) {
	_, _ = fmt.Fprintf(c.stdout, "  %s\t%s\n", repo.Name, cmp.Or(repo.URL, "(no origin)"))
	if len(repo.Setup) > 0 {
		_, _ = fmt.Fprintf(c.stdout, "    setup %s (from %s)\n", strings.Join(repo.Setup, " "), repo.Hint)
	}
	if len(repo.Copy) > 0 {
		_, _ = fmt.Fprintf(c.stdout, "    copy %s\n", strings.Join(repo.Copy, ", "))
	}
}

func (c *cli) printListing(p *project.Project, asJSON bool) error {
	l, err := compose.List(c.ctx, p)
	if err != nil {
		return err
	}
	if asJSON {
		return c.printJSON(l)
	}
	tw := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "REPO\tURL\tSETUP\tTASKS")
	for _, r := range l.Repos {
		name := r.Name
		switch {
		case r.Missing:
			name += " (missing)"
		case r.Unborn:
			name += " (no commits yet)"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", name, r.URL, strings.Join(r.Setup, " "), strings.Join(r.Tasks, ", "))
	}
	for _, u := range l.Unlisted {
		_, _ = fmt.Fprintf(tw, "%s (not in the project)\t%s\t\t\n", u.Name, u.URL)
	}
	return tw.Flush()
}

const repoUsage = `usage: ws repo <command> [flags] [args]

Change which repositories the project lists in .ws.json. A monorepo project
has one repository, its root: there only ls, set, origin, first-commit and agents work.

commands:
  ls                  list the project's repositories and the clones it does not list
  add NAME            list the clone NAME of the project root
  clone URL [NAME]    clone URL into the project root and list it
  new NAME            start an empty repository NAME in the project root and list it
  first-commit NAME   give NAME, which has no commits, an empty first commit to branch tasks from
  origin NAME URL     point origin of NAME at URL and record URL in .ws.json;
                      git must reach URL first, and its branches are fetched
  agents              show or change the agents of new tasks and of commit messages
  set NAME            change the settings of a listed repository
  rm NAME             take a repository out of the project; its folder stays
                      unless -trash, and tasks keep or lose their worktrees by -tasks
`

func (c *cli) repoCommand(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		_, _ = fmt.Fprint(c.stderr, repoUsage)
		if len(args) == 0 {
			return errUsage
		}
		return flag.ErrHelp
	}
	sub := map[string]func([]string) error{
		"ls": c.repoLs, "add": c.repoAdd, "clone": c.repoClone, "new": c.repoNew, "first-commit": c.repoFirstCommit, "origin": c.repoOrigin, "agents": c.repoAgents, "set": c.repoSet, "rm": c.repoRm,
	}
	cmd, ok := sub[args[0]]
	if !ok {
		_, _ = fmt.Fprintf(c.stderr, "ws: unknown repo command %q\n\n%s", args[0], repoUsage)
		return errUsage
	}
	return cmd(args[1:])
}

func (c *cli) project() (*project.Project, error) {
	p, _, err := task.Resolve(c.dir)
	return p, err
}

func (c *cli) repoLs(args []string) error {
	fs := c.flags("repo ls", "[flags]")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	p, err := c.project()
	if err != nil {
		return err
	}
	return c.printListing(p, *asJSON)
}

// settingsFlags adds -setup and -copy.
func settingsFlags(fs *flag.FlagSet) (setup, copies *argvFlag) {
	setup, copies = &argvFlag{}, &argvFlag{}
	fs.Var(setup, "setup", "the setup command of a new worktree, as a JSON array; [] for none")
	fs.Var(copies, "copy", "ignored files copied into a new worktree, as a JSON array")
	return setup, copies
}

func (c *cli) repoAdd(args []string) error {
	fs := c.flags("repo add", "[flags] NAME")
	setup, copies := settingsFlags(fs)
	asJSON := fs.Bool("json", false, "print the project's repositories as JSON")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return c.usageError(fs, "name one clone of the project root")
	}
	p, err := c.project()
	if err != nil {
		return err
	}
	if p, err = compose.Add(c.ctx, p.Root, fs.Arg(0), project.RepoConfig{Setup: nilIfEmpty(setup.argv), Copy: copies.argv}); err != nil {
		return err
	}
	return c.printListing(p, *asJSON)
}

func nilIfEmpty(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	return s
}

func (c *cli) repoClone(args []string) error {
	fs := c.flags("repo clone", "[flags] URL [NAME]")
	setup, copies := settingsFlags(fs)
	asJSON := fs.Bool("json", false, "print the project's repositories as JSON")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.usageError(fs, "name a URL and, optionally, the folder")
	}
	p, err := c.project()
	if err != nil {
		return err
	}
	if p, err = compose.Clone(c.ctx, p, fs.Arg(0), fs.Arg(1), project.RepoConfig{Setup: nilIfEmpty(setup.argv), Copy: copies.argv}); err != nil {
		return err
	}
	return c.printListing(p, *asJSON)
}

func (c *cli) repoNew(args []string) error {
	fs := c.flags("repo new", "[flags] NAME")
	setup, copies := settingsFlags(fs)
	firstCommit := fs.Bool("first-commit", false, "give it an empty first commit to branch tasks from")
	asJSON := fs.Bool("json", false, "print the project's repositories as JSON")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return c.usageError(fs, "name the new repository")
	}
	p, err := c.project()
	if err != nil {
		return err
	}
	if p, err = compose.New(c.ctx, p, fs.Arg(0), project.RepoConfig{Setup: nilIfEmpty(setup.argv), Copy: copies.argv}, *firstCommit); err != nil {
		return err
	}
	return c.printListing(p, *asJSON)
}

func (c *cli) repoFirstCommit(args []string) error {
	fs := c.flags("repo first-commit", "[flags] NAME")
	asJSON := fs.Bool("json", false, "print the project's repositories as JSON")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return c.usageError(fs, "name one repository")
	}
	p, err := c.project()
	if err != nil {
		return err
	}
	if err := compose.FirstCommit(c.ctx, p, fs.Arg(0)); err != nil {
		return err
	}
	return c.printListing(p, *asJSON)
}

func (c *cli) repoOrigin(args []string) error {
	fs := c.flags("repo origin", "[flags] NAME URL")
	asJSON := fs.Bool("json", false, "print the project's repositories as JSON")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 2 {
		return c.usageError(fs, "name one repository and the URL of its origin")
	}
	p, err := c.project()
	if err != nil {
		return err
	}
	if p, err = compose.SetOrigin(c.ctx, p, fs.Arg(0), fs.Arg(1)); err != nil {
		return err
	}
	return c.printListing(p, *asJSON)
}

func (c *cli) repoSet(args []string) error {
	fs := c.flags("repo set", "[flags] NAME")
	setup, copies := settingsFlags(fs)
	asJSON := fs.Bool("json", false, "print the project's repositories as JSON")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return c.usageError(fs, "name one repository")
	}
	if !setup.set && !copies.set {
		return c.usageError(fs, "give -setup or -copy")
	}
	p, err := c.project()
	if err != nil {
		return err
	}
	if p, err = compose.Set(p.Root, fs.Arg(0), compose.Settings{Setup: setup.ptr(), Copy: copies.ptr()}); err != nil {
		return err
	}
	return c.printListing(p, *asJSON)
}

// repoRmResult is the JSON of ws repo rm.
type repoRmResult struct {
	*compose.Removal
	Removed bool   `json:"removed"` // .ws.json no longer lists it
	Error   string `json:"error,omitempty"`
}

func (c *cli) repoRm(args []string) error {
	fs := c.flags("repo rm", "[flags] NAME")
	tasks := fs.String("tasks", "", "what tasks with a worktree of it do: keep (until the task is removed) or remove (refused while one has work to lose)")
	trash := fs.Bool("trash", false, "move its folder to the Trash; refused while it has work to lose or a task keeps a worktree")
	dryRun := fs.Bool("dry-run", false, "show what the removal does and what stops it; change nothing")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return c.usageError(fs, "name one repository")
	}
	choice := compose.TasksChoice(*tasks)
	if !slices.Contains([]compose.TasksChoice{compose.TasksAsk, compose.TasksKeep, compose.TasksRemove}, choice) {
		return c.usageError(fs, "-tasks is keep or remove")
	}
	p, err := c.project()
	if err != nil {
		return err
	}
	opts := compose.RemoveOptions{Tasks: choice, Trash: *trash}
	var r *compose.Removal
	var rmErr error
	if *dryRun {
		r, rmErr = compose.InspectRemoval(c.ctx, p, fs.Arg(0), opts)
		if rmErr == nil && len(r.Problems) > 0 {
			rmErr = compose.ErrRefused
		}
	} else {
		r, rmErr = compose.Remove(c.ctx, p, fs.Arg(0), opts)
	}
	if r == nil {
		return rmErr
	}
	if *asJSON {
		res := repoRmResult{Removal: r, Removed: !*dryRun && rmErr == nil}
		if !errors.Is(rmErr, compose.ErrRefused) {
			res.Error = errString(rmErr)
		}
		if err := c.printJSON(res); err != nil {
			return err
		}
	} else {
		for _, use := range r.Tasks {
			_, _ = fmt.Fprintf(c.stdout, "  task %s has a worktree: %s\n", use.Task, use.Path)
		}
		for _, pr := range r.Problems {
			_, _ = fmt.Fprintf(c.stdout, "  ! %s\n", describe(pr.Repo, pr.Path, pr.Message))
		}
		if rmErr == nil {
			verb := "removed"
			if *dryRun {
				verb = "would remove"
			}
			_, _ = fmt.Fprintf(c.stdout, "%s %s from the project\n", verb, r.Repo)
		}
	}
	return rmErr
}

func (c *cli) check(args []string) error {
	fs := c.flags("check", "[flags]")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	p, err := c.project()
	if err != nil {
		return err
	}
	r, err := check.Check(c.ctx, p)
	if err != nil {
		return err
	}
	if *asJSON {
		return c.printJSON(r)
	}
	if len(r.Findings) == 0 {
		_, _ = fmt.Fprintf(c.stdout, "project %s: no problems\n", r.Project)
		return nil
	}
	for _, f := range r.Findings {
		where := f.Path
		if f.Task != "" {
			where = "task " + f.Task + ": " + where
		}
		_, _ = fmt.Fprintf(c.stdout, "! %s\n  %s\n", where, f.Message)
		if f.Fix != nil {
			_, _ = fmt.Fprintf(c.stdout, "  fix: %s\n       ws fix %s\n", f.Fix.Label, f.ID)
		}
	}
	return nil
}

// fixResult is the JSON of ws fix.
type fixResult struct {
	Results []check.Result `json:"results"`
	Error   string         `json:"error,omitempty"`
}

func (c *cli) fix(args []string) error {
	fs := c.flags("fix", "[flags] (-all | ID...)")
	all := fs.Bool("all", false, "apply every fix ws check offers")
	asJSON := fs.Bool("json", false, "print JSON; command output goes to stderr")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if *all == (fs.NArg() > 0) {
		return c.usageError(fs, "give -all or fix ids from ws check")
	}
	p, err := c.project()
	if err != nil {
		return err
	}
	ids := fs.Args()
	if *all {
		r, err := check.Check(c.ctx, p)
		if err != nil {
			return err
		}
		ids = r.Fixable()
	}
	out := c.stdout
	if *asJSON {
		out = c.stderr
	}
	results, err := check.Apply(c.ctx, p.Root, ids, out)
	if *asJSON {
		if perr := c.printJSON(fixResult{Results: results, Error: errString(err)}); perr != nil {
			return perr
		}
		return err
	}
	for _, r := range results {
		if r.OK {
			_, _ = fmt.Fprintf(c.stdout, "fixed %s\n", r.ID)
		}
	}
	return err
}
