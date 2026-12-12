// Package gitx runs git and parses the plumbing output ws relies on.
package gitx

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"herdr-tools/ws/internal/gitssh"
)

// Error is a git invocation that failed.
type Error struct {
	Dir      string
	Args     []string
	ExitCode int // -1 when git did not exit normally
	Stderr   string
	Err      error
}

func (e *Error) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" {
		msg = e.Err.Error()
	}
	return fmt.Sprintf("git %s (in %s): %s", strings.Join(e.Args, " "), e.Dir, msg)
}

func (e *Error) Unwrap() error { return e.Err }

// exitCode reports whether err is a git Error that exited with code.
func exitCode(err error, code int) bool {
	var ge *Error
	return errors.As(err, &ge) && ge.ExitCode == code
}

// Run runs git in dir and returns stdout without its trailing newlines.
// Git never prompts for credentials: a missing one fails the call.
func Run(ctx context.Context, dir string, args ...string) (string, error) {
	return RunInput(ctx, dir, "", args...)
}

// RunInput is Run with input on git's stdin: for data of any size, which an
// argument could not carry.
func RunInput(ctx context.Context, dir, input string, args ...string) (string, error) {
	cmd := command(ctx, dir, args)
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", runError(dir, args, stderr.String(), err)
	}
	return strings.TrimRight(stdout.String(), "\n"), nil
}

// Lines runs git in dir and calls fn with every line of its stdout, without
// the newline. A line longer than maxLine bytes is cut to at most maxLine
// bytes on a character boundary, and fn gets cut=true. When fn returns false,
// git is stopped and Lines returns nil, so a large output is never read whole.
func Lines(ctx context.Context, dir string, maxLine int, fn func(line string, cut bool) bool, args ...string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := command(ctx, dir, args)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	if err := cmd.Start(); err != nil {
		return runError(dir, args, "", err)
	}
	stopped, readErr := readLines(bufio.NewReader(stdout), maxLine, fn)
	if stopped {
		cancel()
		_ = cmd.Wait() // killed on purpose
		return nil
	}
	if err := cmd.Wait(); err != nil {
		return runError(dir, args, stderr.String(), err)
	}
	if readErr != nil {
		return fmt.Errorf("git %s: read output: %w", strings.Join(args, " "), readErr)
	}
	return nil
}

func readLines(r *bufio.Reader, maxLine int, fn func(line string, cut bool) bool) (stopped bool, err error) {
	var line []byte
	cut := false
	for {
		chunk, err := r.ReadSlice('\n')
		if err == nil {
			chunk = chunk[:len(chunk)-1]
		}
		if room := maxLine - len(line); len(chunk) > room {
			line, cut = append(line, chunk[:room]...), true
		} else {
			line = append(line, chunk...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err == nil || len(line) > 0 || cut {
			text := line
			if cut {
				text = trimPartialRune(text)
			}
			if !fn(string(text), cut) {
				return true, nil
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return false, nil
			}
			return false, err
		}
		line, cut = line[:0], false
	}
}

// trimPartialRune drops a UTF-8 character cut off at the end of b.
func trimPartialRune(b []byte) []byte {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				return b[:i]
			}
			break
		}
	}
	return b
}

func command(ctx context.Context, dir string, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "LC_ALL=C", "GIT_TERMINAL_PROMPT=0"), gitssh.Env()...)
	return cmd
}

func runError(dir string, args []string, stderr string, err error) *Error {
	ge := &Error{Dir: dir, Args: args, ExitCode: -1, Stderr: stderr, Err: err}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		ge.ExitCode = ee.ExitCode()
	}
	return ge
}

// CommonDir returns the absolute git directory shared by all worktrees of dir's repository.
func CommonDir(ctx context.Context, dir string) (string, error) {
	return Run(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
}

// RepoCommonDir is CommonDir that reports ok=false when dir is not inside a git checkout.
func RepoCommonDir(ctx context.Context, dir string) (path string, ok bool, err error) {
	path, err = CommonDir(ctx, dir)
	if exitCode(err, 128) && strings.Contains(err.Error(), "not a git repository") {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return path, true, nil
}

// TopLevel returns the root of the worktree that contains dir.
func TopLevel(ctx context.Context, dir string) (string, error) {
	return Run(ctx, dir, "rev-parse", "--show-toplevel")
}

// CurrentBranch returns the short name of the checked-out branch; ok is false on a detached HEAD.
func CurrentBranch(ctx context.Context, dir string) (branch string, ok bool, err error) {
	out, err := Run(ctx, dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if exitCode(err, 1) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return out, true, nil
}

// Commit resolves ref to a commit id; ok is false when ref does not name a commit.
func Commit(ctx context.Context, dir, ref string) (id string, ok bool, err error) {
	out, err := Run(ctx, dir, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	if exitCode(err, 1) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return out, true, nil
}

// DefaultBase returns the branch new work in dir's repository starts from:
// origin's default branch as a remote-tracking name, such as origin/master.
// A repository whose origin has no branches (no origin, or an empty one) has
// only local history: its base is the branch checked out in dir, such as main.
func DefaultBase(ctx context.Context, dir string) (string, error) {
	out, err := Run(ctx, dir, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
	if err == nil || !exitCode(err, 1) {
		return out, err
	}
	remote, err := OriginHasBranches(ctx, dir)
	if err != nil {
		return "", err
	}
	if remote {
		return "", fmt.Errorf("origin/HEAD is not set in %s: run git -C %s remote set-head origin --auto", dir, dir)
	}
	branch, ok, err := CurrentBranch(ctx, dir)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("origin has no branches and HEAD is detached in %s: check out the main branch", dir)
	}
	return branch, nil
}

// HasCommits reports whether HEAD of dir names a commit; it does not in a
// repository before its first commit.
func HasCommits(ctx context.Context, dir string) (bool, error) {
	_, ok, err := Commit(ctx, dir, "HEAD")
	return ok, err
}

// EmptyTree returns the id of the empty tree in dir's object format.
func EmptyTree(ctx context.Context, dir string) (string, error) {
	return Run(ctx, dir, "hash-object", "-t", "tree", os.DevNull)
}

// HeadOrEmptyTree returns HEAD, or the empty tree before the first commit:
// what the index is compared with.
func HeadOrEmptyTree(ctx context.Context, dir string) (string, error) {
	ok, err := HasCommits(ctx, dir)
	if err != nil || ok {
		return "HEAD", err
	}
	return EmptyTree(ctx, dir)
}

// FirstCommitMessage is the message of the empty first commit ws makes.
const FirstCommitMessage = "Initial commit"

// FirstCommit makes an empty commit the first commit of the branch HEAD of
// dir names, which must have none. The index and the worktree stay as they
// are: staged files stay staged.
func FirstCommit(ctx context.Context, dir string) (string, error) {
	ref, err := Run(ctx, dir, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return "", fmt.Errorf("HEAD of %s names no branch: %w", dir, err)
	}
	tree, err := EmptyTree(ctx, dir)
	if err != nil {
		return "", err
	}
	id, err := Run(ctx, dir, "commit-tree", "-m", FirstCommitMessage, tree)
	if err != nil {
		return "", err
	}
	// The empty old value makes git refuse a branch that has a commit already.
	if _, err := Run(ctx, dir, "update-ref", "-m", "ws: first commit", ref, id, ""); err != nil {
		return "", err
	}
	return id, nil
}

// Init makes dir a new git repository on the branch init.defaultBranch names.
func Init(ctx context.Context, dir string) error {
	_, err := Run(ctx, dir, "init", "--quiet")
	return err
}

// MissingExcludes returns the patterns that $GIT_COMMON_DIR/info/exclude of
// dir's repository lacks. That file applies to every worktree.
func MissingExcludes(ctx context.Context, dir string, patterns []string) ([]string, error) {
	_, data, err := readExclude(ctx, dir)
	if err != nil {
		return nil, err
	}
	return missingLines(data, patterns), nil
}

// Exclude adds the patterns $GIT_COMMON_DIR/info/exclude of dir's repository
// lacks.
func Exclude(ctx context.Context, dir string, patterns []string) error {
	path, data, err := readExclude(ctx, dir)
	if err != nil {
		return err
	}
	missing := missingLines(data, patterns)
	if len(missing) == 0 {
		return nil
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(data, '\n')
	}
	data = append(data, "# ws\n"+strings.Join(missing, "\n")+"\n"...)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func readExclude(ctx context.Context, dir string) (string, []byte, error) {
	common, err := CommonDir(ctx, dir)
	if err != nil {
		return "", nil, err
	}
	path := filepath.Join(common, "info", "exclude")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", nil, fmt.Errorf("read %s: %w", path, err)
	}
	return path, data, nil
}

func missingLines(data []byte, patterns []string) []string {
	have := map[string]bool{}
	for line := range strings.SplitSeq(string(data), "\n") {
		have[strings.TrimSpace(line)] = true
	}
	var missing []string
	for _, p := range patterns {
		if !have[p] {
			missing = append(missing, p)
		}
	}
	return missing
}

// IgnoredFiles lists the files of dir's worktree that git ignores, as paths
// relative to dir. An ignored folder, such as node_modules/, counts as one
// entry ending in a slash and is not walked.
func IgnoredFiles(ctx context.Context, dir string) ([]string, error) {
	out, err := Run(ctx, dir, "--no-optional-locks", "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return nil, err
	}
	list := []string{}
	for f := range strings.SplitSeq(out, "\x00") {
		if f != "" {
			list = append(list, f)
		}
	}
	return list, nil
}

// Upstream returns the short upstream name of branch, or "" when it has none.
func Upstream(ctx context.Context, dir, branch string) (string, error) {
	return Run(ctx, dir, "for-each-ref", "--format=%(upstream:short)", "refs/heads/"+branch)
}

// AheadBehind counts commits on head that base lacks (ahead) and on base that head lacks (behind).
func AheadBehind(ctx context.Context, dir, base, head string) (ahead, behind int, err error) {
	out, err := Run(ctx, dir, "rev-list", "--left-right", "--count", base+"..."+head)
	if err != nil {
		return 0, 0, err
	}
	return parseLeftRight(out)
}

func parseLeftRight(out string) (ahead, behind int, err error) {
	left, right, ok := strings.Cut(out, "\t")
	if !ok {
		return 0, 0, fmt.Errorf("unexpected rev-list output %q", out)
	}
	if behind, err = strconv.Atoi(left); err != nil {
		return 0, 0, fmt.Errorf("unexpected rev-list output %q: %w", out, err)
	}
	if ahead, err = strconv.Atoi(right); err != nil {
		return 0, 0, fmt.Errorf("unexpected rev-list output %q: %w", out, err)
	}
	return ahead, behind, nil
}

// OriginURL returns the URL of the origin remote, or "" when there is none.
func OriginURL(ctx context.Context, dir string) (string, error) {
	out, err := Run(ctx, dir, "config", "--get", "remote.origin.url")
	if exitCode(err, 1) {
		return "", nil
	}
	return out, err
}

// OriginHasBranches reports whether dir's repository has a remote-tracking
// branch of origin: false before origin is fetched or while it is empty.
func OriginHasBranches(ctx context.Context, dir string) (bool, error) {
	out, err := Run(ctx, dir, "for-each-ref", "--count=1", "--format=%(refname)", "refs/remotes/origin/")
	return out != "", err
}

// RemoteHasBranches asks the repository at url whether it has branches. It
// fails when git cannot reach url, so it also checks a URL before it is used.
func RemoteHasBranches(ctx context.Context, dir, url string) (bool, error) {
	out, err := Run(ctx, dir, "ls-remote", "--heads", "--end-of-options", url)
	return out != "", err
}

// SetOrigin points origin of dir's repository at url, adding origin when it
// has none. The remote-tracking branches of the old origin are deleted: they
// describe another repository, or come back with the next fetch.
func SetOrigin(ctx context.Context, dir, url string) error {
	old, err := OriginURL(ctx, dir)
	if err != nil {
		return err
	}
	if old == "" {
		_, err = Run(ctx, dir, "remote", "add", "--end-of-options", "origin", url)
		return err
	}
	if _, err = Run(ctx, dir, "remote", "set-url", "--end-of-options", "origin", url); err != nil {
		return err
	}
	refs, err := Run(ctx, dir, "for-each-ref", "--format=delete %(refname)", "refs/remotes/origin/")
	if err != nil || refs == "" {
		return err
	}
	_, err = RunInput(ctx, dir, refs+"\n", "update-ref", "--no-deref", "--stdin")
	return err
}

// RemoveOrigin removes origin of dir's repository and its remote-tracking
// branches.
func RemoveOrigin(ctx context.Context, dir string) error {
	_, err := Run(ctx, dir, "remote", "remove", "origin")
	return err
}

// Unpushed counts commits of local branches that no remote-tracking branch holds.
func Unpushed(ctx context.Context, dir string) (int, error) {
	out, err := Run(ctx, dir, "rev-list", "--count", "--branches", "--not", "--remotes")
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(out)
	if err != nil {
		return 0, fmt.Errorf("unexpected rev-list output %q: %w", out, err)
	}
	return n, nil
}

// Stashes counts the stash entries of dir's repository.
func Stashes(ctx context.Context, dir string) (int, error) {
	out, err := Run(ctx, dir, "stash", "list")
	if err != nil || out == "" {
		return 0, err
	}
	return strings.Count(out, "\n") + 1, nil
}

// IsAncestor reports whether commit a is reachable from commit b.
func IsAncestor(ctx context.Context, dir, a, b string) (bool, error) {
	_, err := Run(ctx, dir, "merge-base", "--is-ancestor", a, b)
	if exitCode(err, 1) {
		return false, nil
	}
	return err == nil, err
}

// FileStatus is a path git status reports, with its index and worktree
// states as git status --porcelain prints them: X and Y.
type FileStatus struct {
	Path     string
	OldPath  string // the source of a rename or copy in the index
	Index    byte   // X: ' ' unchanged, M, T, A, D, R, C, U unmerged, ? untracked
	Worktree byte   // Y: ' ' unchanged, M, T, D, U unmerged, ? untracked
}

// Untracked reports a file git does not track.
func (f FileStatus) Untracked() bool { return f.Index == '?' }

// Status lists the changed and untracked files of dir's worktree. Ignored
// files are left out. It takes no optional locks, so it never blocks a git
// command run meanwhile.
func Status(ctx context.Context, dir string) ([]FileStatus, error) {
	out, err := Run(ctx, dir, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	return parseStatus(out)
}

// parseStatus reads git status --porcelain=v1 -z: "XY path\0", and for a
// rename or copy "XY new\0old\0".
func parseStatus(out string) ([]FileStatus, error) {
	list := []FileStatus{}
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if f == "" {
			continue
		}
		if len(f) < 4 || f[2] != ' ' {
			return nil, fmt.Errorf("unexpected git status entry %q", f)
		}
		st := FileStatus{Index: f[0], Worktree: f[1], Path: f[3:]}
		if st.Index == 'R' || st.Index == 'C' {
			if i+1 >= len(fields) || fields[i+1] == "" {
				return nil, fmt.Errorf("git status entry %q lacks its source path", f)
			}
			i++
			st.OldPath = fields[i]
		}
		list = append(list, st)
	}
	return list, nil
}

// Changes counts tracked files with changes and untracked files in dir's worktree.
func Changes(ctx context.Context, dir string) (changed, untracked int, err error) {
	list, err := Status(ctx, dir)
	if err != nil {
		return 0, 0, err
	}
	for _, f := range list {
		if f.Untracked() {
			untracked++
		} else {
			changed++
		}
	}
	return changed, untracked, nil
}

// Worktree is one entry of git worktree list.
type Worktree struct {
	Path     string
	Head     string
	Branch   string // full ref such as refs/heads/main; "" when detached or bare
	Detached bool
	Bare     bool
	Locked   bool
	Prunable bool
}

// Worktrees lists every worktree of dir's repository, the main one first.
func Worktrees(ctx context.Context, dir string) ([]Worktree, error) {
	out, err := Run(ctx, dir, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	return parseWorktrees(out)
}

func parseWorktrees(out string) ([]Worktree, error) {
	var list []Worktree
	var cur *Worktree
	for field := range strings.SplitSeq(out, "\x00") {
		if field == "" {
			cur = nil
			continue
		}
		key, value, _ := strings.Cut(field, " ")
		if key == "worktree" {
			list = append(list, Worktree{Path: value})
			cur = &list[len(list)-1]
			continue
		}
		if cur == nil {
			return nil, fmt.Errorf("unexpected worktree list field %q before a worktree", field)
		}
		switch key {
		case "HEAD":
			cur.Head = value
		case "branch":
			cur.Branch = value
		case "detached":
			cur.Detached = true
		case "bare":
			cur.Bare = true
		case "locked":
			cur.Locked = true
		case "prunable":
			cur.Prunable = true
		}
	}
	return list, nil
}
