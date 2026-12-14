package report

import (
	"bytes"
	"testing"

	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

func TestQuestionsReportCauseRequiresCapturedPolicyResultAndClosure(t *testing.T) {
	for _, name := range []string{"disabled", "disabled-before-closure", "disabled-missing-wave", "disabled-with-question-owner", "empty", "empty-before-closure", "empty-missing-result", "empty-null-result", "empty-missing-context", "empty-foreign-context", "empty-context-unavailable", "empty-failed", "positive-missing", "positive-interrupted", "positive-nonempty", "nil-policy", "negative-policy", "foreign-owner"} {
		t.Run(name, func(t *testing.T) {
			f := newFixture()
			cap := 3
			if bytes.HasPrefix([]byte(name), []byte("disabled")) {
				cap = 0
			}
			profile := map[string]any{"framing_strategy": "component_preserving_chorus", "question_max_immediate": cap}
			if name == "nil-policy" {
				delete(profile, "question_max_immediate")
			}
			if name == "negative-policy" {
				profile["question_max_immediate"] = -1
			}
			configuration := f.blobs.put(map[string]any{"configuration_resolution_schema": run.ConfigurationResolutionArtifactV8, "effective_profile": profile})
			f.state.Configuration.Resolution = run.ArtifactRef{ArtifactType: run.ConfigurationResolutionArtifactV8, Content: configuration}
			wave := f.blobs.put(map[string]any{"wave_schema": "chorus-review.raw-ballot-wave.v2", "ballot_refs": []store.ContentRef{}})
			ballots := run.StepState{StepRef: "framing_ballots", StageRef: "framing", Status: "completed", Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.raw-ballot-wave.v2", Content: wave}}}
			questionnaire := f.blobs.put(map[string]any{"questions": []any{}})
			if name == "empty-null-result" {
				questionnaire = f.blobs.put(map[string]any{"questions": nil})
			}
			if name == "positive-nonempty" {
				questionnaire = f.blobs.put(map[string]any{"questions": []any{map[string]any{"question_ref": "q"}}})
			}
			context := f.blobs.put(map[string]any{"presentation_schema": "chorus-review.semantic-question-presentation.v1", "questionnaire_ref": questionnaire, "ballot_wave_ref": wave, "presented_question_refs": []any{}})
			if name == "empty-foreign-context" {
				context = f.blobs.put(map[string]any{"questionnaire_ref": wave, "presented_question_refs": []any{}})
			}
			questions := run.StepState{StepRef: "framing_questions", StageRef: "framing", Status: "completed", Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.semantic-framing-questions.v1", Content: questionnaire}, {ArtifactType: "chorus-review.semantic-question-presentation.v1", Content: context}}}
			outcomes := map[string]string{"framing_ballots": "completed", "framing_questions": "completed"}
			switch name {
			case "disabled-before-closure":
				ballots.Status = "running"
				delete(outcomes, "framing_ballots")
			case "disabled-missing-wave":
				ballots.Outputs = nil
			case "empty-before-closure":
				questions.Status = "running"
				delete(outcomes, "framing_questions")
			case "empty-missing-result":
				questions.Outputs = questions.Outputs[1:]
			case "empty-missing-context":
				questions.Outputs = questions.Outputs[:1]
			case "empty-context-unavailable":
				delete(f.blobs, context.BlobRef)
			case "empty-failed":
				questions.Status = "failed"
				outcomes["framing_questions"] = "failed"
			case "positive-interrupted":
				questions.Status = "running"
				questions.Outputs = nil
				delete(outcomes, "framing_questions")
			case "foreign-owner":
				questions.StageRef = "options"
			}
			f.state.Steps = []run.StepState{ballots}
			if cap != 0 && name != "positive-missing" || name == "disabled-with-question-owner" {
				f.state.Steps = append(f.state.Steps, questions)
			}
			snapshot := f.snapshot(f.state, false)
			snapshot.StepOutcomes = outcomes
			rendered, err := renderProjection(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			disabled := bytes.Contains(rendered, []byte("Questions are disabled by the captured profile."))
			empty := bytes.Contains(rendered, []byte("Questions generation returned an empty result."))
			if disabled != (name == "disabled") || empty != (name == "empty") {
				t.Fatalf("cause inferred beyond actual captured policy/selected result/closure: disabled=%v empty=%v", disabled, empty)
			}
		})
	}
}
