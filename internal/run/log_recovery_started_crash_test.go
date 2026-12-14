package run

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// These are synthetic legal-log cuts of a genuine current native producer,
// not controller-death or original-provider qualification.
func TestAcceptedMixedRecoveryStartedAttemptNeverReplaysAfterCrash(t *testing.T) {
	for _, evidence := range []string{"bound-result", "missing-result"} {
		t.Run(evidence, func(t *testing.T) {
			f := setupMixedRecoveryFixture(t)
			if _, err := submitReviewCue(t, f.run, f.interaction, mixedRecoveryAnswer(f, "dispatch_target")); err != nil {
				t.Fatal(err)
			}
			admitted, err := ReadReducedRunLogV2(f.reader, f.run)
			if err != nil || admitted.FirstUnreadable != nil {
				t.Fatal(err)
			}
			logPath := filepath.Join(f.run, store.RunLogV2Name)
			wire, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			answer, cut := 0, 0
			for i, entry := range admitted.Entries {
				if entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == f.interaction {
					answer = i + 1
				}
				if answer > 0 && i+1 > answer && entry.Kind == "attempt_started" {
					cut = i + 1
					break
				}
			}
			if cut == 0 {
				t.Fatal("accepted mixed answer did not start its captured retry")
			}
			start := admitted.Entries[cut-1]
			binding, ok := attemptResultBindingAtStart(start)
			checkpoint, applicable := attemptResultCheckpointPath(f.reader, binding)
			if !ok || !applicable {
				t.Fatal("common native dispatch lacks its exact result binding")
			}
			if info, err := os.Lstat(checkpoint); err != nil || !info.Mode().IsRegular() {
				t.Fatal("naturally produced exact bound result is absent", err)
			}
			if evidence == "missing-result" {
				if err := os.Remove(checkpoint); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Lstat(checkpoint); !os.IsNotExist(err) {
					t.Fatal("named missing-result fault was not actually established", err)
				}
			}
			prefix := bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil)
			if err := os.WriteFile(logPath, prefix, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(filepath.Join(f.run, "state.yaml")); !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if err := os.Remove(f.responsePath); err != nil {
				t.Fatal(err)
			}
			before := managedBytes(t, f.run)
			result, continueErr := (Service{}).Continue(context.Background(), f.run)
			if evidence == "missing-result" {
				// Public physical refusal precedes even logical interruption repair;
				// no extra fact can discharge this unknown physical obligation.
				reopened, err := ReadReducedRunLogV2(f.reader, f.run)
				if !errors.Is(continueErr, errCleanupCapacityUnestablished) || err != nil || reopened.FirstUnreadable != nil || len(reopened.Entries) != cut {
					t.Fatalf("unknown original occupancy admitted continuation: %v read=%v", continueErr, err)
				}
				if !reflect.DeepEqual(before, managedBytes(t, f.run)) {
					t.Fatal("unknown occupancy changed managed operands or original start facts")
				}
				return
			}
			if continueErr != nil {
				t.Fatal("exact bound result did not permit current-descendant recovery", continueErr)
			}
			reopened, err := ReadReducedRunLogV2(f.reader, f.run)
			if err != nil || reopened.FirstUnreadable != nil {
				t.Fatal("started attempt cut no longer reads", err)
			}
			if accepted := reopened.State.Interactions[f.interaction]; accepted.Answer == nil || len(accepted.Supplies) != 1 {
				t.Fatalf("post-answer recovery rolled back accepted answer or supply: %+v", accepted)
			}
			started := start.Facts["attempt_id"].(string)
			attempt, ok := reopened.State.Attempts[started]
			if !ok || attempt.Status == "running" || attempt.Outcome != "interrupted" {
				t.Fatalf("started attempt reopened as replayable or semantically accepted: %+v", attempt)
			}
			seen := 0
			for _, entry := range reopened.Entries {
				if entry.Kind == "attempt_started" && entry.Facts["attempt_id"] == started {
					seen++
				}
			}
			state := stateFromReducedRunLogV2(reopened.State)
			if seen != 1 || state.PendingInteraction == nil || state.PendingInteraction.InteractionRef == f.interaction || result.PendingInteraction == nil {
				t.Fatalf("started descendant replayed or lost fresh recovery: starts=%d pending=%+v result=%+v", seen, state.PendingInteraction, result)
			}
			pending := reopened.State.Interactions[state.PendingInteraction.InteractionRef]
			if pending.Recovery == nil || len(pending.Recovery.Failures) != 1 || pending.Recovery.Failures[0].Assignment != attempt.Assignment {
				t.Fatal("repeated recovery selected an ancestor or an accepted supplied peer")
			}
			// Complete another REAL public recovery after the synthetic interruption
			// of the retargeted call. Merely presenting this pending is insufficient
			// to prove that retry uses the CURRENT leaf rather than its ancestor.
			current, err := readJSON[AssignmentV1](f.reader, attempt.Assignment)
			if err != nil {
				t.Fatal(err)
			}
			currentRequest, _, currentRequestRef, err := readCapturedFramingRequestV8(f.reader, attempt.Assignment, stepByRef(&state, f.step).Inputs)
			if err != nil || currentRequest.Target.TargetRef != f.target {
				t.Fatal("interrupted call was not actually retargeted", err)
			}
			secondID := state.PendingInteraction.InteractionRef
			if _, err := submitReviewCue(t, f.run, secondID, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": attempt.Assignment, "action": "retry_same_target"}}}); err != nil {
				t.Fatal("current retargeted descendant retry", err)
			}
			final, err := ReadReducedRunLogV2(f.reader, f.run)
			if err != nil || final.FirstUnreadable != nil {
				t.Fatal("second descendant recovery log", err)
			}
			accepted := final.State.Interactions[secondID]
			if accepted.Open || accepted.Answer == nil {
				t.Fatal("second recovery lacks its actual accepted answer")
			}
			finalState := stateFromReducedRunLogV2(final.State)
			found := 0
			for _, row := range finalState.AssignmentExecution.Assignments {
				if row.DecisionRef == nil {
					continue
				}
				decision, err := readJSON[AssignmentDecisionV1](f.reader, *row.DecisionRef)
				if err != nil {
					t.Fatal(err)
				}
				if decision.AnswerRef == nil || *decision.AnswerRef != *accepted.Answer {
					continue
				}
				owner, err := readJSON[AssignmentV1](f.reader, row.AssignmentArtifactRef)
				if err != nil {
					t.Fatal(err)
				}
				next, _, nextRef, err := readCapturedFramingRequestV8(f.reader, row.AssignmentArtifactRef, stepByRef(&finalState, f.step).Inputs)
				if err != nil {
					t.Fatal(err)
				}
				if row.Status != "selected" || next.Target.TargetRef != f.target || owner.PredecessorAssignmentRef == nil || *owner.PredecessorAssignmentRef != current.AssignmentRef || decision.PredecessorAssignmentRef == nil || *decision.PredecessorAssignmentRef != attempt.Assignment || decision.Action != "retry_same_target" || decision.SelectedTargetRef != f.target || owner.AttemptNumber != current.AttemptNumber+1 {
					t.Fatal("second retry lost actual current target/answer/predecessor/selected joins")
				}
				if row.AssignmentArtifactRef == attempt.Assignment || owner.AssignmentRef == current.AssignmentRef || owner.TaskRef == current.TaskRef || row.DecisionRef == nil || currentRequest.AssignmentDecisionRef == *row.DecisionRef || nextRef == currentRequestRef || next.FreshInvocation == nil || currentRequest.FreshInvocation == nil || next.FreshInvocation.FreshnessRef == currentRequest.FreshInvocation.FreshnessRef || next.FreshInvocation.CacheRead {
					t.Fatal("second retry reused ancestor assignment/decision/request/invocation identity")
				}
				if !reflect.DeepEqual(next.ResponseContract, currentRequest.ResponseContract) || !reflect.DeepEqual(next.ReusablePrefixParts, currentRequest.ReusablePrefixParts) || len(next.RequestSuffixParts) != len(currentRequest.RequestSuffixParts) {
					t.Fatal("second retry changed current task/contract")
				}
				for i := range next.RequestSuffixParts {
					if !bytes.Equal(next.RequestSuffixParts[i].Content, currentRequest.RequestSuffixParts[i].Content) {
						t.Fatal("second retry rebuilt current task payload")
					}
				}
				joinedWaves := 0
				for _, waveRow := range finalState.AssignmentExecution.Waves {
					wave, err := readJSON[AssignmentWaveV1](f.reader, waveRow.ArtifactRef)
					if err != nil {
						t.Fatal(err)
					}
					if !containsRef(wave.AssignmentRefs, row.AssignmentArtifactRef) {
						continue
					}
					if len(wave.AssignmentRefs) != 1 || wave.InteractionRef == nil || *wave.InteractionRef != secondID || final.State.Waves[waveRow.WaveRef].Step != f.step || final.State.Waves[waveRow.WaveRef].Status != "complete" {
						t.Fatal("second retry lost its actual interaction/current-wave membership")
					}
					joinedWaves++
				}
				if joinedWaves != 1 {
					t.Fatal("second retry has ambiguous/missing inference wave")
				}
				found++
			}
			starts, settlements := map[string]int{}, map[string]int{}
			for _, entry := range final.Entries {
				if entry.StepRef == nil || *entry.StepRef != f.step {
					continue
				}
				if entry.Kind == "attempt_started" {
					id, _ := entry.Facts["attempt_id"].(string)
					starts[id]++
				}
				if entry.Kind == "wave_settled" {
					id, _ := entry.Facts["wave_ref"].(string)
					settlements[id]++
				}
			}
			if found != 1 || len(starts) != 5 || starts[started] != 1 || len(settlements) != 3 {
				t.Fatalf("repeated retarget recovery replaced/replayed/resettled: descendants=%d starts=%v settlements=%v", found, starts, settlements)
			}
			for _, count := range starts {
				if count != 1 {
					t.Fatal("ancestor attempt replayed")
				}
			}
			for _, count := range settlements {
				if count != 1 {
					t.Fatal("ancestor wave resettled")
				}
			}
		})
	}
}
