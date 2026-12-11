// Package trash moves files and folders to the Trash of the system, so the
// person can bring them back. It needs no program a system may lack: on
// macOS Foundation's trashItemAtURL through osascript (any macOS; the
// /usr/bin/trash command came only with macOS 15), on Linux the
// freedesktop.org Trash specification, which file managers read (no gio).
package trash

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Move moves path to the Trash of the system.
func Move(ctx context.Context, path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err != nil {
		return err
	}
	switch runtime.GOOS {
	case "darwin":
		return moveMac(ctx, abs)
	case "linux":
		home, err := homeTrash()
		if err != nil {
			return err
		}
		return moveFreedesktop(abs, home, os.Getuid(), time.Now())
	default:
		return fmt.Errorf("moving to the Trash is not supported on %s", runtime.GOOS)
	}
}

// macScript asks Foundation, as Finder does, without Finder's automation prompt.
const macScript = `function run(argv) {
  ObjC.import("Foundation");
  const error = Ref();
  const url = $.NSURL.fileURLWithPath(argv[0]);
  if (!$.NSFileManager.defaultManager.trashItemAtURLResultingItemURLError(url, null, error)) {
    throw new Error(ObjC.unwrap(error[0].localizedDescription));
  }
}`

func moveMac(ctx context.Context, path string) error {
	out, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", macScript, path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("move %s to the Trash: %w: %s", path, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// homeTrash is $XDG_DATA_HOME/Trash.
func homeTrash() (string, error) {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		data = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(data, "Trash"), nil
}

// moveFreedesktop puts path into a trash of the freedesktop.org spec: the home
// trash when path is on its disk, else the trash at the top of path's disk
// ($topdir/.Trash/$uid when an administrator made .Trash, else $topdir/.Trash-$uid).
// An .trashinfo file says where it came from and when.
func moveFreedesktop(path, home string, uid int, now time.Time) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	trash, original := home, path
	if devOf(filepath.Dir(path)) != devOf(home) {
		top := mountTop(path)
		trash = topTrash(top, uid)
		rel, err := filepath.Rel(top, path)
		if err != nil {
			return err
		}
		original = rel
	}
	for _, d := range []string{"files", "info"} {
		if err := os.MkdirAll(filepath.Join(trash, d), 0o700); err != nil {
			return fmt.Errorf("move %s to the Trash: %w", path, err)
		}
	}
	// The info file, made first and exclusively, holds the name.
	base := filepath.Base(path)
	for n := 1; ; n++ {
		name := base
		if n > 1 {
			name = base + "." + strconv.Itoa(n)
		}
		info := filepath.Join(trash, "info", name+".trashinfo")
		f, err := os.OpenFile(info, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, werr := fmt.Fprintf(f, "[Trash Info]\nPath=%s\nDeletionDate=%s\n", escapePath(original), now.Format("2006-01-02T15:04:05"))
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr == nil {
			werr = os.Rename(path, filepath.Join(trash, "files", name))
		}
		if werr != nil {
			_ = os.Remove(info)
			return fmt.Errorf("move %s to the Trash: %w", path, werr)
		}
		return nil
	}
}

// topTrash is the trash at the top of a disk for uid: the administrator's
// .Trash (a real folder with the sticky bit) holds one per user; else the user's own.
func topTrash(top string, uid int) string {
	shared := filepath.Join(top, ".Trash")
	if info, err := os.Lstat(shared); err == nil && info.IsDir() && info.Mode()&os.ModeSticky != 0 {
		return filepath.Join(shared, strconv.Itoa(uid))
	}
	return filepath.Join(top, ".Trash-"+strconv.Itoa(uid))
}

// devOf is the device a folder is on.
func devOf(dir string) uint64 {
	var st syscall.Stat_t
	if err := syscall.Stat(dir, &st); err != nil {
		return 0
	}
	return uint64(st.Dev) //nolint:unconvert // int32 on darwin, uint64 on linux
}

// mountTop is the top folder of the disk path's folder is on.
func mountTop(path string) string {
	dir := filepath.Dir(path)
	d := devOf(dir)
	for dir != "/" {
		parent := filepath.Dir(dir)
		if devOf(parent) != d {
			return dir
		}
		dir = parent
	}
	return dir
}

// escapePath is the spec's URL-escaped path: each part escaped, slashes kept.
func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}
