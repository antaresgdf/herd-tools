// Package fsops reads, checks and writes files for the code mod's editor on
// another machine, where every exec is a round trip: a cheap stat tells a
// changed file from an unchanged one before it is read, and a write lands
// whole, keeps the file's mode, and only over the file the editor read.
//
// A file's stamp is its size, modification time, inode and status-change time,
// as one string: what JavaScript compares (its numbers cannot hold the
// nanoseconds since 1970). The inode and change time tell apart a file written
// twice within one modification-time tick, or replaced by another.
package fsops

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// Kind is what a path is.
type Kind string

const (
	Text    Kind = "text"
	Binary  Kind = "binary"
	Large   Kind = "large"
	Missing Kind = "missing"
	Dir     Kind = "dir"
)

// Sniff is how many leading bytes tell text from binary: a NUL among them makes a file binary.
const Sniff = 8000

// Stat is one path's kind and stamp.
type Stat struct {
	Path  string `json:"path"`
	Kind  Kind   `json:"kind"` // "file", "dir" or "missing" from StatAll; Read uses the text kinds
	Size  int64  `json:"size"`
	Stamp string `json:"stamp"` // "" for a missing path
}

func statOf(path string) (Stat, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Stat{Path: path, Kind: Missing}, nil
	}
	if err != nil {
		return Stat{}, err
	}
	kind := Kind("file")
	if info.IsDir() {
		kind = Dir
	}
	ino, ctime := changeOf(info)
	stamp := strconv.FormatInt(info.Size(), 10) + ":" + strconv.FormatInt(info.ModTime().UnixNano(), 10) + ":" +
		strconv.FormatUint(ino, 10) + ":" + strconv.FormatInt(ctime, 10)
	return Stat{Path: path, Kind: kind, Size: info.Size(), Stamp: stamp}, nil
}

// StatAll stats every path; a path that cannot be stat'ed (no permission) is an error.
func StatAll(paths []string) ([]Stat, error) {
	out := make([]Stat, 0, len(paths))
	for _, p := range paths {
		s, err := statOf(p)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// Read writes a header line "KIND SIZE STAMP" to w, then, for a text file of
// at most limit bytes, its bytes; SIZE is then the number of bytes that follow.
// The stamp is taken before the read: a file that changes meanwhile has
// another stamp at the next stat, and is read again.
func Read(path string, limit int64, w io.Writer) error {
	s, err := statOf(path)
	if err != nil {
		return err
	}
	header := func(k Kind) error {
		stamp := s.Stamp
		if stamp == "" {
			stamp = "-"
		}
		_, err := fmt.Fprintf(w, "%s %d %s\n", k, s.Size, stamp)
		return err
	}
	switch {
	case s.Kind == Missing:
		return header(Missing)
	case s.Kind == Dir:
		return header(Dir)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	head := make([]byte, Sniff)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return err
	}
	if bytes.IndexByte(head[:n], 0) >= 0 {
		return header(Binary)
	}
	if s.Size > limit {
		return header(Large)
	}
	// The bytes are read whole before the header: a file that grew or shrank
	// since the stat still gets the size of what is sent.
	var buf bytes.Buffer
	buf.Grow(int(s.Size) + 1)
	buf.Write(head[:n])
	if _, err := buf.ReadFrom(io.LimitReader(f, limit+1-int64(n))); err != nil {
		return err
	}
	data := buf.Bytes()
	if int64(len(data)) > limit {
		s.Size = int64(len(data))
		return header(Large)
	}
	s.Size = int64(len(data))
	if err := header(Text); err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

// ErrConflict: the file is not the one the editor read.
var ErrConflict = errors.New("the file changed since it was read")

// Lock holds off this program's other writes until the returned func runs.
type Lock func() (unlock func(), err error)

// Write puts data in path whole when its stamp is still expect ("" for a
// file that must not exist): a temporary file beside it, the old file's mode,
// then in its place. A link is followed: the file it names is written.
// It returns the new stat, or ErrConflict with the current one.
// size is the number of bytes data must bring, or -1: a stream that ends
// early (its sender killed) is not put in place of the file.
//
// data may take long to arrive (a slow connection), so the stamp is checked
// again once the new file is ready, under lock, right before it goes in place:
// of two of these writes over one stamp, one wins. So are path's links: one
// that names another file by then is a conflict, and neither file is written. Another program that writes
// between that last check and the rename is not seen: no rename can compare
// what it replaces.
func Write(path, expect string, size int64, data io.Reader, lock Lock) (Stat, error) {
	target, err := resolve(path)
	if err != nil {
		return Stat{}, err
	}
	// Before the data is read: what is refused already is refused at once.
	if now, err := checkStamp(path, target, expect); err != nil {
		return now, err
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Stat{}, err
	}
	// The old file's permissions, setuid, setgid and sticky bits stay (a change of
	// them changes the stamp); its owner and other hard links do not (the file is
	// a new one). A rename would replace a file the user may not write: it is
	// refused as writing it would be. A new file's mode is the umask's word.
	perm, mode := fs.FileMode(0o666), fs.FileMode(0)
	if expect != "" {
		info, err := os.Stat(target)
		if err != nil {
			return Stat{}, err
		}
		if err := writable(target); err != nil {
			return Stat{}, fmt.Errorf("%s is read-only: %w", path, err)
		}
		perm, mode = 0o600, info.Mode()&(fs.ModePerm|fs.ModeSetuid|fs.ModeSetgid|fs.ModeSticky)
	}
	name := filepath.Join(dir, "."+filepath.Base(target)+".herdr-"+rand.Text()[:10])
	tmp, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return Stat{}, fmt.Errorf("the file is written whole through a new file beside it, and %s does not take one: %w", dir, err)
	}
	defer os.Remove(name) // gone after the rename; left only on a failure
	if err := fill(tmp, data, size, path); err != nil {
		_ = tmp.Close()
		return Stat{}, err
	}
	if expect != "" {
		if err := tmp.Chmod(mode); err != nil {
			_ = tmp.Close()
			return Stat{}, err
		}
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return Stat{}, err
	}
	if err := tmp.Close(); err != nil {
		return Stat{}, err
	}

	unlock, err := lock()
	if err != nil {
		return Stat{}, err
	}
	defer unlock()
	current, err := resolve(path)
	if err != nil {
		return Stat{}, err
	}
	if now, err := checkStamp(path, current, expect); err != nil {
		return now, err
	}
	if current != target { // one new file or another: the data was staged beside the first
		now, err := statOf(current)
		if err != nil {
			return Stat{}, err
		}
		return now, ErrConflict
	}
	placed := place(name, target, expect == "")
	if placed != nil && !errors.Is(placed, ErrConflict) {
		return Stat{}, placed
	}
	out, err := statOf(target)
	if err != nil {
		return Stat{}, err
	}
	out.Path = path
	return out, placed
}

// link is os.Link; tests replace it with one of a file system without hard links.
var link = os.Link

// place puts the file tmp at target: over the file there, or, when it creates
// one, only where none is (ErrConflict). A new file is linked in place, whole
// for whoever opens it.
func place(tmp, target string, create bool) error {
	if !create {
		return os.Rename(tmp, target)
	}
	err := link(tmp, target)
	switch {
	case err == nil:
		return os.Remove(tmp) // before the stat: losing a link changes the change time
	case errors.Is(err, fs.ErrExist):
		return ErrConflict
	case noHardLinks(err):
		return claim(tmp, target)
	}
	return err
}

// noHardLinks says whether a link failed because the file system has none
// (exFAT, FAT, some network ones). Linux says EPERM for it.
func noHardLinks(err error) bool {
	for _, e := range []error{syscall.EPERM, syscall.ENOTSUP, syscall.EOPNOTSUPP, syscall.ENOSYS} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// claim is place for a new file where there are no hard links: the name is
// taken with an empty file, which only open(2) refuses to do over another
// there, and tmp renamed over it. Who opens it in between finds it empty.
func claim(tmp, target string) error {
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	_ = f.Close()
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(target)
		return err
	}
	return nil
}

// checkStamp refuses a write to target (path as the caller named it) that is
// a folder, or, with ErrConflict, not at the stamp expect. It returns its stat.
func checkStamp(path, target, expect string) (Stat, error) {
	now, err := statOf(target)
	if err != nil {
		return Stat{}, err
	}
	switch {
	case now.Kind == Dir:
		return now, fmt.Errorf("%s is a folder", path)
	case now.Stamp != expect: // a missing file's stamp is ""
		return now, ErrConflict
	}
	return now, nil
}

// fill copies data into f; with size >= 0, exactly that many bytes must come.
func fill(f io.Writer, data io.Reader, size int64, path string) error {
	n, err := io.Copy(f, data)
	if err != nil {
		return err
	}
	if size >= 0 && n != size {
		return fmt.Errorf("%d of %d bytes arrived: %s was not written", n, size, path)
	}
	return nil
}

// Folder is one sub-folder in a listing: whether it is a git checkout and a ws project or task.
type Folder struct {
	Name string `json:"name"`
	Git  bool   `json:"git"`
	WS   bool   `json:"ws"`
}

// Listing is a folder's sub-folders, for picking a folder on another machine.
type Listing struct {
	Dir     string   `json:"dir"`    // the folder, absolute and cleaned
	Parent  string   `json:"parent"` // its parent; "" at the root
	Folders []Folder `json:"folders"`
	Limited bool     `json:"limited"` // more than MaxFolders: the first ones by name
}

// MaxFolders is the most sub-folders a listing names.
const MaxFolders = 2000

// List lists dir's sub-folders by name, hidden ones last, following links
// to folders. "~" and "~/…" count from home; a relative path from the
// working folder (hc exec runs in the home folder).
func List(dir, home string) (Listing, error) {
	switch {
	case dir == "~":
		dir = home
	case strings.HasPrefix(dir, "~/"):
		dir = filepath.Join(home, dir[2:])
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Listing{}, err
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return Listing{}, err
	}
	out := Listing{Dir: abs, Folders: []Folder{}}
	if parent := filepath.Dir(abs); parent != abs {
		out.Parent = parent
	}
	var shown, hidden []Folder
	for _, e := range entries {
		path := filepath.Join(abs, e.Name())
		switch {
		case e.IsDir():
		case e.Type()&fs.ModeSymlink != 0:
			info, err := os.Stat(path) // a link to a folder counts as one
			if err != nil || !info.IsDir() {
				continue
			}
		default:
			continue
		}
		f := Folder{Name: e.Name(), Git: exists(filepath.Join(path, ".git")),
			WS: exists(filepath.Join(path, ".ws.json")) || exists(filepath.Join(path, ".ws-task.json"))}
		if strings.HasPrefix(f.Name, ".") {
			hidden = append(hidden, f)
		} else {
			shown = append(shown, f)
		}
	}
	all := append(shown, hidden...)
	if len(all) > MaxFolders {
		all, out.Limited = all[:MaxFolders], true
	}
	out.Folders = all
	return out, nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// resolve is the file a write to path goes to: path, or the file its links
// name, existing or not (a link to a file not made yet makes that file), in
// the folder it is really in: the same file has one name, whatever links lead
// there. It follows links as the kernel does: ".." after a linked folder
// leaves that folder's target, so no path is cleaned before its links are read.
func resolve(path string) (string, error) {
	at := path
	if !filepath.IsAbs(at) {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		at = wd + "/" + at
	}
	for range 40 {
		i := strings.LastIndexByte(at, '/')
		dir, base := at[:i+1], at[i+1:]
		if base == "" || base == "." || base == ".." { // a folder
			return filepath.EvalSymlinks(at)
		}
		dir, err := realDir(dir)
		if err != nil {
			return "", err
		}
		target := filepath.Join(dir, base)
		info, err := os.Lstat(target)
		if errors.Is(err, fs.ErrNotExist) {
			return target, nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			return target, nil
		}
		if at, err = os.Readlink(target); err != nil {
			return "", err
		}
		if !filepath.IsAbs(at) {
			at = dir + "/" + at
		}
	}
	return "", fmt.Errorf("%s: too many links", path)
}

// realDir is the folder dir without links; what is missing at its end stays as named.
func realDir(dir string) (string, error) {
	real, err := filepath.EvalSymlinks(dir)
	if !errors.Is(err, fs.ErrNotExist) {
		return real, err
	}
	dir = strings.TrimRight(dir, "/")
	i := strings.LastIndexByte(dir, '/')
	if base := dir[i+1:]; i >= 0 && base != "." && base != ".." {
		parent, perr := realDir(dir[:i+1])
		if perr != nil {
			return "", perr
		}
		return filepath.Join(parent, base), nil
	}
	return "", err
}
