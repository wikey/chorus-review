package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/wikey/chorus-review/internal/store"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Selection units do not establish native dispatch, cleanup or effect authority.
func waveSelectorFixture() (OperationDescription, wavePosition) {
	description := OperationDescription{ID: "ballots", StageRef: "framing", StepRef: "framing_ballots", Kind: StepKindWave}
	waveRef := framingRecoveryRecordRef([]byte("wave"))
	position := wavePosition{Owner: &StepState{StepRef: description.StepRef, StageRef: description.StageRef, Status: "running"}, WaveRef: waveRef, WaveStatus: "authorized", Wave: &AssignmentWaveV1{WaveRef: "framing_ballots-wave-000001"}, Plan: &ParallelCallPlanV1{AssignmentWaveRef: waveRef}}
	for i := 0; i < 3; i++ {
		ref := framingRecoveryRecordRef([]byte(fmt.Sprintf("assignment-%d", i)))
		decision := framingRecoveryRecordRef([]byte(fmt.Sprintf("decision-%d", i)))
		request := framingRecoveryRecordRef([]byte(fmt.Sprintf("request-%d", i)))
		position.Wave.AssignmentRefs = append(position.Wave.AssignmentRefs, ref)
		position.Members = append(position.Members, waveMemberPosition{Owner: AssignmentV1{StepRef: description.StepRef}, Row: AssignmentState{AssignmentArtifactRef: ref, Status: "authorized", DecisionRef: &decision}, Request: request})
	}
	return description, position
}

func TestWaveSelectorPreservesDrainSettlementAndRecoveryOrder(t *testing.T) {
	description, position := waveSelectorFixture()
	selected := framingRecoveryRecordRef([]byte("accepted peer"))
	position.Members[0].Row.Status, position.Members[0].Row.SelectedValueRef = "selected", &selected
	uncertain := &position.Members[1]
	uncertain.Row.Status = "running"
	uncertain.Attempts = []ReducedLogAttempt{{Assignment: uncertain.Row.AssignmentArtifactRef, Wave: position.WaveRef, Status: "complete", Outcome: "interrupted", ClosedSequence: 9}}
	action, err := selectWaveAction(description, position, nil)
	if err != nil || action.Kind != waveDispatchCaptured || !reflect.DeepEqual(action.Members, []store.ContentRef{position.Members[2].Row.AssignmentArtifactRef}) {
		t.Fatalf("original never-started member did not precede recovery: %+v %v", action, err)
	}
	position.Members[2].Row.Status = "unresolved"
	action, err = selectWaveAction(description, position, nil)
	if err != nil || action.Kind != waveSettle {
		t.Fatalf("drained wave did not select settlement: %+v %v", action, err)
	}
	position.WaveStatus = "complete"
	action, err = selectWaveAction(description, position, nil)
	want := []store.ContentRef{position.Members[1].Row.AssignmentArtifactRef, position.Members[2].Row.AssignmentArtifactRef}
	if err != nil || action.Kind != wavePresentRecovery || !reflect.DeepEqual(action.Members, want) {
		t.Fatalf("recovery lost uncertain/late failure or included accepted peer: %+v %v", action, err)
	}
	if position.Members[0].Row.SelectedValueRef == nil || *position.Members[0].Row.SelectedValueRef != selected {
		t.Fatal("selection changed accepted peer")
	}
}

func TestWaveSelectorSeparatesRecordedStartFromBatchRunning(t *testing.T) {
	for _, admittedStart := range []bool{false, true} {
		t.Run(fmt.Sprint(admittedStart), func(t *testing.T) {
			description, position := waveSelectorFixture()
			for i := range position.Members {
				value := framingRecoveryRecordRef([]byte(fmt.Sprintf("selected-%d", i)))
				position.Members[i].Row.Status = "selected"
				position.Members[i].Row.SelectedValueRef = &value
			}
			member := &position.Members[1]
			member.Row.Status, member.Row.SelectedValueRef = "running", nil
			member.Call = &ReducedLogCall{Assignment: member.Row.AssignmentArtifactRef, Wave: position.WaveRef, Step: description.StepRef, Request: member.Request}
			if admittedStart {
				member.Attempts = []ReducedLogAttempt{{Assignment: member.Row.AssignmentArtifactRef, Wave: position.WaveRef, Status: "running"}}
			}
			action, err := selectWaveAction(description, position, nil)
			want := waveDispatchCaptured
			if admittedStart {
				want = waveSettle
			}
			if err != nil || action.Kind != want {
				t.Fatalf("recorded start classification: %+v %v", action, err)
			}
		})
	}
}

func TestWaveSelectorCueAndAcceptedPublicationBoundaries(t *testing.T) {
	description, position := waveSelectorFixture()
	position.MissingAcceptedEffects = []recoveryCommitFactV1{{}}
	if action, err := selectWaveAction(description, position, nil); err != nil || action.Kind != waveCompleteAcceptedEffects {
		t.Fatalf("missing accepted suffix was not selected independently of new dispatch: %+v %v", action, err)
	}
	if _, err := selectWaveAction(description, position, &waveCueInput{InteractionID: "foreign"}); err == nil {
		t.Fatal("invalid fresh cue selected accepted repair or dispatch")
	}
	position.Owner.Status = "awaiting_input"
	position.PendingID = "interaction-000001"
	position.Pending = &ReducedLogInteraction{Open: true, Recovery: &ComputedRecoveryInteraction{Failures: []ComputedRecoveryFailure{{Step: description.StepRef}}}}
	cue := &waveCueInput{InteractionID: position.PendingID}
	if action, err := selectWaveAction(description, position, cue); err != nil || action.Kind != wavePrepareRecoveryAnswer {
		t.Fatalf("fresh answer was not privately prepared first: %+v %v", action, err)
	}
	position.MissingAcceptedEffects = nil
	if action, err := selectWaveAction(description, position, nil); err != nil || action.Kind != waveReturnOutcome || action.Outcome != StageAwaitingOperator {
		t.Fatalf("pending recovery did not remain awaiting operator: %+v %v", action, err)
	}
	answer := framingRecoveryRecordRef([]byte("accepted answer"))
	position.Pending.Answer = &answer
	if _, err := selectWaveAction(description, position, cue); err == nil {
		t.Fatal("accepted answer was freshly admitted again")
	}
}

func TestWaveSelectorRetainsPreparationAndCurrentAuthority(t *testing.T) {
	for _, defect := range []string{"fresh", "partial-without-wave", "missing-plan", "missing-request", "wrong-plan", "wrong-position", "wrong-owner", "missing-decision", "running-without-call", "running-captured-plan", "running-wrong-plan-task", "running-missing-plan-request", "wrong-call", "settled-unstarted", "stopped-member"} {
		t.Run(defect, func(t *testing.T) {
			description, position := waveSelectorFixture()
			want := waveActionKind(0)
			switch defect {
			case "fresh":
				position.WaveRef, position.Wave, position.Plan, position.Members = store.ContentRef{}, nil, nil, nil
				want = wavePrepareInitial
			case "partial-without-wave":
				position.WaveRef, position.Wave = store.ContentRef{}, nil
				want = waveCompletePreparation
			case "missing-plan":
				position.Plan = nil
				want = waveCompletePreparation
			case "missing-request":
				position.Members[1].Request = store.ContentRef{}
				want = waveCompletePreparation
			case "wrong-plan":
				position.Plan.AssignmentWaveRef = framingRecoveryRecordRef([]byte("foreign"))
			case "wrong-position":
				position.Wave.AssignmentRefs[1] = position.Wave.AssignmentRefs[0]
			case "wrong-owner":
				position.Members[1].Owner.StepRef = "framing_counsel"
			case "missing-decision":
				position.Members[1].Row.DecisionRef = nil
			case "running-without-call":
				position.Members[1].Row.Status = "running"
			case "running-captured-plan", "running-wrong-plan-task", "running-missing-plan-request":
				member := &position.Members[1]
				member.Row.Status = "running"
				member.Owner.StageRef, member.Owner.TaskRef = description.StageRef, "captured-task"
				position.Wave.Mode = "profile_policy"
				position.Plan.ParallelCallPlanSchema = ParallelCallPlanArtifactV1
				position.Plan.StageRef, position.Plan.CallFamilyRef, position.Plan.Mode = description.StageRef, position.Wave.WaveRef, position.Wave.Mode
				position.Plan.Batches = []ParallelCallBatchV1{{Calls: []ParallelPlannedCallV1{{TaskRef: member.Owner.TaskRef, AssignmentRef: member.Row.AssignmentArtifactRef}}}}
				if defect == "running-captured-plan" {
					want = waveDispatchCaptured
				} else if defect == "running-wrong-plan-task" {
					position.Plan.Batches[0].Calls[0].TaskRef = "foreign-task"
				} else {
					member.Request = store.ContentRef{}
				}
			case "wrong-call":
				member := &position.Members[1]
				member.Call = &ReducedLogCall{Assignment: member.Row.AssignmentArtifactRef, Wave: position.WaveRef, Step: description.StepRef, Request: framingRecoveryRecordRef([]byte("foreign"))}
			case "settled-unstarted":
				position.WaveStatus = "complete"
			case "stopped-member":
				position.Members[1].Row.Status = "stopped"
			}
			action, err := selectWaveAction(description, position, nil)
			if want == 0 {
				if err == nil {
					t.Fatalf("incompatible authority selected work: %+v", action)
				}
			} else if err != nil || action.Kind != want {
				t.Fatalf("missing preparation selection: %+v %v", action, err)
			}
		})
	}
}

func TestWaveSelectorFinishesOnlyMissingResultEffects(t *testing.T) {
	description, position := waveSelectorFixture()
	for i := range position.Members {
		value := framingRecoveryRecordRef([]byte(fmt.Sprintf("selected-%d", i)))
		position.Members[i].Row.Status = "selected"
		position.Members[i].Row.SelectedValueRef = &value
	}
	if action, err := selectWaveAction(description, position, nil); err != nil || action.Kind != waveSettle {
		t.Fatalf("selected wave bypassed settlement: %+v %v", action, err)
	}
	position.WaveStatus = "complete"
	if action, err := selectWaveAction(description, position, nil); err != nil || action.Kind != wavePublishResult {
		t.Fatalf("settled selected wave did not derive missing result: %+v %v", action, err)
	}
	position.PublishedResult = framingRecoveryRecordRef([]byte("result"))
	if action, err := selectWaveAction(description, position, nil); err != nil || action.Kind != waveFinishOwner {
		t.Fatalf("published result was not retained for missing owner finish: %+v %v", action, err)
	}
	position.Owner.Status = "completed"
	if action, err := selectWaveAction(description, position, nil); err != nil || action.Kind != waveReturnOutcome || action.Outcome != StageCompleted {
		t.Fatalf("completed owner selected repeated effects: %+v %v", action, err)
	}
}

type countingWaveEffects struct{ calls int }

func (effects *countingWaveEffects) applyWaveAction(_ *waveRun, _ OperationDescription, _ wavePosition, _ waveAction) (bool, error) {
	effects.calls++
	return false, nil
}

func TestWaveRestrictedReceiverOnlyDeniesEffects(t *testing.T) {
	delegate := &countingWaveEffects{}
	restricted := acceptedWaveEffectsOnly{next: delegate}
	for _, kind := range []waveActionKind{wavePrepareInitial, waveCompletePreparation, waveRepairAttempt, waveDispatchCaptured, wavePrepareRecoveryAnswer, waveSettle, wavePresentRecovery, wavePublishResult, waveFinishOwner} {
		if applied, err := restricted.applyWaveAction(nil, OperationDescription{}, wavePosition{}, waveAction{Kind: kind}); err != nil || applied {
			t.Fatalf("restricted receiver permitted fresh effect %d: %v", kind, err)
		}
	}
	if delegate.calls != 0 {
		t.Fatal("denied effects reached a delegate")
	}
	if _, err := restricted.applyWaveAction(nil, OperationDescription{}, wavePosition{}, waveAction{Kind: waveCompleteAcceptedEffects}); err != nil || delegate.calls != 1 {
		t.Fatal("restricted receiver replaced accepted-publication policy or selected work")
	}
}

func TestBallotWaveRecordedCoordinatesAtNativeRecovery(t *testing.T) {
	fixture := setupMixedRecoveryFixture(t)
	admitted, err := ReadReducedRunLogV2(fixture.reader, fixture.run)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatalf("native pending log: %v %+v", err, admitted.FirstUnreadable)
	}
	description := rawBallotOperationDescription()
	before := waveManagedSnapshot(t, fixture.run)
	position, err := description.Wave.locateWave(fixture.reader, fixture.state, admitted.State)
	if err != nil {
		t.Fatal(err)
	}
	if position.Owner.StepRef != "framing_ballots" || position.PendingID != fixture.interaction || position.Pending == nil || position.Pending.Recovery == nil || len(position.Members) != 3 || position.WaveStatus != "complete" {
		t.Fatalf("binding lost actual native recovery coordinates: %+v", position)
	}
	selected, unresolved := 0, 0
	for _, member := range position.Members {
		switch member.Row.Status {
		case "selected":
			selected++
		case "unresolved":
			unresolved++
		}
	}
	if selected != 1 || unresolved != 2 {
		t.Fatalf("native binding changed accepted peers or unresolved set: %d/%d", selected, unresolved)
	}
	writer, err := store.OpenRunWriter(fixture.run)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	spy := &countingWaveEffects{}
	outcome, err := runStageEngine(waveRun{ctx: context.Background(), writer: writer, reader: fixture.reader, runDir: fixture.run, effects: acceptedWaveEffectsOnly{next: spy}}, description)
	if err != nil || outcome.Kind != StageAwaitingOperator || spy.calls != 0 {
		t.Fatalf("common pending boundary performed effects: %+v %v calls=%d", outcome, err, spy.calls)
	}
	if !reflect.DeepEqual(before, waveManagedSnapshot(t, fixture.run)) {
		t.Fatal("coordinate lookup/common pending outcome changed native run")
	}
}

func TestCommonWaveCapturedOriginalBatchCuts(t *testing.T) {
	for _, boundary := range []string{"before-initial-plan", "before-first-call", "after-first-start-unknown", "after-first-start-bound-result"} {
		t.Run(boundary, func(t *testing.T) {
			fixture := setupMixedRecoveryFixture(t)
			if boundary == "after-first-start-bound-result" {
				primeCommonWaveResultCheckpoint(t, fixture)
			}
			log, err := ReadReducedRunLogV2(fixture.reader, fixture.run)
			if err != nil || log.FirstUnreadable != nil {
				t.Fatal("native logical-cut source", err)
			}
			logPath := filepath.Join(fixture.run, store.RunLogV2Name)
			wire, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(logPath)
			if err != nil {
				t.Fatal(err)
			}
			cut := 0
			for i, entry := range log.Entries {
				if entry.StepRef == nil || *entry.StepRef != "framing_ballots" {
					continue
				}
				if boundary == "before-initial-plan" && entry.Kind == "step_inputs_recorded" {
					first, err := factNonnegativeInt(entry, "first_index")
					if err != nil {
						t.Fatal(err)
					}
					if first == 0 {
						cut = i + 1
						break
					}
				}
				if boundary == "before-first-call" && entry.Kind == "call_authorized" {
					cut = i
					break
				}
				if boundary != "before-first-call" && entry.Kind == "attempt_started" {
					cut = i + 1
					break
				}
			}
			if cut == 0 {
				t.Fatal("native producer did not expose the selected durable boundary")
			}
			if boundary == "after-first-start-unknown" {
				binding, ok := attemptResultBindingAtStart(log.Entries[cut-1])
				checkpoint, applicable := attemptResultCheckpointPath(fixture.reader, binding)
				if !ok || !applicable {
					t.Fatal("missing-result negative lacks an exact admitted dispatch")
				}
				if info, err := os.Lstat(checkpoint); err != nil || !info.Mode().IsRegular() {
					t.Fatalf("missing-result negative did not encounter an actual checkpoint: %v", err)
				}
				if err := os.Remove(checkpoint); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Lstat(checkpoint); !os.IsNotExist(err) {
					t.Fatal("missing-result negative retained its original checkpoint", err)
				}
			}
			// This is a synthetic legal-log cut of a completed finite native run,
			// not a controller-death or original-provider cleanup qualification.
			if err := os.WriteFile(logPath, bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil), info.Mode().Perm()); err != nil {
				t.Fatal(err)
			}
			writer, reader, opened, warnings, dir, err := openLockedRun(fixture.run)
			if err != nil {
				t.Fatal("current cut opener", err)
			}
			defer writer.Close()
			if err := continuationBundleValidator(reader, opened); err != nil {
				t.Fatal("ordinary captured bundle boundary", err)
			}
			producer, err := runLogProducerFor(writer, reader, dir)
			if err != nil {
				t.Fatal(err)
			}
			producer.observeAttemptResultCheckpoints(context.Background(), reader)
			waveCount := len(opened.AssignmentExecution.Waves)
			if boundary == "before-initial-plan" {
				if step := stepByRef(&opened, "framing_ballots"); step == nil || len(step.Inputs) != 2 || len(step.Attempts) != 0 {
					t.Fatal("fresh common boundary was already constructed")
				}
				waveCount++
			}
			before := waveManagedSnapshot(t, dir)
			outcome, err := runStageEngine(waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: reader, runDir: dir, warnings: warnings, effects: ordinaryWaveEffects{}}, rawBallotOperationDescription())
			if boundary == "after-first-start-unknown" {
				if !errors.Is(err, errCleanupCapacityUnestablished) || !reflect.DeepEqual(before, waveManagedSnapshot(t, dir)) {
					t.Fatalf("missing exact result lost no-effect physical refusal: %v", err)
				}
				return
			}
			if err != nil || outcome.Kind != StageAwaitingOperator || outcome.State.PendingInteraction == nil {
				t.Fatalf("common captured remainder %s: kind=%v err=%v", boundary, outcome.Kind, err)
			}
			recovered, err := ReadReducedRunLogV2(reader, dir)
			if err != nil || recovered.FirstUnreadable != nil {
				t.Fatal("common captured result", err)
			}
			interaction := recovered.State.Interactions[outcome.State.PendingInteraction.InteractionRef]
			if interaction.Recovery == nil || len(interaction.Recovery.Failures) != 2 || len(outcome.State.AssignmentExecution.Waves) != waveCount {
				t.Fatal("drain lost late failure/uncertainty or manufactured a carry wave")
			}
			starts, settlements := 0, 0
			for _, entry := range recovered.Entries {
				if entry.StepRef != nil && *entry.StepRef == "framing_ballots" {
					if entry.Kind == "attempt_started" {
						starts++
					}
					if entry.Kind == "wave_settled" {
						settlements++
					}
				}
			}
			if starts != 3 || settlements != 1 {
				t.Fatalf("original members repeated or actual wave resettled: starts=%d settled=%d", starts, settlements)
			}
			selected := 0
			for _, row := range outcome.State.AssignmentExecution.Assignments {
				owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
				if err != nil {
					t.Fatal(err)
				}
				if owner.StepRef == "framing_ballots" && row.Status == "selected" {
					selected++
				}
			}
			if selected != 1 {
				t.Fatal("common recovery included or erased the accepted peer")
			}
		})
	}
}

func TestCommonWaveWholeRecoveryAnswer(t *testing.T) {
	for _, scenario := range []string{"retry-supply", "retarget-supply", "all-supply", "stop", "bad-digest-0", "bad-digest-1", "bad-digest-2", "bad-value-0", "bad-value-1", "bad-value-2"} {
		t.Run(scenario, func(t *testing.T) {
			invalid := strings.HasPrefix(scenario, "bad-")
			var f mixedRecoveryFixture
			if invalid {
				f = setupMixedRecoveryFixtureWithModes(t, map[string]string{"systems_architect": "ballot-three-invalid", "product_manager": "ballot-three-invalid", "radical_pragmatist": "ballot-three-invalid"})
			} else {
				f = setupMixedRecoveryFixture(t)
			}
			digest := fmt.Sprintf("%x", sha256.Sum256(f.exact))
			actions := []any{}
			for index, failure := range f.brief.Facts.Unresolved {
				action := map[string]any{"assignment_ref": failure.AssignmentRef, "action": "operator_supply_response", "response_path": f.responsePath, "response_sha256": digest, "preparation": "manual"}
				if index == 1 && (scenario == "retry-supply" || scenario == "retarget-supply") {
					action = map[string]any{"assignment_ref": failure.AssignmentRef, "action": "retry_same_target"}
					if scenario == "retarget-supply" {
						action["action"], action["target_ref"] = "dispatch_target", f.target
					}
				}
				if invalid && strings.HasSuffix(scenario, fmt.Sprint(index)) {
					if strings.HasPrefix(scenario, "bad-digest-") {
						action["response_sha256"] = strings.Repeat("0", 64)
					} else {
						bad := []byte("{\"judgments\":[]}")
						path := filepath.Join(filepath.Dir(f.responsePath), "invalid-ballot.json")
						if err := os.WriteFile(path, bad, 0600); err != nil {
							t.Fatal(err)
						}
						action["response_path"], action["response_sha256"] = path, fmt.Sprintf("%x", sha256.Sum256(bad))
					}
				}
				actions = append(actions, action)
			}
			response := map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": actions}
			if scenario == "stop" {
				response["action"], response["assignment_actions"] = "stop", []any{}
			}
			wire, err := json.Marshal(response)
			if err != nil {
				t.Fatal(err)
			}
			var decoded assignmentRecoveryResponseV1
			if err := json.Unmarshal(wire, &decoded); err != nil {
				t.Fatal(err)
			}
			answerPath := writeStructuredCue(t, filepath.Dir(f.responsePath), "common-wave-answer.yaml", f.interaction, response)
			answer, err := os.ReadFile(answerPath)
			if err != nil {
				t.Fatal(err)
			}
			writer, reader, _, warnings, dir, err := openLockedRun(f.run)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			if err := continuationBundleValidator(reader, f.state); err != nil {
				t.Fatal(err)
			}
			producer, err := runLogProducerFor(writer, reader, dir)
			if err != nil {
				t.Fatal(err)
			}
			producer.observeAttemptResultCheckpoints(context.Background(), reader)
			state := stateFromReducedRunLogV2(producer.state)
			description := rawBallotOperationDescription()
			position, err := description.Wave.locateWave(reader, state, producer.state)
			if err != nil {
				t.Fatal(err)
			}
			cue := waveCueInput{InteractionID: f.interaction, Answer: answer, Response: decoded}
			before := waveManagedSnapshot(t, dir)
			stateBefore, _ := json.Marshal(state)
			prepared, prepErr := prepareWaveRecoveryAnswer(reader, description, state, position, cue, Service{}.now()())
			stateAfter, _ := json.Marshal(state)
			if !bytes.Equal(stateBefore, stateAfter) || !reflect.DeepEqual(before, waveManagedSnapshot(t, dir)) {
				t.Fatal("whole-answer preparation mutated its input or managed operands")
			}
			if !invalid && prepErr != nil {
				t.Fatal("required complete-answer preparation", prepErr)
			}
			if invalid && prepErr == nil {
				t.Fatal("invalid member escaped whole-answer preparation")
			}
			beforeWaves := len(state.AssignmentExecution.Waves)
			if !invalid && scenario != "stop" {
				wantWaves := beforeWaves
				if scenario != "all-supply" {
					wantWaves++
				}
				if len(prepared.State.AssignmentExecution.Waves) != wantWaves {
					t.Fatal("private answer invented per-supply waves or split retry wave")
				}
			}
			outcome, err := runStageEngine(waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: reader, runDir: dir, warnings: warnings, cue: &cue, effects: ordinaryWaveEffects{}}, description)
			if invalid {
				if strings.HasPrefix(scenario, "bad-value-") {
					if err != nil || outcome.Kind != StageRefused || outcome.FailureCode != "operator_response_rejected" {
						t.Fatalf("semantic supply rejection changed transport: %+v %v", outcome, err)
					}
				} else if err == nil {
					t.Fatal("invalid digest accepted")
				}
				if !reflect.DeepEqual(before, waveManagedSnapshot(t, dir)) {
					t.Fatal("first/middle/last invalid member retained a valid peer or other effect")
				}
				return
			}
			wantKind := StageCompleted
			if scenario == "stop" {
				wantKind = StageTerminal
			}
			if err != nil || outcome.Kind != wantKind {
				t.Fatalf("common complete answer %s: outcome=%+v err=%v", scenario, outcome.Kind, err)
			}
			log, err := ReadReducedRunLogV2(reader, dir)
			if err != nil || log.FirstUnreadable != nil {
				t.Fatal("common complete answer log", err)
			}
			starts, settlements := 0, 0
			for _, entry := range log.Entries {
				if entry.StepRef != nil && *entry.StepRef == "framing_ballots" {
					if entry.Kind == "attempt_started" {
						starts++
					}
					if entry.Kind == "wave_settled" {
						settlements++
					}
				}
			}
			wantStarts, wantSettlements := 3, 1
			if scenario == "retry-supply" || scenario == "retarget-supply" {
				wantStarts++
				wantSettlements++
			}
			if starts != wantStarts || settlements != wantSettlements {
				t.Fatalf("operator supply dispatched, captured ancestor replayed or wave resettled: starts=%d settlements=%d", starts, settlements)
			}
		})
	}
}

type waveManagedOperand struct {
	Mode    os.FileMode
	Content []byte
	Link    string
}

func waveManagedSnapshot(t *testing.T, root string) map[string]waveManagedOperand {
	t.Helper()
	operands := map[string]waveManagedOperand{}
	if err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if filepath.Base(relative) == "writer.lock" {
			return nil
		}
		operand := waveManagedOperand{Mode: info.Mode()}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			operand.Link, err = os.Readlink(path)
		case info.Mode().IsRegular():
			operand.Content, err = os.ReadFile(path)
		case !info.IsDir():
			return fmt.Errorf("unexpected managed operand kind: %s", path)
		}
		if err == nil {
			operands[relative] = operand
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return operands
}

func primeCommonWaveResultCheckpoint(t *testing.T, fixture mixedRecoveryFixture) {
	t.Helper()
	admitted, err := ReadReducedRunLogV2(fixture.reader, fixture.run)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal("native common priming source", err)
	}
	path := filepath.Join(fixture.run, store.RunLogV2Name)
	wire, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	cut := 0
	for i, entry := range admitted.Entries {
		if entry.StepRef != nil && *entry.StepRef == "framing_ballots" && entry.Kind == "call_authorized" {
			cut = i
			break
		}
	}
	if cut == 0 {
		t.Fatal("native common priming lacks original captured plan")
	}
	if err := os.WriteFile(path, bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil), info.Mode().Perm()); err != nil {
		t.Fatal(err)
	}
	writer, reader, _, warnings, dir, err := openLockedRun(fixture.run)
	if err != nil {
		t.Fatal(err)
	}
	outcome, runErr := runStageEngine(waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: reader, runDir: dir, warnings: warnings, effects: ordinaryWaveEffects{}}, rawBallotOperationDescription())
	closeErr := writer.Close()
	if runErr != nil || closeErr != nil || outcome.Kind != StageAwaitingOperator {
		t.Fatalf("actual common finite result source failed: kind=%v run=%v close=%v", outcome.Kind, runErr, closeErr)
	}
	reader = mustReader(t, dir)
	completed, err := ReadReducedRunLogV2(reader, dir)
	if err != nil || completed.FirstUnreadable != nil {
		t.Fatal("actual common result log", err)
	}
	for _, entry := range completed.Entries {
		if entry.StepRef == nil || *entry.StepRef != "framing_ballots" || entry.Kind != "attempt_started" {
			continue
		}
		binding, ok := attemptResultBindingAtStart(entry)
		checkpoint, applicable := attemptResultCheckpointPath(reader, binding)
		if !ok || !applicable {
			t.Fatal("common finite result lacks exact original dispatch address")
		}
		if info, err := os.Lstat(checkpoint); err != nil || !info.Mode().IsRegular() {
			t.Fatalf("actual common finite callback did not publish its bound result: %v", err)
		}
		return
	}
	t.Fatal("actual common finite result has no original admitted start")
}

// O9 composed restricted case: a graph-less acceptedWaveEffectsOnly engine run
// finishes permitted admitted effects, denies the next fresh effect and returns
// internal StageProgress with zero model dispatch and no successor construction.
func TestStageEngineRestrictedProgressPreserved(t *testing.T) {
	f := makeOptionsRecoveryFixture(t, "generate", true)
	v := optionsRecoveryResponse(f, "retry_same_target")
	before, err := ReadReducedRunLogV2(f.reader, f.dir)
	if err != nil || before.FirstUnreadable != nil {
		t.Fatalf("pre-cue log: %v %+v", err, before.FirstUnreadable)
	}
	beforeSeq := before.State.LastSequence
	outcome, err := optionsRecoveryCueOutcome(t, f, v)
	if err != nil || outcome.Kind != StageProgress {
		t.Fatalf("restricted engine denied fresh work outside internal progress: %+v %v", outcome, err)
	}
	after, err := ReadReducedRunLogV2(f.reader, f.dir)
	if err != nil || after.FirstUnreadable != nil {
		t.Fatalf("post-cue log: %v %+v", err, after.FirstUnreadable)
	}
	state := stateFromReducedRunLogV2(after.State)
	if len(state.AssignmentExecution.Assignments) != 2 || state.AssignmentExecution.Assignments[0].Status != "superseded" || state.AssignmentExecution.Assignments[1].Status != "authorized" {
		t.Fatalf("restricted receiver did not finish the permitted admitted successor: %+v", state.AssignmentExecution.Assignments)
	}
	if len(after.State.Attempts) != 1 {
		t.Fatalf("denied fresh work dispatched a model call: %d attempts", len(after.State.Attempts))
	}
	if after.State.LastSequence <= beforeSeq {
		t.Fatal("permitted admitted effects were not recorded")
	}
	if state.PendingInteraction != nil {
		t.Fatal("answered recovery interaction survived the composed boundary")
	}
}
