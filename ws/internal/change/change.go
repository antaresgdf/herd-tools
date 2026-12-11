// Package change works with the uncommitted changes of one checkout: what
// is staged and what is not, staging, unstaging, discarding and committing.
//
// Paths are literal (--literal-pathspecs): a file named "*.go" is that file,
// never a pattern.
package change

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"herdr-tools/ws/internal/gitx"
	"herdr-tools/ws/internal/patch"
)

// File is a changed or untracked file.
type File struct {
	Path    string `json:"path"`
	OldPath string `json:"old_path,omitempty"` // the source of a staged rename
	// Index and Worktree are the staged and unstaged states as git status
	// prints them (M, T, A, D, R, C, U, ?), or "" when that side is unchanged.
	Index    string `json:"index"`
	Worktree string `json:"worktree"`
}

// Staged reports a change in the index.
func (f File) Staged() bool { return f.Index != "" && f.Index != "?" && !f.Conflict() }

// Unstaged reports a change in the worktree, untracked files included.
func (f File) Unstaged() bool { return f.Worktree != "" && !f.Conflict() }

// Conflict reports an unmerged path.
func (f File) Conflict() bool {
	return f.Index == "U" || f.Worktree == "U" || (f.Index == "A" && f.Worktree == "A") || (f.Index == "D" && f.Worktree == "D")
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	return gitx.Run(ctx, dir, append([]string{"--literal-pathspecs"}, args...)...)
}

// List returns the changed and untracked files of the checkout in dir.
func List(ctx context.Context, dir string) ([]File, error) {
	list, err := gitx.Status(ctx, dir)
	if err != nil {
		return nil, err
	}
	out := make([]File, 0, len(list))
	for _, s := range list {
		out = append(out, File{Path: s.Path, OldPath: s.OldPath, Index: state(s.Index), Worktree: state(s.Worktree)})
	}
	return out, nil
}

func state(b byte) string {
	if b == ' ' {
		return ""
	}
	return string(b)
}

// lookup returns the listed file of every path and fails on a path with no change.
func lookup(ctx context.Context, dir string, paths []string) ([]File, error) {
	if len(paths) == 0 {
		return nil, errors.New("name at least one path")
	}
	list, err := List(ctx, dir)
	if err != nil {
		return nil, err
	}
	out := make([]File, 0, len(paths))
	for _, p := range paths {
		i := slices.IndexFunc(list, func(f File) bool { return f.Path == p })
		if i < 0 {
			return nil, fmt.Errorf("%s has no changes", p)
		}
		out = append(out, list[i])
	}
	return out, nil
}

// Stage adds the changes of paths to the index, deletions included; with
// no paths, every change and untracked file.
func Stage(ctx context.Context, dir string, paths []string) error {
	_, err := git(ctx, dir, append([]string{"add", "--all", "--"}, paths...)...)
	return err
}

// Unstage takes the changes of paths out of the index and keeps them in
// the worktree; with no paths, every staged change. A staged rename is
// unstaged whole.
func Unstage(ctx context.Context, dir string, paths []string) error {
	born, err := gitx.HasCommits(ctx, dir)
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		if !born {
			// Before the first commit everything staged is new: unstaging
			// drops it from the index and keeps the file.
			_, err := git(ctx, dir, "rm", "--cached", "--quiet", "-r", "--ignore-unmatch", "--", ".")
			return err
		}
		_, err := git(ctx, dir, "reset", "--quiet")
		return err
	}
	files, err := lookup(ctx, dir, paths)
	if err != nil {
		return err
	}
	args := []string{"restore", "--staged", "--"}
	if !born {
		args = []string{"rm", "--cached", "--quiet", "--"}
	}
	for _, f := range files {
		if !f.Staged() {
			return fmt.Errorf("%s has no staged changes", f.Path)
		}
		args = append(args, f.Path)
		if f.OldPath != "" {
			args = append(args, f.OldPath)
		}
	}
	_, err = git(ctx, dir, args...)
	return err
}

// Discard drops the unstaged changes of paths: a tracked file goes back to
// its staged content, and an untracked file is deleted. Staged changes stay.
// Nothing changes when a path has no unstaged change or is in conflict.
func Discard(ctx context.Context, dir string, paths []string) error {
	files, err := lookup(ctx, dir, paths)
	if err != nil {
		return err
	}
	var tracked, untracked []string
	for _, f := range files {
		switch {
		case f.Conflict():
			return fmt.Errorf("%s is in conflict: resolve it first", f.Path)
		case !f.Unstaged():
			return fmt.Errorf("%s has no unstaged changes", f.Path)
		case f.Worktree == "?":
			untracked = append(untracked, f.Path)
		default:
			tracked = append(tracked, f.Path)
		}
	}
	if len(tracked) > 0 {
		if _, err := git(ctx, dir, append([]string{"restore", "--worktree", "--"}, tracked...)...); err != nil {
			return err
		}
	}
	for _, p := range untracked {
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(p))); err != nil {
			return fmt.Errorf("delete %s: %w", p, err)
		}
	}
	return nil
}

// Commit commits the staged changes with message and returns the new commit.
func Commit(ctx context.Context, dir, message string) (string, error) {
	if strings.TrimSpace(message) == "" {
		return "", errors.New("the commit message is empty")
	}
	list, err := List(ctx, dir)
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(list, File.Conflict) {
		return "", errors.New("some files are in conflict: resolve them first")
	}
	if !slices.ContainsFunc(list, File.Staged) {
		return "", errors.New("nothing is staged")
	}
	// From stdin: an argument has the system's size limit, a message has none.
	if _, err := gitx.RunInput(ctx, dir, message, "commit", "--quiet", "--file=-"); err != nil {
		return "", err
	}
	return gitx.Run(ctx, dir, "rev-parse", "HEAD")
}

// Diff reads the change of path: staged (index against HEAD) or unstaged
// (worktree against the index; an untracked file as added whole). It uses
// plumbing, which no diff setting of the person changes.
func Diff(ctx context.Context, dir, path string, staged bool) (patch.Patch, error) {
	files, err := lookup(ctx, dir, []string{path})
	if err != nil {
		return patch.Patch{}, err
	}
	f := files[0]
	if staged && !f.Staged() || !staged && !f.Unstaged() {
		side := "unstaged"
		if staged {
			side = "staged"
		}
		return patch.Patch{}, fmt.Errorf("%s has no %s changes", path, side)
	}
	if f.Worktree == "?" {
		return patch.NewFile(filepath.Join(dir, filepath.FromSlash(path)))
	}
	args := []string{"--no-optional-locks", "--literal-pathspecs", "diff-files", "-p", "--no-color", "--"}
	if staged {
		head, err := gitx.HeadOrEmptyTree(ctx, dir)
		if err != nil {
			return patch.Patch{}, err
		}
		args = []string{"--no-optional-locks", "--literal-pathspecs", "diff-index", "-p", "-M", "--cached", "--no-color", head, "--"}
		if f.OldPath != "" {
			args = append(args, f.OldPath)
		}
	}
	return patch.Git(ctx, dir, append(args, path)...)
}
