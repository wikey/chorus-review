package cli

import (
	"strconv"

	"github.com/wikey/chorus-review/internal/progress"
	"golang.org/x/sys/unix"
)

type linuxProgressSink struct{ fd int }

func (s *linuxProgressSink) TryFrame(frame string) bool {
	if s.fd < 3 || len(frame) == 0 || len(frame) > progress.MaxFrame || frame[len(frame)-1] != '\n' {
		return false
	}
	// The private fd is nonblocking and above stderr/stdout. A refusal or
	// partial frame disables delivery without a retry or a signal change.
	n, err := unix.Write(s.fd, []byte(frame))
	return err == nil && n == len(frame)
}

func (s *linuxProgressSink) Close() {
	if s.fd >= 3 {
		_ = unix.Close(s.fd)
		s.fd = -1
	}
}

func openAttachedProgress(stderrFD int) progress.Sink {
	return openLinuxProgress(stderrFD, "/proc/self/fd")
}

func openLinuxProgress(stderrFD int, procFDDir string) progress.Sink {
	var original unix.Stat_t
	if unix.Fstat(stderrFD, &original) != nil {
		return nil
	}
	status, err := unix.FcntlInt(uintptr(stderrFD), unix.F_GETFL, 0)
	if err != nil || !writableProgressFD(status) {
		return nil
	}
	device, ok := eligibleProgressFD(stderrFD, original)
	if !ok {
		return nil
	}
	dir, err := unix.Open(procFDDir, unix.O_DIRECTORY|unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil
	}
	defer unix.Close(dir)
	if !progressFilesystem(dir, unix.PROC_SUPER_MAGIC) {
		return nil
	}
	// Opening the procfs descriptor link creates another open description
	// for these endpoint kinds. Dup would share the original status flags.
	fd, err := unix.Openat(dir, strconv.Itoa(stderrFD), unix.O_WRONLY|unix.O_CLOEXEC|unix.O_NONBLOCK|unix.O_NOCTTY, 0)
	if err != nil {
		return nil
	}
	if !checkProgressReopen(stderrFD, status, original, device, fd) || !linuxProgressPeerAvailable(fd) {
		_ = unix.Close(fd)
		return nil
	}
	return &linuxProgressSink{fd: fd}
}

// Reopen can succeed for a pipe whose last reader has already closed.
// Keep saturated (non-writable) peers eligible, but reject known dead peers.
func linuxProgressPeerAvailable(fd int) bool {
	poll := [1]unix.PollFd{{Fd: int32(fd), Events: unix.POLLOUT}}
	_, err := unix.Poll(poll[:], 0)
	return err == nil && poll[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) == 0
}

func checkProgressReopen(originalFD, originalStatus int, original unix.Stat_t, device int, fd int) bool {
	if fd < 3 || fd == originalFD {
		return false
	}
	var reopened, now unix.Stat_t
	if unix.Fstat(fd, &reopened) != nil || unix.Fstat(originalFD, &now) != nil || !sameProgressEndpoint(original, reopened) || !sameProgressEndpoint(original, now) {
		return false
	}
	if peer, ok := eligibleProgressFD(fd, reopened); !ok || peer != device {
		return false
	}
	if peer, ok := eligibleProgressFD(originalFD, now); !ok || peer != device {
		return false
	}
	flags, statusErr := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	local, localErr := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0)
	inherited, inheritedErr := unix.FcntlInt(uintptr(originalFD), unix.F_GETFL, 0)
	return statusErr == nil && localErr == nil && inheritedErr == nil && inherited == originalStatus &&
		flags&unix.O_ACCMODE == unix.O_WRONLY && flags&unix.O_NONBLOCK != 0 && local&unix.FD_CLOEXEC != 0
}

func sameProgressEndpoint(a, b unix.Stat_t) bool {
	return a.Dev == b.Dev && a.Ino == b.Ino && a.Rdev == b.Rdev && a.Mode&unix.S_IFMT == b.Mode&unix.S_IFMT
}

func writableProgressFD(flags int) bool {
	mode := flags & unix.O_ACCMODE
	return flags&unix.O_PATH == 0 && (mode == unix.O_WRONLY || mode == unix.O_RDWR)
}

func eligibleProgressFD(fd int, st unix.Stat_t) (int, bool) {
	switch st.Mode & unix.S_IFMT {
	case unix.S_IFIFO:
		// Named FIFOs have the same file type but live on a different
		// filesystem. Do not guess from a procfs link's printed name.
		return 0, progressFilesystem(fd, unix.PIPEFS_MAGIC)
	case unix.S_IFCHR:
		if _, err := unix.IoctlGetTermios(fd, unix.TCGETS); err != nil {
			return 0, false
		}
		// A PTY master may reopen through ptmx to a new peer even when its
		// inode matches. Only an actual terminal/slave can qualify here.
		if _, err := unix.IoctlGetInt(fd, unix.TIOCGPTN); err != unix.ENOTTY {
			return 0, false
		}
		device, err := unix.IoctlGetInt(fd, unix.TIOCGDEV)
		return device, err == nil
	default:
		return 0, false
	}
}

func progressFilesystem(fd, magic int) bool {
	var stat unix.Statfs_t
	return unix.Fstatfs(fd, &stat) == nil && int(stat.Type) == magic
}
