//go:build cgo

package cli

/*
#include <fcntl.h>
#include <sys/ioctl.h>
#include <sys/param.h>

static int chorus_terminal_path(int fd, char *path) {
	return fcntl(fd, F_GETPATH, path);
}

static int chorus_pty_peer(int fd, char *path) {
	return ioctl(fd, TIOCPTYGNAME, path);
}
*/
import "C"

import (
	"strings"

	"github.com/wikey/chorus-review/internal/progress"
	"golang.org/x/sys/unix"
)

type darwinProgressSink struct{ fd int }

func (s *darwinProgressSink) TryFrame(frame string) bool {
	if s.fd < 3 || len(frame) == 0 || len(frame) > progress.MaxFrame || frame[len(frame)-1] != '\n' {
		return false
	}
	// A partial tty write cannot be withdrawn. Do not retry it.
	n, err := unix.Write(s.fd, []byte(frame))
	return err == nil && n == len(frame)
}

func (s *darwinProgressSink) Close() {
	if s.fd >= 3 {
		_ = unix.Close(s.fd)
		s.fd = -1
	}
}

func openAttachedProgress(originalFD int) progress.Sink {
	var original unix.Stat_t
	if unix.Fstat(originalFD, &original) != nil || original.Mode&unix.S_IFMT != unix.S_IFCHR {
		return nil
	}
	status, err := unix.FcntlInt(uintptr(originalFD), unix.F_GETFL, 0)
	if mode := status & unix.O_ACCMODE; err != nil || (mode != unix.O_WRONLY && mode != unix.O_RDWR) {
		return nil
	}
	path := darwinProgressTTYPath(originalFD)
	if path == "" {
		return nil
	}
	fd, err := unix.Open(path, unix.O_WRONLY|unix.O_NONBLOCK|unix.O_NOCTTY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil
	}
	if !verifyDarwinProgressTTY(originalFD, status, original, fd, path) {
		_ = unix.Close(fd)
		return nil
	}
	return &darwinProgressSink{fd: fd}
}

func darwinProgressTTYPath(fd int) string {
	var fs unix.Statfs_t
	if unix.Fstatfs(fd, &fs) != nil || unix.ByteSliceToString(fs.Fstypename[:]) != "devfs" ||
		unix.ByteSliceToString(fs.Mntonname[:]) != "/dev" {
		return ""
	}
	if _, err := unix.IoctlGetTermios(fd, unix.TIOCGETA); err != nil || darwinPTYPeer(fd) != "" {
		return ""
	}
	var path [C.MAXPATHLEN]C.char
	if C.chorus_terminal_path(C.int(fd), &path[0]) != 0 {
		return ""
	}
	end := 0
	for end < len(path) && path[end] != 0 {
		end++
	}
	p := C.GoStringN(&path[0], C.int(end))
	name, ok := strings.CutPrefix(p, "/dev/")
	// Exclude multiplexer/alias devices and anything other than one direct
	// devfs node. Reopening a multiplexer can select a different endpoint.
	if end == len(path) || !ok || name == "" || name == "." || name == ".." || strings.Contains(name, "/") ||
		name == "tty" || name == "console" || strings.HasPrefix(name, "pty") || name == "ptmx" {
		return ""
	}
	return p
}

func darwinPTYPeer(fd int) string {
	// TIOCPTYGNAME writes 128 bytes and is a master-only ioctl.
	var name [128]C.char
	if C.chorus_pty_peer(C.int(fd), &name[0]) != 0 {
		return ""
	}
	for i, c := range name {
		if c == 0 {
			return C.GoStringN(&name[0], C.int(i))
		}
	}
	return ""
}

func verifyDarwinProgressTTY(originalFD, originalStatus int, original unix.Stat_t, fd int, path string) bool {
	if fd < 3 || fd == originalFD || darwinProgressTTYPath(fd) != path || darwinProgressTTYPath(originalFD) != path {
		return false
	}
	var reopened, now unix.Stat_t
	if unix.Fstat(fd, &reopened) != nil || unix.Fstat(originalFD, &now) != nil ||
		!sameDarwinTTY(original, reopened) || !sameDarwinTTY(original, now) {
		return false
	}
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	local, localErr := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0)
	inherited, inheritedErr := unix.FcntlInt(uintptr(originalFD), unix.F_GETFL, 0)
	poll := [1]unix.PollFd{{Fd: int32(fd), Events: unix.POLLOUT}}
	_, pollErr := unix.Poll(poll[:], 0)
	return err == nil && localErr == nil && inheritedErr == nil && inherited == originalStatus &&
		flags&unix.O_ACCMODE == unix.O_WRONLY && flags&unix.O_NONBLOCK != 0 && local&unix.FD_CLOEXEC != 0 &&
		pollErr == nil && poll[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) == 0
}

func sameDarwinTTY(a, b unix.Stat_t) bool {
	return b.Mode&unix.S_IFMT == unix.S_IFCHR && a.Dev == b.Dev && a.Ino == b.Ino && a.Rdev == b.Rdev
}
