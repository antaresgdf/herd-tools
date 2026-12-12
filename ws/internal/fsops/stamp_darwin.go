package fsops

import (
	"io/fs"
	"syscall"
)

// changeOf gives a file's inode and its status-change time in nanoseconds:
// a file written again within one mtime tick, or replaced by another, still
// gets another stamp.
func changeOf(info fs.FileInfo) (uint64, int64) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0
	}
	return st.Ino, st.Ctimespec.Sec*1e9 + st.Ctimespec.Nsec
}
