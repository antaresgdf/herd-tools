// Package pathx gives file paths one spelling, so ws can compare and store them.
package pathx

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Canonical returns path as an absolute path with symlinks resolved and every
// element spelled as it is stored on disk. On case-insensitive file systems
// ~/work/draik and ~/Work/DRAIK become the same string, as git reports it.
// The path must exist.
func Canonical(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("absolute path of %s: %w", path, err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", path, err)
	}
	sep := string(filepath.Separator)
	vol := filepath.VolumeName(resolved)
	cur := vol + sep
	for elem := range strings.SplitSeq(strings.TrimPrefix(resolved[len(vol):], sep), sep) {
		if elem == "" {
			continue
		}
		name, err := storedName(cur, elem)
		if err != nil {
			return "", err
		}
		cur = filepath.Join(cur, name)
	}
	return cur, nil
}

// storedName returns the directory entry of dir that is the file dir/name.
func storedName(dir, name string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", dir, err)
	}
	for _, e := range entries {
		if e.Name() == name {
			return name, nil
		}
	}
	target, err := os.Lstat(filepath.Join(dir, name))
	if err != nil {
		return "", fmt.Errorf("stat %s: %w", filepath.Join(dir, name), err)
	}
	for _, e := range entries {
		info, err := os.Lstat(filepath.Join(dir, e.Name()))
		if err == nil && os.SameFile(info, target) {
			return e.Name(), nil
		}
	}
	return "", fmt.Errorf("no entry of %s is %s", dir, name)
}

// Same reports whether a and b name the same file. Paths that do not both
// exist are compared as cleaned strings.
func Same(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(ia, ib)
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// Within reports whether path is dir or inside it. Both must be spelled the
// same way, such as canonical paths.
func Within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}
