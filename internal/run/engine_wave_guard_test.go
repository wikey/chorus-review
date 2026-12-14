package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/wikey/chorus-review/internal/store"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// A genuine native prepared retry reaches the ordinary common publication leaf
// and sole scheduler. Cancellation is injected at their actual handoff, not by
// timing or by fabricating a checkpoint. This is not a public-call crash proof.
func TestCommonWaveCancellationAfterRecordedStartPublishesSourceEvidence(t *testing.T) {
	counter := filepath.Join(t.TempDir(), "actual-client-count")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
	f := setupMixedRecoveryFixture(t)
	actions := waveMatrixActions(t, f, []string{"supply", "retry"})
	answer := writeStructuredCue(t, filepath.Dir(f.responsePath), "prepare-no-entry.yaml", f.interaction, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": actions})
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if result, err := (Service{}).Cue(cancelled, CueInput{RunPath: f.run, AnswerPath: answer}); err != nil || !result.Interrupted {
		t.Fatal("preparing actual captured retry", err)
	}
	before, err := os.ReadFile(counter)
	if err != nil {
		t.Fatal(err)
	}
	writer, reader, state, _, dir, err := openLockedRun(f.run)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = writer.Close()
		}
	}()
	if err := continuationBundleValidator(reader, state); err != nil {
		t.Fatal(err)
	}
	producer, err := runLogProducerFor(writer, reader, dir)
	if err != nil {
		t.Fatal(err)
	}
	producer.observeAttemptResultCheckpoints(context.Background(), reader)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	ctx, err = withRestoredCleanup(ctx, writer, reader, dir)
	if err != nil {
		t.Fatal(err)
	}
	description := rawBallotOperationDescription()
	position, err := description.Wave.locateWave(reader, state, producer.state)
	if err != nil {
		t.Fatal(err)
	}
	work := map[store.ContentRef]waveCallV8{}
	attemptID := ""
	for _, member := range position.Members {
		call, err := rawBallotRecordedBindingV8{}.hydrateWaveMember(reader, state, position, member)
		if err != nil {
			t.Fatal(err)
		}
		if err := validateCapturedWaveMember(reader, producer.state, description, position, member, &call); err != nil {
			t.Fatal(err)
		}
		work[member.Row.AssignmentArtifactRef] = call
		attemptID = "attempt-" + call.call.TaskRef
	}
	if len(work) != 1 || attemptID == "" || position.Plan == nil {
		t.Fatal("fixture lacks exactly one ordinary captured retry")
	}
	batches, err := selectParallelBatches(*position.Plan, state.AssignmentExecution.Assignments)
	if err != nil {
		t.Fatal(err)
	}
	state.AssignmentExecution = captureExecutionBeforeMutation(state.AssignmentExecution)
	run := waveRun{ctx: ctx, service: Service{}, writer: writer, reader: reader, runDir: dir, effects: ordinaryWaveEffects{}}
	results, err := executeParallelBatches(ctx, *position.Plan, batches, func(batch ParallelCallBatchV1) error {
		if err := publishCapturedWaveBatch(&run, description, position, &state, work, batch); err != nil {
			return err
		}
		stop()
		return nil
	}, func(_ context.Context, call ParallelPlannedCallV1) indexedParallelResult[stageResult] {
		return indexedParallelResult[stageResult]{Call: call, Err: errors.New("cancelled common invocation entered its executor")}
	}, func(result indexedParallelResult[stageResult]) error {
		if !result.Skipped {
			return errors.New("cancelled common invocation was not source-locally skipped")
		}
		return nil
	})
	if err != nil || len(results) != 1 || !results[0].Skipped {
		t.Fatal("common scheduler post-start cancellation", err)
	}
	after, err := os.ReadFile(counter)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("post-start cancellation entered a client", err)
	}
	admitted, err := ReadReducedRunLogV2(reader, dir)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	starts := 0
	var binding attemptResultBinding
	for _, entry := range admitted.Entries {
		if entry.Kind == "attempt_started" && entry.Facts["attempt_id"] == attemptID {
			starts++
			var ok bool
			binding, ok = attemptResultBindingAtStart(entry)
			if !ok {
				t.Fatal("common start lacks exact source binding")
			}
		}
	}
	if starts != 1 {
		t.Fatal("cancellation did not cross exactly one real common admitted start")
	}
	if _, notEntered, ok := readAttemptCompletionResult(reader, binding); !ok || !notEntered {
		t.Fatal("source-local scheduler cancellation did not publish exact non-entry evidence")
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	closed = true
	fresh, freshReader, _, freshDir, err := openRunCustody(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	observed, err := runLogProducerFor(fresh, freshReader, freshDir)
	if err != nil {
		t.Fatal(err)
	}
	observed.observeAttemptResultCheckpoints(context.Background(), freshReader)
	if err := observed.restoredCleanupError(freshReader); err != nil {
		t.Fatal("fresh writer could not consume real common no-entry evidence", err)
	}
}

func TestCommonWavePublishedCurrentPlanFaultIsNotMissingConstruction(t *testing.T) {
	for _, fault := range []string{"missing", "malformed", "missing-batch"} {
		t.Run(fault, func(t *testing.T) {
			f := setupMixedRecoveryFixture(t)
			admitted, err := ReadReducedRunLogV2(f.reader, f.run)
			if err != nil || admitted.FirstUnreadable != nil {
				t.Fatal(err)
			}
			step := stepByRef(&f.state, "framing_ballots")
			var planRef store.ContentRef
			for _, input := range step.Inputs {
				if input.ArtifactType == ParallelCallPlanArtifactV1 {
					planRef = input.Content
				}
			}
			if planRef.BlobRef == "" {
				t.Fatal("native source has no captured plan")
			}
			cut := 0
			for index, entry := range admitted.Entries {
				if fault != "missing-batch" && entry.Kind == "step_inputs_recorded" && entry.StepRef != nil && *entry.StepRef == "framing_ballots" && slices.Contains(entry.Refs, planRef) {
					cut = index + 1
					break
				}
				if fault == "missing-batch" && entry.Kind == "call_authorized" && entry.StepRef != nil && *entry.StepRef == "framing_ballots" {
					cut = index
					break
				}
			}
			if cut == 0 {
				t.Fatal("native source lacks complete plan boundary")
			}
			logPath := filepath.Join(f.run, store.RunLogV2Name)
			wire, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			prefix := bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil)
			if fault != "malformed" {
				path, err := f.reader.BlobPath(planRef)
				if err != nil {
					t.Fatal(err)
				}
				if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
					t.Fatal("required plan was not actually present", err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Lstat(path); !os.IsNotExist(err) {
					t.Fatal("required plan absence was not established", err)
				}
			} else {
				bad := mustBlob(t, f.reader, "not JSON")
				before, _ := json.Marshal(planRef)
				after, _ := json.Marshal(bad)
				if !bytes.Contains(prefix, before) {
					t.Fatal("native prefix lacks exact required-plan coordinate")
				}
				prefix = bytes.ReplaceAll(prefix, before, after)
			}
			if err := os.WriteFile(logPath, prefix, 0600); err != nil {
				t.Fatal(err)
			}
			before := waveManagedSnapshot(t, f.run)
			_, err = (Service{}).Continue(context.Background(), f.run)
			if err == nil {
				t.Fatal("unavailable admitted current plan was reconstructed or dispatched")
			}
			if !reflect.DeepEqual(before, waveManagedSnapshot(t, f.run)) {
				t.Fatal("required current-plan fault changed managed operands")
			}
			if fault != "malformed" && !errors.Is(err, os.ErrNotExist) {
				t.Fatal("required plan physical fault was concealed", err)
			}
			var malformed *json.SyntaxError
			if fault == "malformed" && !errors.As(err, &malformed) {
				t.Fatal("required plan decode fault was concealed", err)
			}
		})
	}
}

func assertCurrentBallotClosedRecoveryBoundary(t *testing.T) {
	t.Helper()
	f := setupMixedRecoveryFixture(t)
	assert072RecoveryDisplay(t, f.run)
	for _, failure := range f.brief.Facts.Unresolved {
		owner, err := readJSON[AssignmentV1](f.reader, failure.AssignmentRef)
		if err != nil || !strings.HasPrefix(owner.TaskRef, "framing-ballot-") || containsString(failure.AvailableActions, "omit_assignment") || len(failure.SourceAttemptRefs) == 0 {
			t.Fatal("current Ballot failure lost its closed recovery menu", err)
		}
		attempt, err := readJSON[inferenceAttemptWire](f.reader, failure.SourceAttemptRefs[len(failure.SourceAttemptRefs)-1])
		// Current Raw Ballot validates finding identity in its canonical
		// decoder. Retired unit-ballot and Options semantic attribution is
		// not relabelled as a Raw Ballot promise.
		if err != nil || attempt.AdmissionFactRef == nil || attempt.ParseStatus != "malformed" {
			t.Fatalf("current Raw Ballot lacks its canonical refusal attempt: %+v %v", attempt, err)
		}
		admission, err := readJSON[ModelCallAdmissionV1](f.reader, *attempt.AdmissionFactRef)
		if err != nil || admission.Outcome != "canonical_invalid" || admission.GenerationStatus != "accepted" || admission.CanonicalStatus != "rejected" || admission.SemanticStatus != "not_evaluated" {
			t.Fatalf("current Raw Ballot canonical refusal changed attribution: %+v %v", admission, err)
		}
	}
	if f.brief.Facts.FactsSchema == scopedAssignmentRecoveryFacts {
		assertScopedCurrentRecoverySubsetAndStop(t, f.run, f.interaction, func(id string, answer map[string]any) error {
			_, err := submitReviewCue(t, f.run, id, answer)
			return err
		})
		return
	}
	before := waveManagedSnapshot(t, f.run)
	partial := map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": f.brief.Facts.Unresolved[0].AssignmentRef, "action": "retry_same_target"}}}
	if _, err := submitReviewCue(t, f.run, f.interaction, partial); err == nil {
		t.Fatal("partial current recovery accepted")
	}
	if !reflect.DeepEqual(before, waveManagedSnapshot(t, f.run)) {
		t.Fatal("partial recovery changed managed operands")
	}
	stopped, err := submitReviewCue(t, f.run, f.interaction, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "stop"})
	if err != nil || stopped.Status == nil || *stopped.Status != "failed" {
		t.Fatal("current recovery lost answer-level Stop", err)
	}
}

func assertScopedCurrentRecoverySubsetAndStop(t *testing.T, path, id string, apply func(string, map[string]any) error) {
	t.Helper()
	reader := mustReader(t, path)
	read := func() ReducedRunLog {
		t.Helper()
		log, err := ReadReducedRunLogV2(reader, path)
		if err != nil || log.FirstUnreadable != nil {
			t.Fatalf("unreadable scoped subset fixture: %v %+v", err, log.FirstUnreadable)
		}
		return log.State
	}
	before := read()
	failures := before.Interactions[id].Recovery.Failures
	if len(failures) != 2 {
		t.Fatal("fixture does not have two original failures")
	}
	answer := map[string]any{"response_schema": scopedAssignmentRecoveryResponse, "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failures[0].Assignment, "action": "retry_same_target"}}}
	applyErr := apply(id, answer)
	after := read()
	if applyErr != nil {
		accepted := after.Interactions[id]
		unselected := after.AssignmentExecution.Assignments[failures[1].AssignmentIndex]
		selected := after.AssignmentExecution.Assignments[failures[0].AssignmentIndex]
		var newTargets []string
		for key, attempt := range after.Attempts {
			if _, old := before.Attempts[key]; !old {
				newTargets = append(newTargets, attempt.Target+":"+attempt.Outcome)
			}
		}
		t.Fatalf("scoped subset continuation failed: accepted=%v captured=%v selected_original=%s new_attempts=%v unselected=%s unchanged=%v pending=%v err=%v", accepted.Answer != nil, accepted.ScopedRetry != nil, selected.Status, newTargets, unselected.Status, reflect.DeepEqual(unselected, before.AssignmentExecution.Assignments[failures[1].AssignmentIndex]), after.PendingInteraction != nil, applyErr)
	}
	if len(after.Attempts) != len(before.Attempts)+1 || after.PendingInteraction == nil || after.PendingInteraction.InteractionRef == id {
		t.Fatal("subset did not produce one new attempt and a fresh menu")
	}
	accepted := after.Interactions[id]
	freshID := after.PendingInteraction.InteractionRef
	fresh := after.Interactions[freshID].Recovery
	if accepted.Open || accepted.Answer == nil || accepted.ScopedRetry == nil || fresh == nil || fresh.RecoverySchema != scopedRecoveryInteractionSchema || fresh.Wave != before.Interactions[id].Recovery.Wave || len(fresh.Failures) != 1 || fresh.Failures[0].Assignment != failures[1].Assignment || fresh.NativeRiskDigest == "" || checkScopedRecoveryRisk(after, fresh) != nil {
		t.Fatal("subset lost its admission, the original other failure, or its exact fresh wave/risk")
	}
	for index, row := range before.AssignmentExecution.Assignments {
		if index != failures[0].AssignmentIndex && !reflect.DeepEqual(after.AssignmentExecution.Assignments[index], row) {
			t.Fatal("subset changed an unselected original row")
		}
	}
	for attemptID, attempt := range after.Attempts {
		if _, old := before.Attempts[attemptID]; old {
			continue
		}
		owner, err := readJSON[AssignmentV1](reader, attempt.Assignment)
		prior := before.AssignmentExecution.Assignments[failures[0].AssignmentIndex]
		if err != nil || owner.PredecessorAssignmentRef == nil || *owner.PredecessorAssignmentRef != prior.AssignmentRef || attempt.Target != failures[0].Target || attempt.native == nil {
			t.Fatalf("subset entered the wrong member or target: %v", err)
		}
	}
	snapshot := managedBytes(t, path)
	if result, err := (Service{}).Continue(t.Context(), path); err != nil || result.PendingInteraction == nil || !equalBytes(snapshot, managedBytes(t, path)) {
		t.Fatalf("reopen changed the disclosed residual authority: %v", err)
	}
	if err := apply(id, answer); err == nil || !equalBytes(snapshot, managedBytes(t, path)) {
		t.Fatal("stale original subset changed the pending residual", err)
	}
	if err := apply(freshID, answer); err == nil || !equalBytes(snapshot, managedBytes(t, path)) {
		t.Fatal("superseded assignment gained authority from the fresh menu", err)
	}
	if err := apply(freshID, map[string]any{"response_schema": scopedAssignmentRecoveryResponse, "action": "stop"}); err != nil {
		t.Fatal("remaining scoped failure would not stop", err)
	}
	final := read()
	if final.Status != "failed" || final.PendingInteraction != nil || len(final.Attempts) != len(after.Attempts) || len(final.AssignmentExecution.Assignments) != len(after.AssignmentExecution.Assignments) {
		t.Fatal("remaining scoped Stop changed the captured call family")
	}
}

// Native-derived counterfactual units target the actual common consumers.
// They do not claim end-to-end ingress, dispatch or physical coverage.
func inspectCommonCapturedWave(t *testing.T, reader *store.Store, state State, log ReducedRunLog, descriptions ...OperationDescription) (bool, error) {
	t.Helper()
	description := rawBallotOperationDescription()
	if len(descriptions) == 1 {
		description = descriptions[0]
	}
	step := stepByRef(&state, description.StepRef)
	if step == nil || step.Status != "running" || state.PendingInteraction != nil {
		return false, nil
	}
	log.AssignmentExecution, log.Configuration = state.AssignmentExecution, state.Configuration
	position, err := description.Wave.locateWave(reader, state, log)
	if err != nil {
		return true, err
	}
	action, err := selectWaveAction(description, position, nil)
	if err != nil {
		return true, err
	}
	if action.Kind != waveDispatchCaptured {
		return true, errors.New("captured guard probe lacks current dispatch authority")
	}
	for _, member := range position.Members {
		if !containsRef(action.Members, member.Row.AssignmentArtifactRef) {
			continue
		}
		work, err := description.Wave.(waveValueBinding).hydrateWaveMember(reader, state, position, member)
		if err != nil {
			return true, err
		}
		if err := validateCapturedWaveMember(reader, log, description, position, member, &work); err != nil {
			return true, err
		}
	}
	return true, nil
}

func prepareCommonRecoveryProbe(t *testing.T, ctx context.Context, writer *store.RunWriter, reader *store.Store, path string, state State, id string, answer []byte, response assignmentRecoveryResponseV1, presentation ComputedRecoveryInteraction, log ReducedRunLog, descriptions ...OperationDescription) (SingResult, error) {
	t.Helper()
	description := rawBallotOperationDescription()
	if len(descriptions) == 1 {
		description = descriptions[0]
	}
	log.AssignmentExecution, log.Configuration = state.AssignmentExecution, state.Configuration
	position, err := description.Wave.locateWave(reader, state, log)
	if err != nil {
		return SingResult{}, err
	}
	if position.Pending == nil {
		return SingResult{}, errors.New("recovery probe lacks actual pending interaction")
	}
	pending := *position.Pending
	pending.Recovery = &presentation
	position.Pending = &pending
	prepared, err := prepareWaveRecoveryAnswer(reader, description, state, position, waveCueInput{InteractionID: id, Answer: answer, Response: response}, Service{}.now()())
	if err != nil {
		return SingResult{}, err
	}
	run := waveRun{ctx: ctx, service: Service{}, writer: writer, reader: reader, runDir: path, effects: acceptedWaveEffectsOnly{next: ordinaryWaveEffects{}}}
	if err := commitPreparedWaveRecovery(&run, description, prepared); err != nil {
		return SingResult{}, err
	}
	outcome, err := runStageEngine(run, description)
	if err != nil {
		return SingResult{}, err
	}
	return resultForState("cue", reader, path, outcome.State, nil, outcome.Interrupted)
}

func prepareCommonInitialWaveProbe(t *testing.T, writer *store.RunWriter, reader *store.Store, path string, state State, log ReducedRunLog, descriptions ...OperationDescription) (bool, error) {
	t.Helper()
	description := rawBallotOperationDescription()
	if len(descriptions) == 1 {
		description = descriptions[0]
	}
	step := stepByRef(&state, description.StepRef)
	if step == nil || step.Status != "running" || state.PendingInteraction != nil {
		return false, nil
	}
	position, err := description.Wave.locateWave(reader, state, log)
	if err != nil {
		return true, err
	}
	action, err := selectWaveAction(description, position, nil)
	if err != nil {
		return true, err
	}
	if action.Kind != waveCompletePreparation && action.Kind != wavePrepareInitial {
		return true, errors.New("initial guard probe lacks current missing preparation")
	}
	run := waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: reader, runDir: path, effects: ordinaryWaveEffects{}}
	state.AssignmentExecution = captureExecutionBeforeMutation(state.AssignmentExecution)
	return true, completeInitialWavePreparation(&run, description, position, &state)
}
