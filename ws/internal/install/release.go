package install

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
)

// Release is release.json at the top of a release folder:
//
//	release.json, bin/ (ws, herdr-agents, herdr-tools, rg), lspd/ (the daemon),
//	herdr/mods/<name>/, herdr/layouts/<name>.json, herdr/keys.json
type Release struct {
	Version string   `json:"version"`
	OS      string   `json:"os"`
	Arch    string   `json:"arch"`
	API     int      `json:"api"`
	Herdr   []string `json:"herdr"` // the Herdr versions the clones of its shipped mods were made from
	LSP     LSPIndex `json:"lsp"`
}

// LSPIndex names the language-server packages this release can install on demand.
type LSPIndex struct {
	Node     string             `json:"node"` // the package that holds the Node runtime the daemon runs on
	Packages map[string]Package `json:"packages"`
}

// Package is one archive of the release's source, checked by its SHA-256.
type Package struct {
	ID     string `json:"id"`   // folder name under the LSP folder: name-version
	File   string `json:"file"` // archive name in the source
	SHA256 string `json:"sha256"`
}

// ReadRelease reads dir/release.json and checks it fits this computer.
func ReadRelease(dir string) (Release, error) {
	var r Release
	data, err := os.ReadFile(filepath.Join(dir, "release.json"))
	if err != nil {
		return r, fmt.Errorf("not a herdr-tools release folder: %w", err)
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return r, fmt.Errorf("release.json: %w", err)
	}
	if r.Version == "" || r.API < 1 {
		return r, fmt.Errorf("release.json: no version or api")
	}
	if r.OS != runtime.GOOS || r.Arch != runtime.GOARCH {
		return r, fmt.Errorf("this release is for %s/%s, this computer is %s/%s", r.OS, r.Arch, runtime.GOOS, runtime.GOARCH)
	}
	return r, nil
}

// PackageNames lists the LSP packages, sorted.
func (r Release) PackageNames() []string {
	names := make([]string, 0, len(r.LSP.Packages))
	for n := range r.LSP.Packages {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// releaseMods lists the mods a release folder holds.
func releaseMods(dir string) ([]string, error) {
	return subdirs(filepath.Join(dir, "herdr", "mods"))
}

// releaseLayouts lists the layout files a release folder holds.
func releaseLayouts(dir string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(dir, "herdr", "layouts"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".json" {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

func subdirs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && e.Name()[0] != '.' {
			out = append(out, e.Name())
		}
	}
	return out, nil
}
