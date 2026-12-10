package main

import (
	"errors"
	"fmt"
	"path/filepath"

	"herdr-tools/ws/internal/trash"
	"herdr-tools/ws/internal/version"
)

// version prints the build and the API it offers the mods.
func (c *cli) version(args []string) error {
	fs := c.flags("version", "[flags]")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return c.usageError(fs, "version takes no arguments")
	}
	info := version.Get()
	if *asJSON {
		return c.printJSON(info)
	}
	_, err := fmt.Fprintf(c.stdout, "ws %s (api %d)\n", info.Version, info.API)
	return err
}

// trash moves paths to the system's Trash. Relative paths are taken from -C.
// It stops at the first path it cannot move, naming it.
func (c *cli) trash(args []string) error {
	fs := c.flags("trash", "PATH...")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return c.usageError(fs, "name a path")
	}
	paths, err := absPaths(c.dir, fs.Args())
	if err != nil {
		return err
	}
	for _, p := range paths {
		if err := trash.Move(c.ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// absPaths makes paths absolute against dir, refusing an empty one.
func absPaths(dir string, paths []string) ([]string, error) {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if p == "" {
			return nil, errors.New("an empty path")
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		out = append(out, filepath.Clean(p))
	}
	return out, nil
}
