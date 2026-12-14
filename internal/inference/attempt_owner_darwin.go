//go:build darwin && arm64 && cgo

package inference

/*
#include <errno.h>
#include <libproc.h>
#include <signal.h>
#include <sys/proc.h>
#include <sys/wait.h>
#include <unistd.h>

// A successful observation of a waitable child does not consume the wait.
static int chorus_darwin_waitable(pid_t child, int *ready) {
	siginfo_t info = {0};
	*ready = 0;
	int rc;
	do {
		rc = waitid(P_PID, (id_t)child, &info, WEXITED | WNOHANG | WNOWAIT);
	} while (rc == -1 && errno == EINTR);
	if (rc == -1) return errno;
	if (info.si_pid == 0) return 0;
	if (info.si_pid != child) return EIO;
	*ready = 1;
	return 0;
}

static int chorus_darwin_live_anchor(pid_t child) {
	pid_t group = getpgid(child);
	if (group < 0) return errno;
	pid_t session = getsid(child);
	if (session < 0) return errno;
	if (group != child || session != child || getpgrp() == child) return EINVAL;
	struct proc_bsdinfo info = {0};
	errno = 0;
	if (proc_pidinfo(child, PROC_PIDTBSDINFO, 0, &info, sizeof(info)) != sizeof(info)) {
		return errno != 0 ? errno : EIO;
	}
	if (info.pbi_pid != child || info.pbi_pgid != group || info.pbi_ppid != getpid() ||
	    info.pbi_status == 0) return EINVAL;
	if (info.pbi_status == SZOMB) return ESRCH;
	return 0;
}

// This is one bounded process-group sample, not proof of group closure.
static int chorus_darwin_sample(pid_t anchor, int *live) {
	enum { capacity = 512 };
	int pids[capacity] = {0};
	*live = 0;
	errno = 0;
	int n = proc_listpgrppids(anchor, pids, sizeof(pids));
	if (errno != 0) return errno;
	if (n <= 0) return ESRCH;
	if (n >= capacity) return EOVERFLOW;
	int anchor_seen = 0;
	for (int i = 0; i < n; ++i) {
		pid_t pid = (pid_t)pids[i];
		if (pid <= 1) return EIO;
		struct proc_bsdinfo info = {0};
		errno = 0;
		int bytes = proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &info, sizeof(info));
		if (bytes != sizeof(info) && errno == ESRCH) {
			// An unreaped exited process may be visible only to the zombie query.
			errno = 0;
			bytes = proc_pidinfo(pid, PROC_PIDTBSDINFO, 1, &info, sizeof(info));
			if (bytes == sizeof(info) && info.pbi_status != SZOMB) return EIO;
		}
		if (bytes != sizeof(info)) return errno != 0 ? errno : EIO;
		if (info.pbi_pid != pid || info.pbi_pgid != anchor || info.pbi_status == 0) return EIO;
		if (pid == anchor) {
			if (anchor_seen || info.pbi_ppid != getpid() || info.pbi_status != SZOMB) return EIO;
			anchor_seen = 1;
		} else if (info.pbi_status != SZOMB) {
			++*live;
		}
	}
	return anchor_seen ? 0 : ESRCH;
}
*/
import "C"

import (
	"os"
	"os/exec"
	"syscall"
)

func darwinChildWaitable(pid int) (bool, error) {
	if pid <= 1 || int(C.pid_t(pid)) != pid {
		return false, syscall.EINVAL
	}
	var ready C.int
	if n := C.chorus_darwin_waitable(C.pid_t(pid), &ready); n != 0 {
		return false, syscall.Errno(n)
	}
	return ready == 1, nil
}

func darwinLiveAnchor(pid int) error {
	if pid <= 1 || int(C.pid_t(pid)) != pid {
		return syscall.EINVAL
	}
	if n := C.chorus_darwin_live_anchor(C.pid_t(pid)); n != 0 {
		return syscall.Errno(n)
	}
	return nil
}

// The owner has not reaped the authenticated anchor when it calls this. A
// successful empty live count is point-in-time group evidence only.
func darwinGroupLiveCount(anchor int) (int, error) {
	if waitable, err := darwinChildWaitable(anchor); err != nil {
		return 0, err
	} else if !waitable {
		return 0, syscall.EAGAIN
	}
	var count C.int
	if n := C.chorus_darwin_sample(C.pid_t(anchor), &count); n != 0 {
		return 0, syscall.Errno(n)
	}
	return int(count), nil
}

// darwinAnchor is driven by one owner loop. There is no way to construct its
// live custody from recorded evidence. No other code may wait on the command.
type darwinAnchor struct {
	cmd                          *exec.Cmd
	authenticated, lost, retired bool
}

func startDarwinAnchor(cmd *exec.Cmd) (*darwinAnchor, error) {
	if cmd == nil || cmd.Process != nil || cmd.SysProcAttr != nil {
		return nil, syscall.EINVAL
	}
	// cmd.Wait must wait only for the owned child, not for arbitrary I/O.
	for _, stream := range []any{cmd.Stdin, cmd.Stdout, cmd.Stderr} {
		if stream != nil {
			if f, ok := stream.(*os.File); !ok || f == nil {
				return nil, syscall.EINVAL
			}
		}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &darwinAnchor{cmd: cmd}, nil
}

func (a *darwinAnchor) authenticate() error {
	if a == nil || a.retired || a.lost || a.cmd == nil || a.cmd.Process == nil || a.authenticated {
		return syscall.EPERM
	}
	if err := darwinLiveAnchor(a.cmd.Process.Pid); err != nil {
		return err
	}
	a.authenticated = true
	return nil
}

// The group identifier remains pinned by the original unreaped session/group
// leader. For live targets recheck identity. Do not retarget after a failed
// check or issue a signal from a restored observation.
func (a *darwinAnchor) groupAuthority() (int, bool, error) {
	if a == nil || a.retired || !a.authenticated {
		return 0, false, syscall.EPERM
	}
	pid := a.cmd.Process.Pid
	waitable, err := checkDarwinGroupAuthority(pid, darwinChildWaitable, darwinLiveAnchor)
	if err != nil {
		if err != syscall.EAGAIN {
			a.lost = true
			a.authenticated = false
		}
		return 0, false, err
	}
	return pid, waitable, nil
}

func checkDarwinGroupAuthority(pid int, wait func(int) (bool, error), live func(int) error) (bool, error) {
	if exited, err := wait(pid); exited || err != nil {
		return exited, err
	}
	err := live(pid)
	if err != syscall.ESRCH {
		return false, err
	}
	// Darwin can remove an exiting anchor from live lookup before the
	// non-reaping wait observes it. Do not signal in that interval. Only
	// a live direct-child wait can distinguish it from lost ownership.
	if exited, err := wait(pid); exited || err != nil {
		return exited, err
	}
	return false, syscall.EAGAIN
}

func (a *darwinAnchor) signalGroup(sig syscall.Signal) error {
	if sig != syscall.SIGTERM && sig != syscall.SIGKILL {
		return syscall.EINVAL
	}
	pid, _, err := a.groupAuthority()
	if err != nil {
		return err
	}
	return syscall.Kill(-pid, sig)
}

func (a *darwinAnchor) sample() (int, error) {
	pid, waitable, err := a.groupAuthority()
	if err != nil {
		return 0, err
	}
	if !waitable {
		return 0, syscall.EAGAIN
	}
	return darwinGroupLiveCount(pid)
}

func (a *darwinAnchor) join() error {
	if a == nil || a.retired || a.cmd == nil || a.cmd.Process == nil {
		return syscall.EPERM
	}
	waitable, err := darwinChildWaitable(a.cmd.Process.Pid)
	if err != nil {
		return err
	}
	if !waitable {
		return syscall.EAGAIN
	}
	a.retired = true
	return a.cmd.Wait()
}
