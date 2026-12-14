package run

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/request"
)

// Capture only model-visible fixture data for the independent semantic check.
// This adds no product observation API or request-construction alternative.
func TestT010QuestionsCounselSemanticCheckpointInputs(t *testing.T) {
	const answerText = "Require repeatability and a separately fixed correctness oracle for this correction."
	for _, mode := range []string{"answered", "empty", "disabled"} {
		t.Run(mode, func(t *testing.T) {
			var path string
			var state State
			if mode == "empty" {
				t.Setenv("CHORUS_FIXTURE_EMPTY_TASK", "framing-question-generation-000010")
				_, path, state = questionMCPToGeneration051(t, "contrasto")
			} else {
				_, path, state = questionNativeToGeneration051(t, "contrasto", mode == "disabled")
			}
			if mode == "answered" {
				brief := questionAnswerBrief051(t, path)
				if _, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, questionAnswerResponse051(brief, answerText)); err != nil {
					t.Fatal(err)
				}
			}
			for turn := 0; turn < 5; turn++ {
				state = readRunState(t, path)
				if state.PendingInteraction != nil {
					break
				}
				if _, err := (Service{}).Continue(context.Background(), path); err != nil {
					t.Fatal(err)
				}
			}
			state = readRunState(t, path)
			counsel := stepByRef(&state, "framing_counsel")
			if counsel == nil || counsel.Status != "completed" || state.PendingInteraction == nil || stepByRef(&state, "framing_portfolio") == nil {
				t.Fatal("actual native handoff did not reach Problem authoring")
			}
			reader := mustReader(t, path)
			raw, found := publishedStepOutput(stepByRef(&state, "framing_ballots"), rawBallotWaveV2Type)
			if !found {
				t.Fatal("missing actual original Ballot wave")
			}
			wave, err := readJSON[rawBallotWaveV2](reader, raw)
			if err != nil || len(wave.BallotRefs) == 0 {
				t.Fatal("missing actual original roster", err)
			}
			questionRequests, counselRequests := 0, 0
			for _, step := range state.Steps {
				if step.StepRef != "framing_questions" && step.StepRef != "framing_counsel" {
					continue
				}
				for _, artifact := range step.Inputs {
					if artifact.ArtifactType != request.ExecutorRequestSchemaV8 {
						continue
					}
					envelope, err := readJSON[request.ExecutorRequestV8](reader, artifact.Content)
					if err != nil {
						t.Fatal(err)
					}
					if step.StepRef == "framing_questions" {
						questionRequests++
					} else {
						counselRequests++
						var task request.CounselTaskInput
						found := false
						for _, part := range envelope.RequestSuffixParts {
							if strings.HasPrefix(part.PartRef, "counsel-task:") {
								if err := json.Unmarshal(part.Content, &task); err != nil {
									t.Fatal(err)
								}
								found = true
							}
						}
						if !found || len(task.Findings) == 0 || task.OwnBallot == nil || task.OwnBallot.RoleRef != envelope.RoleID {
							t.Fatal("model-visible Counsel lost original evidence")
						}
						if mode == "disabled" && task.QuestionContext != nil {
							t.Fatal("disabled request forged Questions")
						}
						if mode == "empty" && (task.QuestionContext == nil || len(task.QuestionContext.Questions) != 0 || len(task.QuestionContext.Answers) != 0) {
							t.Fatal("genuine empty request lost its distinct context")
						}
						if mode == "answered" {
							if task.QuestionContext == nil || len(task.QuestionContext.Answers) == 0 {
								t.Fatal("answered request lost context")
							}
							for _, answer := range task.QuestionContext.Answers {
								if answer.Text != answerText {
									t.Fatal("answer meaning or bytes changed")
								}
							}
							if !bytes.Contains(envelope.RenderedRequest, []byte(answerText)) {
								t.Fatal("rendered request omitted substantive answers")
							}
						}
					}
					packet := map[string]any{"mode": mode, "profile": envelope.ProfileID, "step": step.StepRef, "role": envelope.RoleID, "request_ref": artifact.Content, "prefix_parts": envelope.ReusablePrefixParts, "suffix_parts": envelope.RequestSuffixParts, "rendered_request": envelope.RenderedRequest, "response_contract": envelope.ResponseContract}
					encoded, err := json.Marshal(packet)
					if err != nil {
						t.Fatal(err)
					}
					t.Logf("T010_SEMANTIC_PACKET=%s", encoded)
				}
			}
			if counselRequests != len(wave.BallotRefs) || mode == "disabled" && questionRequests != 0 || mode != "disabled" && questionRequests != 1 {
				t.Fatalf("unexpected actual model-visible roster: mode=%s Questions=%d Counsel=%d", mode, questionRequests, counselRequests)
			}
		})
	}
}
