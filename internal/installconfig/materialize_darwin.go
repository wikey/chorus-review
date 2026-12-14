//go:build darwin

package installconfig

import "golang.org/x/sys/unix"

const directoryOpenFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
const renameNoReplaceFlag = unix.RENAME_EXCL

func renameAtNoReplace(call linuxRenameCall) error {
	return unix.RenameatxNp(call.oldDirFD, call.oldName, call.newDirFD, call.newName, uint32(call.flags))
}

func syncDirectoryFD(fd int) error { return unix.Fsync(fd) }
