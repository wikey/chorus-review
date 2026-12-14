package run

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func submitMixedChosenFixture(t *testing.T, root, installed, path string, state State, presented problemOptionsInputBriefWireV1, body map[string]any, all []deliberate.ProblemOptionsInputV1) []deliberate.ProblemOptionsInputV1 {
	t.Helper()
	if len(all) != 5 || presented.ChosenAnswers == nil || presented.ChosenAnswers.SettledProblem == "" || presented.ChosenAnswers.AllBound == "" || body["response_schema"] != deliberate.ProblemOptionsInputResponseV2Schema {
		t.Fatalf("mixed journey requires a captured v2 notice and five Problems: %+v", presented.ChosenAnswers)
	}
	reader := mustReader(t, path)
	shape, err := reader.ReadBlob(presented.ResponseSchema)
	want, stockErr := productschema.Read("problem-options-input-response-v2.schema.json")
	if err != nil || stockErr != nil || !bytes.Equal(shape, want) {
		t.Fatalf("mixed cue did not capture the exact response schema: %v %v", err, stockErr)
	}
	// B and D remain open. Settle E, C, then A in the submission; refine C
	// with the same ref so the stale definition differs in exactly one field.
	open := []deliberate.ProblemOptionsInputV1{all[1], all[3]}
	chosen := []deliberate.ChosenProblemAnswerV2{}
	for _, i := range []int{4, 2, 0} {
		chosen = append(chosen, deliberate.ChosenProblemAnswerV2{Problem: all[i].Problem, Solution: deliberate.OptionSolutionV3{Title: "EARLY-ONLY-SOLUTION-" + all[i].Problem.ProblemRef, Approach: "Apply the already selected revision.", ImplementationCommitments: []string{"Implement the revision."}, VerificationExpectations: []string{"Verify the revision against the retained oracle."}, Tradeoffs: []string{}, ResidualRisks: []string{"Retain review of the accepted limitation."}, SourceRefs: []string{"selected-problem", "original-counsel-1"}}})
	}
	body["problem_patches"] = []deliberate.ProblemPatch{{ProblemRef: all[2].Problem.ProblemRef, Outcome: stringPtr("C has a revised outcome at Options admission.")}}
	body["inputs"], body["chosen_answers"] = open, chosen

	refuse := func(name string, invalid map[string]any) {
		t.Helper()
		before := managedBytes(t, path)
		file := writeStructuredCue(t, root, "invalid-chosen-"+name+".yaml", state.PendingInteraction.InteractionRef, invalid)
		if _, err := parallelFixtureCLI(t.Context(), installed, "cue", path, "--answer", file); err == nil || !equalBytes(before, managedBytes(t, path)) {
			t.Fatalf("%s was accepted or retained managed bytes: %v", name, err)
		}
	}
	refuse("stale", body)
	chosen[1].Problem.Outcome = "C has a revised outcome at Options admission."
	stop := map[string]any{"response_schema": deliberate.ProblemOptionsInputResponseV2Schema, "action": "stop", "framing_output_ref": presented.FramingOutputRef, "chosen_answers": []any{}}
	refuse("stop-empty", stop)
	alias := chosen[0].Solution.SourceRefs
	chosen[0].Solution.SourceRefs = []string{"not-in-captured-namespace"}
	refuse("foreign-source", body)
	chosen[0].Solution.SourceRefs = alias
	return open
}

func TestChosenAnswersMixedOptionsJourney(t *testing.T) {
	for _, cross := range []bool{false, true} {
		name := "aria-shape"
		if cross {
			name = "contrasto-shape"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("CHORUS_FIXTURE_PRODUCTION_SHAPE", "chosen-answers")
			members := 1
			if cross {
				members = 2
				t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
			}
			t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", "2")
			testCompositionChorusOptionsInputWithInputs(t, true, chorusOptionsFixtureInputs051{mixedChosen: true}, func(t *testing.T, root, installed, path string, _ store.ContentRef) {
				assertMixedChosenJourney(t, root, installed, path, members)
			})
		})
	}
}

func assertMixedChosenJourney(t *testing.T, root, installed, path string, members int) {
	t.Helper()
	continueRun := func() State {
		t.Helper()
		for n := 0; n < 3; n++ {
			s := readRunState(t, path)
			if s.PendingInteraction != nil {
				return s
			}
			if wire, err := parallelFixtureCLI(t.Context(), installed, "sing", "--run", path); err != nil {
				t.Fatalf("selected graph continuation: %s %v", wire, err)
			}
		}
		t.Fatal("selected graph did not reach its next interaction")
		return State{}
	}
	before := continueRun()
	reader := mustReader(t, path)
	open := []string{"selected-problem-2", "selected-problem-4"}
	settled := []string{"selected-problem-1", "selected-problem-3", "selected-problem-5"}
	frameRef, ok := publishedStepOutput(stepByRef(&before, "options_input"), optionsFrameV2)
	if !ok {
		t.Fatal("missing compact Options frame")
	}
	frame, err := readJSON[optionsFrameWireV2](reader, frameRef)
	if err != nil || len(frame.Units) != 2 || frame.Units[0].UnitRef != open[0] || frame.Units[1].UnitRef != open[1] {
		t.Fatalf("bad compact frame: %+v %v", frame, err)
	}
	answer, err := readJSON[problemOptionsAcceptedAnswerV8](reader, frame.AcceptedAnswerRef)
	if err != nil || answer.Action != "authorize_selected_refinement" || len(answer.Inputs) != 2 || len(answer.ChosenAnswers) != 3 {
		t.Fatalf("bad recorded normalization: %+v %v", answer, err)
	}
	var submitted deliberate.ProblemOptionsInputResponseV2
	if err := json.Unmarshal(answer.Response, &submitted); err != nil || len(submitted.ChosenAnswers) != 3 || submitted.ChosenAnswers[0].Problem.ProblemRef != settled[2] || answer.ChosenAnswers[0].Problem.ProblemRef != settled[0] || answer.ChosenAnswers[1].Problem.Outcome != submitted.ChosenAnswers[1].Problem.Outcome {
		t.Fatalf("submitted evidence and normalized order differ from their contracts: %v", err)
	}
	checkWave := func(state State, family string) []store.ContentRef {
		t.Helper()
		step := stepByRef(&state, family)
		if step == nil || step.Status != "completed" {
			t.Fatalf("missing completed %s", family)
		}
		var plan ParallelCallPlanV1
		var requests []store.ContentRef
		for _, input := range step.Inputs {
			switch input.ArtifactType {
			case ParallelCallPlanArtifactV1:
				plan, err = readJSON[ParallelCallPlanV1](reader, input.Content)
				if err != nil {
					t.Fatal(err)
				}
			case request.ExecutorRequestSchemaV8:
				requests = append(requests, input.Content)
			}
		}
		want := len(open) * members
		if len(requests) != want || plan.ConfiguredMaxParallelCalls != 2 || len(plan.Batches) != want/2 {
			t.Fatalf("%s wrong request roster or batching: %d %+v", family, len(requests), plan)
		}
		attemptRefs := map[store.ContentRef]store.ContentRef{}
		for _, assignment := range state.AssignmentExecution.Assignments {
			owner, err := readJSON[AssignmentV1](reader, assignment.AssignmentArtifactRef)
			if err != nil {
				t.Fatal(err)
			}
			if owner.StepRef != family {
				continue
			}
			if assignment.Status != "selected" || len(assignment.AttemptRefs) != 1 {
				t.Fatalf("unexpected %s assignment attempts: %+v", family, assignment)
			}
			attempt, err := readJSON[inferenceAttemptWire](reader, assignment.AttemptRefs[0])
			if err != nil {
				t.Fatal(err)
			}
			attemptRefs[assignment.AssignmentArtifactRef] = attempt.RequestRef
		}
		if len(attemptRefs) != want {
			t.Fatalf("%s has %d actual assignments, want %d", family, len(attemptRefs), want)
		}
		for index, batch := range plan.Batches {
			if batch.BatchIndex != index+1 || len(batch.Calls) != 2 {
				t.Fatalf("%s has a noncontiguous or unfilled batch: %+v", family, batch)
			}
			for slot, call := range batch.Calls {
				pos := index*2 + slot
				if call.CallPosition != pos+1 || call.BatchPosition != slot+1 || attemptRefs[call.AssignmentRef] != requests[pos] {
					t.Fatalf("%s request does not belong to the expected call and batch slot: %+v", family, call)
				}
				raw, err := reader.ReadBlob(requests[pos])
				if err != nil {
					t.Fatal(err)
				}
				envelope, err := request.DecodeCapturedExecutorRequestV8(raw)
				roles := []string{"systems_architect", "product_manager"}
				if err != nil || envelope.AssignmentRef != call.AssignmentRef || envelope.RoleID != roles[pos%members] {
					t.Fatalf("%s unreadable or foreign captured request: %v", family, err)
				}
				for _, absent := range settled {
					if bytes.Contains(envelope.RenderedRequest, []byte(absent)) || bytes.Contains(envelope.RenderedRequest, []byte("EARLY-ONLY-SOLUTION")) {
						t.Fatalf("%s exposed chosen work in model payload", family)
					}
				}
				found := 0
				for _, part := range envelope.RequestSuffixParts {
					if !strings.HasPrefix(part.PartRef, "options-task:") {
						continue
					}
					found++
					var task request.OptionsEvaluationInputV8 // shared unit/content shape, plus optional evaluation peers
					if err := json.Unmarshal(part.Content, &task); err != nil || task.UnitRef != open[pos/members] || task.Content.Problem.ProblemRef != task.UnitRef {
						t.Fatalf("%s received the wrong open Problem: %s %v", family, part.Content, err)
					}
					if family == "options_evaluate" && len(task.PeerCandidates) == 0 {
						t.Fatal("evaluation received no same-Problem peer candidates")
					}
					for _, peer := range task.PeerCandidates {
						if peer.UnitRef != task.UnitRef || !strings.HasPrefix(peer.CandidateRef, fmt.Sprintf("unit-%d-", pos/members+1)) {
							t.Fatalf("evaluation crossed open Problem boundaries: %+v", peer)
						}
					}
				}
				if found != 1 {
					t.Fatalf("%s lacks one actual model-facing task", family)
				}
			}
		}
		return requests
	}
	checkWave(before, "options_generate")
	cutOptionsLogAfterAcceptedAnswer(t, path)
	reopened := continueRun()
	if ref, _ := publishedStepOutput(stepByRef(&reopened, "options_input"), optionsFrameV2); ref != frameRef {
		t.Fatal("reopening accepted input changed its compact frame")
	}
	// The accepted-answer cut preceded request creation, so the rebuilt
	// request IDs need not match that discarded suffix. The wave cut below
	// is after publication and must retain the newly captured exact refs.
	generation := checkWave(reopened, "options_generate")
	cutOptionsLogAtWave(t, path, "options_generate")
	state := continueRun()
	if got := checkWave(state, "options_generate"); !reflect.DeepEqual(got, generation) {
		t.Fatalf("generation did not retain captured requests: %v -> %v", generation, got)
	}
	if members == 2 {
		evaluation := checkWave(state, "options_evaluate")
		cutOptionsLogAtWave(t, path, "options_evaluate")
		state = continueRun()
		if got := checkWave(state, "options_evaluate"); !reflect.DeepEqual(got, evaluation) {
			t.Fatalf("evaluation did not retain captured requests: %v -> %v", evaluation, got)
		}
	} else if stepByRef(&state, "options_evaluate") != nil {
		t.Fatal("generated-only Options prepared evaluation")
	}
	choice, err := readJSON[optionChoiceBriefWireV3](reader, state.PendingInteraction.Brief)
	if err != nil || len(choice.Units) != 2 || choice.Units[0].UnitRef != open[0] || choice.Units[1].UnitRef != open[1] {
		t.Fatalf("choice did not present exactly B and D: %+v %v", choice, err)
	}
	selection := choiceSelectionResponse(choice, "select", map[string]any{"unit_ref": open[0], "candidate_ref": choice.Units[0].Offers[0].CandidateRef}, map[string]any{"unit_ref": open[1], "solution": choiceAuthoredSolution("selected-problem")})
	file := writeStructuredCue(t, root, "select-mixed-options.yaml", choice.InteractionRef, selection)
	if wire, err := parallelFixtureCLI(t.Context(), installed, "cue", path, "--answer", file); err != nil {
		t.Fatalf("mixed choice could not publish: %s %v", wire, err)
	}
	state = continueRun()
	report, err := readJSON[implementationReportBriefWireV2](reader, state.PendingInteraction.Brief)
	if err != nil || report.Family != "implementation_report" {
		t.Fatalf("missing mixed report interaction: %+v %v", report, err)
	}
	published := stepByRef(&state, "option_choice").Outputs
	if len(published) != 2 || published[0] != (ArtifactRef{deliberate.ImplementationBriefV4, report.ImplementationBriefRef}) || published[1].ArtifactType != optionChoiceOutcomeV4 {
		t.Fatalf("report is not bound to the exact mixed Choice outputs: %+v", published)
	}
	brief, err := readJSON[deliberate.ImplementationBriefV4Wire](reader, report.ImplementationBriefRef)
	if err != nil || brief.OptionsFrameRef != frameRef || brief.ChoiceAnswerRef == nil || brief.ChoicePresentationRef == nil || len(brief.Units) != 5 || len(report.Obligations) != 10 || !reflect.DeepEqual(report.Obligations, brief.Obligations) || !reflect.DeepEqual(report.Risks, brief.Risks) {
		t.Fatalf("mixed brief and report differ: %+v %v", brief, err)
	}
	for i, unit := range brief.Units {
		if unit.UnitIndex != i || unit.UnitRef != fmt.Sprintf("selected-problem-%d", i+1) {
			t.Fatalf("wrong final portfolio order: %+v", brief.Units)
		}
		if i%2 == 0 {
			if unit.Origin.Kind != "chosen" || unit.Origin.OptionsInputAnswerRef == nil || *unit.Origin.OptionsInputAnswerRef != frame.AcceptedAnswerRef || unit.FrameContentRef != nil || !reflect.DeepEqual(unit.Solution, answer.ChosenAnswers[i/2].Solution) {
				t.Fatalf("mixed brief lost accepted chosen provenance: %+v", unit)
			}
		} else if unit.FrameContentRef == nil || *unit.FrameContentRef != frame.Units[i/2].ContentRef || unit.Origin.Kind != []string{"generated", "authored"}[i/2] {
			t.Fatalf("mixed brief lost compact-wave provenance at portfolio position %d: %+v", i, unit)
		}
	}
	for _, artifact := range []struct {
		name string
		ref  store.ContentRef
	}{{"implementation-brief-v4", published[0].Content}, {"option-choice-outcome-v4", published[1].Content}} {
		shape, err := productschema.Read(artifact.name + ".schema.json")
		if err != nil {
			t.Fatal(err)
		}
		wire, err := reader.ReadBlob(artifact.ref)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := responsecontract.Validate(shape, wire); err != nil {
			t.Fatalf("%s wire invalid: %v", artifact.name, err)
		}
	}
	reportAnswer := build051ReportResponse(t, path, report, []store.ContentRef{frame.AcceptedAnswerRef})
	file = writeStructuredCue(t, root, "report-mixed-options.yaml", report.InteractionRef, reportAnswer)
	if wire, err := parallelFixtureCLI(t.Context(), installed, "cue", path, "--answer", file); err != nil {
		t.Fatalf("ordinary report answer could not account for mixed work: %s %v", wire, err)
	}
	state = readRunState(t, path)
	if state.Run.Status != "terminal" || state.PendingInteraction != nil || stepByRef(&state, "implementation_report").Status != "completed" {
		t.Fatalf("mixed Options report did not complete: %+v", state.Run)
	}
	assertChosenArchive(t, installed, path, "completed", report.ImplementationBriefRef, brief, 2)
}
