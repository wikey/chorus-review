package run

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// counsel055BriefFixture builds the recorded state both authoring briefs
// project from: completed Counsel (one admitted role-local contribution with
// mixed resolution bases, one bundle, and a captured shared Questions view
// whose original questionnaire and answer packet roots are deliberately
// unavailable), a completed Framing input with captured concerns, and the
// completed portfolio owner the Options input reads. It is a synthetic
// admitted capture; it does not qualify a target.
func counsel055BriefFixture(t *testing.T) (*store.Store, State, ConfigurationResolutionV8, store.ContentRef, store.ContentRef) {
	t.Helper()
	reader, state, waveRef, _, _ := counsel055ProjectionFixture(t)
	portfolio := mustBlob(t, reader, "recorded selected work")
	outputRef, err := putJSON(reader, framingOutputWireV2{Schema: framingOutputV2, FramingStrategy: "directed", PortfolioRef: &portfolio})
	if err != nil {
		t.Fatal(err)
	}
	state.Steps = append(state.Steps, StepState{StepRef: "framing_portfolio", StageRef: "framing", Status: "completed", Outputs: []ArtifactRef{{problemPortfolioArtifactV1, portfolio}, {framingOutputV2, outputRef}}})
	resolution := ConfigurationResolutionV8{
		EffectiveProfile: EffectiveProfileV8{ProfileID: "captured-profile", OptionsMaxParallelCalls: ptrInt(2)},
		PromptBindings: []catalog.CompiledPromptV3{
			{PromptID: "portfolio-display", PromptKind: catalog.PromptKindRemediationPortfolioDisplay, Content: mustBlob(t, reader, "captured portfolio display prompt")},
			{PromptID: "options-input-display", PromptKind: catalog.PromptKindOptionsInputDisplay, Content: mustBlob(t, reader, "captured options input display prompt")},
		},
		DeliberationBinding: []ArtifactRef{
			{"chorus-review.problem-portfolio-response-v1.schema", mustBlob(t, reader, `{"type":"object","description":"admitted response schema"}`)},
			{"chorus-review.problem-options-input-response-v1.schema", mustBlob(t, reader, `{"type":"object","description":"admitted response schema"}`)},
		},
	}
	return reader, state, resolution, waveRef, outputRef
}

func ptrInt(value int) *int { return &value }

// Test055ClassifiedAuthoringBriefs verifies the E-12 oracle: both authoring
// briefs expose the recorded answers verbatim, the role-local item and bundle
// distinctions, and the covered concerns, without inventing work, guidance or
// a consensus label and without authorizing any additional model call; the
// wave's captured Questions view keeps both briefs independent of ambient
// changes to the original questionnaire and answer packet, and missing
// contributions stay an honest availability failure.
func Test055ClassifiedAuthoringBriefs(t *testing.T) {
	reader, state, resolution, waveRef, outputRef := counsel055BriefFixture(t)
	log := ReducedRunLog{Steps: map[string]ReducedLogStep{"framing_portfolio": {Status: "closed", Outcome: "completed", ExpectedInputs: 1, Inputs: []ArtifactRef{{problemPortfolioArtifactV1, mustBlob(t, reader, "recorded selected work")}}}}}
	description := func(step string) OperationDescription {
		return OperationDescription{StageRef: "framing", StepRef: step, Presentation: step, Operator: problemPortfolioRecordedBindingV8{}, Configuration: &resolution}
	}
	check := func(t *testing.T, wire []byte, stepRef string) problemPortfolioBriefWireV1 {
		t.Helper()
		var raw problemPortfolioBriefWireV1
		if err := json.Unmarshal(wire, &raw); err != nil {
			t.Fatal(err)
		}
		if raw.StepRef != stepRef {
			t.Errorf("brief step=%s want %s", raw.StepRef, stepRef)
		}
		if raw.QuestionContext == nil || len(raw.QuestionContext.Answers) != 1 || raw.QuestionContext.Answers[0].Text != "Require repeatability and a separately fixed correctness oracle for this correction." {
			t.Errorf("brief lost the verbatim recorded answer: %+v", raw.QuestionContext)
		}
		if len(raw.PresentedFindings) != 3 || raw.PresentedFindings[0].Concern != "finding-1 concern text." {
			t.Errorf("brief lost covered concerns: %+v", raw.PresentedFindings)
		}
		if len(raw.Contributions) != 1 {
			t.Fatalf("brief contributions=%d", len(raw.Contributions))
		}
		c := raw.Contributions[0]
		if c.Role != "reviewer" || len(c.Bundles) != 1 || c.Bundles[0].BundleRef != "bundle-1" || !reflect.DeepEqual(c.Bundles[0].ItemRefs, []string{"problem-joint", "problem-standalone"}) {
			t.Errorf("brief lost role attribution or bundle distinction: %+v", c)
		}
		if len(c.Candidate.Problems) != 2 {
			t.Fatalf("brief candidate items=%d", len(c.Candidate.Problems))
		}
		if c.Candidate.Problems[0].Purpose != nil || c.Candidate.Problems[0].Outcome != nil || c.Candidate.Problems[0].Boundaries != nil {
			t.Errorf("brief invented candidate prose: %+v", c.Candidate)
		}
		if c.Candidate.Strategy != nil || c.Candidate.ProblemCountRationale != nil {
			t.Errorf("brief invented a strategy or consensus label: %+v", c.Candidate)
		}
		if bytes.Contains(c.Payload, []byte("consensus")) {
			t.Error("brief invented a consensus label")
		}
		return raw
	}
	t.Run("portfolio_brief", func(t *testing.T) {
		prepared, err := (problemPortfolioRecordedBindingV8{}).prepareOperatorPresentation(reader, state, log, description("framing_portfolio"))
		if err != nil {
			t.Fatal(err)
		}
		if len(prepared.Blobs) != 1 {
			t.Fatalf("portfolio brief prepared unexpected blobs: %d", len(prepared.Blobs))
		}
		check(t, prepared.Blobs[0].Wire, "framing_portfolio")
		if len(prepared.Inputs) != 0 {
			t.Errorf("portfolio brief authorized additional inputs: %+v", prepared.Inputs)
		}
		if len(prepared.Blobs) != 1 {
			t.Errorf("portfolio brief prepared unexpected blobs: %d", len(prepared.Blobs))
		}
	})
	t.Run("options_input_brief", func(t *testing.T) {
		prepared, err := (optionsInputRecordedBindingV8{}).prepareOperatorPresentation(reader, state, log, OperationDescription{StageRef: "options", StepRef: "options_input", Presentation: "options_input", Operator: optionsInputRecordedBindingV8{}, Configuration: &resolution})
		if err != nil {
			t.Fatal(err)
		}
		var briefOptions problemOptionsInputBriefWireV1
		if err := json.Unmarshal(prepared.Blobs[0].Wire, &briefOptions); err != nil {
			t.Fatal(err)
		}
		check(t, prepared.Blobs[0].Wire, "options_input")
		if briefOptions.FramingOutputRef != outputRef {
			t.Errorf("options brief lost the completed framing output: %+v", briefOptions.FramingOutputRef)
		}
	})
	t.Run("captured_question_view_is_deterministic", func(t *testing.T) {
		// The questionnaire and answer packet roots never enter the briefs
		// and are deliberately absent from this fixture: the wave's captured
		// Questions view is the only source, so an identical recorded state
		// produces a byte-identical brief with no ambient dependency.
		first, err := (problemPortfolioRecordedBindingV8{}).prepareOperatorPresentation(reader, state, log, description("framing_portfolio"))
		if err != nil {
			t.Fatal(err)
		}
		firstBytes := first.Blobs[0].Wire
		second, err := (problemPortfolioRecordedBindingV8{}).prepareOperatorPresentation(reader, state, log, description("framing_portfolio"))
		if err != nil {
			t.Fatal(err)
		}
		secondBytes := second.Blobs[0].Wire
		if !bytes.Equal(firstBytes, secondBytes) {
			t.Fatal("identical state produced a different brief")
		}
	})
	t.Run("missing_payload_stays_availability_failure", func(t *testing.T) {
		// Deleting the wave's original Counsel payload must fail the brief
		// honestly; the projection never invents the missing contribution.
		wave, err := readJSON[counselWaveResultV8](reader, waveRef)
		if err != nil {
			t.Fatal(err)
		}
		path, err := reader.BlobPath(wave.Roles[0].ResponseRef)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.WriteFile(path, raw, 0600) })
		if _, err := (problemPortfolioRecordedBindingV8{}).prepareOperatorPresentation(reader, state, log, description("framing_portfolio")); err == nil {
			t.Fatal("missing Counsel contribution hidden")
		}
	})
}

// Test055OptionsActualSelectedInput verifies the E-16 oracle at the actual
// Options generation request: the recorded selected-work value travels to the
// model unchanged, the operator's open exploration guidance stays the
// operator-authored value, the unselected Counsel advice reaches the model
// only as original source bytes, and the captured generation prompt bytes are
// exactly the revised generation prompt — no live re-reading, no re-validation
// of the selected frame, no invented guidance.
func Test055OptionsActualSelectedInput(t *testing.T) {
	type fixture struct {
		reader     *store.Store
		state      State
		resolution ConfigurationResolutionV8
		prepared   catalog.PreparedConfigurationV3
		selected   selectedOptionsFrameV8
		principal  ballotRoleAuthorityV8
		payload    store.ContentRef
		prompt     []byte
	}
	makeFixture := func(t *testing.T, mode string) fixture {
		t.Helper()
		_, reader, _ := choiceRunFixture(t)
		f := fixture{reader: reader}
		if err := json.Unmarshal([]byte(`{"profile_id":"captured-profile","options_chorus":{"generation_context":"`+mode+`","max_candidates_per_member":2},"posture":{"option_mode":"cross_scored"}}`), &f.prepared.Profile); err != nil {
			t.Fatal(err)
		}
		f.resolution.EffectiveProfile.ProfileID = "captured-profile"
		f.resolution.EffectiveFocus.FocusID = "captured-focus"
		for _, kind := range []string{"framed-option-candidates-v2", "framed-option-candidates-general-v2", "framed-option-candidates-assigned-v2", "framed-option-evaluations-v2", "framed-option-evaluations-v2-shared"} {
			f.resolution.DeliberationBinding = append(f.resolution.DeliberationBinding, ArtifactRef{"chorus-review." + kind + ".schema", mustBlob(t, reader, `{"type":"object","description":"admitted schema marker"}`)})
		}
		// The captured generation prompt binding is exactly the revised
		// generation prompt bytes from the packaged source tree.
		promptFile := "options-generation-general-v3.md"
		if mode == "framed_assigned" {
			promptFile = "options-generation-assigned-v3.md"
		}
		promptBytes, err := os.ReadFile("../../config/review-semantics-source/prompts/" + promptFile)
		if err != nil {
			t.Fatal(err)
		}
		f.prompt = promptBytes
		f.resolution.PromptBindings = []catalog.CompiledPromptV3{{PromptID: "captured-generation", PromptKind: catalog.PromptKindOptionGeneration, Content: mustBlob(t, reader, string(promptBytes))}}
		f.resolution.ReviewConstructionBinding.ResponseAuthorityRef = mustBlob(t, reader, "captured response authority")
		f.resolution.ReviewConstructionBinding.SourcePresentationContractRef = mustBlob(t, reader, "captured source presentation")
		f.principal.Role.RoleID = "captured-member"
		f.principal.Role.Instruction = "captured role instruction"
		f.principal.Target.TargetRef = "synthetic-captured-target"
		f.principal.TargetRef = mustBlob(t, reader, "captured target reference")
		f.principal.Resolved.RoleInstructionRef = mustBlob(t, reader, "captured role instruction")
		f.principal.Resolved.ReviewInstructionRef = mustBlob(t, reader, "captured effective instruction")
		work, workRef := choiceWork(t, reader, "problem-1", "guidance-1")
		// The operator authors the open exploration guidance: it is part of
		// the recorded selected work value, not synthesized here.
		work.Guidance = []deliberate.ProblemGuidanceSelection{{GuidanceRef: "guidance-1", ProblemRef: "problem-1", Text: "The operator's recorded exploration guidance.", Qualifications: []string{"Preserve the source requirement when considering this guidance."}, Use: "explore"}}
		f.selected = selectedOptionsFrameV8{Contents: []deliberate.ProblemOptionsInputV1{work}, ContentRefs: []store.ContentRef{workRef}, FrameRef: mustBlob(t, reader, "frame"), OutcomeRef: mustBlob(t, reader, "outcome"), Origin: problemOriginCounselV1, AllocatedTilts: [][]deliberate.ProblemDirectionRef{{{ProblemRef: "problem-1", GuidanceRef: "guidance-1"}}}}
		upstreamRef, err := putJSON(reader, request.ExecutorRequestV8{})
		if err != nil {
			t.Fatal(err)
		}
		payload := mustBlob(t, reader, `{"original":"shared original contribution with unselected advice"}`)
		waveBytes, err := json.Marshal(counselWaveResultV8{Schema: "chorus-review.counsel-wave.v1", Roles: []counselRoleResultV8{{RoleID: "role-one", RequestRef: upstreamRef, AdmissionRef: mustBlob(t, reader, "contribution-one"), ResponseRef: payload}}})
		if err != nil {
			t.Fatal(err)
		}
		f.selected.OriginRoot = mustBlob(t, reader, string(waveBytes))
		f.payload = payload
		f.state.Steps = []StepState{{StepRef: "options_generate", Status: "completed", Outputs: []ArtifactRef{{optionsGenerationWaveV2, mustBlob(t, reader, "already-published generation wave")}}}}
		return f
	}
	for _, mode := range []string{"framed_general", "framed_assigned"} {
		t.Run(mode, func(t *testing.T) {
			f := makeFixture(t, mode)
			construction, input, err := optionsGenerationInputsV8(f.reader, f.state, f.resolution, f.prepared, f.selected, f.principal, 0, 0, 2, "captured-task")
			if err != nil {
				t.Fatal(err)
			}
			// The recorded selected work value travels unchanged: no invented
			// guidance, no automatic selection, no re-validation.
			if !reflect.DeepEqual(input.Content, f.selected.Contents[0]) {
				t.Errorf("selected work changed in transit: %+v", input.Content)
			}
			if !bytes.Equal(construction.ReviewPrompt, f.prompt) {
				t.Errorf("generation prompt bytes differ from the revised source prompt")
			}
			if mode == "framed_assigned" {
				if input.AssignedTilt == nil || *input.AssignedTilt != f.selected.AllocatedTilts[0][0] {
					t.Errorf("recorded direction pair changed: %+v", input.AssignedTilt)
				}
			} else if input.AssignedTilt != nil {
				t.Errorf("general exploration allocated a direction: %+v", input.AssignedTilt)
			}
			// The unselected advice stays advice: it reaches the model as the
			// original contribution source bytes, never as selected work.
			var originalSeen bool
			for _, source := range construction.Sources {
				if bytes.Contains(source.Content, []byte("unselected advice")) {
					originalSeen = true
				}
				if bytes.Contains(source.Content, []byte("The operator's recorded exploration guidance.")) {
					t.Errorf("operator guidance leaked into a source instead of the selected work: %+v", source)
				}
			}
			if !originalSeen {
				t.Error("original contribution bytes missing from the request sources")
			}
		})
	}
}
