package run

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// The MCP fixture exercises lifecycle carriage, not useful generated advice.
// The test marks the selected Options task invalid. Complete operator supply
// closes that advertised failure before the real generated-only choice and Brief.
func Test051AriaSemanticBrief(t *testing.T) {
	for _, mode := range []string{"empty", "supplied"} {
		t.Run(mode, func(t *testing.T) {
			var root, path string
			var state State
			if mode == "empty" {
				t.Setenv("CHORUS_FIXTURE_EMPTY_TASK", "framing-question-generation-000003")
				root, path, state = questionMCPToGeneration051(t, "aria")
			} else {
				var failure ComputedRecoveryFailure
				root, path, state, failure = questionSupplyFailure051(t)
				calls := questionAttemptLaunches051(t, root)
				result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, questionSupplyResponse051(t, root, questionRecoverySchema051(t, path, state), failure, questionSupplyBody051()))
				if err != nil || result.FailureCode != nil || questionAttemptLaunches051(t, root) != calls {
					t.Fatal("Questions supply", result, err)
				}
				if err = os.Remove(filepath.Join(root, "supplied-questions.json")); err != nil {
					t.Fatal(err)
				}
				state = readRunState(t, path)
			}
			reader := mustReader(t, path)
			questionnaire, found := publishedStepOutput(stepByRef(&state, "framing_questions"), catalog.SemanticQuestionsArtifactType)
			if !found {
				t.Fatal("missing questionnaire")
			}
			generated, err := readJSON[deliberate.SemanticQuestionsV1](reader, questionnaire)
			if err != nil || mode == "empty" && len(generated.Questions) != 0 || mode == "supplied" && (len(generated.Questions) != 1 || generated.Questions[0].QuestionRef != "supplied-q") {
				t.Fatal("wrong Questions branch", generated, err)
			}
			for _, live := range []string{"input", "config-home", "review-bundle.yaml"} {
				if _, err = os.Stat(filepath.Join(root, live)); err != nil {
					t.Fatal("missing deletion witness", live, err)
				}
				if err = os.RemoveAll(filepath.Join(root, live)); err != nil {
					t.Fatal(err)
				}
			}
			selected, err := readSelectedBallotInputV8(reader, state)
			if err != nil {
				t.Fatal(err)
			}
			findings := []string{}
			for _, finding := range selected.Input.Findings {
				findings = append(findings, finding.Finding.StableFindingRef)
			}
			instructions := "Implement an isolated verification check over the captured review claims and source associations. Keep the captured sources intact."
			problem := deliberate.ProblemV1{ProblemRef: "source-check", Purpose: "The captured review claims need an inspectable verification check.", Outcome: "An isolated check compares the recorded claims and source associations against independently fixed expectations.", Boundaries: "Preserve original sources and report remaining uncertainty.", FindingRefs: findings, Disposition: "build", DispositionRationale: "Select one bounded verification task for this offline journey.", Instructions: &instructions}
			portfolio := deliberate.ProblemPortfolioV1{Strategy: "Inspect the bounded captured claims.", ProblemCountRationale: "One selected work item covers these fixture findings.", Problems: []deliberate.ProblemV1{problem}}
			work := deliberate.ProblemOptionsInputV1{Problem: problem, Guidance: []deliberate.ProblemGuidanceSelection{{GuidanceRef: "keep-expectations-independent", ProblemRef: problem.ProblemRef, Text: "Fix expected claims and source associations before running the check.", Qualifications: []string{"A matching result does not establish broader implementation correctness."}, Use: "restriction"}}}
			answerText := " \tUse an isolated source check for this correction; leave the wider claim unresolved.\n"
			optionsSupplies, questionAnswers := 0, 0
			for turn := 0; turn < 16; turn++ {
				state = readRunState(t, path)
				if choice := stepByRef(&state, "option_choice"); choice != nil && choice.Status == "completed" && state.PendingInteraction != nil {
					logged, err := ReadReducedRunLogV2(reader, path)
					if err != nil || logged.State.Interactions[state.PendingInteraction.InteractionRef].Presentation != "implementation_report" {
						t.Fatal("Brief did not reach its report interaction", err)
					}
					ref, found := publishedStepOutput(choice, deliberate.ImplementationBriefV4)
					if !found {
						t.Fatal("choice lacks real Brief")
					}
					brief, err := readJSON[deliberate.ImplementationBriefV4Wire](reader, ref)
					if err != nil || len(brief.Units) != 1 || !reflect.DeepEqual(brief.Units[0].WorkFrame, work) || brief.Units[0].Solution.Title != "Supplied isolated source check" {
						t.Fatal("Brief changed selected work/solution", brief, err)
					}
					if optionsSupplies != 1 || mode == "empty" && questionAnswers != 0 || mode == "supplied" && questionAnswers != 1 {
						t.Fatal("wrong supply/answer counts", optionsSupplies, questionAnswers)
					}
					if questionAttemptLaunches051(t, root) != 5 {
						t.Fatal("expected Review, ballot, Questions, Counsel and failed Options launches")
					}
					for _, absent := range []string{"framing_proposal", "framing_unit_factor", "options_evaluate"} {
						if stepByRef(&state, absent) != nil {
							t.Fatal("unexpected stage", absent)
						}
					}
					for _, name := range []string{"framing_ballots", "framing_questions", "framing_counsel", "options_generate"} {
						step := stepByRef(&state, name)
						requests := 0
						for _, input := range step.Inputs {
							if input.ArtifactType == request.ExecutorRequestSchemaV8 {
								requests++
							}
						}
						if requests != 1 {
							t.Fatal("non-singleton native stage", name, requests)
						}
					}
					counsel := stepByRef(&state, "framing_counsel")
					for _, input := range counsel.Inputs {
						if input.ArtifactType != request.ExecutorRequestSchemaV8 {
							continue
						}
						envelope, err := readJSON[request.ExecutorRequestV8](reader, input.Content)
						if err != nil {
							t.Fatal(err)
						}
						var task request.CounselTaskInput
						raw := envelope.RequestSuffixParts[1].Content
						if err = json.Unmarshal(raw, &task); err != nil || task.QuestionContext == nil || task.OwnBallot == nil || task.OwnBallot.RoleRef != envelope.RoleID || len(task.Findings) != len(findings) || bytes.Contains(raw, []byte(`"role_positions"`)) {
							t.Fatal("Counsel context", err)
						}
						if mode == "empty" && (len(task.QuestionContext.Questions) != 0 || len(task.QuestionContext.Answers) != 0) || mode == "supplied" && (len(task.QuestionContext.Answers) != 1 || task.QuestionContext.Answers[0].Text != answerText || task.QuestionContext.Answers[0].QuestionRef != "supplied-q") {
							t.Fatal("Counsel changed Questions meaning", task.QuestionContext)
						}
					}
					before := questionAnswerLog051(t, path)
					if _, err = (Service{}).Continue(context.Background(), path); err != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != 5 {
						t.Fatal("Brief/report boundary changed on reopen", err)
					}
					return
				}
				if state.PendingInteraction == nil {
					result, err := (Service{}).Continue(context.Background(), path)
					if err != nil || result.FailureCode != nil {
						t.Fatal("continue", result, err)
					}
					continue
				}
				logged, err := ReadReducedRunLogV2(reader, path)
				if err != nil {
					t.Fatal(err)
				}
				interaction := logged.State.Interactions[state.PendingInteraction.InteractionRef]
				if interaction.Onward != nil {
					scope := interaction.Onward.Scope
					wantStep, wantStarts := "framing_counsel", 3
					if step := stepByRef(&state, "framing_counsel"); step != nil && step.Status == "completed" {
						wantStep, wantStarts = "options_generate", 4
					}
					before := questionAnswerLog051(t, path)
					if !interaction.Open || scope.Step != wantStep || len(scope.Members) != 1 || questionAttemptLaunches051(t, root) != wantStarts {
						t.Fatalf("unexpected onward owner or start count before consent: %+v", scope)
					}
					if _, err := (Service{}).Continue(t.Context(), path); err != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != wantStarts {
						t.Fatal("unanswered onward offer changed on reopen", err)
					}
					digest, err := prepareWaveJSON(&scope)
					if err != nil {
						t.Fatal(err)
					}
					answer := nativeOnwardResponse{nativeOnwardResponseSchema, "proceed", interaction.Revision, digest.Ref.BlobRef}
					result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, answer)
					if err != nil || result.FailureCode != nil || questionAttemptLaunches051(t, root) != wantStarts+1 {
						t.Fatal("exact onward consent did not start its single member", result, err)
					}
					continue
				}
				var response any
				if interaction.Recovery != nil {
					if len(interaction.Recovery.Failures) != 1 || interaction.Recovery.Failures[0].Step != "options_generate" || optionsSupplies != 0 {
						t.Fatal("unexpected recovery", interaction.Recovery)
					}
					body := []byte(`{"candidates":[{"title":"Supplied isolated source check","approach":"Implement an isolated check with expected claims and source associations fixed independently before execution.","implementation_commitments":["Compare the recorded claims against independent expectations."],"verification_expectations":["Expected and observed claims and source associations match."],"tradeoffs":["Maintain the independent expectation."],"residual_risks":["The expectation itself may be mistaken."],"source_refs":["selected-problem"],"emphasis":{"problem_ref":null,"guidance_ref":null}}]}`)
					response = questionSupplyResponse051(t, root, fixtureRecoveryResponseSchema(t, interaction), interaction.Recovery.Failures[0], body)
					optionsSupplies++
				} else {
					switch interaction.Presentation {
					case "framing_questions":
						if mode != "supplied" || questionAnswers != 0 {
							t.Fatal("unexpected question interaction")
						}
						response = questionAnswerResponse051(questionAnswerBrief051(t, path), answerText)
						questionAnswers++
					case "framing_portfolio":
						brief, err := readJSON[problemPortfolioBriefWireV1](reader, state.PendingInteraction.Brief)
						if err != nil || len(brief.Contributions) != 1 {
							t.Fatal("non-singleton Counsel", err)
						}
						response = map[string]any{"response_schema": "chorus-review.problem-portfolio-response.v1", "action": "authorize_complete_portfolio", "facts_ref": brief.OriginRoot, "portfolio": portfolio, "preparation": "manual"}
					case "options_input":
						t.Setenv("CHORUS_FIXTURE_INVALID_TASK", fmt.Sprintf("options-generate-%06d", state.AssignmentExecution.NextAssignmentNumber))
						brief, err := readJSON[problemOptionsInputBriefWireV1](reader, state.PendingInteraction.Brief)
						if err != nil {
							t.Fatal(err)
						}
						response = map[string]any{"response_schema": "chorus-review.problem-options-input-response.v2", "action": "authorize_complete_options_input", "framing_output_ref": brief.FramingOutputRef, "portfolio": portfolio, "inputs": []deliberate.ProblemOptionsInputV1{work}, "preparation": "manual"}
					case "option_choice":
						var brief struct {
							OptionsFrameRef store.ContentRef `json:"options_frame_ref"`
							Units           []struct {
								UnitRef string `json:"unit_ref"`
								Offers  []struct {
									CandidateRef string `json:"candidate_ref"`
								} `json:"offers"`
							} `json:"units"`
						}
						body, err := reader.ReadBlob(state.PendingInteraction.Brief)
						if err != nil {
							t.Fatal(err)
						}
						if err = json.Unmarshal(body, &brief); err != nil || len(brief.Units) != 1 || len(brief.Units[0].Offers) != 1 {
							t.Fatal("generated-only choice", err)
						}
						response = map[string]any{"response_schema": "chorus-review.option-choice-response.v3", "action": "select", "options_frame_ref": brief.OptionsFrameRef, "selections": []any{map[string]any{"unit_ref": brief.Units[0].UnitRef, "candidate_ref": brief.Units[0].Offers[0].CandidateRef}}}
					default:
						t.Fatal("unexpected interaction", interaction.Presentation)
					}
				}
				result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, response)
				if err != nil || result.FailureCode != nil {
					t.Fatal("cue", interaction.Presentation, result, err)
				}
			}
			t.Fatal("Aria did not reach its Brief")
		})
	}
}
