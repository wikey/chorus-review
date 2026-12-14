//go:build linux

package fsrename

import "golang.org/x/sys/unix"

// NoReplace publishes an object with an owned path boundary without replacement.
func NoReplace(oldPath, newPath string) error {
	return unix.Renameat2(unix.AT_FDCWD, oldPath, unix.AT_FDCWD, newPath, unix.RENAME_NOREPLACE)
}
