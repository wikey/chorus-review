//go:build linux || darwin

package store

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

type faultFunc func(string) error

func openStoreDir(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open directory", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}

func openStoreDirAt(parent *os.File, name string) (*os.File, error) {
	path := filepath.Join(parent.Name(), name)
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "openat directory", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}

// A node left visible by a failed sync is not exempt on the next use.
func ensureSyncedStoreDirAt(parent *os.File, name string, fault faultFunc, point string) (*os.File, error) {
	if err := unix.Mkdirat(int(parent.Fd()), name, 0700); err != nil && !errors.Is(err, unix.EEXIST) {
		return nil, &os.PathError{Op: "mkdirat", Path: filepath.Join(parent.Name(), name), Err: err}
	}
	dir, err := openStoreDirAt(parent, name)
	if err != nil {
		return nil, err
	}
	if err := syncHeldDir(parent, fault, point); err != nil {
		_ = dir.Close()
		return nil, err
	}
	return dir, nil
}

func openRegularAt(dir *os.File, name string, flags int) (*os.File, error) {
	fd, err := unix.Openat(int(dir.Fd()), name, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, &os.PathError{Op: "openat", Path: filepath.Join(dir.Name(), name), Err: err}
	}
	file := os.NewFile(uintptr(fd), filepath.Join(dir.Name(), name))
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = file.Close()
		if err == nil {
			err = fmt.Errorf("not a regular file: %s", file.Name())
		}
		return nil, err
	}
	return file, nil
}

func atomicWrite(path, name string, data []byte, fault faultFunc, point string, noReplace bool) (published bool, err error) {
	dir, err := openStoreDir(path)
	if err != nil {
		return false, err
	}
	defer dir.Close()
	return atomicWriteAt(dir, name, data, fault, point, noReplace)
}

func atomicWriteAt(dir *os.File, name string, data []byte, fault faultFunc, point string, noReplace bool) (published bool, err error) {
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return false, err
	}
	temp := fmt.Sprintf(".tmp-%x", nonce)
	file, err := openRegularAt(dir, temp, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL)
	if err != nil {
		return false, err
	}
	defer func() {
		_ = file.Close()
		if !published && temp != "" {
			_ = unix.Unlinkat(int(dir.Fd()), temp, 0)
		}
	}()
	if err = inject(fault, point+".write"); err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = inject(fault, point+".file_sync")
	}
	if err == nil {
		err = file.Sync()
	}
	if err == nil {
		err = inject(fault, point+".close")
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return false, err
	}
	if err = inject(fault, point+".publish"); err != nil {
		return false, err
	}
	fd := int(dir.Fd())
	if noReplace {
		err = renameNoReplaceAt(fd, temp, fd, name)
		if errors.Is(err, unix.EEXIST) {
			if removeErr := unix.Unlinkat(fd, temp, 0); removeErr != nil {
				return false, removeErr
			}
			temp = ""
			return false, syncIncumbentBlob(dir, name, data, fault, point)
		}
	} else {
		err = unix.Renameat(fd, temp, fd, name)
	}
	if err != nil {
		return false, err
	}
	if err = inject(fault, point+".published"); err != nil {
		return true, err
	}
	return true, syncHeldDir(dir, fault, point+".dir_sync")
}

// Compare only at new publication, not on an admitted-reference read.
func syncIncumbentBlob(dir *os.File, name string, proposed []byte, fault faultFunc, point string) error {
	incumbent, err := openRegularAt(dir, name, unix.O_RDONLY)
	if err != nil {
		return errors.Join(ErrCollision, err)
	}
	defer incumbent.Close()
	stored, err := io.ReadAll(io.LimitReader(incumbent, int64(len(proposed))+1))
	if err != nil || !bytes.Equal(stored, proposed) {
		return errors.Join(ErrCollision, err)
	}
	if err := inject(fault, point+".reuse_file_sync"); err != nil {
		return err
	}
	if err := incumbent.Sync(); err != nil {
		return err
	}
	return syncHeldDir(dir, fault, point+".reuse_dir_sync")
}

func inject(fault faultFunc, point string) error {
	if fault != nil {
		return fault(point)
	}
	return nil
}

func syncHeldDir(dir *os.File, fault faultFunc, point string) error {
	if err := inject(fault, point); err != nil {
		return err
	}
	return dir.Sync()
}

func syncDirFault(path string, fault faultFunc, point string) error {
	dir, err := openStoreDir(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return syncHeldDir(dir, fault, point)
}
