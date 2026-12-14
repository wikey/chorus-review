package inference

import (
	"context"
	"testing"
	"time"
)

// Negative response histories cannot borrow an earlier affirmative closure.
// Every case runs the real helper/client and changes only receiver input.
func TestAttemptOwnerTerminalResponsesFailClosed(t *testing.T) {
	for _, mode := range []string{"negative-final", "negative-proposal", "proposal-start-mismatch", "duplicate-final", "post-final-status", "post-final-proposal"} {
		t.Run(mode, func(t *testing.T) {
			owner := prepareOwnerForTest(t, ownerInvocationForTest(t, "/bin/true", "/bin/true"), 3*time.Second, 5*time.Second)
			if owner.Start(context.Background()) != ownerKnownStarted {
				t.Fatal("actual selected client did not start")
			}
			changed := false
			owner.dropFrame = func(frame ownerFrame) bool {
				if frame.Kind == "SEAL_PROPOSE" && mode == "negative-proposal" {
					*frame.Closed = false
					changed = true
				}
				if frame.Kind == "SEAL_PROPOSE" && mode == "proposal-start-mismatch" {
					*frame.Started = false
					changed = true
				}
				if frame.Kind != "FINAL" {
					return false
				}
				if mode == "negative-final" {
					*frame.Closed = false
					changed = true
				}
				if mode == "duplicate-final" || mode == "post-final-status" || mode == "post-final-proposal" {
					extra := frame
					extra.Sequence++
					if mode == "post-final-status" {
						extra.Kind, extra.Closed, extra.ControlValid = "CLIENT_STATUS", nil, nil
					}
					if mode == "post-final-proposal" {
						extra.Kind, extra.ExitCode, extra.ExitSignal, extra.ControlValid = "SEAL_PROPOSE", nil, "", nil
					}
					owner.mu.Lock()
					owner.pending = &extra
					owner.mu.Unlock()
					changed = true
				}
				return false
			}
			result := owner.Finish()
			if !changed || result.EstablishedComplete() {
				t.Fatalf("negative terminal history established completion: changed=%t result=%+v", changed, result)
			}
			if result.StartKnown != ownerKnownStarted || !result.ProcessStatusKnown || result.ExitCode == nil || *result.ExitCode != 0 || !result.HelperJoined {
				t.Fatalf("invalid terminal history erased actual start/status/join facts: %+v", result)
			}
		})
	}
}
