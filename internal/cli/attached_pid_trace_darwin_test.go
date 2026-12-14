package cli

import (
	"testing"

	"golang.org/x/sys/unix"
)

func requireAttachedPIDTrace(t *testing.T) {
	t.Helper()
	t.Skip("this attached Linux trace requires procfs and pidfds")
}

func openAttachedPIDTrace(int) (int, error)         { return -1, unix.ENOSYS }
func signalAttachedPIDTrace(int, unix.Signal) error { return unix.ENOSYS }
