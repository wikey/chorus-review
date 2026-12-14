package report

import (
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/run"
)

// completedReviewFixture extends the synthetic report fixture with the
// factual completion shape: a settled Review step publishing its normalized
// findings and final candidate, plus the closed review_completion step
// carrying the reference-only completion record.
func completedReviewFixture(t *testing.T) (fixture, run.State, error) {
	t.Helper()
	f := newFixture()
	value := f.blobs.put([]byte("selected value"))
	candidate := f.blobs.put(map[string]any{
		"candidate_ref": "review-candidate-000001", "candidate_revision": 1,
		"role_branches": []any{
			map[string]any{"role_id": "systems_architect", "source": "provider_attempt", "selected_target_ref": "target-a", "attempts": []any{}, "selected_value_ref": map[string]any{"blob_ref": value.BlobRef, "byte_length": value.ByteLength}},
			map[string]any{"role_id": "qa_contracts_engineer", "source": "operator_response", "selected_target_ref": "target-b", "attempts": []any{}, "selected_value_ref": map[string]any{"blob_ref": value.BlobRef, "byte_length": value.ByteLength}},
			map[string]any{"role_id": "radical_pragmatist", "source": "omitted", "attempts": []any{}},
		},
		"normalized_preview_ref": map[string]any{"blob_ref": f.normalized.BlobRef, "byte_length": f.normalized.ByteLength},
		"composition":            map[string]any{"selected_count": 2, "unresolved_count": 0, "omitted_count": 1, "min_successful_roles": 2, "coherent": true, "approval_ready": true},
	})
	record := f.blobs.put(map[string]any{"completion_schema": "chorus-review.review-completion.v1", "final_candidate_ref": map[string]any{"blob_ref": candidate.BlobRef, "byte_length": candidate.ByteLength}, "processing_outcome": "completed"})
	state := cloneState(f.state)
	state.Steps[0].Status = "running"
	state.Steps[0].Outputs = []run.ArtifactRef{{ArtifactType: "chorus-review.normalized-findings.v1", Content: f.normalized}, {ArtifactType: run.ReviewCandidateArtifactV1, Content: candidate}}
	state.Steps = append(state.Steps, run.StepState{StepRef: "review_completion", StageRef: "review", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: run.ReviewCompletionArtifactV1, Content: record}}, Diagnostics: []run.ArtifactRef{}})
	return f, state, nil
}

// TestReportCarriesTheCompletedReviewResultAndItsAttribution is the T014
// witness that the report's review sections carry the actual completed result
// and its attribution, derived through the reference-only record from the
// admitted candidate, with the completion signal staying the review stage's
// stage_finished outcome.
func TestReportCarriesTheCompletedReviewResultAndItsAttribution(t *testing.T) {
	f, state, err := completedReviewFixture(t)
	if err != nil {
		t.Fatal(err)
	}
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	rendered := string(data)
	if states := sectionStates(rendered); states[3] != complete {
		t.Fatalf("completed review reports section 4 as %s:\n%s", states[3], rendered)
	}
	if !strings.Contains(rendered, "Review completion: processing `\"completed\"`") {
		t.Fatalf("report lost the completed result:\n%s", rendered)
	}
	for _, attribution := range []string{"Role `\"systems_architect\"`: source `\"provider_attempt\"`", "Role `\"qa_contracts_engineer\"`: source `\"operator_response\"`; authority `\"operator_cue\"`", "Role `\"radical_pragmatist\"`: source `\"omitted\"`"} {
		if !strings.Contains(rendered, attribution) {
			t.Fatalf("report lost completed-result attribution %q:\n%s", attribution, rendered)
		}
	}
}

// TestReportCompletionSignalStaysTheStageOutcome is the T014 no-second-signal
// witness: a published completion record without the review stage's
// stage_finished outcome must not flip the report's completion state, so the
// only completion signal remains the recorded stage outcome.
func TestReportCompletionSignalStaysTheStageOutcome(t *testing.T) {
	f, state, err := completedReviewFixture(t)
	if err != nil {
		t.Fatal(err)
	}
	state.Steps[1].Status = "running"
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	if states := sectionStates(string(data)); states[3] != partial {
		t.Fatalf("record presence without the stage outcome signaled completion: %s\n%s", states[3], data)
	}
}
