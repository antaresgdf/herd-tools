// Package history reads the commit history of checkouts for display: commit
// lists of one or many repositories, a commit's files, and a file's diff.
//
// Every read uses git's machine formats (NUL and unit separators, -z), turns
// off settings that change that output, and takes no optional locks, so it
// never races a git command the person runs in the same checkout.
package history

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"herdr-tools/ws/internal/fanout"
	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/ops"
)

// Range selects the commits of a checkout to list.
type Range string

const (
	RangeAll      Range = "all"      // everything reachable from HEAD
	RangeTask     Range = "task"     // commits on HEAD beyond the base
	RangeIncoming Range = "incoming" // commits on the upstream or the base that HEAD lacks
)

// ParseRange checks a range name.
func ParseRange(s string) (Range, error) {
	switch r := Range(s); r {
	case RangeAll, RangeTask, RangeIncoming:
		return r, nil
	}
	return "", fmt.Errorf("unknown range %q: use all, task or incoming", s)
}

// Commit is one commit as listed.
type Commit struct {
	Hash        string   `json:"hash"`
	Parents     []string `json:"parents"`
	AuthorName  string   `json:"author_name"` // after .mailmap
	AuthorEmail string   `json:"author_email"`
	AuthorTime  int64    `json:"author_time"` // unix seconds
	CommitTime  int64    `json:"commit_time"` // unix seconds
	Subject     string   `json:"subject"`
	Refs        []Ref    `json:"refs,omitempty"` // branches and tags that point here
}

// RefKind is what a ref names.
type RefKind string

const (
	RefHead   RefKind = "head"   // a detached HEAD
	RefBranch RefKind = "branch" // a local branch
	RefRemote RefKind = "remote" // a remote-tracking branch, such as origin/master
	RefTag    RefKind = "tag"
)

// Ref is a branch or tag that points at a commit.
type Ref struct {
	Name string  `json:"name"` // short: master, origin/master, v1.0
	Kind RefKind `json:"kind"`
	// Head marks the branch checked out here (HEAD -> branch).
	Head bool `json:"head,omitempty"`
}

// parseRefs reads %D of git log --decorate=full. A remote's HEAD is left out:
// it only repeats the remote's default branch.
func parseRefs(d string) []Ref {
	var refs []Ref
	for part := range strings.SplitSeq(d, ", ") {
		head := false
		if rest, ok := strings.CutPrefix(part, "HEAD -> "); ok {
			part, head = rest, true
		}
		part = strings.TrimPrefix(part, "tag: ")
		var r Ref
		switch {
		case part == "":
			continue
		case part == "HEAD":
			r = Ref{Name: "HEAD", Kind: RefHead}
		case strings.HasPrefix(part, "refs/heads/"):
			r = Ref{Name: strings.TrimPrefix(part, "refs/heads/"), Kind: RefBranch, Head: head}
		case strings.HasPrefix(part, "refs/remotes/"):
			if strings.HasSuffix(part, "/HEAD") {
				continue
			}
			r = Ref{Name: strings.TrimPrefix(part, "refs/remotes/"), Kind: RefRemote}
		case strings.HasPrefix(part, "refs/tags/"):
			r = Ref{Name: strings.TrimPrefix(part, "refs/tags/"), Kind: RefTag}
		default:
			continue // stash, notes and other refs
		}
		refs = append(refs, r)
	}
	return refs
}

// Entry is a listed commit of a repository.
type Entry struct {
	Repo string `json:"repo"`
	Commit
	// Unpushed marks a commit on HEAD that the upstream lacks, or the base
	// when the branch has no upstream: what ws push would send.
	Unpushed bool `json:"unpushed"`
	// Graph is the commit's row of the graph, when it was asked for.
	Graph *GraphRow `json:"graph,omitempty"`
}

// LogOptions selects what Log lists.
type LogOptions struct {
	Range Range
	Limit int
	// AllRefs lists every branch, remote branch and tag with RangeAll, not
	// only HEAD.
	AllRefs bool
	// Graph lays out a graph of the commits of a single target, in an order
	// where a commit comes before its parents.
	Graph bool
}

// RepoError is a repository whose history could not be read.
type RepoError struct {
	Repo  string `json:"repo"`
	Error string `json:"error"`
}

// Page is a newest-first list of commits of one or more repositories.
type Page struct {
	Range   Range       `json:"range"`
	Commits []Entry     `json:"commits"`
	More    bool        `json:"more"` // a larger limit would list more commits
	Errors  []RepoError `json:"errors,omitempty"`
}

// read is the prefix of every git call here: no optional locks, and no
// settings that would change the parsed output.
var read = []string{
	"--no-optional-locks",
	"-c", "log.showSignature=false",
	"-c", "i18n.logOutputEncoding=UTF-8",
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	return gitx.Run(ctx, dir, append(append([]string{}, read...), args...)...)
}

// The fields of logFormat, separated by the unit separator. Records end with
// NUL (-z), so subjects and bodies may hold any other character.
const (
	logFormat = "%H%x1f%P%x1f%aN%x1f%aE%x1f%at%x1f%ct%x1f%D%x1f%s"
	logFields = 8
)

// Log lists up to opts.Limit commits of opts.Range across targets, newest
// first. Each repository keeps git's order; repositories are merged by commit
// time. A repository that cannot be read is reported in Errors and the rest
// are listed.
func Log(ctx context.Context, targets []ops.Target, opts LogOptions) (Page, error) {
	if opts.Graph && len(targets) != 1 {
		return Page{}, errors.New("a graph needs exactly one repository")
	}
	if opts.AllRefs && opts.Range != RangeAll {
		return Page{}, errors.New("all refs go with the all range only")
	}
	limit := opts.Limit
	res := fanout.Map(ctx, targets, fanout.Limit, func(ctx context.Context, t ops.Target) (repoLog, error) {
		return logRepo(ctx, t, opts)
	})
	page := Page{Range: opts.Range, Commits: []Entry{}}
	logs := make([][]Entry, 0, len(res))
	for i, r := range res {
		if r.Err != nil {
			page.Errors = append(page.Errors, RepoError{Repo: targets[i].Repo, Error: r.Err.Error()})
			continue
		}
		logs = append(logs, r.Value.entries)
		page.More = page.More || r.Value.more
	}
	page.Commits = merge(logs, limit)
	total := 0
	for _, l := range logs {
		total += len(l)
	}
	page.More = page.More || total > len(page.Commits)
	if opts.Graph {
		rows := layout(page.Commits)
		for i := range page.Commits {
			page.Commits[i].Graph = &rows[i]
		}
	}
	return page, nil
}

// merge takes up to limit entries from newest-first lists, newest first,
// keeping the order within each list.
func merge(lists [][]Entry, limit int) []Entry {
	out := []Entry{}
	next := make([]int, len(lists))
	for len(out) < limit {
		pick := -1
		for i, l := range lists {
			if next[i] < len(l) && (pick < 0 || l[next[i]].CommitTime > lists[pick][next[pick]].CommitTime) {
				pick = i
			}
		}
		if pick < 0 {
			break
		}
		out = append(out, lists[pick][next[pick]])
		next[pick]++
	}
	return out
}

type repoLog struct {
	entries []Entry
	more    bool
}

func logRepo(ctx context.Context, t ops.Target, opts LogOptions) (repoLog, error) {
	rng, limit := opts.Range, opts.Limit
	if born, err := gitx.HasCommits(ctx, t.Dir); err != nil || !born {
		return repoLog{}, err // no commits yet: an empty history
	}
	revs, err := revisions(ctx, t, rng)
	if err != nil {
		return repoLog{}, err
	}
	args := []string{"log", "-z", "--no-color", "--decorate=full", "--format=format:" + logFormat, "--max-count=" + strconv.Itoa(limit+1)}
	if opts.Graph {
		args = append(args, "--date-order")
	}
	if opts.AllRefs {
		args = append(args, "--branches", "--remotes", "--tags")
	}
	args = append(args, "--end-of-options")
	out, err := git(ctx, t.Dir, append(append(args, revs...), "--")...)
	if err != nil {
		return repoLog{}, err
	}
	commits, err := parseLog(out)
	if err != nil {
		return repoLog{}, err
	}
	var unpushed map[string]bool
	if rng != RangeIncoming {
		if unpushed, err = unpushedSet(ctx, t); err != nil {
			return repoLog{}, err
		}
	}
	l := repoLog{more: len(commits) > limit}
	for _, c := range commits[:min(len(commits), limit)] {
		l.entries = append(l.entries, Entry{Repo: t.Repo, Commit: c, Unpushed: unpushed[c.Hash]})
	}
	return l, nil
}

// revisions returns the git log revisions of rng in t.
func revisions(ctx context.Context, t ops.Target, rng Range) ([]string, error) {
	switch rng {
	case RangeAll:
		return []string{"HEAD"}, nil
	case RangeTask:
		if t.Base == "" {
			return nil, errors.New("the checkout has no base")
		}
		return []string{"HEAD", "^" + t.Base}, nil
	case RangeIncoming:
		var revs []string
		p, err := ops.PendingOf(ctx, t)
		switch {
		case errors.Is(err, ops.ErrDetached):
		case err != nil:
			return nil, err
		case p.Upstream != "" && p.Upstream != t.Base:
			revs = append(revs, p.Upstream)
		}
		if t.Base != "" {
			revs = append(revs, t.Base)
		}
		if len(revs) == 0 {
			return nil, errors.New("the checkout has no upstream and no base")
		}
		return append(revs, "^HEAD"), nil
	}
	return nil, fmt.Errorf("unknown range %q", rng)
}

// unpushedSet returns the commits ws push would send: those on HEAD that
// origin lacks. A detached HEAD counts against the base.
func unpushedSet(ctx context.Context, t ops.Target) (map[string]bool, error) {
	var exclude []string
	p, err := ops.PendingOf(ctx, t)
	switch {
	case errors.Is(err, ops.ErrDetached):
		if t.Base != "" {
			exclude = []string{"^" + t.Base}
		}
	case err != nil:
		return nil, err
	case p.Commits > 0:
		exclude = p.Exclude
	}
	if len(exclude) == 0 {
		return nil, nil
	}
	out, err := git(ctx, t.Dir, append(append([]string{"rev-list", "HEAD"}, exclude...), "--")...)
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, h := range strings.Fields(out) {
		set[h] = true
	}
	return set, nil
}

func parseLog(out string) ([]Commit, error) {
	var list []Commit
	for rec := range strings.SplitSeq(out, "\x00") {
		if rec == "" {
			continue
		}
		c, err := parseCommit(rec)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, nil
}

// parseCommit reads a logFormat record. The subject is the last field, so
// it keeps any separator inside it.
func parseCommit(rec string) (Commit, error) {
	f := strings.SplitN(rec, "\x1f", logFields)
	if len(f) != logFields {
		return Commit{}, fmt.Errorf("unexpected git log record %q", rec)
	}
	c := Commit{Hash: f[0], Parents: strings.Fields(f[1]), AuthorName: f[2], AuthorEmail: f[3], Refs: parseRefs(f[6]), Subject: f[7]}
	var err error
	if c.AuthorTime, err = strconv.ParseInt(f[4], 10, 64); err != nil {
		return Commit{}, fmt.Errorf("unexpected git log record %q: %w", rec, err)
	}
	if c.CommitTime, err = strconv.ParseInt(f[5], 10, 64); err != nil {
		return Commit{}, fmt.Errorf("unexpected git log record %q: %w", rec, err)
	}
	return c, nil
}
