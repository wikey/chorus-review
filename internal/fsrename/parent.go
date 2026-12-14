//go:build linux || darwin

package fsrename

import (
	"os"

	"golang.org/x/sys/unix"
)

// OpenParent opens a directory for the final sync at an owned path boundary.
// Requiring a directory at open avoids blocking on a substituted special file.
func OpenParent(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open publication parent", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}
