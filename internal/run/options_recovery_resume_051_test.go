package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func Test051OptionsCapturedRecoveryResume(t *testing.T) {
	type fixture struct {
		writer               *store.RunWriter
		reader               *store.Store
		dir, step            string
		state                State
		resolution           ConfigurationResolutionV8
		owner, request, wave store.ContentRef
		wire                 []byte
	}
	fixed := time.Unix(100, 0)
	put := func(t *testing.T, r *store.Store, v any) store.ContentRef {
		t.Helper()
		ref, e := putJSON(r, v)
		if e != nil {
			t.Fatal(e)
		}
		return ref
	}
	makeFixture := func(t *testing.T, family, status string) fixture {
		t.Helper()
		writer, reader, dir := choiceRunFixture(t)
		f := fixture{writer: writer, reader: reader, dir: dir, step: "options_" + family}
		marker := mustBlob(t, reader, "recorded configuration/assets; no old Review, predecessor, or frame")
		answer := mustBlob(t, reader, "cue_schema: chorus-review.cue-response.v2\ninteraction_ref: recovery-recorded\nresponse: {}\n")
		prior := "assignment-unavailable"
		owner := AssignmentV1{AssignmentSchema: AssignmentArtifactV1, AssignmentRef: "assignment-000001", ConfigurationResolutionRef: marker, StageRef: "options", StepRef: f.step, TaskRef: "recorded-successor-task", MemberID: "member", RoleID: "member", RoleInstructionRef: marker, CanonicalResponseContractRef: marker, GenerationProjectionRef: marker, ProjectionRef: "recorded-projection", ConstructionInputRefs: []ArtifactRef{{problemOptionsInputArtifactV1, marker}}, TargetPolicySource: "recovery_pin", AutomaticTargetAliases: []string{}, AutomaticTargetRefs: []string{}, ApprovedDownstreamPinRef: &answer, CompatibleRegistryTargetRefs: []string{"recorded-target"}, RequiredDownstreamProjectionRefs: []string{}, ReviewMemberCompatibleTargetRefs: []string{}, AttemptNumber: 4, PredecessorAssignmentRef: &prior}
		f.owner = put(t, reader, owner)
		decision := put(t, reader, AssignmentDecisionV1{DecisionSchema: AssignmentDecisionArtifactV1, DecisionRef: "recorded-successor-decision", AssignmentRef: f.owner, Source: "operator_cue", Action: "retry_same_target", SelectedTargetRef: "recorded-target", PredecessorAssignmentRef: &marker, AnswerRef: &answer, OperatorInputRef: &answer, CommittedAt: fixed.UTC().Format(time.RFC3339Nano)})
		work, _ := choiceWork(t, reader, "problem-1", "guidance-1")
		var task any
		ctxRef, artifact := catalog.ContextOptionCandidatesFramedGeneralV2, catalog.FramedOptionCandidatesArtifactTypeV2
		if family == "generate" {
			task = request.OptionsGenerationInputV8{UnitRef: "problem-1", Content: work, MaximumCandidates: 2}
		} else {
			task = request.OptionsEvaluationInputV8{UnitRef: "problem-1", Content: work, PeerCandidates: []request.OptionsEvaluationPeerV8{{CandidateRef: "peer-1"}}, Criteria: []string{"criterion"}}
			ctxRef, artifact = catalog.ContextOptionEvaluationsV2, catalog.FramedOptionEvaluationsArtifactTypeV2
		}
		data, e := json.Marshal(task)
		if e != nil {
			t.Fatal(e)
		}
		envelope := request.ExecutorRequestV8{SchemaVersion: 8, RequestSchema: "synthetic-captured-successor", RoleID: owner.RoleID, AssignmentRef: f.owner, AssignmentDecisionRef: decision, ResolvedTargetRef: marker, ResponseContract: request.ResponseContract{ArtifactType: artifact, CanonicalSchema: []byte(`{"type":"object"}`), ModelCallBinding: &request.ModelCallContextBinding{ContextRef: ctxRef}}, RequestSuffixParts: []request.PartV2{{}, {Content: data}}, FreshInvocation: &request.FreshInvocation{FreshnessRef: "recovery-recorded:assignment-000001", CacheRead: false}}
		envelope.Target.TargetRef = "recorded-target"
		f.wire, e = json.Marshal(envelope)
		if e != nil {
			t.Fatal(e)
		}
		f.request, e = reader.PutBlob(f.wire)
		if e != nil {
			t.Fatal(e)
		}
		id := "recovery-recorded"
		wave := AssignmentWaveV1{WaveSchema: AssignmentWaveArtifactV1, WaveRef: "recorded-recovery-wave", Mode: "recovery", InteractionRef: &id, AssignmentRefs: []store.ContentRef{f.owner}, PlannedStartOffsets: []plannedStartOffsetV1{{AssignmentRef: f.owner}}}
		f.wave = put(t, reader, wave)
		plan, e := buildParallelCallPlan(parallelPlanInput{StageRef: "options", CallFamilyRef: wave.WaveRef, Mode: "recovery", InteractionRef: &id, ConfiguredMaxParallelCalls: 1, AssignmentWaveRef: f.wave}, []parallelCallInput{{TaskRef: owner.TaskRef, AssignmentRef: f.owner, PrefixKey: "options:problem-1"}})
		if e != nil {
			t.Fatal(e)
		}
		planRef := put(t, reader, plan)
		rowStatus := status
		if status == "started" || status == "interrupted" {
			rowStatus = "running"
		}
		row := AssignmentState{AssignmentRef: owner.AssignmentRef, AssignmentArtifactRef: f.owner, Status: rowStatus, DecisionRef: &decision, AttemptRefs: []store.ContentRef{}}
		if e = emitAssignmentRowRunLogV2(writer, reader, dir, fixed, 0, row); e != nil {
			t.Fatal(e)
		}
		if e = emitWaveRowRunLogV2(writer, reader, dir, fixed, 0, AssignmentWaveState{WaveRef: wave.WaveRef, ArtifactRef: f.wave, Status: "authorized"}); e != nil {
			t.Fatal(e)
		}
		if e = ensureStageStartedRunLogV2(writer, reader, dir, fixed, "options", f.step, ArtifactRef{request.ExecutorRequestSchemaV8, f.request}, ArtifactRef{AssignmentWaveArtifactV1, f.wave}, ArtifactRef{ParallelCallPlanArtifactV1, planRef}); e != nil {
			t.Fatal(e)
		}
		if status == "started" || status == "interrupted" {
			if e = appendAdmittedRunLogV2(writer, reader, dir, fixed, "call_authorized", stringPtr("options"), &f.step, []store.ContentRef{f.request, f.owner, f.wave}, map[string]any{"step": f.step, "role": "member", "target": "recorded-target", "compatible_targets": []string{"recorded-target"}}); e != nil {
				t.Fatal(e)
			}
			if e = emitStartedAttemptRunLogV2(writer, reader, dir, fixed, "options", f.step, "recorded-start", "recorded-target", f.request, f.owner, f.wave); e != nil {
				t.Fatal(e)
			}
			if status == "interrupted" {
				if e = emitReviewProcessInterruptedRunLogV2(writer, reader, dir, fixed, f.step, "recorded-start"); e != nil {
					t.Fatal(e)
				}
			}
		}
		producer, e := runLogProducerFor(writer, reader, dir)
		if e != nil {
			t.Fatal(e)
		}
		f.state = stateFromReducedRunLogV2(producer.state)
		f.state.Configuration.Resolution = ArtifactRef{ConfigurationResolutionArtifactV8, marker}
		limit := 1
		f.resolution.EffectiveProfile.OptionsMaxParallelCalls = &limit
		f.resolution.BundleBindingRef = put(t, reader, BundleBindingV1{BindingSchema: "synthetic-captured-bundle"})
		return f
	}
	resume := func(t *testing.T, f fixture) (bool, error) {
		t.Helper()
		p, e := runLogProducerFor(f.writer, f.reader, f.dir)
		if e != nil {
			t.Fatal(e)
		}
		seq := p.state.LastSequence
		// Old ancestor markers exercise captured DATA, never recovery authority.
		// The actual shared dispatch validates its accepted interaction separately.
		handled := false
		state := f.state
		state.Configuration.BundleBinding.Content = f.resolution.BundleBindingRef
		description, _ := sharedOptionsWaveDescriptionV8(f.step)
		log := p.state
		log.Configuration, log.AssignmentExecution = state.Configuration, state.AssignmentExecution
		if step := stepByRef(&state, f.step); step != nil && step.Status == "running" {
			position, err := description.Wave.locateWave(f.reader, state, log)
			e = err
			if e == nil {
				action, err := selectWaveAction(description, position, nil)
				e = err
				if e == nil && action.Kind == waveCompletePreparation {
					e = errors.New("captured data probe lacks required recorded plan or request")
				}
				if e == nil && action.Kind == waveDispatchCaptured {
					handled = true
					for _, member := range position.Members {
						if containsRef(action.Members, member.Row.AssignmentArtifactRef) {
							_, e = description.Wave.(waveValueBinding).hydrateWaveMember(f.reader, state, position, member)
							if e != nil {
								break
							}
						}
					}
				}
			}
		}
		p, err := runLogProducerFor(f.writer, f.reader, f.dir)
		if err != nil {
			t.Fatal(err)
		}
		if p.state.LastSequence != seq {
			t.Fatal("cancelled hydration appended effects")
		}
		return handled, e
	}
	for _, family := range []string{"generate", "evaluate"} {
		for _, status := range []string{"authorized", "running"} {
			t.Run(family+" "+status+" captured request", func(t *testing.T) {
				f := makeFixture(t, family, status)
				if _, e := request.DecodeExecutorRequestV8(f.wire); e == nil {
					t.Fatal("synthetic capture passes fresh envelope admission")
				}
				for i := 0; i < 2; i++ {
					if handled, e := resume(t, f); e != nil || !handled {
						t.Fatalf("captured resume: handled=%v err=%v", handled, e)
					}
				}
				projected, raw, ref, e := readCapturedOptionsRequestV8(f.reader, f.owner, stepByRef(&f.state, f.step).Inputs)
				if e != nil || ref != f.request || !bytes.Equal(raw, f.wire) || projected.FreshInvocation == nil || projected.FreshInvocation.FreshnessRef != "recovery-recorded:assignment-000001" || projected.FreshInvocation.CacheRead {
					t.Fatal("lookup changed captured request or freshness", e)
				}
				data, e := f.reader.ReadBlob(f.request)
				if e != nil || !bytes.Equal(data, f.wire) {
					t.Fatal("stored successor changed", e)
				}
				env, e := request.DecodeCapturedExecutorRequestV8(data)
				if e != nil || env.FreshInvocation == nil || env.FreshInvocation.FreshnessRef != "recovery-recorded:assignment-000001" || env.FreshInvocation.CacheRead {
					t.Fatal("recorded freshness lost", e)
				}
			})
		}
		for _, status := range []string{"started", "interrupted", "authorized-started"} {
			t.Run(family+" excludes "+status, func(t *testing.T) {
				base := status
				if status == "authorized-started" {
					base = "started"
				}
				f := makeFixture(t, family, base)
				if status == "authorized-started" {
					f.state.AssignmentExecution = captureExecutionBeforeMutation(f.state.AssignmentExecution)
					f.state.AssignmentExecution.Assignments[0].Status = "authorized"
				}
				path, e := f.reader.BlobPath(f.request)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.Remove(path); e != nil {
					t.Fatal(e)
				}
				p, e := runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				seq := p.state.LastSequence
				handled, e := resume(t, f)
				if e != nil || handled {
					t.Fatalf("started call replayed: handled=%v err=%v", handled, e)
				}
				p, e = runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil || p.state.LastSequence != seq || len(p.state.Attempts) != 1 {
					t.Fatal("excluded start changed log", e)
				}
			})
		}
		t.Run(family+" recorded plan owns capacity", func(t *testing.T) {
			f := makeFixture(t, family, "authorized")
			f.resolution.EffectiveProfile.OptionsMaxParallelCalls = nil
			if handled, e := resume(t, f); e != nil || !handled {
				t.Fatal("captured plan depended on construction capacity", e)
			}
		})
		for _, name := range []string{"plan", "row", "request", "request read", "request decode", "owner read", "bundle read", "bundle decode"} {
			t.Run(family+" missing "+name, func(t *testing.T) {
				f := makeFixture(t, family, "authorized")
				step := stepByRef(&f.state, f.step)
				remove := func(ref store.ContentRef) {
					path, e := f.reader.BlobPath(ref)
					if e != nil {
						t.Fatal(e)
					}
					if e = os.Remove(path); e != nil {
						t.Fatal(e)
					}
				}
				switch name {
				case "plan":
					step.Inputs = step.Inputs[:2]
				case "row":
					f.state.AssignmentExecution.Assignments = nil
				case "request":
					step.Inputs = step.Inputs[1:]
				case "request read":
					remove(f.request)
				case "request decode":
					step.Inputs[0].Content = mustBlob(t, f.reader, "{")
				case "owner read":
					remove(f.owner)
				case "bundle read":
					remove(f.resolution.BundleBindingRef)
				case "bundle decode":
					f.resolution.BundleBindingRef = mustBlob(t, f.reader, "{")
				}
				if _, e := resume(t, f); e == nil {
					t.Fatal("missing required captured data accepted")
				}
			})
		}
		for _, status := range []string{"selected", "unresolved"} {
			t.Run(family+" skips recorded "+status, func(t *testing.T) {
				f := makeFixture(t, family, "authorized")
				row := &f.state.AssignmentExecution.Assignments[0]
				row.Status = status
				if status == "selected" {
					value := mustBlob(t, f.reader, "selected result")
					row.SelectedValueRef = &value
				}
				if handled, e := resume(t, f); handled || e != nil {
					t.Fatalf("settled row: handled=%v err=%v", handled, e)
				}
			})
		}
		t.Run(family+" non-running is not dispatch", func(t *testing.T) {
			f := makeFixture(t, family, "authorized")
			stepByRef(&f.state, f.step).Status = "awaiting_input"
			if handled, e := resume(t, f); handled || e != nil {
				t.Fatalf("non-running: handled=%v err=%v", handled, e)
			}
		})
	}
}
