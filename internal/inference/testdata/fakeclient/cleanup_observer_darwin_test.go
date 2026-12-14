package main

import "syscall"

// This only checks the fixture's exact direct child, which cooperatively
// stays alive before release. If a faulty submit path leaves an exited child,
// the nonblocking wait consumes that one child's status and the test fails.
func observeFixtureChild(pid int) (live, exitedAndReaped bool, err error) {
	var status syscall.WaitStatus
	child, err := syscall.Wait4(pid, &status, syscall.WNOHANG, nil)
	return err == nil && child == 0, err == nil && child == pid, err
}
