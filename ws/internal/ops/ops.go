// Package ops runs git operations over every repository of a project or a task.
package ops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"

	"herdr-tools/ws/internal/fanout"
	"herdr-tools/ws/internal/gitx"
)

// Target is one checkout to operate on.
type Target struct {
	Repo string
	Dir  string
	// Base is the branch the checkout's work starts from, such as
	// origin/master. Commits beyond it count as unpushed when the branch has
	// no upstream.
	Base string
	// BaseError says why the checkout has no base, such as origin/HEAD not
	// being set; ws status shows it.
	BaseError string
}

// Outcome is the result of an operation on one target.
type Outcome struct {
	Repo    string
	Message string // what was done or why it was skipped
	Skipped bool
	Output  []byte // program output, for Exec
	Err     error
}

// ErrDetached is returned by PendingOf when the checkout has no branch.
var ErrDetached = errors.New("HEAD is detached")

// Pending describes commits on HEAD that origin has not got yet.
type Pending struct {
	Branch   string
	Upstream string // "" when the branch has no upstream, or its remote branch is gone
	// Exclude are git rev-list arguments that leave out what origin has:
	// the upstream, else every branch of origin. Empty when nothing is pending.
	Exclude []string
	Commits int
	Unborn  bool // the branch has no commits yet
	Local   bool // the repository has no origin to push to
}

// PendingOf reports what HEAD of t has that its upstream, or else any branch
// of origin, lacks: what ws push sends.
func PendingOf(ctx context.Context, t Target) (Pending, error) {
	branch, ok, err := gitx.CurrentBranch(ctx, t.Dir)
	if err != nil {
		return Pending{}, err
	}
	if !ok {
		return Pending{}, ErrDetached
	}
	p := Pending{Branch: branch}
	born, err := gitx.HasCommits(ctx, t.Dir)
	if err != nil {
		return Pending{}, err
	}
	url, err := gitx.OriginURL(ctx, t.Dir)
	if err != nil {
		return Pending{}, err
	}
	p.Unborn, p.Local = !born, url == ""
	if p.Unborn || p.Local {
		return p, nil
	}
	up, err := gitx.Upstream(ctx, t.Dir, branch)
	if err != nil {
		return Pending{}, err
	}
	p.Exclude = []string{"--not", "--remotes=origin"}
	if up != "" {
		_, exists, err := gitx.Commit(ctx, t.Dir, up)
		if err != nil {
			return Pending{}, err
		}
		if exists {
			p.Upstream, p.Exclude = up, []string{"^" + up}
		}
	}
	out, err := gitx.Run(ctx, t.Dir, append(append([]string{"rev-list", "--count", "HEAD"}, p.Exclude...), "--")...)
	if err != nil {
		return Pending{}, err
	}
	if p.Commits, err = strconv.Atoi(out); err != nil {
		return Pending{}, fmt.Errorf("unexpected rev-list output %q: %w", out, err)
	}
	return p, nil
}

// RepoStatus is the state of one checkout.
type RepoStatus struct {
	Repo       string `json:"repo"`
	Path       string `json:"path"`
	Branch     string `json:"branch,omitempty"`
	Detached   bool   `json:"detached,omitempty"`
	Upstream   string `json:"upstream,omitempty"`
	Ahead      int    `json:"ahead"`
	Behind     int    `json:"behind"`
	Base       string `json:"base"`
	BaseAhead  int    `json:"base_ahead"`
	BaseBehind int    `json:"base_behind"`
	Unpushed   int    `json:"unpushed"`
	Changed    int    `json:"changed"`
	Untracked  int    `json:"untracked"`
	Unborn     bool   `json:"unborn,omitempty"` // no commits yet
	Local      bool   `json:"local,omitempty"`  // no origin
	BaseError  string `json:"base_error,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Clean reports whether the checkout has no changes and nothing to push.
func (s RepoStatus) Clean() bool {
	return s.Error == "" && s.Changed == 0 && s.Untracked == 0 && s.Unpushed == 0
}

// Status reads every target. A target that cannot be read gets Error.
func Status(ctx context.Context, targets []Target) []RepoStatus {
	res := fanout.Map(ctx, targets, fanout.Limit, status)
	out := make([]RepoStatus, len(targets))
	for i, r := range res {
		out[i] = r.Value
		if r.Err != nil {
			out[i].Error = r.Err.Error()
		}
	}
	return out
}

func status(ctx context.Context, t Target) (RepoStatus, error) {
	s := RepoStatus{Repo: t.Repo, Path: t.Dir, Base: t.Base, BaseError: t.BaseError}
	var err error
	if s.Changed, s.Untracked, err = gitx.Changes(ctx, t.Dir); err != nil {
		return s, err
	}
	branch, ok, err := gitx.CurrentBranch(ctx, t.Dir)
	if err != nil {
		return s, err
	}
	s.Branch, s.Detached = branch, !ok
	born, err := gitx.HasCommits(ctx, t.Dir)
	if err != nil {
		return s, err
	}
	if !born {
		s.Unborn = true
		return s, nil
	}
	if t.Base != "" {
		if s.BaseAhead, s.BaseBehind, err = gitx.AheadBehind(ctx, t.Dir, t.Base, "HEAD"); err != nil {
			return s, err
		}
	}
	if s.Detached {
		return s, nil
	}
	p, err := PendingOf(ctx, t)
	if err != nil {
		return s, err
	}
	s.Upstream, s.Unpushed, s.Local = p.Upstream, p.Commits, p.Local
	if p.Upstream != "" {
		if s.Ahead, s.Behind, err = gitx.AheadBehind(ctx, t.Dir, p.Upstream, "HEAD"); err != nil {
			return s, err
		}
	}
	return s, nil
}

// Fetch fetches origin in every target that has one.
func Fetch(ctx context.Context, targets []Target) []Outcome {
	return each(ctx, targets, func(ctx context.Context, t Target) (Outcome, error) {
		url, err := gitx.OriginURL(ctx, t.Dir)
		if err != nil {
			return Outcome{}, err
		}
		if url == "" {
			return Outcome{Skipped: true, Message: "no origin"}, nil
		}
		if _, err := gitx.Run(ctx, t.Dir, "fetch", "--quiet", "origin"); err != nil {
			return Outcome{}, err
		}
		return Outcome{Message: "fetched"}, nil
	})
}

// Pull fast-forwards every target that has an upstream.
func Pull(ctx context.Context, targets []Target) []Outcome {
	return each(ctx, targets, func(ctx context.Context, t Target) (Outcome, error) {
		p, err := PendingOf(ctx, t)
		if err != nil {
			return Outcome{}, err
		}
		if p.Upstream == "" {
			return Outcome{Skipped: true, Message: "no upstream"}, nil
		}
		if _, err := gitx.Run(ctx, t.Dir, "pull", "--quiet", "--ff-only"); err != nil {
			return Outcome{}, err
		}
		return Outcome{Message: "pulled " + p.Upstream}, nil
	})
}

// PushOptions tunes Push.
type PushOptions struct {
	DryRun bool
}

// Push pushes every target whose branch has commits no remote has. A branch
// without an upstream is pushed to origin under its own name and tracks it.
func Push(ctx context.Context, targets []Target, opts PushOptions) []Outcome {
	return each(ctx, targets, func(ctx context.Context, t Target) (Outcome, error) {
		p, err := PendingOf(ctx, t)
		if err != nil {
			return Outcome{}, err
		}
		switch {
		case p.Local:
			return Outcome{Skipped: true, Message: "no origin"}, nil
		case p.Unborn:
			return Outcome{Skipped: true, Message: "no commits yet"}, nil
		case p.Commits == 0:
			return Outcome{Skipped: true, Message: "nothing to push"}, nil
		}
		args := []string{"push", "--quiet"}
		if opts.DryRun {
			args = append(args, "--dry-run")
		}
		if p.Upstream == "" {
			args = append(args, "--set-upstream", "origin", p.Branch)
		}
		// Once an empty origin has a branch, tasks take their base from
		// origin/HEAD, which a push does not set: ask origin for it.
		filled, err := gitx.OriginHasBranches(ctx, t.Dir)
		if err != nil {
			return Outcome{}, err
		}
		if _, err := gitx.Run(ctx, t.Dir, args...); err != nil {
			return Outcome{}, err
		}
		verb := "pushed"
		if opts.DryRun {
			verb = "would push"
		}
		msg := fmt.Sprintf("%s %d commit(s) of %s", verb, p.Commits, p.Branch)
		if !filled && !opts.DryRun {
			if _, err := gitx.Run(ctx, t.Dir, "remote", "set-head", "origin", "--auto"); err != nil {
				msg += "; origin has no default branch yet, so new tasks have no base: push it"
			}
		}
		return Outcome{Message: msg}, nil
	})
}

// Exec runs argv in every target and keeps its combined output.
func Exec(ctx context.Context, targets []Target, argv []string) []Outcome {
	return each(ctx, targets, func(ctx context.Context, t Target) (Outcome, error) {
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
		cmd.Dir = t.Dir
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		if err := cmd.Run(); err != nil {
			return Outcome{Output: out.Bytes()}, fmt.Errorf("%s: %w", argv[0], err)
		}
		return Outcome{Output: out.Bytes()}, nil
	})
}

func each(ctx context.Context, targets []Target, fn func(context.Context, Target) (Outcome, error)) []Outcome {
	res := fanout.Map(ctx, targets, fanout.Limit, fn)
	out := make([]Outcome, len(targets))
	for i, r := range res {
		out[i] = r.Value
		out[i].Repo = targets[i].Repo
		out[i].Err = r.Err
	}
	return out
}
