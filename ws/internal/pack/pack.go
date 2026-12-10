// Package pack writes reproducible .tar.gz archives for releases: the same
// files give the same bytes, whoever builds them and wherever. Entries are
// sorted, owned by 0:0 with no names, dated Epoch, and modes are 0755 for
// folders and executables, 0644 for other files; links stay links.
package pack

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Epoch is the date every entry gets: 1980-01-01, as reproducible builds do.
var Epoch = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

// Write packs the entries (paths relative to dir; "." for all of dir) into out.
func Write(dir string, entries []string, out string) error {
	var files []string
	for _, e := range entries {
		err := filepath.WalkDir(filepath.Join(dir, e), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			if rel != "." {
				files = append(files, rel)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	sort.Strings(files)
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	gz, err := gzip.NewWriterLevel(f, gzip.BestCompression)
	if err != nil {
		_ = f.Close()
		return err
	}
	tw := tar.NewWriter(gz)
	for _, rel := range files {
		if err := add(tw, dir, rel); err != nil {
			_ = f.Close()
			return err
		}
	}
	if err := tw.Close(); err != nil {
		_ = f.Close()
		return err
	}
	if err := gz.Close(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func add(tw *tar.Writer, dir, rel string) error {
	path := filepath.Join(dir, rel)
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	h := &tar.Header{Name: filepath.ToSlash(rel), ModTime: Epoch, Format: tar.FormatPAX}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		link, err := os.Readlink(path)
		if err != nil {
			return err
		}
		h.Typeflag, h.Linkname, h.Mode = tar.TypeSymlink, link, 0o777
	case info.IsDir():
		h.Typeflag, h.Name, h.Mode = tar.TypeDir, h.Name+"/", 0o755
	case info.Mode().IsRegular():
		h.Typeflag, h.Size, h.Mode = tar.TypeReg, info.Size(), 0o644
		if info.Mode().Perm()&0o111 != 0 {
			h.Mode = 0o755
		}
	default:
		return fmt.Errorf("%s: not a file, folder or link", path)
	}
	if err := tw.WriteHeader(h); err != nil {
		return err
	}
	if h.Typeflag != tar.TypeReg {
		return nil
	}
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	_, err = io.Copy(tw, src)
	return err
}
