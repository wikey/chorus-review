package run

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func TestWaveSettlementRequiresEveryCurrentAttemptClosed(t *testing.T) {
	owner, wave := framingRecoveryRecordRef([]byte("owner")), framingRecoveryRecordRef([]byte("wave"))
	closed := ReducedLogAttempt{Assignment: owner, Wave: wave, Status: "complete", ClosedSequence: 2, Outcome: "interrupted"}
	for _, defect := range []string{"valid", "none", "live", "wrong wave", "sequence", "status", "outcome"} {
		t.Run(defect, func(t *testing.T) {
			log := ReducedRunLog{Attempts: map[string]ReducedLogAttempt{"closed": closed}}
			changed := closed
			switch defect {
			case "none":
				delete(log.Attempts, "closed")
			case "live":
				changed.Status, changed.ClosedSequence = "running", 0
				log.Attempts["live"] = changed
			case "wrong wave":
				changed.Wave = framingRecoveryRecordRef([]byte("other"))
				log.Attempts["closed"] = changed
			case "sequence":
				changed.ClosedSequence = 0
				log.Attempts["closed"] = changed
			case "status":
				changed.Status = "running"
				log.Attempts["closed"] = changed
			case "outcome":
				changed.Outcome = "succeeded"
				log.Attempts["closed"] = changed
			}
			if waveInterruptedMemberClosed(log, owner, wave) != (defect == "valid") {
				t.Fatal("settlement inferred a current closure from incomplete/mismatched history")
			}
		})
	}
}

// Synthetic input-wave obligations, not a native coexisting-recovery prefix.
func TestOptionsWaveSettlesEachRecordedObligation(t *testing.T) {
	f := newOptionsParallelFixture051(t, "generate", "unresolved", true)
	producer, err := runLogProducerFor(f.writer, f.reader, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	state := stateFromReducedRunLogV2(producer.state)
	step := stepByRef(&state, f.step)
	first, err := readJSON[AssignmentWaveV1](f.reader, f.wave)
	if err != nil {
		t.Fatal(err)
	}
	second := first
	second.WaveRef = "separate-recorded-obligation"
	secondRef, err := putJSON(f.reader, second)
	if err != nil {
		t.Fatal(err)
	}
	if err := emitWaveRowRunLogV2(f.writer, f.reader, f.dir, time.Unix(100, 0), 1, AssignmentWaveState{WaveRef: second.WaveRef, ArtifactRef: secondRef, Status: "authorized"}); err != nil {
		t.Fatal(err)
	}
	if err := emitAddedStepInputsRunLogV2(f.writer, f.reader, f.dir, time.Unix(100, 0), "options", f.step, len(step.Inputs), []ArtifactRef{{AssignmentWaveArtifactV1, secondRef}}); err != nil {
		t.Fatal(err)
	}
	path, err := f.reader.BlobPath(f.plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	description := OperationDescription{ID: "options-generate", StageRef: "options", StepRef: f.step, Kind: StepKindWave}
	run := waveRun{ctx: context.Background(), service: Service{}, writer: f.writer, reader: f.reader, runDir: f.dir}
	for _, ref := range []store.ContentRef{f.wave, secondRef} {
		producer, err = runLogProducerFor(f.writer, f.reader, f.dir)
		if err != nil {
			t.Fatal(err)
		}
		state = stateFromReducedRunLogV2(producer.state)
		step = stepByRef(&state, f.step)
		coordinate, err := locateOptionsSettlementV8(f.reader, state, producer.state, *step)
		if err != nil || coordinate == nil || coordinate.WaveRef != ref {
			t.Fatal("shared coordinate hid an original recorded obligation", err)
		}
		if _, err := (ordinaryWaveEffects{}).applyWaveAction(&run, description, wavePosition{Owner: step, Settlement: coordinate}, waveAction{Kind: waveSettle}); err != nil {
			t.Fatal(err)
		}
		path, err := f.reader.BlobPath(ref)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	producer, err = runLogProducerFor(f.writer, f.reader, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	state = stateFromReducedRunLogV2(producer.state)
	coordinate, err := locateOptionsSettlementV8(f.reader, state, producer.state, *stepByRef(&state, f.step))
	if err != nil || coordinate != nil {
		t.Fatal("settled obligations reopened deleted bodies", err)
	}
	for _, row := range state.AssignmentExecution.Waves {
		if row.Status != "complete" {
			t.Fatal("recorded obligation left unsettled")
		}
	}
	log, err := ReadReducedRunLogV2(f.reader, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range log.Entries {
		if entry.Kind == "wave_settled" && entry.StepRef != nil && *entry.StepRef == f.step {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("settled %d facts, want each actual obligation once", count)
	}
}

// Synthetic recorded settlement coordinates; no native controller-death claim.
func TestOptionsWaveSettlementUsesCommonEffect(t *testing.T) {
	for _, family := range []string{"generate", "evaluate"} {
		for _, status := range []string{"selected", "unresolved", "superseded", "stopped", "authorized", "running"} {
			t.Run(family+"/"+status, func(t *testing.T) {
				f := newOptionsParallelFixture051(t, family, status, true)
				path, err := f.reader.BlobPath(f.plan)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				producer, err := runLogProducerFor(f.writer, f.reader, f.dir)
				if err != nil {
					t.Fatal(err)
				}
				state := stateFromReducedRunLogV2(producer.state)
				step := stepByRef(&state, f.step)
				coordinate, err := locateOptionsSettlementV8(f.reader, state, producer.state, *step)
				if err != nil {
					t.Fatal(err)
				}
				ready := status != "authorized" && status != "running"
				if (coordinate != nil) != ready {
					t.Fatal("active/current row settlement barrier changed")
				}
				wave, err := readJSON[AssignmentWaveV1](f.reader, f.wave)
				if err != nil {
					t.Fatal(err)
				}
				position := wavePosition{Owner: step, Wave: &wave, WaveRef: f.wave, WaveStatus: "authorized", Settlement: coordinate}
				description := OperationDescription{ID: "options-" + family, StageRef: "options", StepRef: f.step, Kind: StepKindWave}
				run := waveRun{ctx: context.Background(), service: Service{}, writer: f.writer, reader: f.reader, runDir: f.dir}
				before := waveManagedSnapshot(t, f.dir)
				_, err = (ordinaryWaveEffects{}).applyWaveAction(&run, description, position, waveAction{Kind: waveSettle})
				if ready {
					if err != nil {
						t.Fatal("common settlement reopened old plan/owner/decision", err)
					}
				} else {
					if err == nil || !reflect.DeepEqual(before, waveManagedSnapshot(t, f.dir)) {
						t.Fatal("common settlement accepted active row or changed managed operands", err)
					}
					return
				}
				producer, err = runLogProducerFor(f.writer, f.reader, f.dir)
				if err != nil || producer.state.AssignmentExecution.Waves[0].Status != "complete" {
					t.Fatal("common settlement lost actual wave", err)
				}
				path, err = f.reader.BlobPath(f.wave)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				state = stateFromReducedRunLogV2(producer.state)
				sequence := producer.state.LastSequence
				coordinate, err = locateOptionsSettlementV8(f.reader, state, producer.state, *stepByRef(&state, f.step))
				if err != nil || coordinate != nil {
					t.Fatal("completed common settlement reopened unused body", err)
				}
				after, err := runLogProducerFor(f.writer, f.reader, f.dir)
				if err != nil || after.state.LastSequence != sequence {
					t.Fatal("completed settlement emitted duplicate effects", err)
				}
			})
		}
		for _, fault := range []string{"wave read", "wave decode", "member row"} {
			t.Run(family+"/"+fault, func(t *testing.T) {
				f := newOptionsParallelFixture051(t, family, "unresolved", true)
				producer, err := runLogProducerFor(f.writer, f.reader, f.dir)
				if err != nil {
					t.Fatal(err)
				}
				state := stateFromReducedRunLogV2(producer.state)
				step := stepByRef(&state, f.step)
				coordinate, err := locateOptionsSettlementV8(f.reader, state, producer.state, *step)
				if err != nil || coordinate == nil {
					t.Fatal("valid pre-fault settlement coordinate", err)
				}
				if fault == "wave read" {
					path, err := f.reader.BlobPath(f.wave)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				} else if fault == "wave decode" {
					bad := mustBlob(t, f.reader, "{")
					state.AssignmentExecution.Waves[0].ArtifactRef = bad
					for i := range step.Inputs {
						if step.Inputs[i].ArtifactType == AssignmentWaveArtifactV1 {
							step.Inputs[i].Content = bad
						}
					}
				} else {
					state.AssignmentExecution.Assignments = nil
				}
				before := waveManagedSnapshot(t, f.dir)
				if _, err := locateOptionsSettlementV8(f.reader, state, producer.state, *step); err == nil {
					t.Fatal("common coordinate ignored required settlement operand")
				}
				if !reflect.DeepEqual(before, waveManagedSnapshot(t, f.dir)) {
					t.Fatal("invalid settlement coordinate wrote effects")
				}
				if fault == "wave read" {
					description := OperationDescription{ID: "options-" + family, StageRef: "options", StepRef: f.step, Kind: StepKindWave}
					run := waveRun{ctx: context.Background(), service: Service{}, writer: f.writer, reader: f.reader, runDir: f.dir}
					_, err := (ordinaryWaveEffects{}).applyWaveAction(&run, description, wavePosition{Owner: step, Settlement: coordinate}, waveAction{Kind: waveSettle})
					if err == nil || !reflect.DeepEqual(before, waveManagedSnapshot(t, f.dir)) {
						t.Fatal("settlement effect fault wrote or ignored missing Wave", err)
					}
				}
			})
		}
	}
}

// Private record/hydration units; no native dispatch or cleanup qualification.
func TestOptionsRecoveryRecordPreparationIsPrivate(t *testing.T) {
	for _, family := range []string{"options_generate", "options_evaluate"} {
		t.Run(family, func(t *testing.T) {
			storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
			if err != nil {
				t.Fatal(err)
			}
			writer, dir, err := createRunFixture(storage, "66666666-6666-4666-8666-666666666666")
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			reader, err := storage.BoundRun(dir)
			if err != nil {
				t.Fatal(err)
			}
			bundle, err := putJSON(reader, BundleBindingV1{})
			if err != nil {
				t.Fatal(err)
			}
			ref := framingRecoveryRecordRef([]byte("captured prior"))
			owner := AssignmentV1{AssignmentSchema: AssignmentArtifactV1, AssignmentRef: "assignment-000007", StageRef: "options", StepRef: family, TaskRef: "captured-task", RoleID: "member-1", AttemptNumber: 2, CompatibleRegistryTargetRefs: []string{"current", "alternate"}}
			contextRef, artifact := catalog.ContextOptionCandidatesFramedGeneralV2, catalog.FramedOptionCandidatesArtifactTypeV2
			if family == "options_evaluate" {
				contextRef, artifact = catalog.ContextOptionEvaluationsV2, catalog.FramedOptionEvaluationsArtifactTypeV2
			}
			envelope := request.ExecutorRequestV8{SchemaVersion: 8, RequestSchema: request.ExecutorRequestSchemaV8, AssignmentRef: ref, AssignmentDecisionRef: ref, Target: catalog.ResolvedTarget{TargetRef: "current"}, ResolvedTargetRef: ref, ResponseContract: request.ResponseContract{ArtifactType: artifact, CanonicalSchema: []byte(`{}`), ModelCallBinding: &request.ModelCallContextBinding{ContextRef: contextRef}}, RequestSuffixParts: []request.PartV2{{PartRef: "role", Content: []byte("captured role")}, {PartRef: "options-task:captured-task", Content: []byte(`{"unit_ref":"problem-1","preserved":"qualified source"}`)}}}
			retry := stageRetryV8{InteractionRef: "interaction-000003", Action: "dispatch_target", AnswerRef: framingRecoveryRecordRef([]byte("answer")), PriorRef: ref, Prior: owner, Target: catalog.ResolvedTarget{TargetRef: "alternate"}, TargetRef: ref}
			at := time.Unix(123, 456)
			originalEnvelope, _ := json.Marshal(envelope)
			originalRetry, _ := json.Marshal(retry)
			before := waveManagedSnapshot(t, dir)
			prepared, unit, err := prepareOptionsRecoveryRecordsV8(envelope, retry, 11, at)
			if err != nil || unit != "problem-1" {
				t.Fatal("private Options records", err)
			}
			call, err := hydratePreparedOptionsRecoveryV8(reader, bundle, prepared)
			if err != nil {
				t.Fatal("unpublished Options hydration", err)
			}
			afterEnvelope, _ := json.Marshal(envelope)
			afterRetry, _ := json.Marshal(retry)
			if !bytes.Equal(originalEnvelope, afterEnvelope) || !bytes.Equal(originalRetry, afterRetry) || !reflect.DeepEqual(before, waveManagedSnapshot(t, dir)) {
				t.Fatal("private Options preparation mutated captured operands or managed bytes/modes/links")
			}
			if prepared.Assignment.AssignmentRef != "assignment-000011" || prepared.Assignment.AttemptNumber != 3 || prepared.Assignment.PredecessorAssignmentRef == nil || *prepared.Assignment.PredecessorAssignmentRef != owner.AssignmentRef || prepared.Decision.AnswerRef == nil || *prepared.Decision.AnswerRef != retry.AnswerRef || prepared.Decision.PredecessorAssignmentRef == nil || *prepared.Decision.PredecessorAssignmentRef != retry.PriorRef || prepared.Decision.AssignmentRef != prepared.AssignmentRef || prepared.Envelope.AssignmentRef != prepared.AssignmentRef || prepared.Envelope.AssignmentDecisionRef != prepared.DecisionRef {
				t.Fatal("Options private record closure lost current predecessor/answer/decision joins")
			}
			if prepared.Envelope.RequestSuffixParts[1].PartRef != "options-task:"+prepared.Assignment.TaskRef || !bytes.Equal(prepared.Envelope.RequestSuffixParts[1].Content, envelope.RequestSuffixParts[1].Content) || !reflect.DeepEqual(prepared.Envelope.ResponseContract, envelope.ResponseContract) || prepared.Envelope.FreshInvocation == nil || prepared.Envelope.FreshInvocation.CacheRead || prepared.Envelope.FreshInvocation.FreshnessRef != "interaction-000003:assignment-000011" || call.call.Recovery == nil || call.call.Recovery.AnswerRef != retry.AnswerRef || call.call.Target.TargetRef != "alternate" {
				t.Fatal("Options private hydration changed task meaning/contract/target or lost invocation identity")
			}
			for _, blob := range []struct {
				ref  store.ContentRef
				wire []byte
			}{{prepared.AssignmentRef, prepared.AssignmentWire}, {prepared.DecisionRef, prepared.DecisionWire}, {prepared.RequestRef, prepared.RequestWire}} {
				if framingRecoveryRecordRef(blob.wire) != blob.ref {
					t.Fatal("prepared Options address does not name exact bytes")
				}
				if _, err := reader.ReadBlob(blob.ref); err == nil {
					t.Fatal("unaccepted prepared Options record reached store")
				}
			}
			for _, defect := range []string{"number", "answer", "unit", "task", "step", "schema", "bundle"} {
				t.Run(defect, func(t *testing.T) {
					input, recovery, number, bundleRef := envelope, retry, 12, bundle
					input.RequestSuffixParts = append([]request.PartV2(nil), envelope.RequestSuffixParts...)
					switch defect {
					case "number":
						number = 0
					case "answer":
						recovery.AnswerRef = store.ContentRef{}
					case "unit":
						input.RequestSuffixParts[1].Content = []byte(`{}`)
					case "task":
						input.RequestSuffixParts[1].Content = []byte(`broken`)
					case "step":
						recovery.Prior.StepRef = "framing_counsel"
					case "schema":
						input.ResponseContract.CanonicalSchema = nil
					case "bundle":
						bundleRef = framingRecoveryRecordRef([]byte("missing bundle"))
					}
					snapshot := waveManagedSnapshot(t, dir)
					result, _, err := prepareOptionsRecoveryRecordsV8(input, recovery, number, at)
					if err == nil {
						_, err = hydratePreparedOptionsRecoveryV8(reader, bundleRef, result)
					}
					if err == nil || !reflect.DeepEqual(snapshot, waveManagedSnapshot(t, dir)) {
						t.Fatalf("invalid private Options %s wrote or admitted records: %v", defect, err)
					}
				})
			}
			if err := prepared.commit(reader); err != nil {
				t.Fatal(err)
			}
			wire, err := reader.ReadBlob(prepared.RequestRef)
			if err != nil || !bytes.Equal(wire, prepared.RequestWire) {
				t.Fatal("committed Options request differs from prepared address", err)
			}
			captured, err := request.DecodeCapturedExecutorRequestV8(wire)
			if err != nil || !reflect.DeepEqual(captured, prepared.Envelope) {
				t.Fatal("captured Options request lost prepared values", err)
			}
		})
	}
}
