package run

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// These synthetic admitted captures isolate projection and actual byte carriage.
// They do not qualify a target or replace canonical/native journey evidence.
func Test051OptionsRequestInputProjection(t *testing.T) {
	type fixture struct {
		reader                           *store.Store
		state                            State
		resolution                       ConfigurationResolutionV8
		prepared                         catalog.PreparedConfigurationV3
		selected                         selectedOptionsFrameV8
		principal                        ballotRoleAuthorityV8
		upstream                         request.ExecutorRequestV8
		upstreamRef, payload, generation store.ContentRef
		origin                           string
	}
	makeFixture := func(t *testing.T, origin, mode string) fixture {
		_, reader, _ := choiceRunFixture(t)
		f := fixture{reader: reader, origin: origin}
		put := func(v any) store.ContentRef {
			ref, err := putJSON(reader, v)
			if err != nil {
				t.Fatal(err)
			}
			return ref
		}
		if err := json.Unmarshal([]byte(fmt.Sprintf(`{"profile_id":"captured-profile","options_chorus":{"generation_context":%q,"max_candidates_per_member":2},"posture":{"option_mode":"cross_scored"}}`, mode)), &f.prepared.Profile); err != nil {
			t.Fatal(err)
		}
		f.resolution.EffectiveProfile.ProfileID = "captured-profile"
		f.resolution.EffectiveFocus.FocusID = "captured-focus"
		for _, kind := range []string{"framed-option-candidates-v2", "framed-option-candidates-general-v2", "framed-option-candidates-assigned-v2", "framed-option-evaluations-v2", "framed-option-evaluations-v2-shared"} {
			f.resolution.DeliberationBinding = append(f.resolution.DeliberationBinding, ArtifactRef{"chorus-review." + kind + ".schema", mustBlob(t, reader, `{"type":"object","description":"admitted schema marker"}`)})
		}
		f.resolution.PromptBindings = []catalog.CompiledPromptV3{{PromptID: "captured-generation", PromptKind: catalog.PromptKindOptionGeneration, Content: mustBlob(t, reader, "captured generation instructions")}, {PromptID: "captured-evaluation", PromptKind: catalog.PromptKindOptionEvaluation, Content: mustBlob(t, reader, "captured evaluation instructions")}}
		f.resolution.ReviewConstructionBinding.ResponseAuthorityRef = mustBlob(t, reader, "captured response authority")
		f.resolution.ReviewConstructionBinding.SourcePresentationContractRef = mustBlob(t, reader, "captured source presentation")
		f.principal.Role.RoleID = "captured-member"
		f.principal.Role.Instruction = "captured role instruction"
		f.principal.Target.TargetRef = "synthetic-captured-target"
		f.principal.TargetRef = mustBlob(t, reader, "captured target reference")
		f.principal.Resolved.RoleInstructionRef = mustBlob(t, reader, "captured role instruction")
		f.principal.Resolved.ReviewInstructionRef = mustBlob(t, reader, "captured effective instruction")
		work, workRef := choiceWork(t, reader, "problem-1", "guidance-1")
		f.selected = selectedOptionsFrameV8{Contents: []deliberate.ProblemOptionsInputV1{work}, ContentRefs: []store.ContentRef{workRef}, FrameRef: mustBlob(t, reader, "frame"), OutcomeRef: mustBlob(t, reader, "outcome"), Origin: origin, AllocatedTilts: [][]deliberate.ProblemDirectionRef{{{ProblemRef: "admitted-pair-marker", GuidanceRef: "guidance-1"}}}}
		// Old frame units, current pin/parallel-limit proof and target transport
		// are deliberately unavailable to this non-dispatching projection.
		f.upstream = request.ExecutorRequestV8{SchemaVersion: 8, RequestSchema: request.ExecutorRequestSchemaV8, SourceAliases: []request.SourceAlias{{Alias: "S1", SourceRef: "original-requirements"}, {Alias: "selected-framing-input", SourceRef: "selected-framing-input"}}, Sources: []request.Source{{SourceRef: "original-requirements", ArtifactRole: "requirements", Content: []byte("Original mandatory requirement; guidance exclusions do not repeal it.")}, {SourceRef: "selected-framing-input", ArtifactRole: "framing-input", Content: []byte("{ \"findings\" : [ { \"finding_ref\" : \"finding-1\", \"statement\" : \"Original finding text\" } ] }\n")}}}
		f.upstreamRef = put(f.upstream)
		f.payload = mustBlob(t, reader, `{"original":"shared original contribution"}`)
		f.selected.OriginRoot = put(counselWaveResultV8{Roles: []counselRoleResultV8{{RoleID: "role-one", RequestRef: f.upstreamRef, AdmissionRef: mustBlob(t, reader, "contribution-one"), ResponseRef: f.payload}, {RoleID: "role-two", RequestRef: f.upstreamRef, AdmissionRef: mustBlob(t, reader, "contribution-two"), ResponseRef: f.payload}}})
		f.generation = mustBlob(t, reader, "already-published generation wave")
		f.state.Steps = []StepState{{StepRef: "options_generate", Status: "completed", Outputs: []ArtifactRef{{optionsGenerationWaveV2, f.generation}, {"chorus-review.operator-stage-response.v1", mustBlob(t, reader, "later recorded output")}}}}
		return f
	}
	build := func(f fixture) (request.OptionsConstructionV8, request.OptionsGenerationInputV8, error) {
		return optionsGenerationInputsV8(f.reader, f.state, f.resolution, f.prepared, f.selected, f.principal, 0, 0, 2, "captured-task")
	}
	for _, origin := range []string{problemOriginCounselV1} {
		for _, mode := range []string{"framed_general", "framed_assigned"} {
			t.Run(origin+" "+mode, func(t *testing.T) {
				f := makeFixture(t, origin, mode)
				construction, input, err := build(f)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(input.Content, f.selected.Contents[0]) || input.MaximumCandidates != 2 || construction.Role.RoleID != f.principal.Role.RoleID || construction.Target.TargetRef != f.principal.Target.TargetRef || construction.GenerationProjection.Enforcement != catalog.EnforcementSubmissionTool {
					t.Fatal("admitted input, member, target or enforcement changed")
				}
				if mode == "framed_assigned" {
					if input.AssignedTilt == nil || *input.AssignedTilt != f.selected.AllocatedTilts[0][0] {
						t.Fatal("recorded pair changed")
					}
				} else if input.AssignedTilt != nil {
					t.Fatal("general exploration allocated a direction")
				}
				shown := map[string]request.PresentedSourceV2{}
				for _, source := range construction.Sources {
					shown[source.Alias] = source
				}
				for _, alias := range f.upstream.SourceAliases {
					source := shown[alias.Alias]
					var original request.Source
					for _, v := range f.upstream.Sources {
						if v.SourceRef == alias.SourceRef {
							original = v
						}
					}
					if source.DurableSourceRef != alias.SourceRef || source.ArtifactRole != original.ArtifactRole || !bytes.Equal(source.Content, original.Content) {
						t.Fatalf("original source was changed or omitted: %s", alias.Alias)
					}
				}
				workBytes, err := f.reader.ReadBlob(f.selected.ContentRefs[0])
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(shown["selected-problem"].Content, workBytes) {
					t.Fatal("submitted Problem bytes changed")
				}
				payloadBytes, err := f.reader.ReadBlob(f.payload)
				if err != nil {
					t.Fatal(err)
				}
				if len(construction.Sources) != 5 || len(input.SourceLocations) != 5 {
					t.Fatal("source inventory changed deduplication or membership")
				}
				foundOrigin, foundPayload := false, false
				for _, source := range construction.Sources {
					if source.DurableSourceRef == f.selected.OriginRoot.BlobRef {
						foundOrigin = true
						if origin == problemOriginCounselV1 && (!bytes.Contains(source.Content, []byte("role-one")) || !bytes.Contains(source.Content, []byte("role-two"))) {
							t.Fatal("shared payload merged contribution identity")
						}
					}
					if source.DurableSourceRef == f.payload.BlobRef {
						foundPayload = true
						if source.ArtifactRole != catalog.ProblemCounselArtifactType || source.Alias != "original-counsel-1" || !bytes.Equal(source.Content, payloadBytes) {
							t.Fatal("original Counsel source lost native attribution or recorded bytes")
						}
					}
				}
				if !foundOrigin || !foundPayload {
					t.Fatal("original contribution records/payload omitted")
				}
				envelope, _, err := request.BuildFramedOptionsGenerationV8(construction, input)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Contains(envelope.RenderedRequest, f.upstream.Sources[0].Content) || !bytes.Contains(envelope.RenderedRequest, f.upstream.Sources[1].Content) || !bytes.Contains(envelope.RenderedRequest, []byte("Preserve the source requirement")) {
					t.Fatal("request omitted original sources or submitted qualifications")
				}
				if !bytes.Contains(envelope.RenderedRequest, []byte(catalog.ProblemCounselArtifactType)) || bytes.Contains(envelope.RenderedRequest, []byte("chorus-review.role-portfolio-payload.v1")) {
					t.Fatal("generation rendered retired Counsel attribution")
				}
				peers := []request.OptionsEvaluationPeerV8{{CandidateRef: "captured-peer", UnitRef: "admitted-peer-unit-marker", Content: json.RawMessage(`{"admitted":"candidate"}`)}}
				eval, semantic, err := optionsEvaluationInputsV8(f.reader, f.state, f.resolution, f.prepared, f.selected, f.principal, 0, 0, 2, "evaluation-task", peers)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(semantic.Content, input.Content) || !reflect.DeepEqual(semantic.PeerCandidates, peers) || !reflect.DeepEqual(eval.Sources, construction.Sources) {
					t.Fatal("evaluation changed complete input, peers or sources")
				}
				found := false
				for _, ref := range eval.ConstructionInputRefs {
					if ref.ArtifactType == optionsGenerationWaveV2 {
						found = ref.Content == f.generation
					}
				}
				if !found {
					t.Fatal("evaluation omitted actual published generation ref")
				}
				evaluationEnvelope, _, err := request.BuildFramedOptionsEvaluationV8(eval, semantic)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Contains(evaluationEnvelope.RenderedRequest, []byte(catalog.ProblemCounselArtifactType)) || bytes.Contains(evaluationEnvelope.RenderedRequest, []byte("chorus-review.role-portfolio-payload.v1")) {
					t.Fatal("evaluation rendered retired Counsel attribution")
				}
			})
		}
	}
	callFixture := func(t *testing.T) fixture {
		f := makeFixture(t, problemOriginCounselV1, "framed_general")
		f.principal.Pin = mustBlob(t, f.reader, "captured selected pin")
		f.state.Configuration.Resolution.Content = mustBlob(t, f.reader, "captured configuration")
		var err error
		f.resolution.BundleBindingRef, err = putJSON(f.reader, BundleBindingV1{BindingSchema: "synthetic-admitted-bundle"})
		if err != nil {
			t.Fatal(err)
		}
		generation, err := catalog.GenerationContractForContext(catalog.FramedOptionCandidatesArtifactTypeV2, catalog.ContextOptionCandidatesFramedGeneralV2)
		if err != nil {
			t.Fatal(err)
		}
		evaluation, err := catalog.GenerationContractForContext(catalog.FramedOptionEvaluationsArtifactTypeV2, catalog.ContextOptionEvaluationsV2)
		if err != nil {
			t.Fatal(err)
		}
		f.resolution.CapturedTargetRegistry = []ResolvedTargetV4{{TargetRef: f.principal.Target.TargetRef, SupportedProjectionRefs: []string{generation.ProjectionRef, evaluation.ProjectionRef}}, {TargetRef: "other-captured-target", SupportedProjectionRefs: []string{generation.ProjectionRef, evaluation.ProjectionRef}}}
		return f
	}
	for _, evaluation := range []bool{false, true} {
		t.Run(fmt.Sprintf("inert initial preparation evaluation=%t", evaluation), func(t *testing.T) {
			f := callFixture(t)
			var call stageCall
			var envelope request.ExecutorRequestV8
			var requestRef store.ContentRef
			if evaluation {
				work, err := prepareOptionsEvaluationCallV8(f.reader, f.state, f.resolution, f.prepared, f.selected, f.principal, 0, 0, 2, 9, time.Unix(100, 0), []request.OptionsEvaluationPeerV8{{CandidateRef: "peer-1", UnitRef: "problem-1", Content: json.RawMessage(`{}`)}})
				if err != nil {
					t.Fatal(err)
				}
				call, envelope, requestRef = work.call, work.envelope, work.requestRef
				classifications := map[string]string{}
				for _, criterion := range request.OptionsEvaluationCriteriaV8() {
					classifications[criterion] = "yes"
				}
				wire, err := json.Marshal(map[string]any{"evaluations": []any{map[string]any{"candidate_ref": "peer-1", "classifications": classifications, "rationale": "why"}}})
				if err != nil {
					t.Fatal(err)
				}
				var response optionsEvaluationsResponseV8
				if err = json.Unmarshal(wire, &response); err != nil {
					t.Fatal(err)
				}
				if err = call.Semantic(response); err != nil {
					t.Fatal(err)
				}
				response.Evaluations[0].CandidateRef = "foreign"
				if call.Semantic(response) == nil {
					t.Fatal("fresh evaluation semantic callback lost")
				}
			} else {
				work, err := prepareOptionsGenerationCallV8(f.reader, f.state, f.resolution, f.prepared, f.selected, f.principal, 0, 0, 2, 9, time.Unix(100, 0))
				if err != nil {
					t.Fatal(err)
				}
				call, envelope, requestRef = work.call, work.envelope, work.requestRef
				candidate := collectorCompleteCandidate051()
				candidate.SourceRefs = []string{"S1"}
				if err = call.Semantic(optionsCandidatesResponseV8{Candidates: []optionsCandidateV8{candidate}}); err != nil {
					t.Fatal(err)
				}
				candidate.ImplementationCommitments = nil
				if call.Semantic(optionsCandidatesResponseV8{Candidates: []optionsCandidateV8{candidate}}) == nil {
					t.Fatal("fresh complete-solution callback lost")
				}
			}
			owner, err := readJSON[AssignmentV1](f.reader, call.AssignmentRef)
			if err != nil {
				t.Fatal(err)
			}
			decision, err := readJSON[AssignmentDecisionV1](f.reader, call.DecisionRef)
			if err != nil {
				t.Fatal(err)
			}
			stored, err := f.reader.ReadBlob(requestRef)
			if err != nil {
				t.Fatal(err)
			}
			captured, err := request.DecodeCapturedExecutorRequestV8(stored)
			if err != nil {
				t.Fatal(err)
			}
			if owner.AssignmentRef != "assignment-000009" || owner.TaskRef != call.TaskRef || owner.RoleID != f.principal.Role.RoleID || owner.ConfigurationResolutionRef != f.state.Configuration.Resolution.Content || decision.AssignmentRef != call.AssignmentRef || decision.SelectedTargetRef != f.principal.Target.TargetRef || envelope.AssignmentRef != call.AssignmentRef || captured.AssignmentDecisionRef != call.DecisionRef || call.BundleBinding.BindingSchema != "synthetic-admitted-bundle" || !reflect.DeepEqual(owner.CompatibleRegistryTargetRefs, []string{f.principal.Target.TargetRef, "other-captured-target"}) {
				t.Fatal("selected call bindings changed")
			}
			if owner.TargetPolicySource != "approved_downstream_pin" || owner.ApprovedDownstreamPinRef == nil || *owner.ApprovedDownstreamPinRef != f.principal.Pin || owner.AttemptNumber != 1 || decision.Source != "profile_policy" || captured.FreshInvocation != nil {
				t.Fatal("initial binding changed")
			}
		})
	}
	for _, fault := range []string{"pin", "bundle read", "bundle decode"} {
		t.Run("call preparation missing "+fault, func(t *testing.T) {
			f := callFixture(t)
			switch fault {
			case "pin":
				f.principal.Pin = store.ContentRef{}
			case "bundle read":
				path, err := f.reader.BlobPath(f.resolution.BundleBindingRef)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "bundle decode":
				f.resolution.BundleBindingRef = mustBlob(t, f.reader, "not a bundle object")
			}
			if _, err := prepareOptionsGenerationCallV8(f.reader, f.state, f.resolution, f.prepared, f.selected, f.principal, 0, 0, 2, 9, time.Unix(100, 0)); err == nil {
				t.Fatal("required call data fabricated")
			}
		})
	}

	for _, fault := range []string{"Problem input", "allocated pair", "prompt", "schema", "upstream request", "malformed upstream request", "missing original source"} {
		t.Run("required data "+fault, func(t *testing.T) {
			f := makeFixture(t, problemOriginCounselV1, "framed_assigned")
			switch fault {
			case "Problem input":
				f.selected.ContentRefs = nil
			case "allocated pair":
				f.selected.AllocatedTilts = nil
			case "prompt":
				f.resolution.PromptBindings = nil
			case "schema":
				f.resolution.DeliberationBinding = nil
			case "upstream request":
				path, err := f.reader.BlobPath(f.upstreamRef)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "malformed upstream request", "missing original source":
				ref := mustBlob(t, f.reader, "undecodable captured request")
				if fault == "missing original source" {
					f.upstream.Sources = nil
					var err error
					ref, err = putJSON(f.reader, f.upstream)
					if err != nil {
						t.Fatal(err)
					}
				}
				var err error
				f.selected.OriginRoot, err = putJSON(f.reader, counselWaveResultV8{Roles: []counselRoleResultV8{{RoleID: "role-one", RequestRef: ref, ResponseRef: f.payload}}})
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, _, err := build(f); err == nil {
				t.Fatal("required projection data was fabricated")
			}
		})
	}
}
