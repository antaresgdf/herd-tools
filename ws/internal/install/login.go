package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// The lines herdr-tools adds to a profile file, and takes away on uninstall.
const (
	profileStart = "# herdr-tools: ~/.local/bin first, for ws, herdr-tools and git"
	profileEnd   = "# end herdr-tools"
)

// Login is how this account's login shell finds programs: Herdr starts its
// programs and agents with that shell's PATH.
type Login struct {
	Shell string // $SHELL; "" reads as sh
	Path  string // the PATH a login shell sets up; "" when it was not read (fish)
}

// ReadLogin asks the login shell for its PATH. fish keeps PATH as a list and
// its own way of setting it: its PATH is left unread.
func ReadLogin(ctx context.Context) (Login, error) {
	l := Login{Shell: os.Getenv("SHELL")}
	shell := l.Shell
	if shell == "" {
		shell = "/bin/sh"
	}
	if filepath.Base(shell) == "fish" {
		return l, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, shell, "-lc", `printf '\n%s%s' `+pathMark+` "$PATH"`).Output()
	if err != nil {
		return l, fmt.Errorf("read the PATH of the login shell %s: %w", shell, err)
	}
	l.Path = afterMark(string(out))
	return l, nil
}

// pathMark comes before the PATH a login shell prints: a profile may print
// its own lines first.
const pathMark = "herdr-tools-login-path:"

func afterMark(out string) string {
	at := strings.LastIndex(out, "\n"+pathMark)
	if at < 0 {
		return ""
	}
	return out[at+1+len(pathMark):]
}

// profileFile is the file a login shell of this kind reads at start, or ""
// for fish, which herdr-tools does not edit. bash reads the first of its
// three that exists, so a new .bash_profile would hide a .profile.
func profileFile(shell, home string) string {
	switch filepath.Base(shell) {
	case "zsh":
		return filepath.Join(home, ".zprofile")
	case "fish":
		return ""
	case "bash":
		for _, name := range []string{".bash_profile", ".bash_login", ".profile"} {
			if _, err := os.Stat(filepath.Join(home, name)); err == nil {
				return filepath.Join(home, name)
			}
		}
	}
	return filepath.Join(home, ".profile")
}

// needsPath says whether the login PATH must get binDir: it lacks it, or the
// git herdr-tools links there must come before the system's /usr/bin/git.
func needsPath(loginPath, binDir string, gitLinked bool) bool {
	dirs := filepath.SplitList(loginPath)
	at := indexOf(dirs, binDir)
	if at < 0 {
		return true
	}
	usr := indexOf(dirs, "/usr/bin")
	return gitLinked && usr >= 0 && usr < at
}

func indexOf(list []string, s string) int {
	for i, x := range list {
		if filepath.Clean(x) == filepath.Clean(s) {
			return i
		}
	}
	return -1
}

// profileBlock puts binDir first in PATH; $HOME stays a variable when binDir is under it.
func profileBlock(binDir, home string) string {
	dir := "'" + strings.ReplaceAll(binDir, "'", `'\''`) + "'"
	if rel, err := filepath.Rel(home, binDir); err == nil && !strings.HasPrefix(rel, "..") {
		dir = `"$HOME/` + filepath.ToSlash(rel) + `"`
	}
	return profileStart + "\nexport PATH=" + dir + `:"$PATH"` + "\n" + profileEnd + "\n"
}

// addProfileBlock appends the block to file unless it is there already.
func addProfileBlock(file, block string) error {
	old, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	text := string(old)
	if strings.Contains(text, profileStart) {
		return nil
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if text != "" {
		text += "\n"
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(file); err == nil {
		mode = info.Mode().Perm()
	}
	return writeFileAtomic(file, []byte(text+block), mode)
}

// removeProfileBlock takes the block, and the blank line added before it, out of file.
func removeProfileBlock(file string) error {
	old, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	text := string(old)
	start := strings.Index(text, profileStart)
	if start < 0 {
		return nil
	}
	end := strings.Index(text[start:], profileEnd)
	if end < 0 {
		return fmt.Errorf("%s: the herdr-tools lines have no end line %q: remove them by hand", file, profileEnd)
	}
	end += start + len(profileEnd)
	if end < len(text) && text[end] == '\n' {
		end++
	}
	before := text[:start]
	if strings.HasSuffix(before, "\n\n") {
		before = before[:len(before)-1]
	}
	info, err := os.Stat(file)
	if err != nil {
		return err
	}
	return writeFileAtomic(file, []byte(before+text[end:]), info.Mode().Perm())
}

// HasGit says whether this computer has a git of its own on PATH: not a link
// herdr-tools made, and on macOS not the /usr/bin/git that only asks to
// install Apple's Command Line Tools.
func HasGit(p Paths) bool {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		f := filepath.Join(dir, "git")
		info, err := os.Stat(f)
		if err != nil || info.IsDir() || info.Mode().Perm()&0o111 == 0 || p.ours(f) {
			continue
		}
		if runtime.GOOS == "darwin" && f == "/usr/bin/git" {
			return exec.Command("/usr/bin/xcode-select", "-p").Run() == nil
		}
		return true
	}
	return false
}
