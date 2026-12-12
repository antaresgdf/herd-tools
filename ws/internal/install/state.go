package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// State is what herdr-tools put on this computer: state.json in the data folder.
type State struct {
	Version  string   `json:"version"`
	Previous string   `json:"previous,omitempty"` // the release before, kept to go back to
	Source   string   `json:"source"`             // a dist folder or URL: where LSP packages and other machines' archives come from
	Links    []string `json:"links"`              // links in BinDir: the CLIs, and git where the computer has none
	Profile  string   `json:"profile,omitempty"`  // the profile file that got ~/.local/bin in PATH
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

// lock serializes herdr-tools runs that change the data folder: install,
// uninstall and LSP package installs. The lock file sits beside the data
// folder, so a refused install leaves no data folder behind.
func lock(p Paths) (func(), error) {
	return lockFile(p.lockPath())
}

// LockWrites serializes the writes of herdr-tools fs write (fsops.Lock).
func LockWrites(p Paths) (func(), error) {
	return lockFile(p.writesLockPath())
}

// lockFile holds an exclusive lock on the file at path until the returned func runs.
func lockFile(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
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
