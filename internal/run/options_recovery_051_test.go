package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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

// Real recovery log grammar surrounds synthetic requests. Cancellation ends
// each accepted cue before dispatch, so these are not provider journeys.
type optionsRecoveryFixture struct {
	writer                          *store.RunWriter
	reader                          *store.Store
	dir, step                       string
	state                           State
	owner                           AssignmentV1
	ownerRef, request, wave, config store.ContentRef
	envelope                        request.ExecutorRequestV8
	wire                            []byte
	target                          catalog.ResolvedTarget
	targetRef                       store.ContentRef
}

var optionsRecoveryFixed = time.Unix(100, 0)

func optionsRecoveryPut(t *testing.T, r *store.Store, v any) store.ContentRef {
	t.Helper()
	ref, e := putJSON(r, v)
	if e != nil {
		t.Fatal(e)
	}
	return ref
}

func makeOptionsRecoveryFixture(t *testing.T, family string, captured bool) optionsRecoveryFixture {
	t.Helper()
	fixed := optionsRecoveryFixed
	put := optionsRecoveryPut
	r, _, e := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if e != nil {
		t.Fatal(e)
	}
	writer, dir, e := createRunFixture(r, "55555555-5555-4555-8555-555555555555")
	if e != nil {
		t.Fatal(e)
	}
	r, e = r.BoundRun(dir)
	if e != nil {
		t.Fatal(e)
	}
	f := optionsRecoveryFixture{writer: writer, reader: r, dir: dir, step: "options_" + family}
	mark := mustBlob(t, r, "captured reference; old Review/frame/ancestor unavailable")
	resolution := ConfigurationResolutionV8{ConfigurationResolutionSchema: ConfigurationResolutionSchemaV8}
	limit := 1
	resolution.EffectiveProfile.OptionsMaxParallelCalls = &limit
	resolution.BundleBindingRef = put(t, r, BundleBindingV1{BindingSchema: "captured-test-bundle"})
	originalTarget := catalog.ResolvedTarget{TargetRef: "original-target", Model: "original-model"}
	originalTargetRef := put(t, r, originalTarget)
	f.target = catalog.ResolvedTarget{TargetRef: "remap-target", Model: "remap-model"}
	f.targetRef = put(t, r, f.target)
	resolution.CapturedTargetRegistry = []ResolvedTargetV4{{TargetRef: originalTarget.TargetRef, ResolvedTargetRef: originalTargetRef}, {TargetRef: f.target.TargetRef, ResolvedTargetRef: f.targetRef}}
	f.config = put(t, r, resolution)
	entry := reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.run-local.v3","configuration_artifact_type":"chorus-review.configuration-resolution.v8"}`, mark, mark, mark, mark, mark, mark, resolution.BundleBindingRef, f.config, mark)
	if _, e = writer.AppendRunLogV2(entry, nil, func(v store.RunLogEntryV2) error { _, x := ReduceRunLog([]store.RunLogEntryV2{v}); return x }); e != nil {
		t.Fatal(e)
	}
	old := "unavailable-ancestor"
	f.owner = AssignmentV1{AssignmentSchema: AssignmentArtifactV1, AssignmentRef: "assignment-000001", ConfigurationResolutionRef: f.config, StageRef: "options", StepRef: f.step, TaskRef: "old-task", RoleID: "member-1", MemberID: "member-1", RoleInstructionRef: mark, CanonicalResponseContractRef: mark, GenerationProjectionRef: mark, ProjectionRef: "captured-projection", ConstructionInputRefs: []ArtifactRef{{ConfigurationResolutionArtifactV8, f.config}, {problemOptionsInputArtifactV1, mark}}, TargetPolicySource: "recovery_pin", ApprovedDownstreamPinRef: &mark, AutomaticTargetRefs: []string{}, AutomaticTargetAliases: []string{}, CompatibleRegistryTargetRefs: []string{"original-target", "remap-target"}, RequiredDownstreamProjectionRefs: []string{}, ReviewMemberCompatibleTargetRefs: []string{}, AttemptNumber: 3, PredecessorAssignmentRef: &old}
	f.ownerRef = put(t, r, f.owner)
	decision := put(t, r, AssignmentDecisionV1{DecisionSchema: AssignmentDecisionArtifactV1, DecisionRef: "original-decision", AssignmentRef: f.ownerRef, Source: "profile_policy", Action: "dispatch_profile_target", SelectedTargetRef: "original-target", CommittedAt: fixed.UTC().Format(time.RFC3339Nano)})
	work, _ := choiceWork(t, r, "problem-1", "guidance-1")
	var task any
	ctxRef, artifact := catalog.ContextOptionCandidatesFramedGeneralV2, catalog.FramedOptionCandidatesArtifactTypeV2
	if family == "generate" {
		task = request.OptionsGenerationInputV8{UnitRef: "problem-1", Content: work, SourceLocations: []request.OptionsSourceLocationV8{{Alias: "source-1"}}, MaximumCandidates: 2}
	} else {
		task = request.OptionsEvaluationInputV8{UnitRef: "problem-1", Content: work, PeerCandidates: []request.OptionsEvaluationPeerV8{{CandidateRef: "peer-1", Content: json.RawMessage(`{"preserve":"captured peer"}`)}}, Criteria: []string{"criterion"}}
		ctxRef, artifact = catalog.ContextOptionEvaluationsV2, catalog.FramedOptionEvaluationsArtifactTypeV2
	}
	data, e := json.MarshalIndent(task, "", " ")
	if e != nil {
		t.Fatal(e)
	}
	f.envelope = request.ExecutorRequestV8{SchemaVersion: 8, RequestSchema: "synthetic-captured-request", RoleID: f.owner.RoleID, AssignmentRef: f.ownerRef, AssignmentDecisionRef: decision, ConfigurationResolutionRef: f.config, Target: originalTarget, ResolvedTargetRef: originalTargetRef, ResponseContract: request.ResponseContract{ArtifactType: artifact, CanonicalSchema: []byte(`{"type":"object"}`), ModelCallBinding: &request.ModelCallContextBinding{ContextRef: ctxRef, BindingRef: "recorded-binding", SemanticPolicyRef: "recorded-semantic-policy"}}, ConstructionInputRefs: []request.ArtifactRef{{ArtifactType: problemOptionsInputArtifactV1, Content: mark}}, ReusablePrefixParts: []request.PartV2{{PartRef: "original-prompt", Content: []byte("Original qualified instructions")}}, RequestSuffixParts: []request.PartV2{{PartRef: "original-role", Content: []byte("Original role")}, {PartRef: "options-task:old-task", Content: data}}, SourceAliases: []request.SourceAlias{{Alias: "source-1", SourceRef: "original-requirement"}}, Sources: []request.Source{{SourceRef: "original-requirement", ArtifactRole: "requirements", Content: []byte("Original required behavior.\n")}}, RenderedReusablePrefix: []byte("Original rendered prefix"), RenderedRequest: []byte("Original rendered request; preserve exact bytes\n"), FreshInvocation: &request.FreshInvocation{FreshnessRef: "prior-interaction:assignment-000001", CacheRead: false}, FixtureExecutionBinding: &catalog.FixtureExecutionBindingV1{BehaviorIdentity: "captured-fixture-marker"}}
	f.wire, e = json.Marshal(f.envelope)
	if e != nil {
		t.Fatal(e)
	}
	f.request, e = r.PutBlob(f.wire)
	if e != nil {
		t.Fatal(e)
	}
	wave := AssignmentWaveV1{WaveSchema: AssignmentWaveArtifactV1, WaveRef: "original-wave", Mode: "profile_policy", AssignmentRefs: []store.ContentRef{f.ownerRef}, PlannedStartOffsets: []plannedStartOffsetV1{{AssignmentRef: f.ownerRef}}}
	f.wave = put(t, r, wave)
	row := AssignmentState{AssignmentRef: f.owner.AssignmentRef, AssignmentArtifactRef: f.ownerRef, Status: "running", DecisionRef: &decision, AttemptRefs: []store.ContentRef{}}
	if e = emitAssignmentRowRunLogV2(writer, r, dir, fixed, 0, row); e != nil {
		t.Fatal(e)
	}
	if e = emitWaveRowRunLogV2(writer, r, dir, fixed, 0, AssignmentWaveState{WaveRef: wave.WaveRef, ArtifactRef: f.wave, Status: "authorized"}); e != nil {
		t.Fatal(e)
	}
	roots := []ArtifactRef{{optionsFrameV2, mark}, {problemOptionsOutcomeV1, mark}, {"chorus-review.cue-response.v2", mark}, {request.ExecutorRequestSchemaV8, f.request}, {AssignmentWaveArtifactV1, f.wave}}
	if e = ensureStageStartedRunLogV2(writer, r, dir, fixed, "options", f.step, roots...); e != nil {
		t.Fatal(e)
	}
	if e = appendAdmittedRunLogV2(writer, r, dir, fixed, "call_authorized", stringPtr("options"), &f.step, []store.ContentRef{f.request, f.ownerRef, f.wave}, map[string]any{"step": f.step, "role": "member-1", "target": "original-target", "compatible_targets": []string{"original-target", "remap-target"}}); e != nil {
		t.Fatal(e)
	}
	if e = emitStartedAttemptRunLogV2(writer, r, dir, fixed, "options", f.step, "original-attempt", "original-target", f.request, f.ownerRef, f.wave); e != nil {
		t.Fatal(e)
	}
	if captured {
		if e = appendAdmittedRunLogV2(writer, r, dir, fixed, "attempt_finished", stringPtr("options"), &f.step, []store.ContentRef{}, map[string]string{"step": f.step, "attempt_id": "original-attempt", "outcome": "transport_failed", "diagnostic": "", "artifact_capture": "required"}); e != nil {
			t.Fatal(e)
		}
		attempt := put(t, r, inferenceAttemptWire{AttemptRef: "original-attempt", AssignmentRef: f.ownerRef, AssignmentWaveRef: f.wave, StageRef: "options", TargetRef: "original-target", RequestRef: f.request})
		if e = emitAttemptArtifactsRunLogV2(writer, r, dir, fixed, "options", f.step, "original-attempt", 0, []ArtifactRef{{"chorus-review.inference-attempt.v2", attempt}}); e != nil {
			t.Fatal(e)
		}
		row.AttemptRefs = []store.ContentRef{attempt}
	} else {
		if e = emitReviewProcessInterruptedRunLogV2(writer, r, dir, fixed, f.step, "original-attempt"); e != nil {
			t.Fatal(e)
		}
	}
	row.Status = "unresolved"
	if e = emitAssignmentRowRunLogV2(writer, r, dir, fixed, 0, row); e != nil {
		t.Fatal(e)
	}
	if e = emitSettledWaveRunLogV2(writer, r, dir, fixed, "options", f.step, wave.WaveRef); e != nil {
		t.Fatal(e)
	}
	if e = emitWaveRowRunLogV2(writer, r, dir, fixed, 0, AssignmentWaveState{WaveRef: wave.WaveRef, ArtifactRef: f.wave, Status: "complete"}); e != nil {
		t.Fatal(e)
	}
	p, e := runLogProducerFor(writer, r, dir)
	if e != nil {
		t.Fatal(e)
	}
	brief := mustBlob(t, r, "recorded recovery presentation")
	if e = appendAdmittedRunLogV2(writer, r, dir, fixed, "interaction_requested", stringPtr("options"), &f.step, []store.ContentRef{brief, f.wave}, map[string]any{"interaction_id": "interaction-000001", "revision": p.state.RunRevision + 1, "presentation": "recovery", "recovery_schema": sharedRecoveryInteractionSchemaV1, "brief_output_index": 0, "failures": []recoveryFailureLinkV1{{AssignmentIndex: 0, AttemptSequence: p.state.Attempts["original-attempt"].ClosedSequence, Reason: "interrupted"}}}); e != nil {
		t.Fatal(e)
	}
	p, e = runLogProducerFor(writer, r, dir)
	if e != nil {
		t.Fatal(e)
	}
	f.state = stateFromReducedRunLogV2(p.state)
	return f
}

func optionsRecoveryResponse(f optionsRecoveryFixture, action string) assignmentRecoveryResponseV1 {
	v := assignmentRecoveryResponseV1{ResponseSchema: "chorus-review.assignment-recovery-response.v1", Action: "resolve_assignments", AssignmentActions: []assignmentRecoveryActionV1{{AssignmentRef: f.ownerRef, Action: action}}}
	if action == "dispatch_target" {
		v.AssignmentActions[0].TargetRef = "remap-target"
	}
	if action == "stop" {
		v.Action = "stop"
		v.AssignmentActions = nil
	}
	return v
}

func optionsRecoveryCue(t *testing.T, f optionsRecoveryFixture, v assignmentRecoveryResponseV1) error {
	_, err := optionsRecoveryCueOutcome(t, f, v)
	return err
}

func optionsRecoveryCueOutcome(t *testing.T, f optionsRecoveryFixture, v assignmentRecoveryResponseV1) (StageOutcome, error) {
	t.Helper()
	fixed := optionsRecoveryFixed
	header, wire := choiceCue(t, v)
	if f.state.PendingInteraction != nil && f.state.PendingInteraction.InteractionRef != header.InteractionRef {
		wire = bytes.Replace(wire, []byte(header.InteractionRef), []byte(f.state.PendingInteraction.InteractionRef), 1)
		var e error
		header, e = decodeStrict[cueHeader](wire)
		if e != nil {
			t.Fatal(e)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// This fixture measures private captured-request preparation/publication,
	// not a full public graph or fresh Cue-schema/physical qualification.
	description := optionsGenerationOperationDescription()
	if f.step == "options_evaluate" {
		description = optionsEvaluationOperationDescription()
	}
	admitted, e := ReadReducedRunLogV2(f.reader, f.dir)
	if e != nil {
		return StageOutcome{}, e
	}
	if admitted.FirstUnreadable != nil {
		return StageOutcome{}, admitted.FirstUnreadable
	}
	position, e := description.Wave.locateWave(f.reader, f.state, admitted.State)
	if e != nil {
		return StageOutcome{}, e
	}
	prepared, e := prepareWaveRecoveryAnswer(f.reader, description, f.state, position, waveCueInput{InteractionID: header.InteractionRef, Answer: wire, Response: v}, fixed)
	if e != nil {
		return StageOutcome{}, e
	}
	run := waveRun{ctx: ctx, service: Service{Now: func() time.Time { return fixed }}, writer: f.writer, reader: f.reader, runDir: f.dir, effects: ordinaryWaveEffects{}}
	if err := commitPreparedWaveRecovery(&run, description, prepared); err != nil {
		return StageOutcome{}, err
	}
	run.ctx = context.Background()
	run.effects = acceptedWaveEffectsOnly{next: ordinaryWaveEffects{}}
	return runStageEngine(run, description)
}

func Test051OptionsFreshRecoveryCapturedRequest(t *testing.T) {
	fixed := optionsRecoveryFixed
	put := optionsRecoveryPut
	makeFixture := makeOptionsRecoveryFixture
	response := optionsRecoveryResponse
	cue := func(t *testing.T, f optionsRecoveryFixture, v assignmentRecoveryResponseV1) error {
		return optionsRecoveryCue(t, f, v)
	}
	for _, family := range []string{"generate", "evaluate"} {
		for _, captured := range []bool{false, true} {
			for _, action := range []string{"retry_same_target", "dispatch_target"} {
				name := family + " " + action
				if captured {
					name += " captured"
				} else {
					name += " interrupted"
				}
				t.Run(name, func(t *testing.T) {
					f := makeFixture(t, family, captured)
					v := response(f, action)
					if e := cue(t, f, v); e != nil {
						t.Fatal("captured recovery refused", e)
					}
					p, e := runLogProducerFor(f.writer, f.reader, f.dir)
					if e != nil {
						t.Fatal(e)
					}
					state := stateFromReducedRunLogV2(p.state)
					if len(state.AssignmentExecution.Assignments) != 2 || state.AssignmentExecution.Assignments[0].Status != "superseded" || state.AssignmentExecution.Assignments[1].Status != "authorized" || len(p.state.Attempts) != 1 || state.PendingInteraction != nil {
						t.Fatal("successor publication or no-dispatch boundary changed")
					}
					row := state.AssignmentExecution.Assignments[1]
					owner, e := readJSON[AssignmentV1](f.reader, row.AssignmentArtifactRef)
					if e != nil {
						t.Fatal(e)
					}
					decision, e := readJSON[AssignmentDecisionV1](f.reader, *row.DecisionRef)
					if e != nil {
						t.Fatal(e)
					}
					got, raw, _, e := readCapturedOptionsRequestV8(f.reader, row.AssignmentArtifactRef, stepByRef(&state, f.step).Inputs)
					if e != nil {
						t.Fatal(e)
					}
					expected := f.envelope
					expected.AssignmentRef = row.AssignmentArtifactRef
					expected.AssignmentDecisionRef = *row.DecisionRef
					expected.RequestSuffixParts = append([]request.PartV2{}, expected.RequestSuffixParts...)
					expected.RequestSuffixParts[1].PartRef = "options-task:" + owner.TaskRef
					expected.FreshInvocation = &request.FreshInvocation{FreshnessRef: "interaction-000001:" + owner.AssignmentRef, CacheRead: false}
					target := "original-target"
					if action == "dispatch_target" {
						expected.Target = f.target
						expected.ResolvedTargetRef = f.targetRef
						target = "remap-target"
					}
					if !reflect.DeepEqual(got, expected) || bytes.Equal(raw, f.wire) {
						t.Fatal("captured task/assets/sources/contract or successor metadata changed")
					}
					if owner.AttemptNumber != 4 || owner.PredecessorAssignmentRef == nil || *owner.PredecessorAssignmentRef != f.owner.AssignmentRef || owner.TargetPolicySource != "recovery_pin" || owner.ApprovedDownstreamPinRef == nil || decision.AnswerRef == nil || *owner.ApprovedDownstreamPinRef != *decision.AnswerRef || decision.PredecessorAssignmentRef == nil || *decision.PredecessorAssignmentRef != f.ownerRef || decision.Action != action || decision.SelectedTargetRef != target || !reflect.DeepEqual(owner.ConstructionInputRefs, f.owner.ConstructionInputRefs) {
						t.Fatal("successor lineage or original construction refs changed")
					}
					before := p.state.LastSequence
					if e = cue(t, f, v); e == nil {
						t.Fatal("answered cue accepted twice")
					}
					p, e = runLogProducerFor(f.writer, f.reader, f.dir)
					if e != nil || p.state.LastSequence != before {
						t.Fatal("repeat appended effects", e)
					}
				})
			}
		}
		t.Run(family+" another admitted recovery", func(t *testing.T) {
			f := makeFixture(t, family, false)
			if e := cue(t, f, response(f, "retry_same_target")); e != nil {
				t.Fatal(e)
			}
			p, e := runLogProducerFor(f.writer, f.reader, f.dir)
			if e != nil {
				t.Fatal(e)
			}
			f.state = stateFromReducedRunLogV2(p.state)
			row := f.state.AssignmentExecution.Assignments[1]
			wave := f.state.AssignmentExecution.Waves[1]
			f.ownerRef = row.AssignmentArtifactRef
			f.owner, e = readJSON[AssignmentV1](f.reader, f.ownerRef)
			if e != nil {
				t.Fatal(e)
			}
			_, _, ref, e := readCapturedOptionsRequestV8(f.reader, f.ownerRef, stepByRef(&f.state, f.step).Inputs)
			if e != nil {
				t.Fatal(e)
			}
			row.Status = "running"
			if e = emitAssignmentRowRunLogV2(f.writer, f.reader, f.dir, fixed, 1, row); e != nil {
				t.Fatal(e)
			}
			if e = appendAdmittedRunLogV2(f.writer, f.reader, f.dir, fixed, "call_authorized", stringPtr("options"), &f.step, []store.ContentRef{ref, f.ownerRef, wave.ArtifactRef}, map[string]any{"step": f.step, "role": "member-1", "target": "original-target", "compatible_targets": []string{"original-target", "remap-target"}}); e != nil {
				t.Fatal(e)
			}
			if e = emitStartedAttemptRunLogV2(f.writer, f.reader, f.dir, fixed, "options", f.step, "second-attempt", "original-target", ref, f.ownerRef, wave.ArtifactRef); e != nil {
				t.Fatal(e)
			}
			if e = emitReviewProcessInterruptedRunLogV2(f.writer, f.reader, f.dir, fixed, f.step, "second-attempt"); e != nil {
				t.Fatal(e)
			}
			row.Status = "unresolved"
			if e = emitAssignmentRowRunLogV2(f.writer, f.reader, f.dir, fixed, 1, row); e != nil {
				t.Fatal(e)
			}
			if e = emitSettledWaveRunLogV2(f.writer, f.reader, f.dir, fixed, "options", f.step, wave.WaveRef); e != nil {
				t.Fatal(e)
			}
			wave.Status = "complete"
			if e = emitWaveRowRunLogV2(f.writer, f.reader, f.dir, fixed, 1, wave); e != nil {
				t.Fatal(e)
			}
			p, e = runLogProducerFor(f.writer, f.reader, f.dir)
			if e != nil {
				t.Fatal(e)
			}
			brief := mustBlob(t, f.reader, "second recovery presentation")
			if e = appendAdmittedRunLogV2(f.writer, f.reader, f.dir, fixed, "interaction_requested", stringPtr("options"), &f.step, []store.ContentRef{brief, wave.ArtifactRef}, map[string]any{"interaction_id": "interaction-000002", "revision": p.state.RunRevision + 1, "presentation": "recovery", "recovery_schema": sharedRecoveryInteractionSchemaV1, "brief_output_index": len(p.state.Steps[f.step].Outputs), "failures": []recoveryFailureLinkV1{{AssignmentIndex: 1, AttemptSequence: p.state.Attempts["second-attempt"].ClosedSequence, Reason: "interrupted"}}}); e != nil {
				t.Fatal(e)
			}
			p, e = runLogProducerFor(f.writer, f.reader, f.dir)
			if e != nil {
				t.Fatal(e)
			}
			f.state = stateFromReducedRunLogV2(p.state)
			if e = cue(t, f, response(f, "dispatch_target")); e != nil {
				t.Fatal(e)
			}
			p, e = runLogProducerFor(f.writer, f.reader, f.dir)
			if e != nil {
				t.Fatal(e)
			}
			state := stateFromReducedRunLogV2(p.state)
			if len(state.AssignmentExecution.Assignments) != 3 || len(p.state.Attempts) != 2 || state.AssignmentExecution.Assignments[1].Status != "superseded" {
				t.Fatal("repeat recovery lost lineage or dispatched")
			}
			last := state.AssignmentExecution.Assignments[2]
			env, _, _, e := readCapturedOptionsRequestV8(f.reader, last.AssignmentArtifactRef, stepByRef(&state, f.step).Inputs)
			if e != nil || env.Target.TargetRef != "remap-target" || env.FreshInvocation == nil || env.FreshInvocation.FreshnessRef != "interaction-000002:"+last.AssignmentRef || env.FreshInvocation.CacheRead {
				t.Fatal("second fresh remap lost", e)
			}
		})
		t.Run(family+" Stop uses existing boundary", func(t *testing.T) {
			f := makeFixture(t, family, false)
			if e := cue(t, f, response(f, "stop")); e != nil {
				t.Fatal(e)
			}
			p, e := runLogProducerFor(f.writer, f.reader, f.dir)
			if e != nil || p.state.Interactions["interaction-000001"].Open || p.state.Status != "failed" {
				t.Fatal("Stop did not close recovery", e)
			}
		})
		t.Run(family+" supply uses captured admission", func(t *testing.T) {
			f := makeFixture(t, family, true)
			var data []byte
			var e error
			if family == "generate" {
				data, e = json.Marshal(optionsCandidatesResponseV8{Candidates: []optionsCandidateV8{collectorCompleteCandidate051()}})
			} else {
				data = []byte(`{"evaluations":[{"candidate_ref":"peer-1","classifications":{"criterion":"yes"},"rationale":"why"}]}`)
			}
			if e != nil {
				t.Fatal(e)
			}
			path := filepath.Join(t.TempDir(), "response.json")
			if e = os.WriteFile(path, data, 0600); e != nil {
				t.Fatal(e)
			}
			v := response(f, "operator_supply_response")
			sum := sha256.Sum256(data)
			v.AssignmentActions[0].ResponsePath = path
			v.AssignmentActions[0].ResponseSHA256 = hex.EncodeToString(sum[:])
			v.AssignmentActions[0].Preparation = "manual"
			if e = cue(t, f, v); e != nil {
				t.Fatal(e)
			}
			p, e := runLogProducerFor(f.writer, f.reader, f.dir)
			if e != nil || len(p.state.AssignmentExecution.Assignments) != 2 || p.state.AssignmentExecution.Assignments[1].Status != "selected" || len(p.state.Attempts) != 1 {
				t.Fatal("supply did not publish selected successor", e)
			}
		})
		for _, name := range []string{"unknown action", "foreign target", "same target remap", "retry supply fields", "missing action", "duplicate action", "foreign assignment", "stale revision", "not pending", "resolved row", "missing request", "request decode", "target read", "Stop with actions", "supply not advertised", "captured task", "captured task decode", "captured unit ref", "captured schema", "captured context", "invalid supplied shape", "invalid supplied meaning"} {
			t.Run(family+" refuses "+name, func(t *testing.T) {
				f := makeFixture(t, family, name == "invalid supplied shape" || name == "invalid supplied meaning")
				v := response(f, "retry_same_target")
				switch name {
				case "unknown action":
					v.AssignmentActions[0].Action = "invent"
				case "foreign target":
					v.AssignmentActions[0].Action = "dispatch_target"
					v.AssignmentActions[0].TargetRef = "foreign"
				case "same target remap":
					v.AssignmentActions[0].Action = "dispatch_target"
					v.AssignmentActions[0].TargetRef = "original-target"
				case "retry supply fields":
					v.AssignmentActions[0].ResponsePath = "/irrelevant"
				case "missing action":
					v.AssignmentActions = nil
				case "duplicate action":
					v.AssignmentActions = append(v.AssignmentActions, v.AssignmentActions[0])
				case "foreign assignment":
					v.AssignmentActions[0].AssignmentRef = f.config
				case "stale revision":
					f.state.Run.Revision++
				case "not pending":
					f.state.PendingInteraction = nil
				case "resolved row":
					f.state.AssignmentExecution.Assignments[0].Status = "selected"
				case "missing request":
					step := stepByRef(&f.state, f.step)
					step.Inputs = append(step.Inputs[:3], step.Inputs[4:]...)
				case "request decode":
					stepByRef(&f.state, f.step).Inputs[3].Content = mustBlob(t, f.reader, "{")
				case "target read":
					v = response(f, "dispatch_target")
					path, e := f.reader.BlobPath(f.targetRef)
					if e != nil {
						t.Fatal(e)
					}
					if e = os.Remove(path); e != nil {
						t.Fatal(e)
					}
				case "Stop with actions":
					v.Action = "stop"
				case "supply not advertised":
					v = response(f, "operator_supply_response")
				case "captured task", "captured task decode", "captured unit ref", "captured schema", "captured context":
					env := f.envelope
					env.RequestSuffixParts = append([]request.PartV2{}, env.RequestSuffixParts...)
					switch name {
					case "captured task":
						env.RequestSuffixParts = env.RequestSuffixParts[:1]
					case "captured task decode":
						env.RequestSuffixParts[1].Content = []byte("{")
					case "captured unit ref":
						env.RequestSuffixParts[1].Content = []byte(`{}`)
					case "captured schema":
						env.ResponseContract.CanonicalSchema = nil
					case "captured context":
						env.ResponseContract.ModelCallBinding = nil
					}
					stepByRef(&f.state, f.step).Inputs[3].Content = put(t, f.reader, env)
				case "invalid supplied shape", "invalid supplied meaning":
					data := []byte(`[]`)
					if name == "invalid supplied meaning" {
						if family == "generate" {
							data = []byte(`{"candidates":[{"title":"incomplete"}]}`)
						} else {
							data = []byte(`{"evaluations":[{"candidate_ref":"foreign","classifications":{"criterion":"yes"},"rationale":"why"}]}`)
						}
					}
					path := filepath.Join(t.TempDir(), "response.json")
					if e := os.WriteFile(path, data, 0600); e != nil {
						t.Fatal(e)
					}
					v = response(f, "operator_supply_response")
					sum := sha256.Sum256(data)
					v.AssignmentActions[0].ResponsePath = path
					v.AssignmentActions[0].ResponseSHA256 = hex.EncodeToString(sum[:])
					v.AssignmentActions[0].Preparation = "manual"
				}
				p, e := runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				seq := p.state.LastSequence
				if e = cue(t, f, v); e == nil {
					t.Fatal("fresh refusal lost")
				}
				p, e = runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil || p.state.LastSequence != seq || !p.state.Interactions["interaction-000001"].Open {
					t.Fatal("refused cue changed durable state", e)
				}
			})
		}
	}
}
