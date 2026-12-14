//go:build !linux

package inference

import "syscall"

// Only the Linux legacy launcher has a non-reaping owner wait. Report
// unavailable so the common pre-spawn check stops before creating a child.
func waitLaunchedChild(int) (bool, error) {
	return false, syscall.ENOSYS
}
