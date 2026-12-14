package run

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

func questionAttemptLaunches051(t *testing.T, root string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Count(data, []byte("call\n"))
}

func questionAttemptCut051(t *testing.T, path, boundary string, parent store.ContentRef) {
	t.Helper()
	log, err := mustReader(t, path).ReadRunLogV2(path)
	if err != nil {
		t.Fatal(err)
	}
	cut := 0
	for i, entry := range log.Entries {
		match := ((boundary == "closed" && entry.Kind == "attempt_finished") || (boundary == "unstarted" && entry.Kind == "call_authorized")) && entry.StepRef != nil && *entry.StepRef == "framing_questions"
		if boundary == "rooted" && entry.Kind == "assignment_recorded" {
			for _, ref := range entry.Refs {
				match = match || ref == parent
			}
		}
		if match {
			cut = i + 1
			break
		}
	}
	if cut == 0 {
		t.Fatal("missing publication boundary", boundary)
	}
	raw := questionAnswerLog051(t, path)
	if err = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(bytes.SplitAfter(raw, []byte{'\n'})[:cut], nil), 0600); err != nil {
		t.Fatal(err)
	}
}

func Test051QuestionAttemptPublication(t *testing.T) {
	for _, mode := range []string{"accepted_closed", "invalid_closed", "accepted_rooted", "invalid_rooted"} {
		t.Run(mode, func(t *testing.T) {
			invalid := strings.HasPrefix(mode, "invalid_")
			if invalid {
				t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-question-generation-000003")
			}
			setupBegan := time.Now()
			root, path, complete := questionMCPToGeneration051(t, "aria")
			t.Logf("T005_PHASE_TIMING phase=questions_fixture_and_prior_journey elapsed_seconds=%.9f", time.Since(setupBegan).Seconds())
			probeBegan := time.Now()
			defer func() {
				t.Logf("T005_PHASE_TIMING phase=questions_publication_probe elapsed_seconds=%.9f", time.Since(probeBegan).Seconds())
			}()
			reader := mustReader(t, path)
			step := stepByRef(&complete, "framing_questions")
			var parent store.ContentRef
			for _, item := range step.Attempts {
				if item.ArtifactType == "chorus-review.inference-attempt.v2" {
					parent = item.Content
				}
			}
			wire, err := readJSON[inferenceAttemptWire](reader, parent)
			if err != nil {
				t.Fatal(err)
			}
			calls := questionAttemptLaunches051(t, root)
			questionAttemptCut051(t, path, strings.Split(mode, "_")[1], parent)
			prefix, err := ReadReducedRunLogV2(reader, path)
			if err != nil || prefix.FirstUnreadable != nil {
				t.Fatal("unreadable retained cut", err, prefix.FirstUnreadable)
			}
			attempt := prefix.State.Attempts[wire.AttemptRef]
			if attempt.native != nil {
				if strings.HasSuffix(mode, "_closed") != (prefix.State.PendingAttemptArtifact == wire.AttemptRef) {
					t.Fatal("fixture did not cut at its requested native boundary")
				}
				for _, ref := range []*store.ContentRef{&parent, wire.ProcessObservationRef, &wire.ParseFactRef, wire.AdmissionFactRef, wire.StructuredValueRef, wire.ProviderContentRef} {
					if ref == nil {
						continue
					}
					pathToBlob, err := reader.BlobPath(*ref)
					if err != nil {
						t.Fatal(err)
					}
					before := questionAnswerLog051(t, path)
					restore := withholdTestFiles(t, pathToBlob)
					_, err = (Service{}).Continue(t.Context(), path)
					if !errors.Is(err, os.ErrNotExist) || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != calls {
						t.Fatal("missing native result operand changed the prefix", err)
					}
					restore()
				}
			} else if strings.HasSuffix(mode, "_rooted") {
				needed := parent
				if invalid {
					needed = *wire.AdmissionFactRef
				}
				blob, err := reader.BlobPath(needed)
				if err != nil {
					t.Fatal(err)
				}
				body, err := os.ReadFile(blob)
				if err != nil {
					t.Fatal(err)
				}
				before := questionAnswerLog051(t, path)
				if err = os.Remove(blob); err != nil {
					t.Fatal(err)
				}
				_, missing := (Service{}).Continue(context.Background(), path)
				if err = os.WriteFile(blob, body, 0600); err != nil {
					t.Fatal(err)
				}
				if missing == nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != calls {
					t.Fatal("missing rooted publication operand was guessed or changed committed effects")
				}
			}
			questionAnswerRemove051(t, reader, wire.RequestRef)
			result, err := (Service{}).Continue(context.Background(), path)
			if err != nil || result.FailureCode != nil {
				t.Fatalf("complete recorded Questions publication: %+v %v", result, err)
			}
			current := readRunState(t, path)
			currentStep := stepByRef(&current, "framing_questions")
			if current.PendingInteraction == nil || !reflect.DeepEqual(currentStep.Attempts, step.Attempts) || questionAttemptLaunches051(t, root) != calls {
				t.Fatal("publication lost typed capture, presentation or call count")
			}
			if attempt.native != nil {
				after, err := ReadReducedRunLogV2(reader, path)
				if err != nil || after.FirstUnreadable != nil || after.State.PendingAttemptArtifact != "" {
					t.Fatal("repaired Questions occurrence is not fully associated", err, after.FirstUnreadable)
				}
				got := after.State.Attempts[wire.AttemptRef]
				wantOutcome := "accepted"
				if invalid {
					wantOutcome = "schema_invalid"
				}
				close := attempt.ClosedSequence
				if close == 0 {
					close = prefix.State.LastSequence + 1
				}
				if got.start == nil || *got.start != *attempt.start || got.ClosedSequence != close || got.Outcome != wantOutcome || !sameQuestionsRef(got.Response, wire.ProviderContentRef) || !reflect.DeepEqual(got.nativeScope, attempt.nativeScope) || got.nativeProcess != *wire.ProcessObservationRef || nativeOrdinaryCoverage(after.State.RunID, got) {
					t.Fatal("repair replayed, revised or conferred cleanup on the captured result")
				}
				associations := 0
				for _, entry := range after.Entries[prefix.State.LastSequence:] {
					switch entry.Kind {
					case "attempt_started", "attempt_scope_observed", "process_interrupted":
						t.Fatalf("repair appended forbidden effect %s", entry.Kind)
					case "attempt_artifacts_recorded":
						if entry.Sequence != close+1 || entry.Facts["attempt_id"] != wire.AttemptRef || entry.Refs[0] != parent {
							t.Fatal("repair associated the wrong result")
						}
						associations++
					}
				}
				if associations != 1 {
					t.Fatal("repair did not record exactly one association")
				}
			}
			if !invalid {
				want, _ := publishedStepOutput(step, catalog.SemanticQuestionsArtifactType)
				got, ok := publishedStepOutput(currentStep, catalog.SemanticQuestionsArtifactType)
				if !ok || got != want {
					t.Fatal("publication changed admitted value")
				}
			} else {
				log, err := ReadReducedRunLogV2(reader, path)
				if err != nil {
					t.Fatal(err)
				}
				recovery := log.State.Interactions[current.PendingInteraction.InteractionRef].Recovery
				if recovery == nil || len(recovery.Failures) != 1 || recovery.Failures[0].Assignment != wire.AssignmentRef || recovery.Failures[0].Target != wire.TargetRef || !containsString(recovery.Failures[0].Actions, "supply") {
					t.Fatal("recorded invalid result lost recovery evidence")
				}
			}
			before := questionAnswerLog051(t, path)
			if _, err = (Service{}).Continue(context.Background(), path); err != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != calls {
				t.Fatal("completed publication reopen changed state", err)
			}
		})
	}
}

func Test051QuestionAttemptPublisherFault(t *testing.T) {
	for _, mode := range []string{"accepted_rooted", "invalid_closed", "interrupted_rooted", "interrupted_closed", "unlaunched_rooted", "unlaunched_closed"} {
		t.Run(mode, func(t *testing.T) {
			invalid := strings.HasPrefix(mode, "invalid_")
			interrupted := strings.HasPrefix(mode, "interrupted_")
			unlaunched := strings.HasPrefix(mode, "unlaunched_")
			if invalid {
				t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-question-generation-000003")
			}
			setupBegan := time.Now()
			root, path, _ := questionMCPToGeneration051(t, "aria")
			t.Logf("T005_PHASE_TIMING phase=questions_fixture_and_prior_journey elapsed_seconds=%.9f", time.Since(setupBegan).Seconds())
			probeBegan := time.Now()
			defer func() {
				t.Logf("T005_PHASE_TIMING phase=questions_fault_and_repair_probe elapsed_seconds=%.9f", time.Since(probeBegan).Seconds())
			}()
			calls := questionAttemptLaunches051(t, root)
			questionAttemptCut051(t, path, "unstarted", store.ContentRef{})
			wantCalls := calls + 1
			if unlaunched {
				wrapper := filepath.Join(root, "offline-fixture")
				if err := os.Rename(wrapper, wrapper+".held"); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Rename(wrapper+".held", wrapper) })
				wantCalls = calls
			}
			injected := errors.New("controlled rooted Questions publication failure")
			prior := semanticQuestionAttemptPublicationFault
			faultSeen := false
			semanticQuestionAttemptPublicationFault = func(boundary string) error {
				if boundary == strings.Split(mode, "_")[1] {
					faultSeen = true
					return injected
				}
				return nil
			}
			t.Cleanup(func() { semanticQuestionAttemptPublicationFault = prior })
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var started chan bool
			if interrupted {
				t.Setenv("CHORUS_FIXTURE_COOPERATIVE_DELAY", "1")
				t.Setenv("CHORUS_FIXTURE_DELAY_TASK", "framing-question-generation-000003")
				started = make(chan bool, 1)
				go func() {
					deadline := time.Now().Add(5 * time.Second)
					for time.Now().Before(deadline) {
						data, _ := os.ReadFile(filepath.Join(root, "calls"))
						if bytes.Count(data, []byte("call\n")) == calls+1 {
							cancel()
							started <- true
							return
						}
						time.Sleep(5 * time.Millisecond)
					}
					cancel()
					started <- false
				}()
			}
			faultBegan := time.Now()
			_, err := (Service{}).Continue(ctx, path)
			t.Logf("T005_PHASE_TIMING phase=questions_faulted_call_and_publication elapsed_seconds=%.9f", time.Since(faultBegan).Seconds())
			semanticQuestionAttemptPublicationFault = prior
			if interrupted && !<-started {
				t.Fatal("external Questions client did not start before cancellation")
			}
			reader := mustReader(t, path)
			prefix, readErr := ReadReducedRunLogV2(reader, path)
			if readErr != nil || prefix.FirstUnreadable != nil {
				t.Fatalf("publication fault did not leave a readable prefix: %v %v", readErr, prefix.FirstUnreadable)
			}
			pendingID := prefix.State.PendingAttemptArtifact
			closed := prefix.State.Attempts[pendingID]
			nativeClosed := closed.native != nil && (invalid || interrupted) && strings.HasSuffix(mode, "_closed")
			if unlaunched && runtime.GOOS == "darwin" {
				// Native preflight refuses the withheld executable before
				// entry. No result exists at which to inject either fault.
				if !errors.Is(err, errCleanupCapacityUnestablished) || faultSeen || pendingID != "" || prefix.State.PendingInteraction != nil || questionAttemptLaunches051(t, root) != calls {
					t.Fatal("native preflight did not refuse before publication or launch", err)
				}
				for _, a := range prefix.State.Attempts {
					if a.Step == "framing_questions" {
						t.Fatal("native preflight refusal left a Questions entry")
					}
				}
				_, err = (Service{}).Continue(t.Context(), path)
				reopened, e := ReadReducedRunLogV2(reader, path)
				if e != nil || reopened.FirstUnreadable != nil {
					t.Fatal("native preflight reopen lost readable custody", e, reopened.FirstUnreadable)
				}
				for _, entry := range reopened.Entries {
					if entry.Sequence > prefix.State.LastSequence && entry.Kind != "revision_recorded" {
						t.Fatal("native preflight reopen appended an unexpected transition", entry.Kind)
					}
				}
				if !errors.Is(err, errCleanupCapacityUnestablished) || !reflect.DeepEqual(prefix.State.Attempts, reopened.State.Attempts) || !reflect.DeepEqual(prefix.State.AssignmentExecution, reopened.State.AssignmentExecution) || reopened.State.PendingAttemptArtifact != "" || reopened.State.PendingInteraction != nil || questionAttemptLaunches051(t, root) != calls {
					t.Fatal("native preflight refusal replayed or changed the executable prefix", err)
				}
				return
			}
			// A native controller can surface its association guard after
			// the injected leaf error. Require the actual fault and cut.
			nativeGuard := nativeClosed && err != nil && strings.Contains(err.Error(), "holds captured artifacts without its recorded association")
			if !faultSeen || (!errors.Is(err, injected) && !nativeGuard) || questionAttemptLaunches051(t, root) != wantCalls {
				t.Fatalf("publication fault lost its exact launch/no-start count: %v", err)
			}
			rooted := readRunState(t, path)
			var parent store.ContentRef
			for _, row := range rooted.AssignmentExecution.Assignments {
				owner, err := readJSON[AssignmentV1](mustReader(t, path), row.AssignmentArtifactRef)
				if err != nil {
					t.Fatal(err)
				}
				if owner.StepRef == "framing_questions" && len(row.AttemptRefs) == 1 {
					parent = row.AttemptRefs[0]
				}
			}
			wire, err := readJSON[inferenceAttemptWire](mustReader(t, path), parent)
			if err != nil {
				t.Fatal(err)
			}
			var riskDigest string
			if nativeClosed {
				wantOutcome := "schema_invalid"
				if interrupted {
					wantOutcome = "interrupted"
				}
				if closed.ClosedSequence != prefix.State.LastSequence || closed.Outcome != wantOutcome || closed.nativeScope != nil || closed.nativeProcess.BlobRef != "" || wire.ProcessObservationRef == nil || prefix.State.PendingInteraction != nil {
					t.Fatal("fixture did not reach the native closed-association cut")
				}
				_, riskDigest, err = nativeRetryRiskSnapshot(prefix.State)
				if err != nil || riskDigest == "" {
					t.Fatal("closed attempt lost its original risk", err)
				}
				// Exercise the join with a real, readable attempt from another
				// assignment substituted in a model of the current prefix.
				foreign := store.ContentRef{}
				for _, row := range prefix.State.AssignmentExecution.Assignments {
					if row.AssignmentArtifactRef != closed.Assignment && len(row.AttemptRefs) > 0 {
						foreign = row.AttemptRefs[0]
						break
					}
				}
				index, err := assignmentIndexAtAttempt(prefix.State.AssignmentExecution.Assignments, closed.Assignment)
				if err != nil || !validContentRef(foreign) {
					t.Fatal("fixture lacks two distinct attempt roots", err)
				}
				rejected := cloneReducedLog(prefix.State)
				rejected.AssignmentExecution.Assignments[index].AttemptRefs = []store.ContentRef{foreign}
				before := questionAnswerLog051(t, path)
				writer, lockedReader, _, dir, err := openRunCustody(path)
				if err != nil {
					t.Fatal(err)
				}
				_, err = prepareReopenedNativeQuestions(waveRun{ctx: t.Context(), writer: writer, reader: lockedReader, runDir: dir}, rejected)
				closeErr := writer.Close()
				if err == nil || closeErr != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != wantCalls {
					t.Fatal("foreign association root wrote or launched", err, closeErr)
				}
				for _, ref := range []store.ContentRef{parent, *wire.ProcessObservationRef} {
					name, err := reader.BlobPath(ref)
					if err != nil {
						t.Fatal(err)
					}
					before := questionAnswerLog051(t, path)
					restore := withholdTestFiles(t, name)
					_, err = (Service{}).Continue(t.Context(), path)
					if !errors.Is(err, os.ErrNotExist) || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != wantCalls {
						t.Fatal("missing association evidence wrote or launched", err)
					}
					restore()
				}
			}
			questionAnswerRemove051(t, reader, wire.RequestRef)
			repairBegan := time.Now()
			result, err := (Service{}).Continue(context.Background(), path)
			t.Logf("T005_PHASE_TIMING phase=questions_recorded_result_repair elapsed_seconds=%.9f", time.Since(repairBegan).Seconds())
			if err != nil || result.FailureCode != nil || questionAttemptLaunches051(t, root) != wantCalls {
				t.Fatalf("rooted publication resume: %+v %v", result, err)
			}
			current := readRunState(t, path)
			if current.PendingInteraction == nil {
				t.Fatal("rooted attempt did not reach its presentation")
			}
			log, err := ReadReducedRunLogV2(mustReader(t, path), path)
			if err != nil {
				t.Fatal(err)
			}
			recovery := log.State.Interactions[current.PendingInteraction.InteractionRef].Recovery
			if invalid || interrupted || unlaunched {
				if recovery == nil || len(recovery.Failures) != 1 || recovery.Failures[0].Assignment != wire.AssignmentRef || !containsString(recovery.Failures[0].Actions, "supply") {
					t.Fatal("rooted failure lost its captured attempt recovery")
				}
				if unlaunched && recovery.Failures[0].Outcome != "refused" {
					t.Fatal("captured launch refusal changed classification")
				}
				if interrupted && (recovery.Failures[0].Outcome != "interrupted" || recovery.Failures[0].Reason != "interrupted") {
					t.Fatal("recorded cancellation lost its interruption classification")
				}
			} else if recovery != nil {
				t.Fatal("rooted accepted result became an uncertain failure")
			}
			if nativeClosed {
				post := log.State.Attempts[pendingID]
				if post.start == nil || *post.start != *closed.start || post.ClosedSequence != closed.ClosedSequence || post.Outcome != closed.Outcome || post.nativeScope != nil || post.nativeProcess != *wire.ProcessObservationRef || log.State.PendingAttemptArtifact != "" || recovery == nil || recovery.RecoverySchema != scopedRecoveryInteractionSchema || recovery.NativeRiskDigest != riskDigest || recovery.Wave != closed.Wave {
					t.Fatal("association changed the admitted attempt or its uncertainty")
				}
				associated := 0
				for _, entry := range log.Entries {
					if entry.Sequence <= closed.ClosedSequence {
						continue
					}
					if entry.Kind == "attempt_started" {
						t.Fatal("repair replayed a start")
					}
					if entry.Kind == "attempt_artifacts_recorded" && entry.Facts["attempt_id"] == pendingID {
						if entry.Sequence != closed.ClosedSequence+1 || entry.Refs[0] != parent {
							t.Fatal("repair did not append the exact adjacent association")
						}
						associated++
					}
				}
				before := questionAnswerLog051(t, path)
				if _, err = (Service{}).Continue(t.Context(), path); err != nil || associated != 1 || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != wantCalls {
					t.Fatal("closed association did not reopen exactly once without replay", err)
				}
				stop, err := questionNativeCue051(t, path, current.PendingInteraction.InteractionRef, map[string]any{"response_schema": scopedAssignmentRecoveryResponse, "action": "stop"})
				if err != nil || stop.FailureCode != nil || stop.PendingInteraction != nil || questionAttemptLaunches051(t, root) != wantCalls {
					t.Fatal("closed association turned Stop into launch authority", stop, err)
				}
			}
			t.Log("actual publication fault/cancellation used a deliberately cut unstarted fixture prefix; not a natural-crash witness")
		})
	}
}
