package run

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func Test051FramingTaskProjection(t *testing.T) {
	for _, answered := range []bool{false, true} {
		name := "no_questions"
		if answered {
			name = "answered_questions"
		}
		t.Run(name, func(t *testing.T) {
			counter := filepath.Join(t.TempDir(), "process-count")
			t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
			probed := false
			probe := func(t *testing.T, _, _, path string, state State, _ semanticQuestionBriefV1) {
				probed = true
				reader := mustReader(t, path)
				t.Run("publication", func(t *testing.T) {
					assert051QuestionsPublications(t, reader, path, counter, state, answered)
				})
				config, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
				if err != nil {
					t.Fatal(err)
				}
				baselineRole := counselWaveRoles051(t, reader, state)[0]
				baseline, err := readCounselTaskInputV8(reader, state, config, baselineRole)
				if err != nil || baseline.QuestionContext == nil || (len(baseline.QuestionContext.Questions) > 0) != answered {
					t.Fatal("ordinary native task prefix", err)
				}
				selected, err := readSelectedBallotInputV8(reader, state)
				if err != nil {
					t.Fatal(err)
				}
				factsRef := stepByRef(&state, "framing_counsel").Inputs[0].Content
				facts, err := readJSON[semanticQuestionPresentationWireV1](reader, factsRef)
				if err != nil {
					t.Fatal(err)
				}
				logPath := filepath.Join(path, store.RunLogV2Name)
				before, err := os.ReadFile(logPath)
				if err != nil {
					t.Fatal(err)
				}
				calls, err := os.ReadFile(counter)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("physical offline prefix launches=%d; following probes use synthetic captured copies", bytes.Count(calls, []byte{'\n'}))
				cases := []string{"ordinary", "input schema metadata", "outcome metadata", "context pin copy", "old approved pin absent", "choice output suffix", "facts metadata", "facts schema unavailable", "choice still open", "questions still open", "input unavailable", "input malformed", "outcome unavailable", "context unavailable", "facts unavailable", "facts malformed", "questionnaire unavailable"}
				if answered {
					cases = append(cases, "packet metadata", "extra recorded answer", "answer identity copy", "captured answer meaning", "answer schema unavailable", "packet unavailable", "packet malformed", "recorded empty answers", "presented question unavailable", "questionnaire malformed", "captured question meaning")
				}
				for _, name := range cases {
					t.Run(name, func(t *testing.T) {
						local := state
						local.Steps = append([]StepState{}, state.Steps...)
						for i := range local.Steps {
							local.Steps[i].Inputs = append([]ArtifactRef{}, state.Steps[i].Inputs...)
							local.Steps[i].Outputs = append([]ArtifactRef{}, state.Steps[i].Outputs...)
						}
						ballots, counsel := stepByRef(&local, "framing_ballots"), stepByRef(&local, "framing_counsel")
						questions, choice := stepByRef(&local, "framing_questions"), stepByRef(&local, "framing_input")
						put := func(value any) store.ContentRef {
							ref, err := putJSON(reader, value)
							if err != nil {
								t.Fatal(err)
							}
							return ref
						}
						mutate := func(ref store.ContentRef, edit func(map[string]any)) store.ContentRef {
							value, err := readJSON[map[string]any](reader, ref)
							if err != nil {
								t.Fatal(err)
							}
							edit(value)
							return put(value)
						}
						remove := func(ref store.ContentRef) {
							data, err := reader.ReadBlob(ref)
							if err != nil {
								t.Fatal(err)
							}
							path, err := reader.BlobPath(ref)
							if err != nil {
								t.Fatal(err)
							}
							if err := os.Remove(path); err != nil {
								t.Fatal(err)
							}
							t.Cleanup(func() {
								refAfter, err := reader.PutBlob(data)
								if err != nil || refAfter != ref {
									t.Fatal("restore exact test-owned blob", err)
								}
							})
						}
						expected, refusal := baseline, false
						expected.SupportAliases = maps.Clone(baseline.SupportAliases)
						relocate := func(old, current store.ContentRef) {
							for alias, location := range expected.SupportAliases {
								if location.ContentRef == old {
									location.ContentRef = current
									expected.SupportAliases[alias] = location
								}
							}
						}
						switch name {
						case "input schema metadata":
							ballots.Inputs[0].Content = mutate(selected.InputRef, func(v map[string]any) { v["framing_input_schema"] = "synthetic-captured-input" })
							wire, err := reader.ReadBlob(ballots.Inputs[0].Content)
							if err != nil {
								t.Fatal(err)
							}
							if _, err := deliberate.DecodeFramingInputV2(wire, true); err == nil {
								t.Fatal("fresh input decoder admitted invalid new input metadata")
							}
						case "outcome metadata":
							ballots.Inputs[1].Content = mutate(selected.OutcomeRef, func(v map[string]any) { v["schema"], v["result_refs"] = "synthetic-captured-outcome", []any{} })
						case "context pin copy":
							input := selected.Input
							input.ReviewContextRef = mutate(input.ReviewContextRef, func(v map[string]any) { v["review_record_ref"] = store.ContentRef{} })
							ballots.Inputs[0].Content = put(input)
						case "old approved pin absent":
							local.ReviewControl.ApprovedReviewRecordRef = nil
						case "choice output suffix":
							choice.Outputs = append(choice.Outputs, ArtifactRef{"synthetic-evidence", factsRef})
						case "facts metadata":
							counsel.Inputs[0].Content = mutate(factsRef, func(v map[string]any) {
								v["presentation_schema"] = "synthetic-captured-presentation"
							})
						case "facts schema unavailable", "answer schema unavailable":
							schema := "semantic-framing-questions-v1"
							if name == "answer schema unavailable" {
								schema = "framing-text-answers-v1"
							}
							ref, _, err := capturedForwardSchema(reader, config, schema)
							if err != nil {
								t.Fatal(err)
							}
							remove(ref)
						case "choice still open":
							choice.Status, refusal = "running", true
						case "questions still open":
							questions.Status, refusal = "running", true
						case "input unavailable":
							remove(selected.InputRef)
							refusal = true
						case "input malformed":
							ballots.Inputs[0].Content, refusal = mustBlob(t, reader, "not JSON"), true
						case "outcome unavailable":
							remove(selected.OutcomeRef)
							refusal = true
						case "context unavailable":
							remove(selected.Input.ReviewContextRef)
							refusal = true
						case "facts unavailable":
							remove(factsRef)
							refusal = true
						case "facts malformed":
							counsel.Inputs[0].Content, refusal = mustBlob(t, reader, "not JSON"), true
						case "packet unavailable":
							remove(counsel.Inputs[1].Content)
							refusal = true
						case "packet malformed":
							counsel.Inputs[1].Content, refusal = mustBlob(t, reader, "not JSON"), true
						case "questionnaire unavailable":
							remove(facts.QuestionnaireRef)
							refusal = answered
						case "presented question unavailable":
							copy := facts
							copy.PresentedQuestionRefs = []string{"missing-captured-question"}
							counsel.Inputs[0].Content, refusal = put(copy), true
						case "questionnaire malformed":
							copy := facts
							copy.QuestionnaireRef = mustBlob(t, reader, "not JSON")
							counsel.Inputs[0].Content, refusal = put(copy), true
						case "captured question meaning":
							questionnaire, err := readJSON[deliberate.SemanticQuestionsV1](reader, facts.QuestionnaireRef)
							if err != nil || len(questionnaire.Questions) == 0 {
								t.Fatal("fixture lacks generated question body", err)
							}
							questionnaire.Questions[0].Text = "  A copied captured qualification.\n"
							copy := facts
							copy.QuestionnaireRef = put(questionnaire)
							counsel.Inputs[0].Content = put(copy)
							context := *baseline.QuestionContext
							context.Questions = slices.Clone(context.Questions)
							context.Questions[0].Text = questionnaire.Questions[0].Text
							expected.QuestionContext = &context
							relocate(facts.QuestionnaireRef, copy.QuestionnaireRef)
						case "packet metadata", "extra recorded answer", "answer identity copy", "captured answer meaning", "recorded empty answers":
							old := counsel.Inputs[1].Content
							packet, err := readJSON[deliberate.SemanticAnswerPacketV1](reader, old)
							if err != nil || len(packet.Answers) == 0 {
								t.Fatal("fixture lacks answered packet", err)
							}
							switch name {
							case "packet metadata":
								packet.PacketSchema, packet.QuestionnaireRef = "synthetic-captured-packet", store.ContentRef{}
							case "extra recorded answer":
								packet.Answers = append(packet.Answers, packet.Answers[0])
							case "answer identity copy":
								packet.Answers[0].QuestionRef = "synthetic-copied-question"
							case "captured answer meaning":
								packet.Answers[0].Text = "  Copied captured uncertainty.\n"
							case "recorded empty answers":
								packet.Answers = nil
							}
							counsel.Inputs[1].Content = put(packet)
							expected.QuestionContext = &request.CounselSemanticContext{Questions: slices.Clone(baseline.QuestionContext.Questions), Answers: slices.Clone(packet.Answers)}
							for alias := range expected.SupportAliases {
								if strings.HasPrefix(alias, "answer:") {
									delete(expected.SupportAliases, alias)
								}
							}
							for i, answer := range packet.Answers {
								expected.SupportAliases["answer:"+answer.QuestionRef] = deliberate.CounselSourceLocation{ContentRef: counsel.Inputs[1].Content, Pointer: fmt.Sprintf("/answers/%d", i)}
							}
						}
						relocate(selected.InputRef, ballots.Inputs[0].Content)
						relocate(factsRef, counsel.Inputs[0].Content)
						if answered {
							relocate(stepByRef(&state, "framing_counsel").Inputs[1].Content, counsel.Inputs[1].Content)
						}
						got, err := readCounselTaskInputV8(reader, local, config, baselineRole)
						after, logErr := os.ReadFile(logPath)
						callsAfter, callErr := os.ReadFile(counter)
						if logErr != nil || callErr != nil || !bytes.Equal(after, before) || !bytes.Equal(callsAfter, calls) {
							t.Fatal("inert task projection published or dispatched", logErr, callErr)
						}
						if refusal {
							if err == nil {
								t.Fatal("task projection concealed missing data or an open predecessor")
							}
						} else if err != nil || !reflect.DeepEqual(got, expected) {
							t.Fatalf("captured task was readmitted or changed: %v\ngot=%#v\nwant=%#v", err, got, expected)
						}
					})
				}
			}
			if answered {
				exerciseCompositionLegacyCutover(t, 4, false, func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}, probe)
			} else {
				// A genuine empty generation publishes Questions evidence; captured
				// zero instead omits the owner and feeds Raw Ballots to Counsel.
				t.Setenv("CHORUS_FIXTURE_EMPTY_TASK", "framing-question-generation-000007")
				exerciseCompositionLegacyCutover(t, 4, true, probe)
			}
			if !probed {
				t.Fatal("native fixture skipped task projection probes")
			}
		})
	}
}
