package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

func Test051SemanticPortfolioHandoff(t *testing.T) {
	for _, mode := range []string{"answered", "empty", "disabled"} {
		t.Run(mode, func(t *testing.T) {
			for _, boundary := range []string{"complete", "closed", "started", "partial"} {
				t.Run(boundary, func(t *testing.T) {
					var path string
					var state State
					if mode == "empty" {
						t.Setenv("CHORUS_FIXTURE_EMPTY_TASK", "framing-question-generation-000003")
						_, path, state = questionMCPToGeneration051(t, "aria")
					} else {
						_, path, state = questionNativeToGeneration051(t, "aria", mode == "disabled")
					}
					if mode == "answered" {
						brief := questionAnswerBrief051(t, path)
						result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, questionAnswerResponse051(brief, "Require repeatability and a separately fixed correctness oracle for this correction."))
						if err != nil || result.FailureCode != nil {
							t.Fatal(result, err)
						}
					}
					for turn := 0; turn < 5; turn++ {
						state = readRunState(t, path)
						if state.PendingInteraction != nil {
							break
						}
						result, err := (Service{}).Continue(context.Background(), path)
						if err != nil || result.FailureCode != nil {
							t.Fatal(result, err)
						}
					}
					complete := readRunState(t, path)
					counsel, portfolio := stepByRef(&complete, "framing_counsel"), stepByRef(&complete, "framing_portfolio")
					if counsel == nil || portfolio == nil || complete.PendingInteraction == nil {
						t.Fatal("missing portfolio")
					}
					expectedType := semanticQuestionPresentationV1
					if mode == "disabled" {
						expectedType = rawBallotWaveV2Type
					}
					if portfolio.Inputs[0] != counsel.Inputs[0] || portfolio.Inputs[0].ArtifactType != expectedType {
						t.Fatalf("portfolio relabeled semantic presentation: %+v", portfolio.Inputs[0])
					}
					if mode == "answered" && (portfolio.Inputs[1] != counsel.Inputs[1] || portfolio.Inputs[1].ArtifactType != deliberate.SemanticAnswerPacketV1Schema) {
						t.Fatalf("portfolio relabeled semantic packet: %+v", portfolio.Inputs[1])
					}
					reader := mustReader(t, path)
					calls := questionAnswerCalls051(t, path)
					if boundary != "complete" {
						log, err := ReadReducedRunLogV2(reader, path)
						if err != nil {
							t.Fatal(err)
						}
						cut := 0
						var partial []byte
						for i, entry := range log.Entries {
							if entry.StepRef == nil {
								continue
							}
							if boundary == "closed" && *entry.StepRef == "framing_counsel" && entry.Kind == "stage_finished" || boundary == "started" && *entry.StepRef == "framing_portfolio" && entry.Kind == "stage_started" {
								cut = i + 1
								break
							}
							if boundary == "partial" && *entry.StepRef == "framing_portfolio" && entry.Kind == "step_inputs_recorded" {
								entry.Refs = entry.Refs[:1]
								entry.Facts["inputs"] = entry.Facts["inputs"].([]any)[:1]
								partial, err = json.Marshal(entry)
								if err != nil {
									t.Fatal(err)
								}
								partial = append(partial, '\n')
								cut = i + 1
								break
							}
						}
						if cut == 0 {
							t.Fatal("missing cut", boundary)
						}
						lines := bytes.SplitAfter(questionAnswerLog051(t, path), []byte{'\n'})[:cut]
						if partial != nil {
							lines[cut-1] = partial
							t.Log("synthetic one-input portfolio batch, not an original log-line cut")
						}
						if err = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines, nil), 0600); err != nil {
							t.Fatal(err)
						}
					}
					if mode != "disabled" {
						questionnaire, found := publishedStepOutput(stepByRef(&complete, "framing_questions"), catalog.SemanticQuestionsArtifactType)
						if !found {
							t.Fatal("missing questionnaire")
						}
						log, err := ReadReducedRunLogV2(reader, path)
						if err != nil || log.FirstUnreadable != nil {
							t.Fatal("unreadable handoff prefix", err, log.FirstUnreadable)
						}
						retainedResult := false
						for _, attempt := range log.State.Attempts {
							if attempt.Step == "framing_questions" && attempt.Response != nil && *attempt.Response == questionnaire && nativeOrdinaryCoverage(log.State.RunID, attempt) {
								retainedResult = true
							}
						}
						if retainedResult {
							if mode != "empty" {
								t.Fatal("expected the aliased captured result only in the empty branch")
							}
							blob, err := reader.BlobPath(questionnaire)
							if err != nil {
								t.Fatal(err)
							}
							before := questionAnswerLog051(t, path)
							restore := withholdTestFiles(t, blob)
							_, err = (Service{}).Continue(t.Context(), path)
							if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "read captured native result authority") || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAnswerCalls051(t, path) != calls {
								t.Fatal("removed captured result did not refuse before an effect", err)
							}
							restore()
						} else {
							questionAnswerRemove051(t, reader, questionnaire)
						}
					} else if stepByRef(&complete, "framing_questions") != nil {
						t.Fatal("disabled portfolio has fabricated Questions")
					}
					result, err := (Service{}).Continue(context.Background(), path)
					if err != nil || result.FailureCode != nil {
						t.Fatal(result, err)
					}
					current := readRunState(t, path)
					actual := stepByRef(&current, "framing_portfolio")
					if actual == nil || !reflect.DeepEqual(actual.Inputs, portfolio.Inputs) || !reflect.DeepEqual(actual.Outputs, portfolio.Outputs) || current.PendingInteraction == nil || current.PendingInteraction.Brief != complete.PendingInteraction.Brief || questionAnswerCalls051(t, path) != calls {
						t.Fatal("portfolio projection changed its recorded inputs, presentation or call authorizations")
					}
					before := questionAnswerLog051(t, path)
					if _, err = (Service{}).Continue(context.Background(), path); err != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) {
						t.Fatal("pending reopen changed log", err)
					}
				})
			}
		})
	}
}
