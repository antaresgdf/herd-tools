package history

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/patch"
)

// File is a file a commit changes, compared with the commit's first parent.
type File struct {
	Path    string `json:"path"`
	OldPath string `json:"old_path,omitempty"` // the path before a rename
	Status  string `json:"status"`             // A, D, M, R, T or U, as git diff --name-status prints
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
	Binary  bool   `json:"binary,omitempty"` // Added and Deleted are 0
}

// Detail is a commit with its message and files.
type Detail struct {
	Repo string `json:"repo"`
	Commit
	Message string `json:"message"`
	// Parent is the commit Files compare with: the first parent, so a
	// merge shows what it brought into the branch. "" for a root commit.
	Parent string `json:"parent,omitempty"`
	Files  []File `json:"files"`
}

// Show reads the commit rev of the checkout in dir.
func Show(ctx context.Context, repo, dir, rev string) (Detail, error) {
	hash, err := resolve(ctx, dir, rev)
	if err != nil {
		return Detail{}, err
	}
	// One commit: NUL parts the listed fields, whose subject is last, from the message.
	out, err := git(ctx, dir, "log", "--no-color", "--no-walk", "--decorate=full", "--format=format:"+logFormat+"%x00%B", "--end-of-options", hash, "--")
	if err != nil {
		return Detail{}, err
	}
	rec, message, _ := strings.Cut(out, "\x00")
	c, err := parseCommit(rec)
	if err != nil {
		return Detail{}, err
	}
	d := Detail{Repo: repo, Commit: c, Message: strings.TrimRight(message, "\n")}
	if len(c.Parents) > 0 {
		d.Parent = c.Parents[0]
	}
	if d.Files, err = files(ctx, dir, d.Parent, hash); err != nil {
		return Detail{}, err
	}
	return d, nil
}

func resolve(ctx context.Context, dir, rev string) (string, error) {
	hash, ok, err := gitx.Commit(ctx, dir, rev)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("%q is not a commit", rev)
	}
	return hash, nil
}

// treeArgs are the diff-tree arguments that compare hash with parent, or
// with nothing for a root commit.
func treeArgs(parent, hash string) []string {
	if parent == "" {
		return []string{"--root", hash}
	}
	return []string{parent, hash}
}

// files lists what hash changes against parent, with renames detected.
func files(ctx context.Context, dir, parent, hash string) ([]File, error) {
	args := []string{"diff-tree", "-r", "-M", "--no-commit-id", "--raw", "--numstat", "-z"}
	out, err := git(ctx, dir, append(args, treeArgs(parent, hash)...)...)
	if err != nil {
		return nil, err
	}
	return parseFiles(out)
}

// parseFiles reads diff-tree --raw --numstat -z: every raw record, then
// every numstat record, in the same order.
//
//	raw:     :<mode> <mode> <oid> <oid> <status>\0<path>\0 (renames: <old>\0<new>\0)
//	numstat: <added>\t<deleted>\t<path>\0 (renames: <added>\t<deleted>\t\0<old>\0<new>\0)
//
// Binary files have "-" for both counts.
func parseFiles(out string) ([]File, error) {
	tok := strings.Split(out, "\x00")
	i := 0
	take := func() (string, error) {
		if i >= len(tok) {
			return "", fmt.Errorf("truncated diff-tree output %q", out)
		}
		i++
		return tok[i-1], nil
	}
	list := []File{}
	for i < len(tok) && strings.HasPrefix(tok[i], ":") {
		head, _ := take()
		fields := strings.Fields(head)
		if len(fields) != 5 || fields[4] == "" {
			return nil, fmt.Errorf("unexpected diff-tree record %q", head)
		}
		f := File{Status: fields[4][:1]}
		path, err := take()
		if err != nil {
			return nil, err
		}
		if f.Status == "R" || f.Status == "C" {
			f.OldPath = path
			if path, err = take(); err != nil {
				return nil, err
			}
		}
		f.Path = path
		list = append(list, f)
	}
	for k := range list {
		head, err := take()
		if err != nil {
			return nil, err
		}
		counts := strings.SplitN(head, "\t", 3)
		if len(counts) != 3 {
			return nil, fmt.Errorf("unexpected numstat record %q", head)
		}
		path := counts[2]
		if path == "" { // a rename: the paths follow
			if _, err := take(); err != nil {
				return nil, err
			}
			if path, err = take(); err != nil {
				return nil, err
			}
		}
		f := &list[k]
		if path != f.Path {
			return nil, fmt.Errorf("numstat record %q does not match %q", head, f.Path)
		}
		if counts[0] == "-" && counts[1] == "-" {
			f.Binary = true
			continue
		}
		if f.Added, err = strconv.Atoi(counts[0]); err != nil {
			return nil, fmt.Errorf("unexpected numstat record %q: %w", head, err)
		}
		if f.Deleted, err = strconv.Atoi(counts[1]); err != nil {
			return nil, fmt.Errorf("unexpected numstat record %q: %w", head, err)
		}
	}
	for _, rest := range tok[i:] {
		if rest != "" {
			return nil, fmt.Errorf("unexpected diff-tree record %q", rest)
		}
	}
	return list, nil
}

// FileDiff is the change of one file in a commit.
type FileDiff struct {
	Repo   string `json:"repo"`
	Commit string `json:"commit"`
	File   File   `json:"file"`
	patch.Patch
}

// Diff reads the change of path, a file that commit rev changes, against the commit's first parent.
func Diff(ctx context.Context, repo, dir, rev, path string) (FileDiff, error) {
	hash, err := resolve(ctx, dir, rev)
	if err != nil {
		return FileDiff{}, err
	}
	parents, err := git(ctx, dir, "rev-parse", hash+"^@")
	if err != nil {
		return FileDiff{}, err
	}
	parent, _, _ := strings.Cut(parents, "\n")
	list, err := files(ctx, dir, parent, hash)
	if err != nil {
		return FileDiff{}, err
	}
	d := FileDiff{Repo: repo, Commit: hash, Patch: patch.Patch{Lines: []string{}}}
	found := false
	for _, f := range list {
		if f.Path == path {
			d.File, found = f, true
			break
		}
	}
	if !found {
		return FileDiff{}, fmt.Errorf("commit %.12s does not change %q", hash, path)
	}
	if d.File.Binary {
		d.Binary = true
		return d, nil
	}
	args := []string{"diff-tree", "-p", "-M", "--no-commit-id", "--no-color", "--no-ext-diff", "--no-textconv"}
	args = append(append(args, treeArgs(parent, hash)...), "--")
	if d.File.OldPath != "" {
		args = append(args, d.File.OldPath) // both paths, so the rename is found
	}
	args = append(args, d.File.Path)
	if d.Patch, err = patch.Git(ctx, dir, append(append([]string{}, read...), args...)...); err != nil {
		return FileDiff{}, err
	}
	return d, nil
}
