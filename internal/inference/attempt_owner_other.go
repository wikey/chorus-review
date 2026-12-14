//go:build !linux && !(darwin && arm64 && cgo)

package inference

// RunAttemptOwnerPrivateMode explicitly rejects this Linux-only private mode.
func RunAttemptOwnerPrivateMode(args []string) (bool, int) {
	if len(args) > 0 {
		switch args[0] {
		case "--chorus-private-attempt-owner-probe", "--chorus-private-darwin-attempt-owner", "--chorus-private-darwin-attempt-anchor":
			return true, 2
		}
	}
	return false, 0
}
