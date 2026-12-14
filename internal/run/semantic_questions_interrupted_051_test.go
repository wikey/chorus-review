package run

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

func Test051QuestionInterruption(t *testing.T) {
	for _, boundary := range []string{"started", "accepted_capture", "failed_capture", "selected", "settled", "failed_settled", "publication_fault"} {
		t.Run(boundary, func(t *testing.T) {
			failed := strings.HasPrefix(boundary, "failed_")
			if failed {
				t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-question-generation-000003")
			}
			root, path, complete := questionMCPToGeneration051(t, "aria")
			launches := func() int {
				data, err := os.ReadFile(filepath.Join(root, "calls"))
				if err != nil {
					t.Fatal(err)
				}
				return bytes.Count(data, []byte("call\n"))
			}
			reader := mustReader(t, path)
			log, err := reader.ReadRunLogV2(path)
			if err != nil {
				t.Fatal(err)
			}
			step := stepByRef(&complete, "framing_questions")
			var attemptRef store.ContentRef
			for _, artifact := range step.Attempts {
				if artifact.ArtifactType == "chorus-review.inference-attempt.v2" {
					attemptRef = artifact.Content
				}
			}
			wire, err := readJSON[inferenceAttemptWire](reader, attemptRef)
			if err != nil {
				t.Fatal(err)
			}
			questionnaire, hadQuestionnaire := publishedStepOutput(step, catalog.SemanticQuestionsArtifactType)
			cut := 0
			for i, entry := range log.Entries {
				if entry.StepRef != nil && *entry.StepRef == "framing_questions" {
					if boundary == "started" && entry.Kind == "attempt_started" || boundary == "publication_fault" && entry.Kind == "call_authorized" || (boundary == "accepted_capture" || boundary == "failed_capture") && entry.Kind == "attempt_artifacts_recorded" || (boundary == "settled" || boundary == "failed_settled") && entry.Kind == "wave_settled" {
						cut = i + 1
						break
					}
				}
				if boundary == "selected" && entry.Kind == "assignment_recorded" {
					for _, ref := range entry.Refs {
						if ref == attemptRef {
							cut = i + 1
						}
					}
					if cut != 0 {
						break
					}
				}
			}
			if cut == 0 {
				t.Fatal("missing exact Questions cut", boundary)
			}
			calls := launches()
			raw := questionAnswerLog051(t, path)
			if err = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(bytes.SplitAfter(raw, []byte{'\n'})[:cut], nil), 0600); err != nil {
				t.Fatal(err)
			}
			if boundary == "started" || boundary == "accepted_capture" || boundary == "failed_capture" {
				// A real produced prefix is legally rewound here. A fresh Cue
				// at this non-pending cut must refuse before the opener repairs
				// the interruption/captured attempt. The existing Continue below
				// remains the matched authorized repair control.
				before := waveManagedSnapshot(t, path)
				answer := writeStructuredCue(t, root, "before-repair-cue.yaml", "interaction-999999", map[string]any{"response_schema": "chorus-review.framing-text-answers.v1", "action": "stop", "questionnaire_ref": questionnaire})
				_, refused := (Service{}).Cue(context.Background(), CueInput{RunPath: path, AnswerPath: answer})
				if refused == nil || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) || launches() != calls {
					t.Fatal("fresh non-pending Cue repaired or changed the native captured prefix before refusal", refused)
				}
			}
			if boundary == "accepted_capture" || boundary == "failed_capture" {
				blob, err := reader.BlobPath(attemptRef)
				if err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(blob)
				if err != nil {
					t.Fatal(err)
				}
				before := questionAnswerLog051(t, path)
				if err = os.Remove(blob); err != nil {
					t.Fatal(err)
				}
				_, missing := (Service{}).Continue(context.Background(), path)
				if err = os.WriteFile(blob, data, 0600); err != nil {
					t.Fatal(err)
				}
				if missing == nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || launches() != calls {
					t.Fatal("missing recorded attempt was guessed or changed committed state")
				}
				questionAnswerRemove051(t, reader, wire.RequestRef)
			}
			uncertain := boundary == "started" || boundary == "publication_fault"
			if boundary == "publication_fault" {
				injected := errors.New("controlled Questions post-call publication fault")
				prior := parallelPublicationFault
				parallelPublicationFault = func(task string) error {
					if strings.HasPrefix(task, "framing-question-generation-") {
						return injected
					}
					return nil
				}
				_, err = (Service{}).Continue(context.Background(), path)
				parallelPublicationFault = prior
				if !errors.Is(err, injected) || launches() != calls+1 {
					t.Fatalf("actual call/publication fault: %v", err)
				}
				calls++
				t.Log("injected publication failure followed a real external call from a deliberately cut unstarted prefix; not a natural-crash witness")
			}
			result, err := (Service{}).Continue(context.Background(), path)
			if err != nil || result.FailureCode != nil {
				t.Fatalf("Questions %s continuation: %+v %v", boundary, result, err)
			}
			current := readRunState(t, path)
			if current.PendingInteraction == nil || launches() != calls {
				t.Fatal("reopen lost its presentation or dispatched inference")
			}
			if uncertain || failed {
				reduced, err := ReadReducedRunLogV2(reader, path)
				if err != nil || reduced.FirstUnreadable != nil {
					t.Fatal("recovery reduction", err, reduced.FirstUnreadable)
				}
				interaction := reduced.State.Interactions[current.PendingInteraction.InteractionRef]
				if interaction.Recovery == nil || len(interaction.Recovery.Failures) != 1 {
					t.Fatal("missing singleton Questions recovery")
				}
				failure := interaction.Recovery.Failures[0]
				if failure.Assignment != wire.AssignmentRef || failure.Target != wire.TargetRef || failure.Step != "framing_questions" || !containsString(failure.Actions, "retry") || !containsString(failure.Actions, "stop") || containsString(failure.Actions, "supply") == uncertain {
					t.Fatalf("recovery lost recorded authority/action honesty: %+v", failure)
				}
				if uncertain {
					if failure.Reason != "interrupted" || len(current.AssignmentExecution.Assignments[failure.AssignmentIndex].AttemptRefs) != 0 {
						t.Fatal("uncertain call fabricated an inference attempt")
					}
				} else {
					row := current.AssignmentExecution.Assignments[failure.AssignmentIndex]
					if len(row.AttemptRefs) != 1 || row.AttemptRefs[0] != attemptRef {
						t.Fatal("failed capture lost its original typed attempt")
					}
				}
			} else {
				value, found := publishedStepOutput(stepByRef(&current, "framing_questions"), catalog.SemanticQuestionsArtifactType)
				if !hadQuestionnaire || !found || value != questionnaire || questionAnswerBrief051(t, path).Facts.QuestionnaireRef != questionnaire {
					t.Fatal("accepted capture changed questionnaire identity")
				}
			}
			before := questionAnswerLog051(t, path)
			if _, err = (Service{}).Continue(context.Background(), path); err != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || launches() != calls {
				t.Fatal("pending reopen changed committed state or calls", err)
			}
		})
	}
}
