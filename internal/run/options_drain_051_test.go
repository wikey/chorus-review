package run

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// Synthetic admitted data targets the actual common selector, hydration and
// current-operand guard. This never executes effects or qualifies a provider.
func Test051OptionsCapturedDrain(t *testing.T) {
	type fixture struct {
		writer                            *store.RunWriter
		reader                            *store.Store
		dir, step                         string
		state                             State
		resolution                        ConfigurationResolutionV8
		owner                             AssignmentV1
		ownerRef, decision, request, wave store.ContentRef
		envelope                          request.ExecutorRequestV8
		wire                              []byte
	}
	fixed := time.Unix(100, 0)
	put := func(t *testing.T, reader *store.Store, v any) store.ContentRef {
		t.Helper()
		ref, err := putJSON(reader, v)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	makeFixture := func(t *testing.T, family, status string) fixture {
		t.Helper()
		writer, reader, dir := choiceRunFixture(t)
		f := fixture{writer: writer, reader: reader, dir: dir, step: "options_" + family}
		ref := mustBlob(t, reader, "captured reference")
		f.owner = AssignmentV1{AssignmentSchema: AssignmentArtifactV1, AssignmentRef: "assignment-000001", ConfigurationResolutionRef: ref, StageRef: "options", StepRef: f.step, TaskRef: "recorded-task", MemberID: "recorded-member", RoleID: "recorded-member", RoleInstructionRef: ref, CanonicalResponseContractRef: ref, GenerationProjectionRef: ref, ProjectionRef: "recorded-projection", ConstructionInputRefs: []ArtifactRef{{problemOptionsInputArtifactV1, ref}}, TargetPolicySource: "approved_downstream_pin", AutomaticTargetAliases: []string{}, AutomaticTargetRefs: []string{}, ApprovedDownstreamPinRef: &ref, CompatibleRegistryTargetRefs: []string{"recorded-target"}, RequiredDownstreamProjectionRefs: []string{}, ReviewMemberCompatibleTargetRefs: []string{}, AttemptNumber: 1}
		f.ownerRef = put(t, reader, f.owner)
		f.decision = put(t, reader, AssignmentDecisionV1{DecisionSchema: AssignmentDecisionArtifactV1, DecisionRef: "recorded-decision", AssignmentRef: f.ownerRef, Source: "profile_policy", Action: "dispatch_profile_target", SelectedTargetRef: "recorded-target", CommittedAt: fixed.UTC().Format(time.RFC3339Nano)})
		work, _ := choiceWork(t, reader, "problem-1", "guidance-1")
		var task any
		contextRef := catalog.ContextOptionCandidatesFramedGeneralV2
		artifact := catalog.FramedOptionCandidatesArtifactTypeV2
		if family == "generate" {
			task = request.OptionsGenerationInputV8{UnitRef: "problem-1", Content: work, MaximumCandidates: 2, SourceLocations: []request.OptionsSourceLocationV8{{Alias: "source-1"}}}
		} else {
			task = request.OptionsEvaluationInputV8{UnitRef: "problem-1", Content: work, PeerCandidates: []request.OptionsEvaluationPeerV8{{CandidateRef: "peer-1"}}, Criteria: []string{"criterion"}}
			contextRef = catalog.ContextOptionEvaluationsV2
			artifact = catalog.FramedOptionEvaluationsArtifactTypeV2
		}
		data, err := json.Marshal(task)
		if err != nil {
			t.Fatal(err)
		}
		f.envelope = request.ExecutorRequestV8{SchemaVersion: 8, RequestSchema: "synthetic-admitted-request", RoleID: f.owner.RoleID, AssignmentRef: f.ownerRef, AssignmentDecisionRef: f.decision, ResolvedTargetRef: ref, ResponseContract: request.ResponseContract{ArtifactType: artifact, CanonicalSchema: []byte(`{"type":"object"}`), ModelCallBinding: &request.ModelCallContextBinding{ContextRef: contextRef}}, RequestSuffixParts: []request.PartV2{{}, {Content: data}}}
		f.envelope.Target.TargetRef = "recorded-target"
		f.wire, err = json.Marshal(f.envelope)
		if err != nil {
			t.Fatal(err)
		}
		f.request, err = reader.PutBlob(f.wire)
		if err != nil {
			t.Fatal(err)
		}
		wave := AssignmentWaveV1{WaveSchema: AssignmentWaveArtifactV1, WaveRef: "recorded-wave", Mode: "profile_policy", AssignmentRefs: []store.ContentRef{f.ownerRef}, PlannedStartOffsets: []plannedStartOffsetV1{{AssignmentRef: f.ownerRef, OffsetMS: 0}}}
		f.wave = put(t, reader, wave)
		plan, err := buildParallelCallPlan(parallelPlanInput{StageRef: "options", CallFamilyRef: wave.WaveRef, Mode: "profile_policy", ConfiguredMaxParallelCalls: 1, AssignmentWaveRef: f.wave}, []parallelCallInput{{TaskRef: f.owner.TaskRef, AssignmentRef: f.ownerRef, PrefixKey: "options:problem-1"}})
		if err != nil {
			t.Fatal(err)
		}
		planRef := put(t, reader, plan)
		row := AssignmentState{AssignmentRef: f.owner.AssignmentRef, AssignmentArtifactRef: f.ownerRef, Status: status, DecisionRef: &f.decision, AttemptRefs: []store.ContentRef{}}
		if err = emitAssignmentRowRunLogV2(writer, reader, dir, fixed, 0, row); err != nil {
			t.Fatal(err)
		}
		if err = emitWaveRowRunLogV2(writer, reader, dir, fixed, 0, AssignmentWaveState{WaveRef: wave.WaveRef, ArtifactRef: f.wave, Status: "authorized"}); err != nil {
			t.Fatal(err)
		}
		if err = ensureStageStartedRunLogV2(writer, reader, dir, fixed, "options", f.step, ArtifactRef{request.ExecutorRequestSchemaV8, f.request}, ArtifactRef{AssignmentWaveArtifactV1, f.wave}, ArtifactRef{ParallelCallPlanArtifactV1, planRef}); err != nil {
			t.Fatal(err)
		}
		producer, err := runLogProducerFor(writer, reader, dir)
		if err != nil {
			t.Fatal(err)
		}
		f.state = stateFromReducedRunLogV2(producer.state)
		f.state.Configuration.Resolution = ArtifactRef{ConfigurationResolutionArtifactV8, ref}
		limit := 1
		f.resolution.EffectiveProfile.OptionsMaxParallelCalls = &limit
		f.resolution.BundleBindingRef = put(t, reader, BundleBindingV1{BindingSchema: "synthetic-captured-bundle"})
		return f
	}
	drain := func(t *testing.T, f fixture) error {
		t.Helper()
		before, err := runLogProducerFor(f.writer, f.reader, f.dir)
		if err != nil {
			t.Fatal(err)
		}
		sequence := before.state.LastSequence
		state := f.state
		state.Configuration.BundleBinding.Content = f.resolution.BundleBindingRef
		description, _ := sharedOptionsWaveDescriptionV8(f.step)
		log := before.state
		log.AssignmentExecution, log.Configuration = state.AssignmentExecution, state.Configuration
		position, e := description.Wave.locateWave(f.reader, state, log)
		err = e
		if err == nil {
			action, e := selectWaveAction(description, position, nil)
			err = e
			if err == nil && action.Kind == waveDispatchCaptured {
				_, err = inspectCommonCapturedWave(t, f.reader, state, log, description)
			}
			if err == nil && action.Kind == waveCompletePreparation {
				_, err = description.Wave.(waveCapturedInitialBinding).prepareCapturedInitialWave(f.reader, state, log, position)
			}
		}
		after, e := runLogProducerFor(f.writer, f.reader, f.dir)
		if e != nil {
			t.Fatal(e)
		}
		if after.state.LastSequence != sequence {
			t.Fatal("cancelled drain appended effects")
		}
		return err
	}
	for _, family := range []string{"generate", "evaluate"} {
		for _, status := range []string{"authorized", "running"} {
			t.Run(family+" "+status+" never started", func(t *testing.T) {
				f := makeFixture(t, family, status)
				if _, err := request.DecodeExecutorRequestV8(f.wire); err == nil {
					t.Fatal("synthetic envelope unexpectedly passes fresh admission")
				}
				if err := drain(t, f); err != nil {
					t.Fatal(err)
				}
				data, err := f.reader.ReadBlob(f.request)
				if err != nil || !bytes.Equal(data, f.wire) {
					t.Fatal("captured request changed", err)
				}
			})
		}
		t.Run(family+" hydrated metadata and fresh callbacks", func(t *testing.T) {
			f := makeFixture(t, family, "authorized")
			call, ref, err := readCapturedOptionsCallV8(f.reader, f.state.AssignmentExecution.Assignments[0], stepByRef(&f.state, f.step).Inputs, f.resolution.BundleBindingRef)
			if err != nil {
				t.Fatal(err)
			}
			if ref != f.request || call.TaskRef != f.owner.TaskRef || call.AssignmentID != f.owner.AssignmentRef || call.AssignmentRef != f.ownerRef || call.DecisionRef != f.decision || call.Role != f.owner.RoleID || call.StageRef != f.owner.StageRef || call.Target.TargetRef != f.envelope.Target.TargetRef || call.ResolvedTargetRef != f.envelope.ResolvedTargetRef || call.ContextRef != f.envelope.ResponseContract.ModelCallBinding.ContextRef || call.ContractType != f.envelope.ResponseContract.ArtifactType || !bytes.Equal(call.Contract, f.envelope.ResponseContract.CanonicalSchema) || strings.Join(call.CompatibleTargetRefs, ",") != "recorded-target" || call.BundleBinding.BindingSchema != "synthetic-captured-bundle" {
				t.Fatal("captured call metadata changed")
			}
			var good, bad []byte
			if family == "generate" {
				good, err = json.Marshal(optionsCandidatesResponseV8{Candidates: []optionsCandidateV8{collectorCompleteCandidate051()}})
				if err != nil {
					t.Fatal(err)
				}
				candidate := collectorCompleteCandidate051()
				candidate.VerificationExpectations = nil
				bad, err = json.Marshal(optionsCandidatesResponseV8{Candidates: []optionsCandidateV8{candidate}})
				if err != nil {
					t.Fatal(err)
				}
			} else {
				good = []byte(`{"evaluations":[{"candidate_ref":"peer-1","classifications":{"criterion":"yes"},"rationale":"why"}]}`)
				bad = []byte(`{"evaluations":[{"candidate_ref":"foreign","classifications":{"criterion":"yes"},"rationale":"why"}]}`)
			}
			parsed, err := call.Parse(good)
			if err != nil {
				t.Fatal(err)
			}
			if err = call.Semantic(parsed); err != nil {
				t.Fatal(err)
			}
			parsed, err = call.Parse(bad)
			if err != nil {
				t.Fatal(err)
			}
			if call.Semantic(parsed) == nil {
				t.Fatal("fresh semantic refusal lost")
			}
			if _, err = call.Parse([]byte(`[]`)); err == nil {
				t.Fatal("fresh schema refusal lost")
			}
		})
		for _, test := range []struct {
			name   string
			mutate func(*fixture)
		}{
			{"missing current decision", func(f *fixture) { f.state.AssignmentExecution.Assignments[0].DecisionRef = nil }},
			{"superseded current row", func(f *fixture) {
				f.state.AssignmentExecution.Assignments[0].SupersededBy = stringPtr("replacement-row")
			}},
			{"already selected value", func(f *fixture) { f.state.AssignmentExecution.Assignments[0].SelectedValueRef = &f.request }},
			{"operator result already recorded", func(f *fixture) { f.state.AssignmentExecution.Assignments[0].OperatorResponseRef = &f.request }},
			{"request uses another decision", func(f *fixture) {
				f.envelope.AssignmentDecisionRef = f.request
				stepByRef(&f.state, f.step).Inputs[0].Content = put(t, f.reader, f.envelope)
			}},
			{"decision selects another target", func(f *fixture) {
				decision, err := readJSON[AssignmentDecisionV1](f.reader, f.decision)
				if err != nil {
					t.Fatal(err)
				}
				decision.SelectedTargetRef = "other-target"
				ref := put(t, f.reader, decision)
				f.state.AssignmentExecution.Assignments[0].DecisionRef = &ref
				f.envelope.AssignmentDecisionRef = ref
				stepByRef(&f.state, f.step).Inputs[0].Content = put(t, f.reader, f.envelope)
			}},
			{"missing task", func(f *fixture) {
				f.envelope.RequestSuffixParts = nil
				stepByRef(&f.state, f.step).Inputs[0].Content = put(t, f.reader, f.envelope)
			}},
			{"undecodable task", func(f *fixture) {
				f.envelope.RequestSuffixParts[1].Content = []byte("{")
				stepByRef(&f.state, f.step).Inputs[0].Content = put(t, f.reader, f.envelope)
			}},
			{"missing schema", func(f *fixture) {
				f.envelope.ResponseContract.CanonicalSchema = nil
				stepByRef(&f.state, f.step).Inputs[0].Content = put(t, f.reader, f.envelope)
			}},
			{"missing execution context", func(f *fixture) {
				f.envelope.ResponseContract.ModelCallBinding = nil
				stepByRef(&f.state, f.step).Inputs[0].Content = put(t, f.reader, f.envelope)
			}},
			{"unrecorded wave", func(f *fixture) { f.state.AssignmentExecution.Waves = nil }},
			{"missing plan", func(f *fixture) { stepByRef(&f.state, f.step).Inputs = stepByRef(&f.state, f.step).Inputs[:2] }},
			{"missing request publication", func(f *fixture) { stepByRef(&f.state, f.step).Inputs = stepByRef(&f.state, f.step).Inputs[1:] }},
			{"unreadable request", func(f *fixture) {
				path, err := f.reader.BlobPath(f.request)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}},
			{"undecodable request", func(f *fixture) { stepByRef(&f.state, f.step).Inputs[0].Content = mustBlob(t, f.reader, "{") }},
			{"unreadable bundle", func(f *fixture) { f.resolution.BundleBindingRef = store.ContentRef{} }},
			{"undecodable bundle", func(f *fixture) { f.resolution.BundleBindingRef = mustBlob(t, f.reader, "{") }},
		} {
			t.Run(family+" "+test.name, func(t *testing.T) {
				f := makeFixture(t, family, "authorized")
				test.mutate(&f)
				if err := drain(t, f); err == nil {
					t.Fatal("required data or authority loss accepted")
				}
			})
		}
		for _, oldCapacity := range []string{"absent", "different"} {
			t.Run(family+" recorded plan capacity "+oldCapacity, func(t *testing.T) {
				f := makeFixture(t, family, "authorized")
				value := 2
				f.resolution.EffectiveProfile.OptionsMaxParallelCalls = &value
				if oldCapacity == "absent" {
					f.resolution.EffectiveProfile.OptionsMaxParallelCalls = nil
				}
				if e := drain(t, f); e != nil {
					t.Fatal("captured plan depended on old capacity", e)
				}
			})
		}
		for _, status := range []string{"running", "authorized"} {
			t.Run(family+" excludes started "+status, func(t *testing.T) {
				f := makeFixture(t, family, "running")
				if err := appendAdmittedRunLogV2(f.writer, f.reader, f.dir, fixed, "call_authorized", stringPtr("options"), &f.step, []store.ContentRef{f.request, f.ownerRef, f.wave}, map[string]any{"step": f.step, "role": f.owner.RoleID, "target": "recorded-target", "compatible_targets": []string{"recorded-target"}}); err != nil {
					t.Fatal(err)
				}
				if err := emitStartedAttemptRunLogV2(f.writer, f.reader, f.dir, fixed, "options", f.step, "recorded-attempt", "recorded-target", f.request, f.ownerRef, f.wave); err != nil {
					t.Fatal(err)
				}
				f.state.AssignmentExecution = captureExecutionBeforeMutation(f.state.AssignmentExecution)
				f.state.AssignmentExecution.Assignments[0].Status = status
				path, err := f.reader.BlobPath(f.request)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.Remove(path); err != nil {
					t.Fatal(err)
				}
				p, err := runLogProducerFor(f.writer, f.reader, f.dir)
				if err != nil {
					t.Fatal(err)
				}
				seq := p.state.LastSequence
				if err = drain(t, f); err != nil {
					t.Fatalf("started call exclusion: %v", err)
				}
				p, err = runLogProducerFor(f.writer, f.reader, f.dir)
				if err != nil || p.state.LastSequence != seq || len(p.state.Attempts) != 1 {
					t.Fatal("started assignment was replayed", err)
				}
			})
		}
	}
}
