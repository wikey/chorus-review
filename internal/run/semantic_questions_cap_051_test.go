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
)

func Test051QuestionCapturedCap(t *testing.T) {
	for _, cap := range []int{0, 1, 2, 3, 100} {
		t.Run(fmt.Sprint(cap), func(t *testing.T) {
			t.Setenv("CHORUS_FIXTURE_THREE_QUESTIONS_TASK", "framing-question-generation-000003")
			profilePath := ""
			stopStep := "framing_questions"
			if cap == 0 {
				stopStep = "framing_counsel"
			}
			root, path, state := questionMCPUntil051(t, "aria", func(root string) {
				profilePath = filepath.Join(runFixtureConfigRoot(filepath.Join(root, "config-home")), "profiles.yaml")
				raw, err := os.ReadFile(profilePath)
				if err != nil {
					t.Fatal(err)
				}
				old := []byte("max_immediate_questions: 100")
				if !bytes.Contains(raw, old) {
					t.Fatal("fresh profile cap edit did not match")
				}
				raw = bytes.ReplaceAll(raw, old, []byte(fmt.Sprintf("max_immediate_questions: %d", cap)))
				if cap == 0 {
					raw = bytes.ReplaceAll(raw, []byte("        framing_questions_display:\n            prompt_id: framing-semantic-questions-display-v1\n"), nil)
					raw = bytes.ReplaceAll(raw, []byte("        framing_question_generation:\n            prompt_id: framing-question-generation-v1\n"), nil)
				}
				if err = os.WriteFile(profilePath, raw, 0600); err != nil {
					t.Fatal(err)
				}
			}, stopStep, func(_ string, _ State) {
				if err := os.Remove(profilePath); err != nil {
					t.Fatal(err)
				}
			})
			reader := mustReader(t, path)
			step := stepByRef(&state, "framing_questions")
			resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
			if err != nil || resolution.EffectiveProfile.QuestionMaxImmediate == nil || *resolution.EffectiveProfile.QuestionMaxImmediate != cap {
				t.Fatal("captured cap changed", err)
			}
			if _, err = os.Stat(profilePath); !os.IsNotExist(err) {
				t.Fatal("live profile was not removed", err)
			}
			if cap == 0 {
				// One-invocation boundary semantics: the zero-cap seed has no
				// Questions interaction to stop on, so the same invocation
				// completes Counsel and lands on the portfolio boundary. The
				// witness keeps its substance: no Questions effects, the raw
				// ballot handoff, and exactly one Counsel launch.
				counsel := stepByRef(&state, "framing_counsel")
				if step != nil || counsel == nil || counsel.Status != "completed" || len(counsel.Attempts) == 0 || state.PendingInteraction == nil || questionAttemptLaunches051(t, root) != 3 {
					t.Fatal("captured zero created Questions effects or lost its Counsel completion")
				}
				task, err := readCounselTaskInputV8(reader, state, resolution, "generalist")
				selected, selectedErr := readSelectedBallotInputV8(reader, state)
				if err != nil || selectedErr != nil || task.QuestionContext != nil || !reflect.DeepEqual(task.Findings, selected.Input.Findings) || task.OwnBallot == nil || task.OwnBallot.RoleRef != "generalist" {
					t.Fatal("zero handoff lost full selected findings/original ballot", task, err, selectedErr)
				}
				raw, err := json.Marshal(task)
				if err != nil || bytes.Contains(raw, []byte("question_context")) || bytes.Contains(raw, []byte("role_positions")) {
					t.Fatal("zero invented questions-only context", err)
				}
				return
			}
			questionnaire, found := publishedStepOutput(step, catalog.SemanticQuestionsArtifactType)
			if !found {
				t.Fatal("generated questionnaire absent")
			}
			value, err := readJSON[deliberate.SemanticQuestionsV1](reader, questionnaire)
			if err != nil || len(value.Questions) != 3 {
				t.Fatal("cap limited generation rather than presentation", value, err)
			}
			order := []string{"controlled-question-c", "controlled-question-a", "controlled-question-b"}
			for i, question := range value.Questions {
				if question.QuestionRef != order[i] || len(question.RolePositions) != 1 {
					t.Fatal("generated order or original role positions lost")
				}
			}
			presentationRef, found := publishedStepOutput(step, semanticQuestionPresentationV1)
			if !found {
				t.Fatal("presentation absent")
			}
			presentation, err := readJSON[semanticQuestionPresentationWireV1](reader, presentationRef)
			n := min(cap, len(order))
			if err != nil || !reflect.DeepEqual(presentation.PresentedQuestionRefs, order[:n]) || presentation.QuestionnaireRef != questionnaire {
				t.Fatal("presentation changed generated prefix", presentation, err)
			}
			if questionAttemptLaunches051(t, root) != 3 || len(questionRetryRequests051(t, path, state)) != 1 {
				t.Fatal("expected Review, ballot and one Questions process even at cap zero")
			}
			answers := []deliberate.SemanticTextAnswer{}
			if n == 0 {
				if state.PendingInteraction != nil || step.Status != "completed" {
					t.Fatal("zero cap requested answers")
				}
				questionAnswerRemove051(t, reader, questionnaire)
			} else {
				if state.PendingInteraction == nil {
					t.Fatal("positive prefix not presented")
				}
				for i := n - 1; i >= 0; i-- {
					answers = append(answers, deliberate.SemanticTextAnswer{QuestionRef: order[i], Text: fmt.Sprintf(" \tKeep %s bounded; leave the wider claim unresolved.\n", order[i])})
				}
				response := deliberate.SemanticAnswersResponseV1{ResponseSchema: deliberate.FramingTextAnswersV1Schema, Action: "continue", QuestionnaireRef: questionnaire, Answers: answers}
				if n < len(order) {
					bad := response
					bad.Answers = append(append([]deliberate.SemanticTextAnswer{}, answers...), deliberate.SemanticTextAnswer{QuestionRef: order[n], Text: "This question was not presented."})
					before := questionAnswerLog051(t, path)
					result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, bad)
					if err == nil && result.FailureCode == nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || !reflect.DeepEqual(readRunState(t, path), state) || questionAttemptLaunches051(t, root) != 3 {
						t.Fatal("unpresented extra answer changed committed state")
					}
				}
				before := questionAnswerLog051(t, path)
				if _, err = (Service{}).Continue(context.Background(), path); err != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != 3 {
					t.Fatal("captured prefix pending reopen changed state", err)
				}
				result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, response)
				if err != nil || result.FailureCode != nil {
					t.Fatal("presented answers", result, err)
				}
				state = readRunState(t, path)
				_, packet := questionAnswerPacket051(t, path)
				if !reflect.DeepEqual(packet.Answers, answers) || !reflect.DeepEqual(packet.PresentedQuestionRefs, order[:n]) {
					t.Fatal("verbatim answer order changed")
				}
			}
			task, err := readCounselTaskInputV8(reader, state, resolution, "generalist")
			if err != nil || task.QuestionContext == nil || len(task.QuestionContext.Questions) != n || !reflect.DeepEqual(task.QuestionContext.Answers, answers) || task.OwnBallot == nil || task.OwnBallot.RoleRef != "generalist" {
				t.Fatal("Counsel lost presented-only answers or original ballot", task, err)
			}
			for i, question := range task.QuestionContext.Questions {
				if question.QuestionRef != order[i] {
					t.Fatal("Counsel reordered questions")
				}
			}
			raw, err := json.Marshal(task)
			if err != nil || bytes.Contains(raw, []byte(`"role_positions"`)) {
				t.Fatal("generated role positions leaked to Counsel", err)
			}
			for _, unpresented := range order[n:] {
				if bytes.Contains(raw, []byte(unpresented)) {
					t.Fatal("unpresented question leaked to Counsel", unpresented)
				}
			}
			// The answer Cue completes Counsel in the same invocation; only
			// its one launch may follow the three seed launches.
			if questionAttemptLaunches051(t, root) != 4 {
				t.Fatal("handoff/readback dispatched more than Counsel")
			}
		})
	}
}
