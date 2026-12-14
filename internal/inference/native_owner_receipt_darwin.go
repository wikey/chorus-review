//go:build darwin && arm64 && cgo

package inference

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// AdoptNativeOwnerReceipt performs first receipt ingress before the run
// writer appends its typed fact. It is never a later projection or restart
// signal path. Synchronizing first adoption does not trust raw visibility.
func AdoptNativeOwnerReceipt(evidenceDir string, expected NativeOwnerBinding, client string) (NativeOwnerReceipt, error) {
	var none NativeOwnerReceipt
	if !filepath.IsAbs(evidenceDir) || !expected.Valid() || client == "" {
		return none, errors.New("invalid native owner receipt authority")
	}
	dir, err := openDarwinOwnerEvidence(evidenceDir)
	if err != nil {
		return none, err
	}
	defer dir.Close()
	dirfd := int(dir.Fd())
	fd, err := unix.Openat(dirfd, darwinObservationName, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return none, err
	}
	file := os.NewFile(uintptr(fd), darwinObservationName)
	defer file.Close()
	var opened unix.Stat_t
	if err = unix.Fstat(fd, &opened); err != nil {
		return none, err
	}
	if opened.Mode&unix.S_IFMT != unix.S_IFREG || opened.Mode&0777 != 0600 || opened.Uid != uint32(os.Geteuid()) || opened.Nlink != 1 || opened.Size <= 0 || opened.Size > nativeOwnerReceiptBytes {
		return none, errors.New("native owner receipt is not one bounded private file")
	}
	content, err := io.ReadAll(io.LimitReader(file, nativeOwnerReceiptBytes+1))
	if err != nil {
		return none, err
	}
	if int64(len(content)) != opened.Size {
		return none, errors.New("native owner receipt changed length during adoption")
	}
	value, err := decodeNativeOwnerReceipt(content, expected, client)
	if err != nil {
		return none, err
	}
	confirm := func() error {
		var held, named unix.Stat_t
		if err := unix.Fstat(fd, &held); err != nil {
			return err
		}
		if err := unix.Fstatat(dirfd, darwinObservationName, &named, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return err
		}
		for _, seen := range []unix.Stat_t{held, named} {
			if seen.Dev != opened.Dev || seen.Ino != opened.Ino || seen.Size != opened.Size || seen.Mode != opened.Mode || seen.Uid != opened.Uid || seen.Nlink != opened.Nlink {
				return errors.New("native owner receipt no longer occupies the exact observed name")
			}
		}
		return nil
	}
	if err := confirm(); err != nil {
		return none, err
	}
	if err := file.Sync(); err != nil {
		return none, err
	}
	if err := dir.Sync(); err != nil {
		return none, err
	}
	if err := confirm(); err != nil {
		return none, err
	}
	return value, nil
}
