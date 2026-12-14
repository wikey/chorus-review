package run

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func Test051QuestionPublication(t *testing.T) {
	for _, mode := range []string{"questions_result", "questions_presentation", "questions_requested", "empty_result", "empty_presentation", "empty_closed", "empty_counsel_start", "answered_closed", "answered_counsel_start", "answered_partial_inputs"} {
		t.Run(mode, func(t *testing.T) {
			if strings.HasPrefix(mode, "empty_") {
				t.Setenv("CHORUS_FIXTURE_EMPTY_TASK", "framing-question-generation-000003")
			}
			root, path, complete := questionMCPToGeneration051(t, "aria")
			reader := mustReader(t, path)
			if strings.HasPrefix(mode, "answered_") {
				brief := questionAnswerBrief051(t, path)
				response := questionAnswerResponse051(brief, "Retain the observed limitation and a bounded correction.")
				result, err := questionNativeCue051(t, path, complete.PendingInteraction.InteractionRef, response)
				if err != nil || result.FailureCode != nil {
					t.Fatal("answered setup", result, err)
				}
				complete = readRunState(t, path)
			}
			step := stepByRef(&complete, "framing_questions")
			questionnaire, found := publishedStepOutput(step, catalog.SemanticQuestionsArtifactType)
			if !found {
				t.Fatal("missing generated result")
			}
			presentation, found := publishedStepOutput(step, semanticQuestionPresentationV1)
			if !found {
				t.Fatal("missing presentation")
			}
			resolution, err := readJSON[ConfigurationResolutionV8](reader, complete.Configuration.Resolution.Content)
			if err != nil {
				t.Fatal(err)
			}
			answerSchema, _, err := capturedForwardSchema(reader, resolution, "framing-text-answers-v1")
			if err != nil {
				t.Fatal(err)
			}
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
				if *entry.StepRef == step.StepRef {
					if entry.Kind == "artifact_published" && len(entry.Refs) == 1 && (strings.HasSuffix(mode, "_result") && entry.Refs[0] == questionnaire || strings.HasSuffix(mode, "_presentation") && entry.Refs[0] == presentation) || strings.HasSuffix(mode, "_closed") && entry.Kind == "stage_finished" || mode == "questions_requested" && entry.Kind == "interaction_requested" {
						cut = i + 1
						break
					}
				}
				if *entry.StepRef == "framing_counsel" {
					if strings.HasSuffix(mode, "_counsel_start") && entry.Kind == "stage_started" {
						cut = i + 1
						break
					}
					if mode == "answered_partial_inputs" && entry.Kind == "step_inputs_recorded" {
						if len(entry.Refs) != 2 {
							t.Fatal("expected two-input answered handoff")
						}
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
			}
			if cut == 0 {
				t.Fatal("missing publication boundary", mode)
			}
			lines := bytes.SplitAfter(questionAnswerLog051(t, path), []byte{'\n'})[:cut]
			if partial != nil {
				lines[cut-1] = partial
				t.Log("synthetic one-of-two Counsel input batch, not an original log-line cut")
			}
			prefix := bytes.Join(lines, nil)
			if err = os.WriteFile(filepath.Join(path, store.RunLogV2Name), prefix, 0600); err != nil {
				t.Fatal(err)
			}
			// One-invocation boundary semantics: the empty_ and answered_ cuts
			// truncate Counsel, so Continue re-derives the Counsel tail inside
			// the same invocation and must re-read the recorded Counsel input
			// chain (review record, questionnaire). Only the answer schema and
			// the Questions executor request stay removable as witnesses that
			// re-entry reuses the captured Questions attempt.
			rederive := strings.HasPrefix(mode, "empty_") || strings.HasPrefix(mode, "answered_")
			questionAnswerRemove051(t, reader, answerSchema)
			if !rederive {
				questionAnswerRemove051(t, reader, *reviewAuthorityPinV8(complete))
			}
			requests := 0
			for _, input := range step.Inputs {
				if input.ArtifactType == request.ExecutorRequestSchemaV8 {
					questionAnswerRemove051(t, reader, input.Content)
					requests++
				}
			}
			if requests != 1 {
				t.Fatal("missing exact request removal", requests)
			}
			if !rederive && !strings.HasSuffix(mode, "_result") {
				questionAnswerRemove051(t, reader, questionnaire)
			}
			if strings.HasPrefix(mode, "answered_") && !rederive {
				for _, interaction := range log.State.Interactions {
					if interaction.Presentation == "framing_questions" && interaction.Answer != nil {
						questionAnswerRemove051(t, reader, *interaction.Answer)
					}
				}
			}
			calls := questionAttemptLaunches051(t, root)
			switch mode {
			case "questions_result":
				questionPublicationNeeded051(t, root, path, questionnaire)
			case "questions_presentation":
				questionPublicationNeeded051(t, root, path, presentation)
			case "answered_closed":
				outcome, found := publishedStepOutput(step, semanticQuestionOutcomeV1)
				if !found {
					t.Fatal("missing recorded answer outcome")
				}
				questionPublicationNeeded051(t, root, path, outcome)
			}
			result, err := (Service{}).Continue(context.Background(), path)
			if err != nil || result.FailureCode != nil {
				t.Fatalf("Questions publication %s: %+v %v", mode, result, err)
			}
			current := readRunState(t, path)
			actual := stepByRef(&current, step.StepRef)
			launched := questionAttemptLaunches051(t, root)
			if rederive {
				// The re-derived Counsel dispatch legitimately launches its one
				// fixture member; the Questions re-derivation itself must still
				// reuse the captured attempt without launching.
				launched--
			}
			if !reflect.DeepEqual(actual.Inputs, step.Inputs) || !reflect.DeepEqual(actual.Outputs, step.Outputs) || launched != calls {
				t.Fatal("publication changed captured records or launched")
			}
			if strings.HasPrefix(mode, "questions_") {
				if current.PendingInteraction == nil || current.PendingInteraction.Brief != complete.PendingInteraction.Brief {
					t.Fatal("question brief changed")
				}
				before := questionAnswerLog051(t, path)
				brief := questionAnswerBrief051(t, path)
				result, err = questionNativeCue051(t, path, current.PendingInteraction.InteractionRef, questionAnswerResponse051(brief, "A concrete qualification."))
				if err == nil && result.FailureCode == nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != calls {
					t.Fatal("fresh Cue skipped its missing captured schema")
				}
				if _, err = (Service{}).Continue(context.Background(), path); err != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) {
					t.Fatal("pending publication reopen changed state", err)
				}
				return
			}
			// One-invocation boundary: Continue re-derives the truncated
			// Counsel tail and re-lands on the portfolio operator boundary
			// with the same published substance.
			counsel := stepByRef(&current, "framing_counsel")
			if actual.Status != "completed" || counsel == nil || len(counsel.Attempts) == 0 {
				t.Fatal("recorded Questions missed its re-derived Counsel tail")
			}
			before := stepByRef(&complete, "framing_counsel")
			preMembers, postMembers := []store.ContentRef{}, []store.ContentRef{}
			for _, out := range before.Outputs {
				if out.ArtifactType == catalog.ProblemCounselArtifactType {
					preMembers = append(preMembers, out.Content)
				}
			}
			for _, out := range counsel.Outputs {
				if out.ArtifactType == catalog.ProblemCounselArtifactType {
					postMembers = append(postMembers, out.Content)
				}
			}
			if len(preMembers) == 0 || !reflect.DeepEqual(preMembers, postMembers) {
				t.Fatal("re-derived Counsel lost its published member substance")
			}
			if current.PendingInteraction == nil {
				t.Fatal("re-derived Counsel tail lost its portfolio boundary")
			}
			briefBlob, e := mustReader(t, path).ReadBlob(current.PendingInteraction.Brief)
			if e != nil || !bytes.Contains(briefBlob, []byte(`"family":"framing_portfolio"`)) {
				t.Fatal("re-derived tail stopped on a non-portfolio boundary", e)
			}
		})
	}
}

func questionPublicationNeeded051(t *testing.T, root, path string, ref store.ContentRef) {
	t.Helper()
	blob, err := mustReader(t, path).BlobPath(ref)
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(blob)
	if err != nil {
		t.Fatal(err)
	}
	before, calls := questionAnswerLog051(t, path), questionAttemptLaunches051(t, root)
	if err = os.Remove(blob); err != nil {
		t.Fatal(err)
	}
	_, missing := (Service{}).Continue(context.Background(), path)
	if err = os.WriteFile(blob, body, 0600); err != nil {
		t.Fatal(err)
	}
	if missing == nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != calls {
		t.Fatal("required publication body was guessed or dispatched")
	}
}
