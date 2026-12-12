package fsops

import "syscall"

// writable says whether this user may write the file at path, as open(2) would decide.
func writable(path string) error {
	return syscall.Access(path, 0x2) // W_OK
}
