package cli

import (
	"testing"

	"golang.org/x/sys/unix"
)

func requireAttachedPIDTrace(*testing.T) {}

func openAttachedPIDTrace(pid int) (int, error) { return unix.PidfdOpen(pid, 0) }
func signalAttachedPIDTrace(fd int, sig unix.Signal) error {
	return unix.PidfdSendSignal(fd, sig, nil, 0)
}
