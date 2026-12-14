//go:build linux

package inference

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func waitLaunchedChild(pid int) (bool, error) {
	for {
		var info unix.Siginfo
		err := unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT|unix.WNOHANG, nil)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil {
			return false, os.NewSyscallError("waitid", err)
		}
		return info.Signo != 0, nil
	}
}
