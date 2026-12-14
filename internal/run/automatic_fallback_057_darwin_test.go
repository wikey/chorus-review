//go:build darwin && arm64 && cgo

package run

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDarwinAutomaticFallbackRefusesAfterPrimaryPreflight057(t *testing.T) {
	client := buildFixture(t)
	for _, tc := range []struct {
		name    string
		healthy bool
	}{
		{"healthy_target_control", true},
		{"refused_primary_no_automatic_successor", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("CHORUS_FIXTURE_COUNT_FILE", filepath.Join(root, "calls"))
			selection := fallbackSelection(t, root, client, "launch-refused", 1)
			if tc.healthy {
				// Keep the same profile and alternative. Only the primary's
				// executable changes to the audited healthy fixture.
				primary := fixtureTargetV3(t, "primary", "fixture-v1", client, nil, 15000)
				selection.Roles[0].Targets[0], selection.Target = primary, primary
			}
			fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection)
			result, err := (Service{}).Sing(t.Context(), fixture.Input)
			if result.Run == nil {
				t.Fatalf("Review did not record its initial authority: %+v %v", result, err)
			}
			path := *result.Run
			log, readErr := ReadReducedRunLogV2(mustReader(t, path), path)
			if readErr != nil || log.FirstUnreadable != nil {
				t.Fatalf("cannot inspect Review authority: %v %+v", readErr, log.FirstUnreadable)
			}
			if len(log.State.AssignmentExecution.Assignments) != 1 || len(log.State.Calls) != 1 {
				t.Fatalf("unexpected successor or missing primary: assignments=%d authorized=%d", len(log.State.AssignmentExecution.Assignments), len(log.State.Calls))
			}
			for _, call := range log.State.Calls {
				if call.Target != "primary" {
					t.Fatalf("authorized unexpected target %q", call.Target)
				}
			}
			if tc.healthy {
				if err != nil || readRunState(t, path).ReviewControl.CompletedReviewRef == nil || questionAttemptLaunches051(t, root) != 1 {
					t.Fatalf("healthy target did not complete one audited attempt: %+v %v", result, err)
				}
				return
			}
			if !errors.Is(err, errCleanupCapacityUnestablished) || !strings.Contains(err.Error(), "native_scoped_advancement_unestablished") {
				t.Fatalf("unexpected native fallback disposition: %+v %v", result, err)
			}
			if _, err := os.Lstat(filepath.Join(root, "calls")); !os.IsNotExist(err) {
				t.Fatalf("preflight refusal invoked a client, or the start counter is unreadable: %v", err)
			}
		})
	}
}
