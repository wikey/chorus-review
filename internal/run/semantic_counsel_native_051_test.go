package run

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
)

func Test051SemanticCounselNative(t *testing.T) {
	for _, variant := range []struct {
		profile      string
		roles        int
		zero, repeat bool
	}{{"aria", 1, false, false}, {"contrasto", 3, false, false}, {"ode", 5, false, false}, {"aria", 1, true, false}, {"aria", 1, false, true}} {
		name := variant.profile
		if variant.zero {
			name += "-zero"
		}
		if variant.repeat {
			name += "-repeat"
		}
		t.Run(name, func(t *testing.T) {
			_, path, state := questionNativeToGeneration051(t, variant.profile, variant.zero)
			reader := mustReader(t, path)
			text := "Require repeatability and a separately fixed correctness oracle for this correction."
			if variant.repeat {
				text = "For this correction, require repeatability only; keep correctness unproven."
			}
			var answers []deliberate.SemanticTextAnswer
			if !variant.zero {
				brief := questionAnswerBrief051(t, path)
				response := questionAnswerResponse051(brief, text)
				answers = response.Answers
				result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, response)
				if err != nil || result.Outcome == "failed" {
					t.Fatalf("Cue: %+v %v", result, err)
				}
			}
			// One-invocation boundary semantics: the answer Cue (or the
			// zero-cap seed) completes Counsel itself, so the role call count
			// is asserted from the Counsel step's own authorized calls.
			for turn := 0; turn < 5; turn++ {
				state = readRunState(t, path)
				if state.PendingInteraction != nil {
					break
				}
				result, err := (Service{}).Continue(context.Background(), path)
				if err != nil || result.Outcome == "failed" {
					t.Fatalf("Counsel continuation: %+v %v", result, err)
				}
			}
			state = readRunState(t, path)
			if state.PendingInteraction == nil {
				t.Fatal("Counsel did not publish portfolio")
			}
			admitted, err := ReadReducedRunLogV2(reader, path)
			if err != nil {
				t.Fatal(err)
			}
			if admitted.State.Interactions[state.PendingInteraction.InteractionRef].Presentation != "framing_portfolio" {
				t.Fatalf("unexpected Counsel boundary: %+v", state.PendingInteraction)
			}
			step := stepByRef(&state, "framing_counsel")
			counselCalls := 0
			for _, entry := range admitted.Entries {
				if entry.Kind == "call_authorized" && entry.Facts["step"] == "framing_counsel" {
					counselCalls++
				}
			}
			if step == nil || step.Status != "completed" || counselCalls != variant.roles {
				t.Fatalf("Counsel role call count or completion lost: %+v", step)
			}
			ref, ok := publishedStepOutput(step, "chorus-review.counsel-wave.v1")
			if !ok {
				t.Fatal("missing Counsel wave")
			}
			wave, err := readJSON[counselWaveResultV8](reader, ref)
			if err != nil {
				t.Fatal(err)
			}
			if len(wave.Roles) != variant.roles || wave.FactsRef != step.Inputs[0].Content {
				t.Fatal("published semantic handoff/role wave lost")
			}
			if variant.zero {
				if wave.PacketRef != nil {
					t.Fatal("cap0 invented answer packet")
				}
			} else {
				packetRef, _ := questionAnswerPacket051(t, path)
				if wave.PacketRef == nil || *wave.PacketRef != packetRef {
					t.Fatal("Counsel wave lost semantic answer packet provenance")
				}
			}
			for _, role := range wave.Roles {
				envelope, err := readJSON[request.ExecutorRequestV8](reader, role.RequestRef)
				if err != nil {
					t.Fatal(err)
				}
				if envelope.ResponseContract.ModelCallBinding.ContextRef != catalog.ContextProblemCounsel || envelope.RoleID != role.RoleID {
					t.Fatal("Counsel request has wrong role/context")
				}
				var task request.CounselTaskInput
				raw := envelope.RequestSuffixParts[1].Content
				if err = json.Unmarshal(raw, &task); err != nil {
					t.Fatal(err)
				}
				if task.OwnBallot == nil || task.OwnBallot.RoleRef != role.RoleID || len(task.Findings) == 0 || !variant.zero && task.QuestionContext == nil || bytes.Contains(raw, []byte(`"role_positions"`)) {
					t.Fatal("active Counsel lost original ballots or includes generated positions")
				}
				if variant.zero {
					if task.QuestionContext != nil || bytes.Contains(raw, []byte("question_context")) {
						t.Fatal("cap0 request fabricated questions/answers")
					}
				} else if !reflect.DeepEqual(task.QuestionContext.Answers, answers) {
					t.Fatal("native request changed answer text")
				}
				value, err := readJSON[deliberate.ProblemCounselV2](reader, role.ResponseRef)
				if err != nil {
					t.Fatal(err)
				}
				if len(value.Items) != 1 {
					t.Fatal("unexpected fixture Problem count")
				}
				p := value.Items[0]
				if p.Priority.Value != "medium" || p.Effort.Estimate != "unknown" {
					t.Fatal("fixture answer pooled or replaced independent ratings")
				}
				if variant.repeat {
					if len(p.Advice) != 2 || !strings.Contains(p.Note, "correctness unproven") {
						t.Fatal("limited semantic answer ignored")
					}
				} else if len(p.Advice) != 3 {
					t.Fatal("expected fixture advice absent")
				}
				if !variant.zero {
					for _, a := range p.Advice {
						if !strings.Contains(a.Rationale, text) {
							t.Fatal("native Counsel ignored recorded answer")
						}
					}
				}
			}
			before := questionAnswerLog051(t, path)
			result, err := (Service{}).Continue(context.Background(), path)
			if err != nil || result.Outcome == "failed" || !bytes.Equal(before, questionAnswerLog051(t, path)) {
				t.Fatalf("portfolio reopen changed committed state: %+v %v", result, err)
			}
		})
	}
}
