package run

import (
	"context"
	"encoding/json"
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

// This fixture measures exact association/storage/selection only. It is not a
// real physical-cleanup or provider qualification witness; native tests own that.
type waveNonEntryTest struct {
	reader           *store.Store
	log              ReducedRunLog
	description      OperationDescription
	wave, assignment store.ContentRef
	binding          attemptResultBinding
	member           waveMemberPosition
}

func newWaveNonEntryTest(t *testing.T, family string) waveNonEntryTest {
	t.Helper()
	reader, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "private-store"))
	if err != nil {
		t.Fatal(err)
	}
	stage := "framing"
	if family == "review" {
		stage = "review"
	}
	if strings.HasPrefix(family, "options_") {
		stage = "options"
	}
	configuration := mustBlob(t, reader, "configuration")
	request := mustBlob(t, reader, "captured request")
	wave := mustBlob(t, reader, "captured wave")
	decision := mustBlob(t, reader, "captured decision")
	owner := AssignmentV1{AssignmentSchema: AssignmentArtifactV1, AssignmentRef: "assignment-000001", ConfigurationResolutionRef: configuration, StageRef: stage, StepRef: family, RoleID: "role", TaskRef: "task"}
	assignment, err := putJSON(reader, owner)
	if err != nil {
		t.Fatal(err)
	}
	row := AssignmentState{AssignmentRef: owner.AssignmentRef, AssignmentArtifactRef: assignment, Status: "unresolved", DecisionRef: &decision, AttemptRefs: []store.ContentRef{}}
	call := ReducedLogCall{Step: family, Role: "role", Target: "target", Request: request, Assignment: assignment, Wave: wave}
	log := ReducedRunLog{Configuration: ConfigurationState{Resolution: ArtifactRef{ConfigurationResolutionArtifactV8, configuration}}, AssignmentExecution: AssignmentExecutionState{Assignments: []AssignmentState{row}, Waves: []AssignmentWaveState{{WaveRef: "wave", ArtifactRef: wave, Status: "authorized"}}}, Calls: []ReducedLogCall{call}, Attempts: map[string]ReducedLogAttempt{}}
	entry := store.RunLogEntryV2{LogSchema: store.RunLogSchemaV2, Sequence: 7, ObservedAt: "2026-10-23T00:00:00.000000Z", Kind: "attempt_started", Refs: []store.ContentRef{request, assignment, wave}, Facts: map[string]any{"step": family, "attempt_id": "attempt-one", "target": "target"}}
	if err := reduceAttemptStarted(&log, entry); err != nil {
		t.Fatal(err)
	}
	binding, ok := attemptResultBindingAtStart(entry)
	if !ok {
		t.Fatal("actual start derivation failed")
	}
	producer := &runLogProducer{state: log, resultBindings: map[string]attemptResultBinding{binding.Attempt: binding}}
	ctx := context.WithValue(context.Background(), restoredCleanupContextKey{}, restoredCleanupContext{producer, reader})
	if err := publishInvocationNotEntered(ctx, binding.Attempt, binding.Request, binding.Target); err != nil {
		t.Fatal(err)
	}
	closed := store.RunLogEntryV2{LogSchema: store.RunLogSchemaV2, Sequence: 8, Kind: "process_interrupted", Refs: []store.ContentRef{}, Facts: map[string]any{"step": family, "attempt_id": binding.Attempt, "artifact_capture": "none"}}
	if err := reduceProcessInterrupted(&log, closed); err != nil {
		t.Fatal(err)
	}
	attempt := log.Attempts[binding.Attempt]
	if attempt.start == nil || *attempt.start != binding {
		t.Fatal("closure discarded actual admitted start coordinates")
	}
	serialized, err := json.Marshal(attempt)
	if err != nil || strings.Contains(string(serialized), binding.StartSHA256) {
		t.Fatal("private start coordinate leaked into serialized projection", err)
	}
	member := waveMemberPosition{Owner: owner, Row: row, Request: request, Call: &call, Attempts: []ReducedLogAttempt{attempt}, NonEntry: []attemptResultBinding{binding}}
	return waveNonEntryTest{reader, log, OperationDescription{StageRef: stage, StepRef: family}, wave, assignment, binding, member}
}

func TestCommonWaveNonEntryRequiresEveryExactCurrentSourceResult(t *testing.T) {
	for _, family := range []string{"review", "framing_ballots", "framing_questions", "framing_counsel", "options_generate", "options_evaluate"} {
		t.Run(family, func(t *testing.T) {
			f := newWaveNonEntryTest(t, family)
			coordinates, err := waveNonEntryCoordinates(f.reader, f.log, f.description, f.wave, f.assignment)
			if err != nil || len(coordinates) != 1 || coordinates[0] != f.binding {
				t.Fatal("exact source coordinates missing", err)
			}
			position := wavePosition{WaveRef: f.wave, WaveStatus: "authorized", Members: []waveMemberPosition{f.member}}
			if err := projectWaveNonEntryCoordinates(f.reader, f.log, f.description, &position); err != nil || !waveMemberHasNonEntryCoordinates(position.Members[0]) {
				t.Fatal("common projection lost exact source data", err)
			}
			if ok, err := recheckWaveNonEntryCoordinates(f.reader, f.log, f.description, position, f.member); err != nil || !ok {
				t.Fatal("current exact source recheck failed", err)
			}
			copied := f.member
			copied.NonEntry = append([]attemptResultBinding(nil), copied.NonEntry...)
			copied.NonEntry[0].Sequence++
			if ok, err := recheckWaveNonEntryCoordinates(f.reader, f.log, f.description, position, copied); err == nil || ok {
				t.Fatal("copied source coordinate granted eligibility")
			}
			actual := f.log.Attempts[f.binding.Attempt]
			actual.start = nil
			f.log.Attempts[f.binding.Attempt] = actual
			if coordinates, err := waveNonEntryCoordinates(f.reader, f.log, f.description, f.wave, f.assignment); err != nil || len(coordinates) != 0 {
				t.Fatal("a binding reconstructed from reduced fields was accepted", err)
			}
		})
	}
}

func TestCommonWaveNonEntryMissingForeignOrdinaryAndNewerStartsDeny(t *testing.T) {
	for _, fault := range []string{"missing", "malformed", "foreign-request", "foreign-assignment", "foreign-wave", "foreign-step", "foreign-target", "foreign-start-hash", "foreign-start-sequence", "ordinary-clean-result", "newer-unknown", "newer-entered", "selected-row", "superseded-row", "published-attempt", "copied-row", "copied-decision"} {
		t.Run(fault, func(t *testing.T) {
			f := newWaveNonEntryTest(t, "review")
			path, ok := attemptResultCheckpointPath(f.reader, f.binding)
			if !ok {
				t.Fatal("source result has no exact path")
			}
			binding := f.binding
			switch fault {
			case "missing":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "malformed":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("not JSON"), 0400); err != nil {
					t.Fatal(err)
				}
			case "ordinary-clean-result":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				process := mustBlob(t, f.reader, "ordinary process, never a non-entry proof")
				if err := writeAttemptResultValue(f.reader, binding, attemptResultCheckpoint{attemptResultCheckpointSchema, binding, strings.Repeat("a", 32), process}); err != nil {
					t.Fatal(err)
				}
			case "newer-unknown", "newer-entered":
				entry := store.RunLogEntryV2{LogSchema: store.RunLogSchemaV2, Sequence: 9, ObservedAt: "2026-10-23T00:00:01.000000Z", Kind: "attempt_started", Refs: []store.ContentRef{binding.Request, binding.Assignment, binding.Wave}, Facts: map[string]any{"step": binding.Step, "attempt_id": "attempt-one:dispatch-000002", "target": binding.Target}}
				if err := reduceAttemptStarted(&f.log, entry); err != nil {
					t.Fatal(err)
				}
				if fault == "newer-entered" {
					actual := f.log.Attempts["attempt-one:dispatch-000002"]
					actual.Status, actual.Outcome, actual.ClosedSequence = "complete", "interrupted", 10
					f.log.Attempts["attempt-one:dispatch-000002"] = actual
				}
			case "selected-row":
				f.log.AssignmentExecution.Assignments[0].Status = "selected"
				value := mustBlob(t, f.reader, "selected")
				f.log.AssignmentExecution.Assignments[0].SelectedValueRef = &value
			case "superseded-row":
				next := "assignment-000002"
				f.log.AssignmentExecution.Assignments[0].Status = "superseded"
				f.log.AssignmentExecution.Assignments[0].SupersededBy = &next
			case "published-attempt":
				f.log.AssignmentExecution.Assignments[0].AttemptRefs = []store.ContentRef{mustBlob(t, f.reader, "published")}
			case "copied-row", "copied-decision":
				member := f.member
				if fault == "copied-row" {
					member.Row.Status = "authorized"
				} else {
					foreign := mustBlob(t, f.reader, "foreign decision")
					member.Row.DecisionRef = &foreign
				}
				before := f.log
				before.AssignmentExecution.Assignments = append([]AssignmentState(nil), f.log.AssignmentExecution.Assignments...)
				before.Calls = append([]ReducedLogCall(nil), f.log.Calls...)
				before.Attempts = map[string]ReducedLogAttempt{}
				for id, attempt := range f.log.Attempts {
					before.Attempts[id] = attempt
				}
				if err := validateCapturedWaveMember(f.reader, f.log, f.description, wavePosition{WaveRef: f.wave}, member, &waveCallV8{}); err == nil || !strings.Contains(err.Error(), "actual current row") {
					t.Fatal("copied current row/decision was accepted", err)
				}
				if !reflect.DeepEqual(before, f.log) {
					t.Fatal("rejected data altered actual log")
				}
				return
			default:
				switch fault {
				case "foreign-request":
					binding.Request = parallelFixtureRef(991)
				case "foreign-assignment":
					binding.Assignment = parallelFixtureRef(992)
				case "foreign-wave":
					binding.Wave = parallelFixtureRef(993)
				case "foreign-step":
					binding.Step = "foreign"
				case "foreign-target":
					binding.Target = "foreign"
				case "foreign-start-hash":
					binding.StartSHA256 = strings.Repeat("b", 64)
				case "foreign-start-sequence":
					binding.Sequence++
				}
				wire, err := json.Marshal(invocationNotEnteredResult{invocationNotEnteredResultSchema, binding})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append(wire, '\n'), 0400); err != nil {
					t.Fatal(err)
				}
			}
			coordinates, err := waveNonEntryCoordinates(f.reader, f.log, f.description, f.wave, f.assignment)
			if err != nil || len(coordinates) != 0 {
				t.Fatal("missing/foreign/entered/currently-selected history became non-entry eligibility", err)
			}
			if ok, err := recheckWaveNonEntryCoordinates(f.reader, f.log, f.description, wavePosition{WaveRef: f.wave}, f.member); err == nil || ok {
				t.Fatal("stale selected coordinate bypassed fresh effect recheck")
			}
		})
	}
}

func nativeReviewNonEntryFixture(t *testing.T) (string, *heldFramingJourney) {
	t.Helper()
	root, journey, first := cancelHeldReviewWithWaitingFollowers(t)
	if first.err != nil || first.result.Run == nil || !first.result.Interrupted {
		t.Fatalf("native first cancellation: %+v %v", first.result, first.err)
	}
	journey.run = *first.result.Run
	if len(heldStarts(t, journey.dir)) != 1 {
		t.Fatal("native cancellation launched a waiting follower")
	}
	return root, journey
}

func cancelHeldReviewWithWaitingFollowers(t *testing.T) (string, *heldFramingJourney, heldFramingOutcome) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "native-held")
	selected := contrastoSelection(t, root, buildFixture(t), nil, "")
	selected.Profile.FramingChorus, selected.Profile.OptionsChorus, selected.Deliberation = nil, nil, nil
	selected.Profile.ReviewChorus.MaxParallelCalls = 3
	guard := fixtureTargetV3(t, "nonentry-held", "nonentry-client", buildFixture(t), []string{"CHORUS_FIXTURE_PARALLEL_DIR=" + dir, "CHORUS_FIXTURE_COOPERATIVE_HOLD=1"}, 60000)
	guard.Dispatch.SamePrefixFollowerOffsetMS = 5000
	selected.CapturedTargets = []catalog.ResolvedTarget{guard}
	for i := range selected.Roles {
		selected.Roles[i].Targets = []catalog.ResolvedTarget{guard}
		selected.Roles[i].Role.OrderedTargetAliases = []string{guard.TargetRef}
	}
	fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selected)
	journey := &heldFramingJourney{dir: dir}
	startHeldCommand(journey, func(ctx context.Context) (SingResult, error) { return (Service{}).Sing(ctx, fixture.Input) })
	t.Cleanup(func() {
		journey.cancel()
		if !journey.consumed {
			select {
			case <-journey.done:
				journey.consumed = true
			case <-time.After(15 * time.Second):
				t.Error("native non-entry fixture did not drain")
			}
		}
	})
	waitHeldStarts(t, journey, 1)
	journey.cancel()
	return root, journey, finishHeld(t, journey)
}

func TestCommonWaveNonEntryRepeatedNativeCancellationKeepsOriginalBarrier(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("legacy reusable logical non-entry is Linux-only; Darwin requires a separate onward decision after uncertain cancellation")
	}
	_, journey := nativeReviewNonEntryFixture(t)
	before := readRunState(t, journey.run)
	inputs, _ := json.Marshal(reviewStep(&before).Inputs)
	startHeldCommand(journey, func(ctx context.Context) (SingResult, error) { return (Service{}).Continue(ctx, journey.run) })
	deadline := time.Now().Add(4 * time.Second)
	for {
		log, err := ReadReducedRunLogV2(mustReader(t, journey.run), journey.run)
		if err != nil || log.FirstUnreadable != nil {
			t.Fatal(err)
		}
		second := 0
		for id := range log.State.Attempts {
			if strings.Contains(id, ":dispatch-000002") {
				second++
			}
		}
		if second == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("repeated pre-entry cut did not reach exact new logical starts")
		}
		time.Sleep(2 * time.Millisecond)
	}
	journey.cancel()
	second := finishHeld(t, journey)
	if second.err != nil || !second.result.Interrupted || len(heldStarts(t, journey.dir)) != 1 {
		t.Fatalf("second source-local pre-entry cancellation: %+v %v", second.result, second.err)
	}
	startHeldCommand(journey, func(ctx context.Context) (SingResult, error) { return (Service{}).Continue(ctx, journey.run) })
	deadline = time.Now().Add(15 * time.Second)
	for len(heldStarts(t, journey.dir)) < 3 {
		if time.Now().After(deadline) {
			t.Fatal("original holes did not launch after repeated non-entry")
		}
		time.Sleep(2 * time.Millisecond)
	}
	// Both original remainder members are now physically held. The later
	// original batch must not fill their occupied slots or overtake the barrier.
	time.Sleep(100 * time.Millisecond)
	if count := len(heldStarts(t, journey.dir)); count != 3 {
		t.Fatalf("later original batch bypassed held non-entry remainder: %d", count)
	}
	if err := os.WriteFile(filepath.Join(journey.dir, "release-all"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	third := finishHeld(t, journey)
	if third.err != nil {
		t.Fatal(third.err)
	}
	if count := len(heldStarts(t, journey.dir)); count != 6 {
		t.Fatalf("repeated non-entry lost or replayed actual clients: %d", count)
	}
	final := readRunState(t, journey.run)
	after, _ := json.Marshal(reviewStep(&final).Inputs)
	if !reflect.DeepEqual(inputs, after) {
		t.Fatal("repeated non-entry replaced original captured scheduling")
	}
	log, err := ReadReducedRunLogV2(mustReader(t, journey.run), journey.run)
	if err != nil || log.FirstUnreadable != nil {
		t.Fatal(err)
	}
	thirdDispatches := 0
	for id := range log.State.Attempts {
		if strings.Contains(id, ":dispatch-000003") {
			thirdDispatches++
		}
	}
	if thirdDispatches != 2 {
		t.Fatalf("historical unentered starts did not retain exact fresh logical dispatches: %d", thirdDispatches)
	}
}

func TestCommonWaveNonEntryOtherUnknownStillDeniesAtSpareCapacity(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("legacy reusable non-entry plus an unrelated cleanup obligation is Linux-only; Darwin uses the captured native risk gate")
	}
	_, journey := nativeReviewNonEntryFixture(t)
	writer, reader, state, _, dir, err := openLockedRun(journey.run)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	log, err := ReadReducedRunLogV2(reader, dir)
	if err != nil || log.FirstUnreadable != nil {
		t.Fatal(err)
	}
	var plan ParallelCallPlanV1
	for _, input := range reviewStep(&state).Inputs {
		if input.ArtifactType == ParallelCallPlanArtifactV1 {
			plan, err = readJSON[ParallelCallPlanV1](reader, input.Content)
			if err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if len(plan.Batches) != 2 || len(plan.Batches[0].Calls) != 3 {
		t.Fatal("actual native original plan differs")
	}
	description := reviewCallsOperationDescription()
	for _, planned := range plan.Batches[0].Calls[1:] {
		coordinates, err := waveNonEntryCoordinates(reader, log.State, description, plan.AssignmentWaveRef, planned.AssignmentRef)
		if err != nil || len(coordinates) != 1 {
			t.Fatal("matched native source proof is missing before adding unrelated unknown", err)
		}
	}
	// Match Continue's fresh writer-local observation of the real earlier
	// source results before recording an independently uncovered obligation.
	producer, err := runLogProducerFor(writer, reader, dir)
	if err != nil {
		t.Fatal(err)
	}
	producer.observeAttemptResultCheckpoints(context.Background(), reader)
	if err := requireRestoredCleanup(writer, reader, dir); err != nil {
		t.Fatal(err)
	}
	prepared, err := readCapturedReviewExecutionV8(reader, state)
	if err != nil {
		t.Fatal(err)
	}
	calls, err := restoreReviewPlanCallsV8(reader, state, prepared, plan)
	if err != nil {
		t.Fatal(err)
	}
	unknown := calls[3]
	owner, err := readJSON[AssignmentV1](reader, unknown.AssignmentRef)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	if err := appendAdmittedRunLogV2(writer, reader, dir, at, "call_authorized", &description.StageRef, &description.StepRef, []store.ContentRef{unknown.RequestRef, unknown.AssignmentRef, plan.AssignmentWaveRef}, map[string]any{"step": description.StepRef, "role": owner.RoleID, "target": unknown.Target.TargetRef, "compatible_targets": owner.CompatibleRegistryTargetRefs}); err != nil {
		t.Fatal(err)
	}
	// A synthetic exact captured start with no invocation/result proof creates
	// a real Unknown obligation, not a client launch or crash qualification.
	if err := emitStartedAttemptRunLogV2(writer, reader, dir, at, description.StageRef, description.StepRef, "unknown-native-other-member", unknown.Target.TargetRef, unknown.RequestRef, unknown.AssignmentRef, plan.AssignmentWaveRef); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	reader = mustReader(t, dir)
	before, err := ReadReducedRunLogV2(reader, dir)
	if err != nil || before.FirstUnreadable != nil {
		t.Fatal(err)
	}
	_, err = (Service{}).Continue(context.Background(), dir)
	if !errors.Is(err, errCleanupCapacityUnestablished) {
		t.Fatal("valid non-entry data excused another uncovered physical obligation", err)
	}
	after, readErr := ReadReducedRunLogV2(reader, dir)
	if readErr != nil || after.FirstUnreadable != nil || len(after.State.Attempts) != len(before.State.Attempts) || len(heldStarts(t, journey.dir)) != 1 || after.State.PendingInteraction != nil || after.State.ReviewControl.CurrentCandidateRef != nil {
		t.Fatal("Unknown allowed new start/presentation/result", readErr)
	}
	for _, entry := range after.Entries[len(before.Entries):] {
		if entry.Kind == "wave_settled" || entry.Kind == "stage_finished" || entry.Kind == "interaction_requested" || entry.Kind == "attempt_started" {
			t.Fatal("Unknown allowed a forbidden effect", entry.Kind)
		}
	}
}

func TestCommonWaveNonEntryEffectsRecheckLostSourceAfterSelection(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("legacy source-local non-entry checkpoint recheck is Linux-only; Darwin rechecks admitted onward authority separately")
	}
	for _, effect := range []string{"dispatch", "batch-publication"} {
		t.Run(effect, func(t *testing.T) {
			_, journey := nativeReviewNonEntryFixture(t)
			writer, reader, state, _, dir, err := openLockedRun(journey.run)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			producer, err := runLogProducerFor(writer, reader, dir)
			if err != nil {
				t.Fatal(err)
			}
			producer.observeAttemptResultCheckpoints(context.Background(), reader)
			if err := requireRestoredCleanup(writer, reader, dir); err != nil {
				t.Fatal(err)
			}
			description := reviewCallsOperationDescription()
			position, err := description.Wave.locateWave(reader, state, producer.state)
			if err != nil {
				t.Fatal(err)
			}
			if err := projectWaveNonEntryCoordinates(reader, producer.state, description, &position); err != nil {
				t.Fatal(err)
			}
			work := map[store.ContentRef]waveCallV8{}
			members := []store.ContentRef{}
			var lost attemptResultBinding
			for _, member := range position.Members {
				if !waveMemberHasNonEntryCoordinates(member) {
					continue
				}
				call, err := description.Wave.(waveCallBinding).hydrateWaveMember(reader, state, position, member)
				if err != nil {
					t.Fatal(err)
				}
				if err := validateCapturedWaveMember(reader, producer.state, description, position, member, &call); err != nil {
					t.Fatal("positive current native non-entry member", err)
				}
				if len(members) == 0 {
					lost = member.NonEntry[0]
				}
				members = append(members, member.Row.AssignmentArtifactRef)
				work[member.Row.AssignmentArtifactRef] = call
			}
			if len(members) != 2 || position.Plan == nil {
				t.Fatal("current native original holes absent")
			}
			batch := position.Plan.Batches[0]
			batch.Calls = nil
			for _, planned := range position.Plan.Batches[0].Calls {
				if _, exists := work[planned.AssignmentRef]; exists {
					batch.Calls = append(batch.Calls, planned)
				}
			}
			path, ok := attemptResultCheckpointPath(reader, lost)
			if !ok {
				t.Fatal("selected source result has no exact path")
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			// Earlier source observation remains private physical evidence, never
			// a substitute for the effect-owned fresh logical non-entry join.
			if err := requireRestoredCleanup(writer, reader, dir); err != nil {
				t.Fatal("independent earlier physical conjunction unexpectedly lost", err)
			}
			before := waveManagedSnapshot(t, dir)
			beforeState, err := json.Marshal(state)
			if err != nil {
				t.Fatal(err)
			}
			run := waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: reader, runDir: dir, effects: ordinaryWaveEffects{}}
			if effect == "dispatch" {
				err = dispatchCapturedWave(&run, description, position, waveAction{Kind: waveDispatchCaptured, Members: members}, &state)
			} else {
				err = publishCapturedWaveBatch(&run, description, position, &state, work, batch)
			}
			if err == nil || !strings.Contains(err.Error(), "non-entry selection lost its actual source results") {
				t.Fatal("actual effect failed to recheck selected source", err)
			}
			afterState, marshalErr := json.Marshal(state)
			if marshalErr != nil || !reflect.DeepEqual(beforeState, afterState) || !reflect.DeepEqual(before, waveManagedSnapshot(t, dir)) || len(heldStarts(t, journey.dir)) != 1 {
				t.Fatal("lost source proof allowed mutation or invocation", marshalErr)
			}
		})
	}
}
