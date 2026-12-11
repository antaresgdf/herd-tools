// Command herdr-git is bin/git of a macOS release: it runs the git the
// release carries in git/ (dugite-native's portable build). That git looks
// for its programs and templates where it was built, not where it is, so
// this sets GIT_EXEC_PATH and GIT_TEMPLATE_DIR to its own folders first.
// ~/.local/bin/git links here on a Mac without git of its own.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func main() {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "herdr-tools git:", err)
		os.Exit(1)
	}
	root := filepath.Join(filepath.Dir(exe), "..", "git")
	git := filepath.Join(root, "bin", "git")
	err = syscall.Exec(git, append([]string{"git"}, os.Args[1:]...), gitEnv(os.Environ(), root))
	fmt.Fprintf(os.Stderr, "herdr-tools git: run %s: %v\n", git, err)
	os.Exit(1)
}

// gitEnv is env with the release's git folders. GIT_EXEC_PATH is always its
// own: another git's programs do not fit this git. A template folder the
// person chose stays.
func gitEnv(env []string, root string) []string {
	out := make([]string, 0, len(env)+2)
	template := false
	for _, kv := range env {
		switch {
		case len(kv) >= 14 && kv[:14] == "GIT_EXEC_PATH=":
			continue
		case len(kv) >= 17 && kv[:17] == "GIT_TEMPLATE_DIR=":
			template = true
		}
		out = append(out, kv)
	}
	out = append(out, "GIT_EXEC_PATH="+filepath.Join(root, "libexec", "git-core"))
	if !template {
		out = append(out, "GIT_TEMPLATE_DIR="+filepath.Join(root, "share", "git-core", "templates"))
	}
	return out
}
