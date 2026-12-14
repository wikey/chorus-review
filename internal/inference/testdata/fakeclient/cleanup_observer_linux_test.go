package main

import "golang.org/x/sys/unix"

func observeFixtureChild(pid int) (live, exitedAndReaped bool, err error) {
	var info unix.Siginfo
	err = unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT|unix.WNOHANG, nil)
	return err == nil && info.Signo == 0, false, err
}
