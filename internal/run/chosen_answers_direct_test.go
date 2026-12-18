package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/progress"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func TestChosenAnswersAllBoundOptionsJourney(t *testing.T) {
	t.Run("direct and interrupted handoff", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
		testCompositionChorusOptionsInputWithInputs(t, false, chorusOptionsFixtureInputs051{atPending: func(t *testing.T, root, installed, path string, before State, presented problemOptionsInputBriefWireV1, work deliberate.ProblemPortfolioV1) {
			assertDirectChosenJourney(t, root, installed, path, before, presented, work, nil)
		}})
	})
	t.Run("zero build still terminates separately", func(t *testing.T) {
		testCompositionChorusOptionsInputWithInputs(t, false, chorusOptionsFixtureInputs051{atPending: func(t *testing.T, root, installed, path string, before State, brief problemOptionsInputBriefWireV1, work deliberate.ProblemPortfolioV1) {
			for i := range work.Problems {
				work.Problems[i].Disposition = "defer"
			}
			body := map[string]any{"response_schema": deliberate.ProblemOptionsInputResponseV2Schema, "framing_output_ref": brief.FramingOutputRef, "action": "authorize_complete_options_input", "portfolio": work, "inputs": []any{}, "chosen_answers": []any{}}
			file := writeStructuredCue(t, root, "066-zero-build.yaml", brief.InteractionRef, body)
			sink := newReviewProgressCapture()
			result, err := (Service{}).Cue(attachReviewProgressCapture(t.Context(), sink), CueInput{RunPath: path, AnswerPath: file})
			if err != nil || result.AttachedBoundary.Kind != progress.NoBuild || result.PendingInteraction != nil || len(sink.snapshot()) != 0 {
				t.Fatalf("zero-build transition misclassified or invented Options work: %+v %v %q", result, err, sink.snapshot())
			}
			state := readRunState(t, path)
			reader := mustReader(t, path)
			log, err := ReadReducedRunLogV2(reader, path)
			input := log.State.Steps["options_input"]
			if err != nil || log.FirstUnreadable != nil || state.Run.Status != "terminal" || state.PendingInteraction != nil || input.Outcome != "no_build" || len(input.Outputs) != 3 || stepByRef(&state, "implementation_report") != nil || !reflect.DeepEqual(before.AssignmentExecution, state.AssignmentExecution) {
				t.Fatalf("zero-build manufactured a brief or call work: %+v %v", input, err)
			}
		}})
	})
}

func assertDirectChosenJourney(t *testing.T, root, installed, path string, before State, presented problemOptionsInputBriefWireV1, work deliberate.ProblemPortfolioV1, observed context.Context) {
	t.Helper()
	if presented.ChosenAnswers == nil {
		t.Fatal("no direct handoff notice was captured")
	}
	list := []deliberate.ChosenProblemAnswerV2{}
	for i := len(work.Problems) - 1; i >= 0; i-- {
		problem := work.Problems[i]
		list = append(list, deliberate.ChosenProblemAnswerV2{Problem: problem, Solution: deliberate.OptionSolutionV3{Title: "Resolve " + problem.ProblemRef, Approach: "Apply the preselected change.", ImplementationCommitments: []string{"Implement the revision."}, VerificationExpectations: []string{"Check the recorded outcome."}, Tradeoffs: []string{}, ResidualRisks: []string{"A bounded uncertainty remains."}, SourceRefs: []string{"selected-problem", "original-counsel-1"}}})
	}
	file := writeStructuredCue(t, root, "066-all-bound.yaml", presented.InteractionRef, map[string]any{"response_schema": deliberate.ProblemOptionsInputResponseV2Schema, "framing_output_ref": presented.FramingOutputRef, "action": "authorize_selected_refinement", "base_ref": presented.PresentedWorkRef, "inputs": []any{}, "chosen_answers": list})
	if observed != nil {
		result, err := (Service{}).Cue(observed, CueInput{RunPath: path, AnswerPath: file})
		if err != nil || result.PendingInteraction == nil || result.AttachedBoundary.Kind != progress.Waiting || result.AttachedBoundary.Decision != progress.ImplementationReport {
			t.Fatalf("all-bound did not yield its actual Report boundary: %+v %v", result, err)
		}
	} else if wire, err := parallelFixtureCLI(t.Context(), installed, "cue", path, "--answer", file); err != nil {
		t.Fatalf("all-bound cue was refused: %s %v", wire, err)
	}
	reader := mustReader(t, path)
	assertHandoff := func(t *testing.T) ([]ArtifactRef, store.ContentRef, implementationReportBriefWireV2) {
		t.Helper()
		state := readRunState(t, path)
		if !reflect.DeepEqual(state.AssignmentExecution, before.AssignmentExecution) {
			t.Fatal("all-bound attempted call or wave work")
		}
		for _, absent := range []string{"options_generate", "options_evaluate", "option_choice"} {
			if stepByRef(&state, absent) != nil {
				t.Fatalf("all-bound invented %s", absent)
			}
		}
		log, err := ReadReducedRunLogV2(reader, path)
		step := log.State.Steps["options_input"]
		if err != nil || log.FirstUnreadable != nil || step.Outcome != "brief_ready" || len(step.Outputs) != 4 || step.Outputs[3].ArtifactType != deliberate.ImplementationBriefV4 || state.PendingInteraction == nil {
			t.Fatalf("invalid direct publication: %+v %v", step, err)
		}
		if log.State.Interactions[presented.InteractionRef].Answer == nil {
			t.Fatal("missing original accepted Options answer")
		}
		answer := *log.State.Interactions[presented.InteractionRef].Answer
		frame, err := readJSON[optionsFrameWireV2](reader, step.Outputs[1].Content)
		if err != nil || frame.Units == nil || len(frame.Units) != 0 || frame.AcceptedAnswerRef != answer {
			t.Fatalf("direct publisher did not retain an empty admitted frame: %+v %v", frame, err)
		}
		outcome, err := readJSON[interactionOutcomeV2](reader, step.Outputs[2].Content)
		if err != nil || outcome.Result != "selected" || outcome.AnswerRef != answer || !reflect.DeepEqual(outcome.ResultRefs, []ArtifactRef{step.Outputs[1]}) {
			t.Fatalf("direct result is not the admitted selection: %+v %v", outcome, err)
		}
		owner := log.State.Steps["implementation_report"]
		if !reflect.DeepEqual(owner.Inputs, []ArtifactRef{step.Outputs[3]}) {
			t.Fatalf("report attached a different brief: %+v", owner.Inputs)
		}
		report, err := readJSON[implementationReportBriefWireV2](reader, state.PendingInteraction.Brief)
		if err != nil || report.Family != "implementation_report" || report.ImplementationBriefRef != step.Outputs[3].Content {
			t.Fatalf("direct publisher did not reach the ordinary report: %+v %v", report, err)
		}
		return step.Outputs, answer, report
	}
	outputs, answer, report := assertHandoff(t)
	brief, err := readJSON[deliberate.ImplementationBriefV4Wire](reader, outputs[3].Content)
	if err != nil || len(brief.Units) != len(work.Problems) || len(brief.Obligations) != 2*len(work.Problems) || len(brief.Risks) != len(work.Problems) || brief.ChoiceAnswerRef != nil || brief.ChoicePresentationRef != nil || brief.OptionsFrameRef != outputs[1].Content || brief.OptionsInputOutcomeRef != outputs[2].Content || !reflect.DeepEqual(report.Obligations, brief.Obligations) || !reflect.DeepEqual(report.Risks, brief.Risks) {
		t.Fatalf("direct brief does not carry the ordinary handoff body: %+v %v", brief, err)
	}
	for i, unit := range brief.Units {
		if unit.UnitIndex != i || unit.UnitRef != work.Problems[i].ProblemRef || unit.FrameContentRef != nil || unit.Origin.Kind != "chosen" || unit.Origin.OptionsInputAnswerRef == nil || *unit.Origin.OptionsInputAnswerRef != answer || !reflect.DeepEqual(unit.WorkFrame.Problem, work.Problems[i]) || !reflect.DeepEqual(unit.Solution, list[len(list)-1-i].Solution) {
			t.Fatalf("direct brief changed portfolio order, decision, or provenance: %+v", unit)
		}
	}
	for _, artifact := range []struct {
		name string
		ref  store.ContentRef
	}{{"implementation-brief-v4", outputs[3].Content}, {"options-frame-v2", outputs[1].Content}} {
		shape, err := productschema.Read(artifact.name + ".schema.json")
		if err != nil {
			t.Fatal(err)
		}
		wire, err := reader.ReadBlob(artifact.ref)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := responsecontract.Validate(shape, wire); err != nil {
			t.Fatalf("%s direct wire invalid: %v", artifact.name, err)
		}
	}

	log, err := ReadReducedRunLogV2(reader, path)
	if err != nil || log.FirstUnreadable != nil {
		t.Fatal("unreadable all-bound log", err)
	}
	logPath := filepath.Join(path, store.RunLogV2Name)
	wire, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(wire, []byte{'\n'})
	cuts := map[string]int{}
	for i, entry := range log.Entries {
		if entry.StepRef == nil {
			continue
		}
		switch *entry.StepRef {
		case "options_input":
			if entry.Kind == "interaction_answered" {
				cuts["accepted answer"] = i + 1
			}
			if entry.Kind == "artifact_published" {
				if kind, ok := entry.Facts["artifact_type"].(string); ok {
					cuts[kind] = i + 1
				}
			}
		case "implementation_report":
			if entry.Kind == "stage_started" {
				cuts["report start"] = i + 1
			}
		}
	}
	for _, cut := range []string{"accepted answer", optionsFrameV2, problemOptionsOutcomeV1, deliberate.ImplementationBriefV4, "report start"} {
		t.Run(cut, func(t *testing.T) {
			if cuts[cut] == 0 {
				t.Fatal("direct log lacks required interruption boundary")
			}
			if err := os.WriteFile(logPath, bytes.Join(lines[:cuts[cut]], nil), 0600); err != nil {
				t.Fatal(err)
			}
			if cut == deliberate.ImplementationBriefV4 {
				// Preserve evidence but make the settled projection input
				// temporarily unavailable. A published slot must win.
				p, err := reader.BlobPath(answer)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(p, p+".fixture-withheld"); err != nil {
					t.Fatal(err)
				}
				defer func() {
					if err := os.Rename(p+".fixture-withheld", p); err != nil {
						t.Error(err)
					}
				}()
			}
			if wire, err := parallelFixtureCLI(t.Context(), installed, "sing", "--run", path); err != nil {
				t.Fatalf("direct recovery could not reuse the recorded prefix: %s %v", wire, err)
			}
			got, sameAnswer, current := assertHandoff(t)
			if !reflect.DeepEqual(got, outputs) || sameAnswer != answer || current.ImplementationBriefRef != report.ImplementationBriefRef || current.InteractionRef != report.InteractionRef {
				t.Fatalf("recovery replaced the accepted answer, report cue or output slots: %+v", got)
			}
			settled := managedBytes(t, path)
			if wire, err := parallelFixtureCLI(t.Context(), installed, "sing", "--run", path); err != nil || !equalBytes(settled, managedBytes(t, path)) {
				t.Fatalf("repeated direct resume had effects: %s %v", wire, err)
			}
		})
	}
	body := build051ReportResponse(t, path, report, []store.ContentRef{answer})
	file = writeStructuredCue(t, root, "066-direct-report.yaml", report.InteractionRef, body)
	if wire, err := parallelFixtureCLI(t.Context(), installed, "cue", path, "--answer", file); err != nil {
		t.Fatalf("report could not account for direct handoff: %s %v", wire, err)
	}
	state := readRunState(t, path)
	if state.Run.Status != "terminal" || !reflect.DeepEqual(state.AssignmentExecution, before.AssignmentExecution) {
		t.Fatalf("direct report did not terminate normally: %+v", state.Run)
	}
	assertChosenArchive(t, installed, path, "brief_ready", outputs[3].Content, brief, 0)
}
