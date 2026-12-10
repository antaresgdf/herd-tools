package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"herdr-tools/ws/internal/keys"
)

// State is what herdr-tools put on this computer: state.json in the data folder.
type State struct {
	Version   string            `json:"version"`
	Previous  string            `json:"previous,omitempty"` // the release before, kept to go back to
	Source    string            `json:"source"`             // a dist folder or URL: where LSP packages come from
	HerdrHome string            `json:"herdr_home,omitempty"`
	Mods      []string          `json:"mods"`
	Layouts   map[string]string `json:"layouts"` // file name -> SHA-256 as installed
	Keys      keys.Owned        `json:"keys"`
	Links     []string          `json:"links"`
}

// ReadState returns the state, or a zero State when nothing is installed.
func ReadState(p Paths) (State, error) {
	var s State
	data, err := os.ReadFile(p.statePath())
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("%s: %w", p.statePath(), err)
	}
	return s, nil
}

func writeState(p Paths, s State) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(p.statePath(), append(data, '\n'), 0o644)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func union(a, b []string) []string {
	out := append([]string{}, a...)
	for _, x := range b {
		if !contains(out, x) {
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}

// marker is the file in each installed mod folder that says herdr-tools put it
// there, with the SHA-256 of every file it put there.
const marker = ".herdr-tools.json"

type modMarker struct {
	Version string            `json:"version"`
	Files   map[string]string `json:"files"`
}

// herdrWrites names the files Herdr itself writes into mod folders for editors.
func herdrWrites(rel string) bool {
	base := filepath.Base(rel)
	return base == "jsconfig.json" || strings.HasSuffix(base, ".d.ts")
}

// modFiles hashes the files of a mod folder: not the marker, not what Herdr writes.
func modFiles(dir string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if d.IsDir() || rel == marker || herdrWrites(rel) {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			out[filepath.ToSlash(rel)] = "link:" + link
			return nil
		}
		sum, err := fileSHA256(path)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = sum
		return nil
	})
	return out, err
}

func readMarker(dir string) (modMarker, bool) {
	var m modMarker
	data, err := os.ReadFile(filepath.Join(dir, marker))
	if err != nil || json.Unmarshal(data, &m) != nil {
		return m, false
	}
	return m, true
}

// modOwned says whether dir is a mod herdr-tools put there and nobody changed
// since: its marker's files, and no others but Herdr's own.
func modOwned(dir string) (bool, string) {
	m, ok := readMarker(dir)
	if !ok {
		return false, "not herdr-tools'"
	}
	files, err := modFiles(dir)
	if err != nil {
		return false, err.Error()
	}
	for rel, sum := range m.Files {
		if files[rel] != sum {
			return false, "changed since herdr-tools installed it (" + rel + ")"
		}
	}
	for rel := range files {
		if _, ok := m.Files[rel]; !ok {
			return false, "has a file herdr-tools did not put there (" + rel + ")"
		}
	}
	return true, ""
}

// lock serializes herdr-tools runs that change the data folder: install,
// uninstall and LSP package installs. The lock file sits beside the data
// folder, so a refused install leaves no data folder behind.
func lock(p Paths) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(p.Data), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(p.lockPath(), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("lock %s: %w", f.Name(), err)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}
