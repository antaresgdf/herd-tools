// Package refs lists and changes the branches and tags of one repository.
package refs

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"herdr-tools/ws/internal/gitx"
)

// Branch is a local or remote-tracking branch.
type Branch struct {
	Name     string `json:"name"` // master, or origin/master for a remote branch
	Remote   bool   `json:"remote,omitempty"`
	Current  bool   `json:"current,omitempty"`  // checked out here
	Worktree string `json:"worktree,omitempty"` // another worktree that has it checked out
	Upstream string `json:"upstream,omitempty"`
	Gone     bool   `json:"gone,omitempty"` // the upstream was deleted on the remote
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
	Commit   string `json:"commit"`
	Time     int64  `json:"time"` // commit time, unix seconds
	Subject  string `json:"subject"`
	Unborn   bool   `json:"unborn,omitempty"` // checked out here and has no commits yet
}

const branchFormat = "%(refname)%00%(symref)%00%(HEAD)%00%(worktreepath)%00%(upstream:short)%00%(upstream:track,nobracket)%00%(objectname)%00%(committerdate:unix)%00%(contents:subject)"

// Branches lists the local branches, then the remote-tracking ones, each
// newest first. A remote's HEAD is left out.
func Branches(ctx context.Context, dir string) ([]Branch, error) {
	out, err := gitx.Run(ctx, dir, "for-each-ref", "--sort=-committerdate", "--format="+branchFormat, "refs/heads", "refs/remotes")
	if err != nil {
		return nil, err
	}
	var local, remote []Branch
	for line := range strings.SplitSeq(out, "\n") {
		if line == "" {
			continue
		}
		f := strings.Split(line, "\x00")
		if len(f) != 9 {
			return nil, fmt.Errorf("unexpected for-each-ref line %q", line)
		}
		if f[1] != "" {
			continue // a symbolic ref such as origin/HEAD
		}
		b := Branch{Upstream: f[4], Commit: f[6], Subject: f[8], Current: f[2] == "*"}
		if b.Time, err = strconv.ParseInt(f[7], 10, 64); err != nil {
			return nil, fmt.Errorf("unexpected for-each-ref line %q: %w", line, err)
		}
		if !b.Current {
			b.Worktree = f[3]
		}
		if b.Ahead, b.Behind, b.Gone, err = parseTrack(f[5]); err != nil {
			return nil, err
		}
		if name, ok := strings.CutPrefix(f[0], "refs/heads/"); ok {
			b.Name = name
			local = append(local, b)
		} else {
			b.Name, b.Remote = strings.TrimPrefix(f[0], "refs/remotes/"), true
			remote = append(remote, b)
		}
	}
	// git lists no ref for a branch before its first commit.
	head, ok, err := gitx.CurrentBranch(ctx, dir)
	if err != nil {
		return nil, err
	}
	if born, err := gitx.HasCommits(ctx, dir); err != nil {
		return nil, err
	} else if ok && !born {
		local = append([]Branch{{Name: head, Current: true, Unborn: true}}, local...)
	}
	return append(append([]Branch{}, local...), remote...), nil
}

// parseTrack reads %(upstream:track,nobracket): "ahead 1, behind 2", "gone" or "".
func parseTrack(s string) (ahead, behind int, gone bool, err error) {
	if s == "gone" {
		return 0, 0, true, nil
	}
	for part := range strings.SplitSeq(s, ", ") {
		if part == "" {
			continue
		}
		word, n, ok := strings.Cut(part, " ")
		v, convErr := strconv.Atoi(n)
		switch {
		case !ok || convErr != nil:
			return 0, 0, false, fmt.Errorf("unexpected upstream track %q", s)
		case word == "ahead":
			ahead = v
		case word == "behind":
			behind = v
		default:
			return 0, 0, false, fmt.Errorf("unexpected upstream track %q", s)
		}
	}
	return ahead, behind, false, nil
}

func exists(ctx context.Context, dir, ref string) (bool, error) {
	_, ok, err := gitx.Commit(ctx, dir, ref)
	return ok, err
}

// Switch checks out branch in the checkout in dir. branch is a local
// branch, or a remote-tracking one such as origin/feature: then a local
// branch of the same name is made to track it. A checkout with changes to
// tracked files is refused, so nothing is carried over or lost.
func Switch(ctx context.Context, dir, branch string) (string, error) {
	changed, _, err := gitx.Changes(ctx, dir)
	if err != nil {
		return "", err
	}
	if changed > 0 {
		return "", fmt.Errorf("%d tracked file(s) have changes: commit or discard them first", changed)
	}
	if _, err := gitx.Run(ctx, dir, "check-ref-format", "--branch", branch); err != nil {
		return "", fmt.Errorf("%q is not a branch name", branch)
	}
	local, err := exists(ctx, dir, "refs/heads/"+branch)
	if err != nil {
		return "", err
	}
	if local {
		_, err := gitx.Run(ctx, dir, "switch", "--quiet", "--end-of-options", branch)
		return branch, err
	}
	remote, err := exists(ctx, dir, "refs/remotes/"+branch)
	if err != nil {
		return "", err
	}
	_, name, ok := strings.Cut(branch, "/")
	if !remote || !ok {
		return "", fmt.Errorf("no branch %q", branch)
	}
	if taken, err := exists(ctx, dir, "refs/heads/"+name); err != nil {
		return "", err
	} else if taken {
		return "", fmt.Errorf("a local branch %q exists already: switch to it", name)
	}
	_, err = gitx.Run(ctx, dir, "switch", "--quiet", "--create", name, "--track", "--end-of-options", "refs/remotes/"+branch)
	return name, err
}

// Tag is a tag of the repository.
type Tag struct {
	Name      string `json:"name"`
	Commit    string `json:"commit"` // the tagged commit
	Annotated bool   `json:"annotated,omitempty"`
	Time      int64  `json:"time"`    // tag time, or commit time for a lightweight tag
	Subject   string `json:"subject"` // the tag's message, or the commit's for a lightweight tag
}

const tagFormat = "%(refname:strip=2)%00%(objecttype)%00%(*objectname)%00%(objectname)%00%(creatordate:unix)%00%(contents:subject)"

// Tags lists the tags, newest first.
func Tags(ctx context.Context, dir string) ([]Tag, error) {
	out, err := gitx.Run(ctx, dir, "for-each-ref", "--sort=-creatordate", "--format="+tagFormat, "refs/tags")
	if err != nil {
		return nil, err
	}
	list := []Tag{}
	for line := range strings.SplitSeq(out, "\n") {
		if line == "" {
			continue
		}
		f := strings.Split(line, "\x00")
		if len(f) != 6 {
			return nil, fmt.Errorf("unexpected for-each-ref line %q", line)
		}
		t := Tag{Name: f[0], Annotated: f[1] == "tag", Commit: f[3], Subject: f[5]}
		if t.Annotated {
			t.Commit = f[2]
		}
		if t.Time, err = strconv.ParseInt(f[4], 10, 64); err != nil {
			return nil, fmt.Errorf("unexpected for-each-ref line %q: %w", line, err)
		}
		list = append(list, t)
	}
	return list, nil
}

func checkTag(ctx context.Context, dir, name string) error {
	if strings.HasPrefix(name, "-") {
		return fmt.Errorf("%q is not a tag name", name)
	}
	if _, err := gitx.Run(ctx, dir, "check-ref-format", "refs/tags/"+name); err != nil {
		return fmt.Errorf("%q is not a tag name", name)
	}
	return nil
}

// CreateTag makes an annotated tag name on the commit rev, with message.
// Annotated tags keep who tagged and when, so they suit releases.
func CreateTag(ctx context.Context, dir, name, rev, message string) error {
	if err := checkTag(ctx, dir, name); err != nil {
		return err
	}
	if strings.TrimSpace(message) == "" {
		return errors.New("an annotated tag needs a message")
	}
	hash, ok, err := gitx.Commit(ctx, dir, rev)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%q is not a commit", rev)
	}
	// From stdin: an argument has the system's size limit, a message has none.
	_, err = gitx.RunInput(ctx, dir, message, "tag", "--annotate", "--file=-", "--end-of-options", name, hash)
	return err
}

// PushTag sends tag name to origin; nothing else is pushed.
func PushTag(ctx context.Context, dir, name string) error {
	if err := checkTag(ctx, dir, name); err != nil {
		return err
	}
	_, err := gitx.Run(ctx, dir, "push", "--quiet", "origin", "refs/tags/"+name+":refs/tags/"+name)
	return err
}

// DeleteTag deletes tag name here and, with remote, on origin first: when
// origin refuses, the local tag stays, so a retry finds it.
func DeleteTag(ctx context.Context, dir, name string, remote bool) error {
	if err := checkTag(ctx, dir, name); err != nil {
		return err
	}
	if ok, err := exists(ctx, dir, "refs/tags/"+name); err != nil {
		return err
	} else if !ok {
		return fmt.Errorf("no tag %q", name)
	}
	if remote {
		if _, err := gitx.Run(ctx, dir, "push", "--quiet", "origin", "--delete", "refs/tags/"+name); err != nil {
			return err
		}
	}
	_, err := gitx.Run(ctx, dir, "update-ref", "-d", "refs/tags/"+name)
	return err
}
