//go:build linux

package installconfig

import "golang.org/x/sys/unix"

const directoryOpenFlags = unix.O_PATH | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
const renameNoReplaceFlag = unix.RENAME_NOREPLACE

func renameAtNoReplace(call linuxRenameCall) error {
	return unix.Renameat2(call.oldDirFD, call.oldName, call.newDirFD, call.newName, call.flags)
}

// An O_PATH descriptor names the held directory but cannot be synced itself.
func syncDirectoryFD(fd int) error {
	dir, err := unix.Openat(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(dir)
	return unix.Fsync(dir)
}
