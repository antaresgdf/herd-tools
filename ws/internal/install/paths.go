// Package install puts a herdr-tools release on this computer and takes it
// away: the CLIs and the language-server daemon under the data folder, the
// mods, layouts and keys in Herdr's home. It changes only what it put there
// itself and refuses, before changing anything, when a name is taken.
package install

import (
	"errors"
	"os"
	"path/filepath"
)

// Paths are the folders a release goes to.
type Paths struct {
	Data      string // ${XDG_DATA_HOME:-~/.local/share}/herdr-tools
	State     string // ${XDG_STATE_HOME:-~/.local/state}/herdr-tools: the daemon's state and log
	HerdrHome string // ${HERDR_APP_HOME:-~/.config/herdr-app}
	BinDir    string // ~/.local/bin: links to the CLIs people run themselves
}

// DefaultPaths reads the environment as Herdr and the XDG spec do.
func DefaultPaths() (Paths, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, err
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(home, ".local", "share")
	}
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	herdr := os.Getenv("HERDR_APP_HOME")
	if herdr == "" {
		herdr = filepath.Join(home, ".config", "herdr-app")
	}
	if !filepath.IsAbs(data) || !filepath.IsAbs(state) || !filepath.IsAbs(herdr) {
		return Paths{}, errors.New("XDG_DATA_HOME, XDG_STATE_HOME and HERDR_APP_HOME must be absolute paths")
	}
	return Paths{
		Data:      filepath.Join(data, "herdr-tools"),
		State:     filepath.Join(state, "herdr-tools"),
		HerdrHome: herdr,
		BinDir:    filepath.Join(home, ".local", "bin"),
	}, nil
}

func (p Paths) versions() string        { return filepath.Join(p.Data, "versions") }
func (p Paths) version(v string) string { return filepath.Join(p.versions(), v) }

// Current is the link to the release in use: what the mods run.
func (p Paths) Current() string { return filepath.Join(p.Data, "current") }

// LSP holds the language-server packages, shared by releases.
func (p Paths) LSP() string { return filepath.Join(p.Data, "lsp") }

func (p Paths) statePath() string { return filepath.Join(p.Data, "state.json") }
func (p Paths) lockPath() string  { return filepath.Join(filepath.Dir(p.Data), ".herdr-tools.lock") }
func (p Paths) staging() string   { return filepath.Join(p.Data, "staging") }

func (p Paths) mods() string    { return filepath.Join(p.HerdrHome, "mods") }
func (p Paths) layouts() string { return filepath.Join(p.HerdrHome, "layouts") }
func (p Paths) keysFile() string {
	return filepath.Join(p.HerdrHome, "keys.json")
}

// herdrStaging is on the same disk as the mods, so a staged mod moves in with
// one rename. Herdr does not load anything from it.
func (p Paths) herdrStaging() string { return filepath.Join(p.HerdrHome, ".herdr-tools-staging") }

// LinkedCLIs are the CLIs linked into BinDir for people to run.
var LinkedCLIs = []string{"ws", "herdr-tools"}
