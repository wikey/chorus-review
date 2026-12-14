package run

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

// These two literal answers drive the finite responder, not an arbitrary-prose
// classifier. Operator selection remains explicit. Independent readback judges
// whether the recorded differences are worthwhile; equality checks do not.
func Test051SemanticSelectedWork(t *testing.T) {
	var firstFindings []deliberate.FramingFinding
	var firstSources []store.ContentRef
	var works []deliberate.ProblemOptionsInputV1
	for _, repeatOnly := range []bool{false, true} {
		name := "repeatability_and_independent_correctness"
		text := "Require repeatability and a separately fixed correctness oracle for this correction."
		instructions := "Implement an isolated check that repeats the captured review and compares each result against independently fixed expected concerns, plan quotes and source associations. Fix expectations before execution and report mismatches."
		if repeatOnly {
			name = "repeatability_with_correctness_unproven"
			text = "For this correction, require repeatability only; keep correctness unproven."
			instructions = "Implement an isolated repeatability check over identical captured inputs. Record both results and compare their findings and evidence. Report correctness as unproven, retaining the independent verification obligation for subsequent work."
		}
		t.Run(name, func(t *testing.T) {
			_, path, state := questionNativeToGeneration051(t, "aria", false)
			reader := mustReader(t, path)
			selected, err := readSelectedBallotInputV8(reader, state)
			if err != nil {
				t.Fatal(err)
			}
			if !repeatOnly {
				firstFindings, firstSources = selected.Input.Findings, selected.Sources
			} else if !reflect.DeepEqual(firstFindings, selected.Input.Findings) || !reflect.DeepEqual(firstSources, selected.Sources) {
				t.Fatal("paired source content or selected findings changed")
			}
			response := questionAnswerResponse051(questionAnswerBrief051(t, path), text)
			if result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, response); err != nil || result.FailureCode != nil {
				t.Fatal(result, err)
			}
			for turn := 0; turn < 5; turn++ {
				state = readRunState(t, path)
				if state.PendingInteraction != nil {
					break
				}
				if result, err := (Service{}).Continue(context.Background(), path); err != nil || result.FailureCode != nil {
					t.Fatal(result, err)
				}
			}
			state = readRunState(t, path)
			if state.PendingInteraction == nil {
				t.Fatal("no portfolio")
			}
			brief, err := readJSON[problemPortfolioBriefWireV1](reader, state.PendingInteraction.Brief)
			if err != nil || brief.Family != "framing_portfolio" || len(brief.Contributions) != 1 {
				t.Fatal("expected singleton portfolio", brief, err)
			}
			original := brief.Contributions[0]
			counsel, err := readJSON[deliberate.ProblemCounselV2](reader, original.PayloadRef)
			if err != nil || len(counsel.Items) != 1 {
				t.Fatal("Counsel", err)
			}
			cp := counsel.Items[0]
			adviceIndex, wantAdvice := 1, 3
			if repeatOnly {
				adviceIndex, wantAdvice = 0, 2
			}
			if len(cp.Advice) != wantAdvice {
				t.Fatal("actual answer-informed Counsel did not change", cp)
			}
			advice := cp.Advice[adviceIndex]
			// The finite selected-work script demands the authored Problem prose
			// it admits; in v2 the Counsel item carries no purpose/outcome/
			// boundaries prose, so the operator authors the scripted literals.
			purpose := "The plan states a bounded fixture correction but identifies no check that verifies the deterministic review evidence requested by the spec."
			outcome := "The bounded fixture correction has independently fixed expected evidence and an honest comparison of the observed result against it."
			boundaries := "Address verification of the captured fixture plan's bounded correction, preserve the presented sources and retain their binding requirements."
			if repeatOnly {
				outcome = "The bounded fixture correction records repeatability evidence while explicitly leaving correctness unproven."
			}
			problem := deliberate.ProblemV1{ProblemRef: "selected-verification", Purpose: purpose, Outcome: outcome, Boundaries: boundaries, FindingRefs: cp.FindingRefs, Disposition: "build", DispositionRationale: "Select the bounded verification work informed by this answer, retaining the limits on the resulting claim.", Instructions: &instructions}
			portfolio := deliberate.ProblemPortfolioV1{Strategy: "Implement the selected evidence check and report its limits.", ProblemCountRationale: "One bounded verification task covers the selected finding.", Problems: []deliberate.ProblemV1{problem}}
			work := deliberate.ProblemOptionsInputV1{
				Problem: problem,
				Guidance: []deliberate.ProblemGuidanceSelection{
					{GuidanceRef: "selected-method", ProblemRef: problem.ProblemRef, Text: advice.Text, Qualifications: advice.Qualifications, Use: "exploration", CounselRefs: []deliberate.CounselItemRef{{ContributionRef: original.ContributionRef, ItemRef: advice.ItemRef}}},
					{GuidanceRef: "claim-boundary", ProblemRef: problem.ProblemRef, Text: "Report only the verification actually established by this selected check.", Qualifications: []string{"An independently binding source requirement remains applicable when its verification is deferred."}, Use: "restriction"},
				},
				Exclusions: []deliberate.ProblemExclusion{{ExclusionRef: "implementation-change", ProblemRef: problem.ProblemRef, ExcludedMeaning: "Changing the reviewed implementation is outside this selected verification check."}},
			}
			if repeatOnly {
				work.Exclusions = append(work.Exclusions, deliberate.ProblemExclusion{ExclusionRef: "oracle-this-check", ProblemRef: problem.ProblemRef, ExcludedMeaning: "An independent correctness oracle is outside this selected repeatability check. Correctness remains unproven and its verification obligation is retained, not waived."})
			}
			calls := questionAnswerCalls051(t, path)
			portfolioResponse := map[string]any{"response_schema": "chorus-review.problem-portfolio-response.v1", "action": "authorize_complete_portfolio", "facts_ref": brief.OriginRoot, "portfolio": portfolio, "preparation": "manual"}
			if result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, portfolioResponse); err != nil || result.FailureCode != nil {
				t.Fatal(result, err)
			}
			state = readRunState(t, path)
			if state.PendingInteraction == nil {
				if result, err := (Service{}).Continue(context.Background(), path); err != nil || result.FailureCode != nil {
					t.Fatal(result, err)
				}
				state = readRunState(t, path)
			}
			if state.PendingInteraction == nil {
				t.Fatal("no Options-input interaction")
			}
			options, err := readJSON[problemOptionsInputBriefWireV1](reader, state.PendingInteraction.Brief)
			if err != nil || options.Family != "options_input" {
				t.Fatal(options, err)
			}
			optionsResponse := map[string]any{"response_schema": "chorus-review.problem-options-input-response.v2", "action": "authorize_complete_options_input", "framing_output_ref": options.FramingOutputRef, "portfolio": portfolio, "inputs": []deliberate.ProblemOptionsInputV1{work}, "preparation": "manual"}
			if result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, optionsResponse); err != nil || result.FailureCode != nil {
				t.Fatal(result, err)
			}
			state = readRunState(t, path)
			step := stepByRef(&state, "options_input")
			frameRef, found := publishedStepOutput(step, optionsFrameV2)
			// One-invocation boundary semantics: the options-input Cue
			// dispatches the single Options generation in the same invocation.
			if step == nil || step.Status != "completed" || !found || questionAnswerCalls051(t, path) != calls+1 {
				t.Fatal("selected-work publication or inference boundary changed")
			}
			frame, err := readJSON[optionsFrameWireV2](reader, frameRef)
			if err != nil || len(frame.Units) != 1 || frame.Units[0].UnitRef != problem.ProblemRef {
				t.Fatal(frame, err)
			}
			actual, err := readJSON[deliberate.ProblemOptionsInputV1](reader, frame.Units[0].ContentRef)
			if err != nil || !reflect.DeepEqual(actual, work) {
				t.Fatal("published selected work changed", actual, err)
			}
			works = append(works, actual)
			for label, value := range map[string]any{"actual_counsel": counsel, "operator_answers": response.Answers, "published_selected_work": actual} {
				body, err := json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("paired_case=%s %s=%s", name, label, body)
			}
		})
	}
	if len(works) != 2 {
		t.Fatal("both selected-work branches must complete")
	}
	if works[0].Problem.Outcome == works[1].Problem.Outcome || *works[0].Problem.Instructions == *works[1].Problem.Instructions || works[0].Guidance[0].Text == works[1].Guidance[0].Text || len(works[0].Exclusions) == len(works[1].Exclusions) {
		t.Fatal("paired selected work did not preserve its consequential differences")
	}
}
