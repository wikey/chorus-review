package run

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

// Test055CounselWaveHeldRoleLocalCallPolicy holds real fixture clients to
// observe the unchanged Counsel call policy under the changed role-local v2
// construction. The recorded responses carry the controlled classification
// script (mixed resolution bases and one proposed bundle), so any
// classification-based call change — an extra or missing member, a
// classification gate, or a peer-completion dependency — fails here. The
// matching scheduler evidence for review/ballots/options waves is reused from
// TestCompositionNativeBatchMatrix; this file adds the changed-path
// observations over the v2 Counsel wave itself.
func Test055CounselWaveHeldRoleLocalCallPolicy(t *testing.T) {
	for _, spec := range []struct {
		name     string
		capacity int
	}{
		{"capacity_one_larger_roster", 1},
		{"capacity_two_filled_batch_and_cleanup_barrier", 2},
	} {
		t.Run(spec.name, func(t *testing.T) {
			noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
			after := func(t *testing.T, root, installed, path string, _ State, _ semanticQuestionBriefV1) {
				dir := t.TempDir()
				script := filepath.Join(root, "offline-fixture")
				wrapper, e := os.ReadFile(script)
				if e != nil {
					t.Fatal(e)
				}
				changed := bytes.Replace(wrapper, []byte("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX=review"), []byte("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX=framing-counsel-\nexport CHORUS_FIXTURE_PARALLEL_DIR="+fmt.Sprintf("%q", dir)), 1)
				if bytes.Equal(wrapper, changed) {
					t.Fatal("held counsel fixture did not switch off completed Review")
				}
				if e = os.WriteFile(script, changed, 0700); e != nil {
					t.Fatal(e)
				}
				defer func() { _ = os.WriteFile(filepath.Join(dir, "release-all"), nil, 0600) }()
				// One-invocation semantics: the answers cue already dispatched
				// Counsel, so the bounded-dispatch witness holds the wave's
				// replay. Cut the legal log before the Counsel stage's first
				// recorded entry; the replay sing re-dispatches the wave
				// through the held fixture.
				rawLog, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
				if e != nil {
					t.Fatal(e)
				}
				captured, e := ReadReducedRunLogV2(mustReader(t, path), path)
				if e != nil || captured.FirstUnreadable != nil {
					t.Fatal(e)
				}
				cut := 0
				for index, entry := range captured.Entries {
					if entry.StepRef != nil && *entry.StepRef == "framing_counsel" {
						cut = index
						break
					}
				}
				if cut == 0 {
					t.Fatal("held counsel lacks a cuttable dispatch boundary")
				}
				if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(bytes.SplitAfter(rawLog, []byte{'\n'})[:cut], nil), 0600); e != nil {
					t.Fatal(e)
				}
				type outcome struct {
					output []byte
					err    error
				}
				done := make(chan outcome, 1)
				go func() {
					out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
					done <- outcome{out, e}
				}()
				await := func(want int) []heldFixtureEvent {
					deadline := time.Now().Add(20 * time.Second)
					for {
						starts := heldStarts(t, dir)
						if len(starts) >= want {
							return starts
						}
						select {
						case result := <-done:
							t.Fatalf("held counsel ended before %d starts: %s %v", want, result.output, result.err)
						default:
						}
						if time.Now().After(deadline) {
							t.Fatalf("held counsel started %d want %d", len(starts), want)
						}
						time.Sleep(3 * time.Millisecond)
					}
				}
				release := func(task string) {
					if e := os.WriteFile(filepath.Join(dir, "release-"+task), nil, 0600); e != nil {
						t.Fatal(e)
					}
				}
				if spec.capacity == 1 {
					// Configured capacity one against a three-role roster: the
					// stage cap admits exactly one member at a time.
					first := await(1)
					time.Sleep(35 * time.Millisecond)
					if count := len(heldStarts(t, dir)); count != 1 {
						t.Fatalf("captured one-slot policy permitted %d held peers", count)
					}
					release(first[0].task)
					next := await(2)
					release(next[1].task)
					last := await(3)
					release(last[2].task)
				} else {
					// The non-final first batch fills to the stage cap with
					// simultaneous independent role-local calls: both members
					// run while neither has completed, so no member's dispatch
					// depends on a peer's completion.
					first := await(2)
					time.Sleep(35 * time.Millisecond)
					if count := len(heldStarts(t, dir)); count != 2 {
						t.Fatalf("captured two-slot policy permitted %d held peers", count)
					}
					release(first[0].task)
					time.Sleep(35 * time.Millisecond)
					if count := len(heldStarts(t, dir)); count != 2 {
						t.Fatalf("next counsel batch launched before first batch settled: %d", count)
					}
					release(first[1].task)
					last := await(3)
					release(last[2].task)
				}
				select {
				case result := <-done:
					if result.err != nil {
						t.Fatalf("held counsel failed to drain: %s %v", result.output, result.err)
					}
				case <-time.After(20 * time.Second):
					t.Fatal("held counsel did not drain")
				}
				final := readRunState(t, path)
				step := stepByRef(&final, "framing_counsel")
				if step == nil || step.Status != "completed" || len(step.Attempts) < 12 {
					t.Fatalf("held counsel lost admitted peers: %+v", step)
				}
				// Changed-path observation: every settled member carries the
				// recorded v2 classification, the call count stays the roster
				// count, and each member made exactly one call.
				reader := mustReader(t, path)
				members := 0
				bases := map[string]bool{}
				for _, row := range final.AssignmentExecution.Assignments {
					if row.Status != "selected" || row.SelectedValueRef == nil {
						continue
					}
					owner, e := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
					if e != nil || owner.StepRef != "framing_counsel" {
						continue
					}
					if len(row.AttemptRefs) != 1 {
						t.Fatalf("classification changed the Counsel call policy: settled member made %d attempts", len(row.AttemptRefs))
					}
					members++
					attempt, e := readJSON[inferenceAttemptWire](reader, row.AttemptRefs[0])
					if e != nil || attempt.AdmissionFactRef == nil {
						t.Fatalf("held Counsel member lacks admitted response: %v", e)
					}
					admission, e := readJSON[ModelCallAdmissionV1](reader, *attempt.AdmissionFactRef)
					if e != nil || admission.StructuredValueRef == nil {
						t.Fatalf("held Counsel member lacks an admitted structured value: %v", e)
					}
					payload, e := readJSON[deliberate.ProblemCounselV2](reader, *admission.StructuredValueRef)
					if e != nil {
						t.Fatalf("held Counsel response is not the recorded v2 value: %v", e)
					}
					for _, item := range payload.Items {
						bases[item.ResolutionBasis] = true
					}
					if len(payload.Bundles) != 1 || payload.Bundles[0].BundleRef != "controlled-bundle-01" || len(payload.Bundles[0].ItemRefs) != 2 {
						t.Fatalf("held Counsel response lost the controlled bundle script: %+v", payload.Bundles)
					}
				}
				if members != 3 {
					t.Fatalf("classification changed the Counsel call count: %d settled members, want roster 3", members)
				}
				if len(bases) < 2 {
					t.Fatalf("held admitted Counsel responses lack mixed resolution bases: %v", bases)
				}
			}
			exerciseCompositionLegacyCutoverWithCapacity(t, 4, false, false, "", spec.capacity, noop, after)
		})
	}
}
