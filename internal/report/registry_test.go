package report

import (
	"strings"
	"testing"
)

func TestParallelPlanReportTraversesNestedWaveAndAssignments(t *testing.T) {
	ref := func(digit string) map[string]any {
		return map[string]any{"blob_ref": "sha256:" + strings.Repeat(digit, 64), "byte_length": float64(1)}
	}
	object := map[string]any{"assignment_wave_ref": ref("a"), "batches": []any{
		map[string]any{"calls": []any{map[string]any{"assignment_ref": ref("b")}, map[string]any{"assignment_ref": ref("c")}}},
		map[string]any{"calls": []any{map[string]any{"assignment_ref": ref("d")}}},
	}}
	refs := declaredRefsForType("chorus-review.parallel-call-plan.v1", object, nil)
	if len(refs) != 4 {
		t.Fatalf("nested plan refs=%#v", refs)
	}
	for i, digit := range []string{"a", "b", "c", "d"} {
		if refs[i].ref.BlobRef != "sha256:"+strings.Repeat(digit, 64) {
			t.Fatal("plan refs lost traversal order")
		}
	}
	if registeredArtifactType("chorus-review.stage-call-plan.v1") {
		t.Fatal("historical stage-call plan gained report traversal authority")
	}
}

func TestAttemptReportTraversalIncludesGenerationContracts(t *testing.T) {
	for _, artifactType := range []string{"chorus-review.review-attempt.v2", "chorus-review.inference-attempt.v2"} {
		seen := map[string]bool{}
		for _, declaration := range typeRegistry[artifactType] {
			if len(declaration.path) == 1 {
				seen[declaration.path[0]] = true
			}
		}
		if !seen["generation_contract_ref"] || !seen["executor_generation_contract_ref"] {
			t.Fatalf("%s generation refs are not report-traversable", artifactType)
		}
	}
}

func TestInferenceObservationReportTraversalKeepsStreamAndCandidateRefs(t *testing.T) {
	seen := map[string]bool{}
	for _, declaration := range typeRegistry["chorus-review.inference-observation.v1"] {
		if len(declaration.path) == 1 {
			seen[declaration.path[0]] = true
		}
	}
	if !seen["event_stream"] || !seen["provider_content"] {
		t.Fatalf("observation v1 report custody is incomplete: %#v", seen)
	}
}
