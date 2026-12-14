package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	terminaldomain "github.com/wikey/chorus-review/internal/terminal"
	productschema "github.com/wikey/chorus-review/schemas"
)

// Spec 051 T002/H: the native Options choice answer is normalized exactly
// once at ingress from the immutable presented Brief, and its completion
// projects that recorded value into the missing Brief without rebuilding or
// reproving admitted offers. The reduced-log fixtures below are synthetic
// admitted markers, not managed model journeys; genuine native evidence
// remains owed after the asset tranche.

func choiceRunFixture(t *testing.T, graph ...string) (*store.RunWriter, *store.Store, string) {
	t.Helper()
	storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	writer, runDir, err := createRunFixture(storage, "55555555-5555-4555-8555-555555555555")
	if err != nil {
		t.Fatal(err)
	}
	storage, err = storage.BoundRun(runDir)
	if err != nil {
		t.Fatal(err)
	}
	root, err := storage.PutBlob([]byte("root"))
	if err != nil {
		t.Fatal(err)
	}
	// Synthetic projection fixture: only the required current identity header
	// is materialized; the remaining marker slots stay opaque unit operands.
	configuration := mustBlob(t, storage, `{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`)
	facts := `{"run_id":"r","layout_generation":"chorus-review.layout.run-local.v3"}`
	if len(graph) != 0 {
		facts = fmt.Sprintf(`{"run_id":"r","layout_generation":"chorus-review.layout.run-local.v3","graph_identity":%q}`, graph[0])
	}
	first := reducedTestEntry(t, 1, "run_created", facts, root, root, root, root, root, root, root, configuration, root)
	if _, err = writer.AppendRunLogV2(first, nil, func(entry store.RunLogEntryV2) error {
		_, e := ReduceRunLog([]store.RunLogEntryV2{entry})
		return e
	}); err != nil {
		t.Fatal(err)
	}
	return writer, storage, runDir
}

func choiceRequestInteraction(t *testing.T, writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, presented store.ContentRef) {
	t.Helper()
	if err := appendAdmittedRunLogV2(writer, reader, runDir, at, "interaction_requested", stringPtr("options"), stringPtr("option_choice"), []store.ContentRef{presented}, map[string]any{"interaction_id": "interaction-000001", "revision": 1, "presentation": "option_choice"}); err != nil {
		t.Fatal(err)
	}
}

func choiceWork(t *testing.T, reader *store.Store, problemRef, guidanceRef string) (deliberate.ProblemOptionsInputV1, store.ContentRef) {
	t.Helper()
	work := deliberate.ProblemOptionsInputV1{Problem: deliberate.ProblemV1{ProblemRef: problemRef, Purpose: "purpose", Outcome: "outcome", Boundaries: "boundaries", FindingRefs: []string{"finding-1"}, Disposition: "build", DispositionRationale: "why"}, Guidance: []deliberate.ProblemGuidanceSelection{{GuidanceRef: guidanceRef, ProblemRef: problemRef, Text: "explore the admitted work", Qualifications: []string{"Preserve the source requirement when considering this guidance."}, Use: "exploration"}}, Exclusions: []deliberate.ProblemExclusion{{ExclusionRef: "e-1", ProblemRef: problemRef, ExcludedMeaning: "Exclude the optional caching experiment from this phase."}}}
	ref, err := putJSON(reader, work)
	if err != nil {
		t.Fatal(err)
	}
	return work, ref
}

func choiceCue(t *testing.T, response any) (cueHeader, []byte) {
	t.Helper()
	body, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	cue := []byte("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: interaction-000001\nresponse: " + string(body) + "\n")
	header, err := decodeStrict[cueHeader](cue)
	if err != nil {
		t.Fatal(err)
	}
	return header, cue
}

func choiceSelectionResponse(brief optionChoiceBriefWireV3, action string, selections ...map[string]any) map[string]any {
	response := map[string]any{"response_schema": deliberate.OptionChoiceResponseV3, "options_frame_ref": map[string]any{"blob_ref": brief.OptionsFrameRef.BlobRef, "byte_length": brief.OptionsFrameRef.ByteLength}, "action": action}
	if selections != nil {
		response["selections"] = selections
	}
	return response
}

func choiceAuthoredSolution(sourceRef string) map[string]any {
	return map[string]any{"title": "Authored title", "approach": "Authored approach", "implementation_commitments": []string{"Commit to the selected work."}, "verification_expectations": []string{"Verify the selected work."}, "tradeoffs": []any{}, "residual_risks": []any{}, "source_refs": []string{sourceRef}}
}

// choiceAnswerBlob encodes the once-normalized accepted answer value with an
// anonymous struct: the tests decode and construct the admitted record by its
// wire contract, never through new production helper types.
func choiceAnswerBlob(t *testing.T, response string, presentation, frame, outcome, generation store.ContentRef, evaluation *store.ContentRef, units []deliberate.BriefOptionUnitV3) []byte {
	t.Helper()
	value := struct {
		CueSchema              string                         `json:"cue_schema"`
		InteractionRef         string                         `json:"interaction_ref"`
		Response               json.RawMessage                `json:"response"`
		PresentationRef        store.ContentRef               `json:"presentation_ref"`
		OptionsFrameRef        store.ContentRef               `json:"options_frame_ref"`
		OptionsInputOutcomeRef store.ContentRef               `json:"options_input_outcome_ref"`
		GenerationWaveRef      store.ContentRef               `json:"generation_wave_ref"`
		EvaluationWaveRef      *store.ContentRef              `json:"evaluation_wave_ref,omitempty"`
		AdmittedUnits          []deliberate.BriefOptionUnitV3 `json:"admitted_units,omitempty"`
	}{CueSchema: "chorus-review.cue-response.v2", InteractionRef: "interaction-000001", Response: json.RawMessage(response), PresentationRef: presentation, OptionsFrameRef: frame, OptionsInputOutcomeRef: outcome, GenerationWaveRef: generation, EvaluationWaveRef: evaluation, AdmittedUnits: units}
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func Test051ChoiceUsesAdmittedOffers(t *testing.T) {
	fixed := time.Unix(100, 0)
	responseShape, err := productschema.Read("option-choice-response-v3.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	// admitChoice presents one immutable choice Brief built from the supplied
	// admitted units and offers the fresh external cue response to the
	// existing ingress entrypoint. The presented Brief names the actual
	// option-choice-response-v3 schema bytes, never an object-only stand-in.
	admitChoice := func(t *testing.T, build func(*store.Store) []optionChoiceUnitV3, respond func(optionChoiceBriefWireV3) any) (SingResult, error, *store.RunWriter, *store.Store, string) {
		writer, reader, runDir := choiceRunFixture(t, RunChosenAnswersGraphIdentityV1)
		roots := []ArtifactRef{{optionsFrameV2, mustBlob(t, reader, "selected frame")}, {problemOptionsOutcomeV1, mustBlob(t, reader, "options input outcome")}, {optionsGenerationWaveV2, mustBlob(t, reader, "generation wave")}}
		if err := ensureStageStartedRunLogV2(writer, reader, runDir, fixed, "options", "option_choice", roots...); err != nil {
			t.Fatal(err)
		}
		schemaRef, err := reader.PutBlob(responseShape)
		if err != nil {
			t.Fatal(err)
		}
		brief := optionChoiceBriefWireV3{Schema: optionChoiceBriefV3, InteractionRef: "interaction-000001", StageRef: "options", StepRef: "option_choice", Family: "option_choice", OptionsFrameRef: roots[0].Content, OptionsInputOutcomeRef: roots[1].Content, GenerationWaveRef: roots[2].Content, Units: build(reader), Actions: []string{"select", "stop"}, DisplayPrompt: mustBlob(t, reader, "display prompt"), ResponseSchema: schemaRef}
		briefRef, err := putJSON(reader, brief)
		if err != nil {
			t.Fatal(err)
		}
		choiceRequestInteraction(t, writer, reader, runDir, fixed, briefRef)
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		header, cue := choiceCue(t, respond(brief))
		// This is a domain/projection unit with opaque root markers, not a
		// physical bundle fixture. Public native custody remains covered by
		// the CLI journeys. Use the actual typed preparation and common
		// publisher without fabricating a bundle or exempting public ingress.
		admitted, err := ReadReducedRunLogV2(reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		prepared, err := (Service{}).locateFreshOperatorCue(reader, admitted, header)
		if err != nil || prepared == nil {
			t.Fatalf("current Choice locator: %v", err)
		}
		answer, err := (optionChoiceRecordedBindingV8{}).prepareOperatorAnswer(reader, stateFromReducedRunLogV2(producer.state), producer.state, header, cue)
		if err != nil {
			return SingResult{}, err, writer, reader, runDir
		}
		prepared.Answer = answer
		result, err := (Service{Now: func() time.Time { return fixed }}).publishPreparedOperatorCue(writer, reader, runDir, nil, stateFromReducedRunLogV2(producer.state), *prepared)
		return result, err, writer, reader, runDir
	}
	offered := func() deliberate.OptionSolutionV3 {
		return deliberate.OptionSolutionV3{Title: "Offered title", Approach: "Offered approach", ImplementationCommitments: []string{"Offered commitment."}, VerificationExpectations: []string{"Offered verification."}, Tradeoffs: []string{}, ResidualRisks: []string{}, SourceRefs: []string{}}
	}

	t.Run("select copies admitted offers, provenance and the whole work frame", func(t *testing.T) {
		var workRefs []store.ContentRef
		result, err, writer, reader, runDir := admitChoice(t, func(reader *store.Store) []optionChoiceUnitV3 {
			_, firstWork := choiceWork(t, reader, "problem-v1-1", "g-1")
			_, secondWork := choiceWork(t, reader, "problem-v1-2", "g-2")
			_, thirdWork := choiceWork(t, reader, "problem-v1-3", "g-3")
			workRefs = []store.ContentRef{firstWork, secondWork, thirdWork}
			evalResult := mustBlob(t, reader, "evaluation result")
			operatorResponse := mustBlob(t, reader, "operator response")
			return []optionChoiceUnitV3{
				{UnitRef: "problem-v1-1", UnitIndex: 0, FrameContentRef: firstWork, SourceAliases: []string{"src-a"}, Offers: []optionChoiceOfferV3{{CandidateRef: "unit-1-member-1-candidate-1", Solution: offered(), GenerationResultRef: mustBlob(t, reader, "generation result"), SelectedValueRef: mustBlob(t, reader, "selected value"), AssignmentRef: mustBlob(t, reader, "assignment"), Authorship: "provider", EvaluationResultRefs: []store.ContentRef{evalResult}, Evaluations: []optionChoiceEvaluationV3{{EvaluatorMemberRef: "member-2", EvaluationResultRef: evalResult, SelectedValueRef: mustBlob(t, reader, "evaluation value"), Authorship: "provider", Classifications: map[string]string{"clarity": "clear"}, Rationale: "Peer evaluation."}}}}},
				{UnitRef: "problem-v1-2", UnitIndex: 1, FrameContentRef: secondWork, SourceAliases: []string{"src-b"}, Offers: []optionChoiceOfferV3{{CandidateRef: "unit-2-member-1-candidate-1", Solution: offered(), GenerationResultRef: mustBlob(t, reader, "generation result"), SelectedValueRef: mustBlob(t, reader, "selected value"), AssignmentRef: mustBlob(t, reader, "assignment"), Authorship: "operator", OperatorResponseRef: &operatorResponse, EvaluationResultRefs: []store.ContentRef{}, Evaluations: []optionChoiceEvaluationV3{}}}},
				{UnitRef: "problem-v1-3", UnitIndex: 2, FrameContentRef: thirdWork, SourceAliases: []string{"src-c"}, Offers: []optionChoiceOfferV3{{CandidateRef: "unit-3-member-1-candidate-1", Solution: offered(), GenerationResultRef: mustBlob(t, reader, "generation result"), SelectedValueRef: mustBlob(t, reader, "selected value"), AssignmentRef: mustBlob(t, reader, "assignment"), Authorship: "provider", EvaluationResultRefs: []store.ContentRef{}, Evaluations: []optionChoiceEvaluationV3{}}}},
			}
		}, func(brief optionChoiceBriefWireV3) any {
			return choiceSelectionResponse(brief, "select",
				map[string]any{"unit_ref": "problem-v1-1", "candidate_ref": "unit-1-member-1-candidate-1"},
				map[string]any{"unit_ref": "problem-v1-2", "candidate_ref": "unit-2-member-1-candidate-1"},
				map[string]any{"unit_ref": "problem-v1-3", "solution": choiceAuthoredSolution("src-c"), "preparation": "manual"})
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Outcome != "succeeded" || !result.continueAfterCue {
			t.Fatalf("accepted selection did not hand control to Continue: %+v", result)
		}
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		interaction := producer.state.Interactions["interaction-000001"]
		if interaction.Open || interaction.Answer == nil {
			t.Fatalf("answered event does not carry the accepted answer: %+v", interaction)
		}
		blobBytes, err := reader.ReadBlob(*interaction.Answer)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(blobBytes), `"tradeoffs":[]`) {
			t.Fatalf("raw submitted response lost its explicit empty arrays: %s", blobBytes)
		}
		if strings.Contains(string(blobBytes), "choice_answer_ref") {
			t.Fatalf("answer blob contains its own hash: %s", blobBytes)
		}
		var admitted struct {
			CueSchema              string                         `json:"cue_schema"`
			InteractionRef         string                         `json:"interaction_ref"`
			Response               json.RawMessage                `json:"response"`
			PresentationRef        store.ContentRef               `json:"presentation_ref"`
			OptionsFrameRef        store.ContentRef               `json:"options_frame_ref"`
			OptionsInputOutcomeRef store.ContentRef               `json:"options_input_outcome_ref"`
			GenerationWaveRef      store.ContentRef               `json:"generation_wave_ref"`
			AdmittedUnits          []deliberate.BriefOptionUnitV3 `json:"admitted_units"`
		}
		if err = json.Unmarshal(blobBytes, &admitted); err != nil {
			t.Fatal(err)
		}
		if admitted.CueSchema != "chorus-review.cue-response.v2" || admitted.InteractionRef != "interaction-000001" || admitted.PresentationRef.BlobRef == "" || admitted.OptionsFrameRef.BlobRef == "" || admitted.OptionsInputOutcomeRef.BlobRef == "" || admitted.GenerationWaveRef.BlobRef == "" {
			t.Fatalf("accepted answer lost its bound presentation/frame/outcome refs: %+v", admitted)
		}
		if !strings.Contains(string(admitted.Response), `"tradeoffs":[]`) {
			t.Fatalf("raw response lost its explicit empty array: %s", admitted.Response)
		}
		if len(admitted.AdmittedUnits) != 3 {
			t.Fatalf("normalized selections were not recorded once: %+v", admitted.AdmittedUnits)
		}
		first, second, third := admitted.AdmittedUnits[0], admitted.AdmittedUnits[1], admitted.AdmittedUnits[2]
		if first.Origin.Kind != "generated" || first.Origin.CandidateRef == nil || *first.Origin.CandidateRef != "unit-1-member-1-candidate-1" || first.Origin.Authorship == nil || *first.Origin.Authorship != "provider" || first.Origin.OperatorResponseRef != nil || len(first.Origin.Evaluations) != 1 || len(first.Origin.EvaluationResultRefs) != 1 || first.Origin.Evaluations[0].EvaluatorMemberRef != "member-2" {
			t.Fatalf("admitted provider offer provenance was not copied as offered: %+v", first)
		}
		if !reflect.DeepEqual(first.Solution, offered()) {
			t.Fatalf("offered solution was not copied as offered: %+v", first.Solution)
		}
		for i, unit := range admitted.AdmittedUnits {
			expected, err := readJSON[deliberate.ProblemOptionsInputV1](reader, workRefs[i])
			if err != nil || !reflect.DeepEqual(unit.WorkFrame, expected) {
				t.Fatalf("complete input changed at ingress for unit %d: %+v %v", i, unit.WorkFrame, err)
			}
		}
		if first.WorkFrame.Problem.ProblemRef != "problem-v1-1" || first.WorkFrame.Guidance[0].GuidanceRef != "g-1" || first.WorkFrame.Guidance[0].Text != "explore the admitted work" || first.FrameContentRef != workRefs[0] {
			t.Fatalf("whole ProblemOptionsInputV1 was not read from the presented FrameContentRef: %+v", first)
		}
		if second.Origin.Kind != "generated" || second.Origin.Authorship == nil || *second.Origin.Authorship != "operator" || second.Origin.OperatorResponseRef == nil || second.WorkFrame.Problem.ProblemRef != "problem-v1-2" || second.FrameContentRef != workRefs[1] {
			t.Fatalf("operator-supplied offer provenance was not copied: %+v", second)
		}
		if third.Origin.Kind != "authored" || third.Origin.ChoiceAnswerRef != nil || third.Origin.Preparation == nil || *third.Origin.Preparation != "manual" || third.Solution.Title != "Authored title" || third.WorkFrame.Problem.ProblemRef != "problem-v1-3" || third.FrameContentRef != workRefs[2] {
			t.Fatalf("authored selection was not normalized with its deferred answer binding: %+v", third)
		}
	})

	t.Run("invalid-looking admitted offer is copied without re-validation", func(t *testing.T) {
		// Synthetic admitted marker: a naturally reachable presentation has
		// validated offers, so this weird offered solution witnesses that
		// ingress projects admitted presentation bytes instead of re-proving
		// them against the solution validator.
		weird := deliberate.OptionSolutionV3{Title: " ", Approach: "Offered approach", ImplementationCommitments: []string{}, VerificationExpectations: []string{}, Tradeoffs: []string{}, ResidualRisks: []string{}, SourceRefs: []string{}}
		_, err, _, _, _ := admitChoice(t, func(reader *store.Store) []optionChoiceUnitV3 {
			_, work := choiceWork(t, reader, "problem-v1-1", "g-1")
			return []optionChoiceUnitV3{{UnitRef: "problem-v1-1", UnitIndex: 0, FrameContentRef: work, SourceAliases: []string{"src-a"}, Offers: []optionChoiceOfferV3{{CandidateRef: "unit-1-member-1-candidate-1", Solution: weird, GenerationResultRef: mustBlob(t, reader, "generation result"), SelectedValueRef: mustBlob(t, reader, "selected value"), AssignmentRef: mustBlob(t, reader, "assignment"), Authorship: "provider", EvaluationResultRefs: []store.ContentRef{}, Evaluations: []optionChoiceEvaluationV3{}}}}}
		}, func(brief optionChoiceBriefWireV3) any {
			return choiceSelectionResponse(brief, "select", map[string]any{"unit_ref": "problem-v1-1", "candidate_ref": "unit-1-member-1-candidate-1"})
		})
		if err != nil {
			t.Fatalf("admitted offer was re-validated instead of copied: %v", err)
		}
	})

	for _, refusal := range []struct {
		name     string
		response func(brief optionChoiceBriefWireV3) any
		message  string
	}{
		{"incomplete authored solution", func(brief optionChoiceBriefWireV3) any {
			return choiceSelectionResponse(brief, "select", map[string]any{"unit_ref": "problem-v1-1", "solution": map[string]any{"title": " ", "approach": "Authored approach", "implementation_commitments": []string{"Commit to the selected work."}, "verification_expectations": []string{"Verify the selected work."}, "tradeoffs": []any{}, "residual_risks": []any{}, "source_refs": []string{"src-c"}}})
		}, "option solution is incomplete"},
		{"foreign authored source", func(brief optionChoiceBriefWireV3) any {
			return choiceSelectionResponse(brief, "select", map[string]any{"unit_ref": "problem-v1-1", "solution": choiceAuthoredSolution("src-zz")})
		}, "foreign or repeated source"},
		{"unoffered candidate", func(brief optionChoiceBriefWireV3) any {
			return choiceSelectionResponse(brief, "select", map[string]any{"unit_ref": "problem-v1-1", "candidate_ref": "unit-1-member-1-candidate-9"})
		}, "not offered"},
		{"foreign unit identity", func(brief optionChoiceBriefWireV3) any {
			return choiceSelectionResponse(brief, "select", map[string]any{"unit_ref": "problem-v9-9", "candidate_ref": "unit-1-member-1-candidate-1"})
		}, "unit order or identity differs"},
		{"candidate carrying an authored solution", func(brief optionChoiceBriefWireV3) any {
			return choiceSelectionResponse(brief, "select", map[string]any{"unit_ref": "problem-v1-1", "candidate_ref": "unit-1-member-1-candidate-1", "solution": choiceAuthoredSolution("src-a")})
		}, "invalid Options choice"},
		{"stop carrying selections", func(brief optionChoiceBriefWireV3) any {
			return choiceSelectionResponse(brief, "stop", map[string]any{"unit_ref": "problem-v1-1", "candidate_ref": "unit-1-member-1-candidate-1"})
		}, "invalid Options choice"},
	} {
		t.Run("fresh refusal/"+refusal.name, func(t *testing.T) {
			_, err, writer, reader, runDir := admitChoice(t, func(reader *store.Store) []optionChoiceUnitV3 {
				_, work := choiceWork(t, reader, "problem-v1-1", "g-1")
				return []optionChoiceUnitV3{{UnitRef: "problem-v1-1", UnitIndex: 0, FrameContentRef: work, SourceAliases: []string{"src-a", "src-c"}, Offers: []optionChoiceOfferV3{{CandidateRef: "unit-1-member-1-candidate-1", Solution: offered(), GenerationResultRef: mustBlob(t, reader, "generation result"), SelectedValueRef: mustBlob(t, reader, "selected value"), AssignmentRef: mustBlob(t, reader, "assignment"), Authorship: "provider", EvaluationResultRefs: []store.ContentRef{}, Evaluations: []optionChoiceEvaluationV3{}}}}}
			}, refusal.response)
			if err == nil || !strings.Contains(err.Error(), refusal.message) {
				t.Fatalf("fresh %s did not reach its expected refusal: %v", refusal.name, err)
			}
			producer, readErr := runLogProducerFor(writer, reader, runDir)
			if readErr != nil || producer.state.Interactions["interaction-000001"].Answer != nil {
				t.Fatalf("rejected response was recorded as answered: %v", readErr)
			}
		})
	}

	t.Run("stop records no selected work", func(t *testing.T) {
		_, err, writer, reader, runDir := admitChoice(t, func(reader *store.Store) []optionChoiceUnitV3 {
			_, work := choiceWork(t, reader, "problem-v1-1", "g-1")
			return []optionChoiceUnitV3{{UnitRef: "problem-v1-1", UnitIndex: 0, FrameContentRef: work, SourceAliases: []string{"src-a"}, Offers: []optionChoiceOfferV3{{CandidateRef: "unit-1-member-1-candidate-1", Solution: offered(), GenerationResultRef: mustBlob(t, reader, "generation result"), SelectedValueRef: mustBlob(t, reader, "selected value"), AssignmentRef: mustBlob(t, reader, "assignment"), Authorship: "provider", EvaluationResultRefs: []store.ContentRef{}, Evaluations: []optionChoiceEvaluationV3{}}}}}
		}, func(brief optionChoiceBriefWireV3) any {
			return choiceSelectionResponse(brief, "stop")
		})
		if err != nil {
			t.Fatal(err)
		}
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		answer := producer.state.Interactions["interaction-000001"].Answer
		if answer == nil {
			t.Fatal("stop was not answered")
		}
		blobBytes, err := reader.ReadBlob(*answer)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(blobBytes), "admitted_units") {
			t.Fatalf("stop normalized unselected work: %s", blobBytes)
		}
		if !strings.Contains(string(blobBytes), `"action":"stop"`) {
			t.Fatalf("raw stop response was not preserved: %s", blobBytes)
		}
	})
}

func Test051ChoiceCompletionProjection(t *testing.T) {
	fixed := time.Unix(100, 0)
	briefShape, err := productschema.Read("implementation-brief-v4.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	outcomeShape, err := productschema.Read("option-choice-outcome-v4.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	continueChoice := func(t *testing.T, writer *store.RunWriter, reader *store.Store, runDir string) (SingResult, error) {
		t.Helper()
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		// The old context and the captured schemas are deliberately
		// unavailable: the answered event alone must reach the answer.
		return runStageComponent051(t, Service{Now: func() time.Time { return fixed }}, context.Background(), writer, reader, runDir, nil, stateFromReducedRunLogV2(producer.state), ConfigurationResolutionV8{}, choiceComponent051(false))
	}
	answerUnits := func(t *testing.T, reader *store.Store) ([]deliberate.BriefOptionUnitV3, store.ContentRef) {
		work, workRef := choiceWork(t, reader, "problem-v1-1", "g-1")
		candidate, generation, evidence, assignment, authorship := "unit-1-member-1-candidate-1", mustBlob(t, reader, "generation result"), mustBlob(t, reader, "selected value"), mustBlob(t, reader, "assignment"), "provider"
		otherWork, otherRef := choiceWork(t, reader, "problem-v1-2", "g-2")
		units := []deliberate.BriefOptionUnitV3{
			{UnitRef: "problem-v1-1", UnitIndex: 0, FrameContentRef: workRef, WorkFrame: work, Solution: deliberate.OptionSolutionV3{Title: "Offered title", Approach: "Offered approach", ImplementationCommitments: []string{"Offered commitment."}, VerificationExpectations: []string{"Offered verification."}, Tradeoffs: []string{}, ResidualRisks: []string{}, SourceRefs: []string{}}, Origin: deliberate.BriefOptionOriginV3{Kind: "generated", CandidateRef: &candidate, GenerationResultRef: &generation, SelectedValueRef: &evidence, AssignmentRef: &assignment, Authorship: &authorship}},
			{UnitRef: "problem-v1-2", UnitIndex: 1, FrameContentRef: otherRef, WorkFrame: otherWork, Solution: deliberate.OptionSolutionV3{Title: "Authored title", Approach: "Authored approach", ImplementationCommitments: []string{"Commit to the selected work."}, VerificationExpectations: []string{"Verify the selected work."}, Tradeoffs: []string{}, ResidualRisks: []string{"Retain the authored risk."}, SourceRefs: []string{}}, Origin: deliberate.BriefOptionOriginV3{Kind: "authored"}},
		}
		return units, workRef
	}
	selectResponse := func(frame store.ContentRef) string {
		encoded, err := json.Marshal(frame)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf(`{"response_schema":"chorus-review.option-choice-response.v3","options_frame_ref":%s,"action":"select"}`, encoded)
	}

	t.Run("accepted answer combines mixed work from normalized selections", func(t *testing.T) {
		writer, reader, runDir := choiceRunFixture(t, RunChosenAnswersGraphIdentityV1)
		units, _ := answerUnits(t, reader)
		chosenProblem := deliberate.CloneProblemOptionsInput(units[0].WorkFrame).Problem
		chosenProblem.ProblemRef = "chosen-problem"
		chosenSolution := units[0].Solution
		chosenSolution.SourceRefs = []string{"selected-problem"}
		portfolio := deliberate.ProblemPortfolioV1{Problems: []deliberate.ProblemV1{units[0].WorkFrame.Problem, chosenProblem, units[1].WorkFrame.Problem}}
		optionsAnswer, err := putJSON(reader, problemOptionsAcceptedAnswerV8{Action: "authorize_complete_options_input", ProblemPortfolio: &portfolio, ChosenAnswers: []deliberate.ChosenProblemAnswerV2{{Problem: chosenProblem, Solution: chosenSolution}}})
		if err != nil {
			t.Fatal(err)
		}
		frameRef, err := putJSON(reader, optionsFrameWireV2{Schema: optionsFrameV2, AcceptedAnswerRef: optionsAnswer})
		if err != nil {
			t.Fatal(err)
		}
		outcomeRef, generationRef := mustBlob(t, reader, "options input outcome"), mustBlob(t, reader, "generation wave")
		if err := ensureStageStartedRunLogV2(writer, reader, runDir, fixed, "options", "option_choice", ArtifactRef{optionsFrameV2, frameRef}, ArtifactRef{problemOptionsOutcomeV1, outcomeRef}, ArtifactRef{optionsGenerationWaveV2, generationRef}); err != nil {
			t.Fatal(err)
		}
		presented := mustBlob(t, reader, "presentation bytes that are not a Brief")
		answerRef, err := reader.PutBlob(choiceAnswerBlob(t, selectResponse(frameRef), presented, frameRef, outcomeRef, generationRef, nil, units))
		if err != nil {
			t.Fatal(err)
		}
		choiceRequestInteraction(t, writer, reader, runDir, fixed, presented)
		if err := emitAnsweredInteractionRunLogV2(writer, reader, runDir, fixed, "options", "option_choice", "interaction-000001", "select", answerRef); err != nil {
			t.Fatal(err)
		}
		if _, err := continueChoice(t, writer, reader, runDir); err != nil {
			t.Fatal(err)
		}
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		step := producer.state.Steps["option_choice"]
		if step.Status != "closed" || step.Outcome != "completed" || len(step.Outputs) != 2 || step.Outputs[0].ArtifactType != deliberate.ImplementationBriefV4 || step.Outputs[1].ArtifactType != optionChoiceOutcomeV4 {
			t.Fatalf("accepted selection did not publish exactly its Brief and outcome: %+v", step)
		}
		if len(step.Inputs) != 4 || step.Inputs[3] != (ArtifactRef{"chorus-review.cue-response.v2", answerRef}) {
			t.Fatalf("accepted answer root was not recorded once: %+v", step.Inputs)
		}
		briefBytes, err := reader.ReadBlob(step.Outputs[0].Content)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = responsecontract.Validate(briefShape, briefBytes); err != nil {
			t.Fatalf("projected Brief is not schema valid: %v", err)
		}
		brief, err := readJSON[deliberate.ImplementationBriefV4Wire](reader, step.Outputs[0].Content)
		if err != nil {
			t.Fatal(err)
		}
		if brief.Schema != deliberate.ImplementationBriefV4 || brief.RunID != "r" || brief.OptionsFrameRef != frameRef || brief.OptionsInputOutcomeRef != outcomeRef || brief.ChoicePresentationRef == nil || *brief.ChoicePresentationRef != presented || brief.ChoiceAnswerRef == nil || *brief.ChoiceAnswerRef != answerRef {
			t.Fatalf("projected Brief lost its admitted bindings: %+v", brief)
		}
		if len(brief.Units) != 3 || brief.Units[2].Origin.ChoiceAnswerRef == nil || *brief.Units[2].Origin.ChoiceAnswerRef != answerRef {
			t.Fatalf("authored ChoiceAnswerRef was not bound to the now-known answer ref: %+v", brief.Units)
		}
		settled := brief.Units[1]
		if settled.UnitIndex != 1 || settled.UnitRef != chosenProblem.ProblemRef || settled.FrameContentRef != nil || settled.Origin.Kind != "chosen" || settled.Origin.OptionsInputAnswerRef == nil || *settled.Origin.OptionsInputAnswerRef != optionsAnswer || !reflect.DeepEqual(settled.WorkFrame.Problem, chosenProblem) {
			t.Fatalf("mixed brief lost early settlement identity or provenance: %+v", settled)
		}
		if brief.Units[0].Origin.CandidateRef == nil || *brief.Units[0].Origin.CandidateRef != "unit-1-member-1-candidate-1" || brief.Units[2].UnitIndex != 2 || brief.Units[2].FrameContentRef == nil || *brief.Units[2].FrameContentRef != units[1].FrameContentRef || !reflect.DeepEqual(brief.Units[0].WorkFrame, units[0].WorkFrame) || !reflect.DeepEqual(brief.Units[2].WorkFrame, units[1].WorkFrame) {
			t.Fatalf("normalized open selections were not projected: %+v", brief.Units)
		}
		if len(brief.Obligations) != 6 || len(brief.Risks) != 1 {
			t.Fatalf("Brief effects were not derived from the admitted solutions: %+v", brief)
		}
		outcomeBytes, err := reader.ReadBlob(step.Outputs[1].Content)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = responsecontract.Validate(outcomeShape, outcomeBytes); err != nil {
			t.Fatalf("published choice outcome is not schema valid: %v", err)
		}
		outcome, err := readJSON[interactionOutcomeV2](reader, step.Outputs[1].Content)
		if err != nil || outcome.Action != "select" || outcome.Result != "selected" || outcome.AnswerRef != answerRef || len(outcome.ResultRefs) != 1 || outcome.ResultRefs[0] != step.Outputs[0] {
			t.Fatalf("published outcome differs from the accepted selection: %+v %v", outcome, err)
		}
		applyStartComponent051(t, Service{Now: func() time.Time { return fixed }}, writer, reader, runDir, implementationReportOperationDescription())
		report := producer.state.Steps["implementation_report"]
		if report.Status != "open" || len(report.Inputs) != 1 || report.Inputs[0] != step.Outputs[0] {
			t.Fatalf("report successor lost its exact selected brief: %+v", report)
		}
		ref, err := selectedImplementationBriefRefV8(producer.state)
		if err != nil || ref != step.Outputs[0] {
			t.Fatalf("report reader cannot read the published Brief without old context or schemas: %+v %v", ref, err)
		}
	})

	t.Run("existing publications win and repeated completion appends nothing", func(t *testing.T) {
		writer, reader, runDir := choiceRunFixture(t)
		frameRef, outcomeRef, generationRef := mustBlob(t, reader, "selected frame"), mustBlob(t, reader, "options input outcome"), mustBlob(t, reader, "generation wave")
		// Synthetic admitted prefix differs from the bound answer. It is not
		// a naturally produced state, and completion must leave it alone.
		prefixMarker := mustBlob(t, reader, "synthetic recorded frame input")
		if err := ensureStageStartedRunLogV2(writer, reader, runDir, fixed, "options", "option_choice", ArtifactRef{optionsFrameV2, prefixMarker}, ArtifactRef{problemOptionsOutcomeV1, outcomeRef}, ArtifactRef{optionsGenerationWaveV2, generationRef}); err != nil {
			t.Fatal(err)
		}
		units, _ := answerUnits(t, reader)
		presented := mustBlob(t, reader, "presentation bytes that are not a Brief")
		answerRef, err := reader.PutBlob(choiceAnswerBlob(t, selectResponse(frameRef), presented, frameRef, outcomeRef, generationRef, nil, units))
		if err != nil {
			t.Fatal(err)
		}
		// Once published, the Brief needs neither normalized source units nor
		// a repeated schema check. These omissions/markers are synthetic.
		answerRef, err = reader.PutBlob(choiceAnswerBlob(t, selectResponse(frameRef), presented, frameRef, outcomeRef, generationRef, nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		published := deliberate.BuildImplementationBriefV3("r", frameRef, outcomeRef, presented, answerRef, []deliberate.BriefOptionUnitV3{units[1]})
		published.Units[0].Solution.Title = "Published title"
		published.Schema = "synthetic-admitted-schema-marker"
		publishedBriefRef, err := putJSON(reader, published)
		if err != nil {
			t.Fatal(err)
		}
		publishedOutcomeRef, err := putJSON(reader, interactionOutcomeV2{Schema: optionChoiceOutcomeV3, InteractionRef: "interaction-000001", AnswerRef: answerRef, Action: "select", ResultRefs: []ArtifactRef{{deliberate.ImplementationBriefV3, publishedBriefRef}}, Result: "selected"})
		if err != nil {
			t.Fatal(err)
		}
		if err = emitAddedStepOutputsRunLogV2(writer, reader, runDir, fixed, "options", "option_choice", 0, []ArtifactRef{{deliberate.ImplementationBriefV3, publishedBriefRef}, {optionChoiceOutcomeV3, publishedOutcomeRef}}); err != nil {
			t.Fatal(err)
		}
		choiceRequestInteraction(t, writer, reader, runDir, fixed, presented)
		if err = emitAnsweredInteractionRunLogV2(writer, reader, runDir, fixed, "options", "option_choice", "interaction-000001", "select", answerRef); err != nil {
			t.Fatal(err)
		}
		if _, err := continueChoice(t, writer, reader, runDir); err != nil {
			t.Fatal(err)
		}
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		step := producer.state.Steps["option_choice"]
		if step.Status != "closed" || step.Outcome != "completed" || len(step.Outputs) != 2 || step.Outputs[0].Content != publishedBriefRef || step.Outputs[1].Content != publishedOutcomeRef {
			t.Fatalf("existing published refs were recomputed or dropped: %+v", step)
		}
		sequence := producer.state.LastSequence
		if _, err = continueChoice(t, writer, reader, runDir); err != nil {
			t.Fatal(err)
		}
		producer, err = runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		if producer.state.LastSequence != sequence {
			t.Fatalf("repeated completion appended another effect: %d", producer.state.LastSequence)
		}
		if _, err := selectedImplementationBriefRefV8(producer.state); !errors.Is(err, errUnsupportedLegacyBrief) {
			t.Fatalf("legacy Brief was selected as executable report input: %v", err)
		}
	})

	t.Run("missing normalized selections fail honestly", func(t *testing.T) {
		writer, reader, runDir := choiceRunFixture(t)
		frameRef, outcomeRef, generationRef := mustBlob(t, reader, "selected frame"), mustBlob(t, reader, "options input outcome"), mustBlob(t, reader, "generation wave")
		if err := ensureStageStartedRunLogV2(writer, reader, runDir, fixed, "options", "option_choice", ArtifactRef{optionsFrameV2, frameRef}, ArtifactRef{problemOptionsOutcomeV1, outcomeRef}, ArtifactRef{optionsGenerationWaveV2, generationRef}); err != nil {
			t.Fatal(err)
		}
		presented := mustBlob(t, reader, "presentation bytes that are not a Brief")
		answerRef, err := reader.PutBlob(choiceAnswerBlob(t, selectResponse(frameRef), presented, frameRef, outcomeRef, generationRef, nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		choiceRequestInteraction(t, writer, reader, runDir, fixed, presented)
		if err = emitAnsweredInteractionRunLogV2(writer, reader, runDir, fixed, "options", "option_choice", "interaction-000001", "select", answerRef); err != nil {
			t.Fatal(err)
		}
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		sequence := producer.state.LastSequence
		if _, err := continueChoice(t, writer, reader, runDir); err == nil || !strings.Contains(err.Error(), "normalized") {
			t.Fatalf("missing admitted selections were silently repaired: %v", err)
		}
		producer, err = runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		step := producer.state.Steps["option_choice"]
		if step.Status != "open" || len(step.Outputs) != 0 || producer.state.LastSequence != sequence {
			t.Fatalf("failed completion published side effects: %+v", step)
		}
	})

	t.Run("unreadable answer blob fails honestly", func(t *testing.T) {
		writer, reader, runDir := choiceRunFixture(t)
		frameRef, outcomeRef, generationRef := mustBlob(t, reader, "selected frame"), mustBlob(t, reader, "options input outcome"), mustBlob(t, reader, "generation wave")
		if err := ensureStageStartedRunLogV2(writer, reader, runDir, fixed, "options", "option_choice", ArtifactRef{optionsFrameV2, frameRef}, ArtifactRef{problemOptionsOutcomeV1, outcomeRef}, ArtifactRef{optionsGenerationWaveV2, generationRef}); err != nil {
			t.Fatal(err)
		}
		presented := mustBlob(t, reader, "presentation bytes that are not a Brief")
		answerRef, err := reader.PutBlob(choiceAnswerBlob(t, selectResponse(frameRef), presented, frameRef, outcomeRef, generationRef, nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		choiceRequestInteraction(t, writer, reader, runDir, fixed, presented)
		if err := emitAnsweredInteractionRunLogV2(writer, reader, runDir, fixed, "options", "option_choice", "interaction-000001", "select", answerRef); err != nil {
			t.Fatal(err)
		}
		// Storage loss occurs after the answered event. New-entry wire admission
		// correctly refuses a reference that is already missing before append.
		path, err := reader.BlobPath(answerRef)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if _, err := runStageComponent051(t, Service{Now: func() time.Time { return fixed }}, context.Background(), writer, reader, runDir, nil, State{}, ConfigurationResolutionV8{}, choiceComponent051(false)); err == nil {
			t.Fatal("unreadable answer blob was silently accepted")
		}
	})

	t.Run("stop closes the run without selected work and without terminal validation", func(t *testing.T) {
		writer, reader, runDir := choiceRunFixture(t)
		frameRef, outcomeRef, generationRef := mustBlob(t, reader, "selected frame"), mustBlob(t, reader, "options input outcome"), mustBlob(t, reader, "generation wave")
		if err := ensureStageStartedRunLogV2(writer, reader, runDir, fixed, "options", "option_choice", ArtifactRef{optionsFrameV2, frameRef}, ArtifactRef{problemOptionsOutcomeV1, outcomeRef}, ArtifactRef{optionsGenerationWaveV2, generationRef}); err != nil {
			t.Fatal(err)
		}
		presented := mustBlob(t, reader, "presentation bytes that are not a Brief")
		frameJSON, err := json.Marshal(frameRef)
		if err != nil {
			t.Fatal(err)
		}
		response := fmt.Sprintf(`{"response_schema":"chorus-review.option-choice-response.v3","options_frame_ref":%s,"action":"stop"}`, frameJSON)
		answerRef, err := reader.PutBlob(choiceAnswerBlob(t, response, presented, frameRef, outcomeRef, generationRef, nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		choiceRequestInteraction(t, writer, reader, runDir, fixed, presented)
		if err = emitAnsweredInteractionRunLogV2(writer, reader, runDir, fixed, "options", "option_choice", "interaction-000001", "stop", answerRef); err != nil {
			t.Fatal(err)
		}
		if _, err := continueChoice(t, writer, reader, runDir); err != nil {
			t.Fatal(err)
		}
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		step := producer.state.Steps["option_choice"]
		if step.Status != "closed" || step.Outcome != "stopped" || len(step.Outputs) != 1 || step.Outputs[0].ArtifactType != optionChoiceOutcomeV3 {
			t.Fatalf("stop published selected work or lost its outcome: %+v", step)
		}
		outcomeBytes, err := reader.ReadBlob(step.Outputs[0].Content)
		if err != nil {
			t.Fatal(err)
		}
		legacyOutcome, err := productschema.Read("option-choice-outcome-v3.schema.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = responsecontract.Validate(legacyOutcome, outcomeBytes); err != nil {
			t.Fatalf("legacy stop outcome is not schema valid: %v", err)
		}
		outcome, err := readJSON[interactionOutcomeV2](reader, step.Outputs[0].Content)
		if err != nil || outcome.Result != "stopped" || len(outcome.ResultRefs) != 0 {
			t.Fatalf("stop outcome differs from a distinct final cancellation: %+v %v", outcome, err)
		}
		if _, err := runStageComponent051(t, Service{Now: func() time.Time { return fixed }}, context.Background(), writer, reader, runDir, nil, State{}, ConfigurationResolutionV8{}, terminalComponent051("option-choice-stop", "options", "option_choice")); err != nil {
			t.Fatal(err)
		}
		if producer.state.Status != "terminal" || producer.state.Terminal == nil {
			t.Fatalf("stop did not close the run: status=%s", producer.state.Status)
		}
		terminal, err := readJSON[terminaldomain.TerminalResponse](reader, producer.state.Terminal.Content)
		if err != nil || terminal.Disposition != "cancelled" || len(terminal.EvidenceRefs) != 1 || terminal.EvidenceRefs[0].ArtifactType != optionChoiceOutcomeV3 {
			t.Fatalf("terminal response lost its cancelled choice evidence: %+v %v", terminal, err)
		}
		if _, exists := producer.state.Steps["implementation_report"]; exists {
			t.Fatal("stop published an implementation report step")
		}
		// The report consumer keeps its completed-choice prerequisite: a
		// stopped choice never yields a selected Brief.
		if _, err = selectedImplementationBriefRefV8(producer.state); err == nil {
			t.Fatal("stopped choice yielded a selected Brief")
		}
	})

	t.Run("torn choice start reopens and appends the published wave roots", func(t *testing.T) {
		writer, reader, runDir := choiceRunFixture(t)
		frameRef, outcomeRef := mustBlob(t, reader, "selected frame"), mustBlob(t, reader, "options input outcome")
		generationRef, err := putJSON(reader, optionsGenerationWaveWireV2{Schema: optionsGenerationWaveV2, OptionsFrameRef: frameRef, OptionsInputOutcomeRef: outcomeRef, Status: "completed"})
		if err != nil {
			t.Fatal(err)
		}
		evalRef := mustBlob(t, reader, "evaluation wave")
		for _, wave := range []struct {
			step, kind string
			ref        store.ContentRef
		}{
			{"options_generate", optionsGenerationWaveV2, generationRef},
			{"options_evaluate", optionsEvaluationWaveV2, evalRef},
		} {
			if err := ensureStageStartedRunLogV2(writer, reader, runDir, fixed, "options", wave.step); err != nil {
				t.Fatal(err)
			}
			if err := emitAddedStepOutputsRunLogV2(writer, reader, runDir, fixed, "options", wave.step, 0, []ArtifactRef{{wave.kind, wave.ref}}); err != nil {
				t.Fatal(err)
			}
			if err := appendAdmittedRunLogV2(writer, reader, runDir, fixed, "stage_finished", stringPtr("options"), &wave.step, []store.ContentRef{wave.ref}, map[string]string{"stage": "options", "step": wave.step, "outcome": "completed"}); err != nil {
				t.Fatal(err)
			}
		}
		if err := appendAdmittedRunLogV2(writer, reader, runDir, fixed, "stage_started", stringPtr("options"), stringPtr("option_choice"), []store.ContentRef{}, map[string]any{"stage": "options", "step": "option_choice", "initial_input_count": 4}); err != nil {
			t.Fatal(err)
		}
		// A synthetic admitted prefix marker isolates projection from reproof.
		prefixMarker := mustBlob(t, reader, "synthetic choice prefix")
		if err := appendAdmittedRunLogV2(writer, reader, runDir, fixed, "step_inputs_recorded", stringPtr("options"), stringPtr("option_choice"), []store.ContentRef{prefixMarker}, map[string]any{"step": "option_choice", "first_index": 0, "inputs": []ArtifactRef{{optionsFrameV2, prefixMarker}}}); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		writer, err = store.OpenRunWriter(runDir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = writer.Close() })
		if _, err = runLogProducerFor(writer, reader, runDir); err != nil {
			t.Fatalf("torn choice start was refused at reopen: %v", err)
		}
		// Only repair is witnessed. The fixture deliberately lacks the later
		// presentation context and must still report that missing data.
		if _, err = runStageComponent051(t, Service{Now: func() time.Time { return fixed }}, context.Background(), writer, reader, runDir, nil, State{}, ConfigurationResolutionV8{}, choiceComponent051(true)); err == nil {
			t.Fatal("missing later presentation context was silently accepted")
		}
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		expected := []ArtifactRef{{optionsFrameV2, prefixMarker}, {problemOptionsOutcomeV1, outcomeRef}, {optionsGenerationWaveV2, generationRef}, {optionsEvaluationWaveV2, evalRef}}
		if !slices.Equal(producer.state.Steps["option_choice"].Inputs, expected) {
			t.Fatalf("torn start did not append the published root suffix: %+v", producer.state.Steps["option_choice"].Inputs)
		}
	})

	t.Run("torn report start is repaired from the published brief", func(t *testing.T) {
		writer, reader, runDir := choiceRunFixture(t, RunChosenAnswersGraphIdentityV1)
		frameRef, outcomeRef, generationRef := mustBlob(t, reader, "selected frame"), mustBlob(t, reader, "options input outcome"), mustBlob(t, reader, "generation wave")
		if err := ensureStageStartedRunLogV2(writer, reader, runDir, fixed, "options", "option_choice", ArtifactRef{optionsFrameV2, frameRef}, ArtifactRef{problemOptionsOutcomeV1, outcomeRef}, ArtifactRef{optionsGenerationWaveV2, generationRef}); err != nil {
			t.Fatal(err)
		}
		units, _ := answerUnits(t, reader)
		presented := mustBlob(t, reader, "presentation bytes that are not a Brief")
		answerRef, err := reader.PutBlob(choiceAnswerBlob(t, selectResponse(frameRef), presented, frameRef, outcomeRef, generationRef, nil, units))
		if err != nil {
			t.Fatal(err)
		}
		selected := units[0]
		published := deliberate.BuildImplementationBriefV4("r", frameRef, outcomeRef, &presented, &answerRef, []deliberate.BriefOptionUnitV4{{UnitRef: selected.UnitRef, FrameContentRef: &selected.FrameContentRef, WorkFrame: selected.WorkFrame, Solution: selected.Solution, Origin: deliberate.BriefOptionOriginV4{BriefOptionOriginV3: selected.Origin}}})
		publishedBriefRef, err := putJSON(reader, published)
		if err != nil {
			t.Fatal(err)
		}
		publishedOutcomeRef, err := putJSON(reader, interactionOutcomeV2{Schema: optionChoiceOutcomeV4, InteractionRef: "interaction-000001", AnswerRef: answerRef, Action: "select", ResultRefs: []ArtifactRef{{deliberate.ImplementationBriefV4, publishedBriefRef}}, Result: "selected"})
		if err != nil {
			t.Fatal(err)
		}
		if err = emitAddedStepOutputsRunLogV2(writer, reader, runDir, fixed, "options", "option_choice", 0, []ArtifactRef{{deliberate.ImplementationBriefV4, publishedBriefRef}, {optionChoiceOutcomeV4, publishedOutcomeRef}}); err != nil {
			t.Fatal(err)
		}
		choiceRequestInteraction(t, writer, reader, runDir, fixed, presented)
		if err = emitAnsweredInteractionRunLogV2(writer, reader, runDir, fixed, "options", "option_choice", "interaction-000001", "select", answerRef); err != nil {
			t.Fatal(err)
		}
		if err = emitAddedStepInputsRunLogV2(writer, reader, runDir, fixed, "options", "option_choice", 3, []ArtifactRef{{"chorus-review.cue-response.v2", answerRef}}); err != nil {
			t.Fatal(err)
		}
		if err = appendAdmittedRunLogV2(writer, reader, runDir, fixed, "stage_finished", stringPtr("options"), stringPtr("option_choice"), []store.ContentRef{publishedOutcomeRef}, map[string]string{"stage": "options", "step": "option_choice", "outcome": "completed"}); err != nil {
			t.Fatal(err)
		}
		if err = appendAdmittedRunLogV2(writer, reader, runDir, fixed, "stage_started", stringPtr("implementation"), stringPtr("implementation_report"), []store.ContentRef{}, map[string]any{"stage": "implementation", "step": "implementation_report", "initial_input_count": 1}); err != nil {
			t.Fatal(err)
		}
		if err = writer.Close(); err != nil {
			t.Fatal(err)
		}
		writer, err = store.OpenRunWriter(runDir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = writer.Close() })
		if _, err = runLogProducerFor(writer, reader, runDir); err != nil {
			t.Fatalf("torn report start was refused at reopen: %v", err)
		}
		if _, err = continueChoice(t, writer, reader, runDir); err != nil {
			t.Fatal(err)
		}
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		applyStartComponent051(t, Service{Now: func() time.Time { return fixed }}, writer, reader, runDir, implementationReportOperationDescription())
		report := producer.state.Steps["implementation_report"]
		if len(report.Inputs) != 1 || report.Inputs[0] != (ArtifactRef{deliberate.ImplementationBriefV4, publishedBriefRef}) {
			t.Fatalf("torn report start was not repaired from the published brief: %+v", report)
		}
	})
}
