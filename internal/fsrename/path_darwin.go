//go:build darwin

package fsrename

import "golang.org/x/sys/unix"

// NoReplace publishes an object with an owned path boundary without replacement.
func NoReplace(oldPath, newPath string) error {
	return unix.RenamexNp(oldPath, newPath, unix.RENAME_EXCL)
}
