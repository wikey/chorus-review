package report

import (
	"encoding/json"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// counsel055Sentinel is one role's recorded v2 Counsel value whose
// classification and finding partition would FAIL fresh admission: its first
// item names a foreign finding and both items repeat the same coverage. The
// evidence readers must still reach every original, support and bundle
// location from the stored bytes — repeat admission would reject the value,
// so a hidden second admission fails this test.
func counsel055Sentinel(t *testing.T, blobs fakeBlobs, put func(any) store.ContentRef) (deliberate.ProblemCounselV2, map[string]store.ContentRef) {
	t.Helper()
	support := map[string]store.ContentRef{
		"perspective": put(map[string]any{"text": "perspective source"}),
		"item":        put(map[string]any{"text": "Problem source"}),
		"advice":      put(map[string]any{"text": "advice source"}),
	}
	value := deliberate.ProblemCounselV2{
		Perspective: deliberate.ProblemCounselPerspective{ItemRef: "perspective", Text: "Keep the decision space explicit.", SupportRefs: []deliberate.CounselSourceLocation{{ContentRef: support["perspective"], Pointer: "/text"}}},
		Items: []deliberate.ProblemCounselItem{
			{ItemRef: "problem-joint", FindingRefs: []string{"finding-1", "finding-foreign"}, ResolutionBasis: "answer_directed", Disposition: deliberate.CounselAssessment{Value: "build", Rationale: "rationale"}, Priority: deliberate.CounselAssessment{Value: "high", Rationale: "rationale"}, Effort: deliberate.CounselEffort{Estimate: "unknown", Basis: "basis", Uncertainty: "uncertainty"}, Advice: []deliberate.ProblemCounselAdvice{{ItemRef: "advice-1", Text: "advice", Rationale: "rationale", SupportRefs: []deliberate.CounselSourceLocation{{ContentRef: support["advice"], Pointer: "/text"}}}}, SupportRefs: []deliberate.CounselSourceLocation{{ContentRef: support["item"], Pointer: "/text"}}},
			{ItemRef: "problem-repeat", FindingRefs: []string{"finding-1"}, ResolutionBasis: "investigation_led", Disposition: deliberate.CounselAssessment{Value: "defer", Rationale: "rationale"}, Priority: deliberate.CounselAssessment{Value: "low", Rationale: "rationale"}, Effort: deliberate.CounselEffort{Estimate: "unknown", Basis: "basis", Uncertainty: "uncertainty"}},
		},
		Bundles: []deliberate.ProblemCounselBundle{{BundleRef: "bundle-1", ItemRefs: []string{"problem-joint", "problem-repeat"}, Rationale: "Both corrections touch the same release boundary.", Boundaries: "Each item keeps its own disposition and priority."}},
	}
	// Prove the sentinel property against the real fresh-admission policy.
	if err := deliberate.ValidateAdmittedProblemCounselV2(value, []string{"finding-1"}, map[string]int{"high": 1, "low": 100}); err == nil {
		t.Fatal("sentinel must fail fresh admission to detect a hidden second admission")
	}
	return value, support
}

// Test055CounselRecordedEvidence covers the report-side E-19 consumers over a
// fresh recorded v2 run: the report adapter navigates the admitted v2 roots,
// and the typed report references keep every original, bound-support and
// bundle location reachable from a stored admitted sentinel whose
// classification and partition would fail fresh admission — without any
// decoder, policy or note-sufficiency gate. The live/capture/archive consumer
// cases live in internal/run.
func Test055CounselRecordedEvidence(t *testing.T) {
	f := newFixture()
	f.state.Configuration.Resolution.ArtifactType = run.ConfigurationResolutionArtifactV8
	put := func(value any) store.ContentRef { return f.blobs.put(value) }
	value, support := counsel055Sentinel(t, f.blobs, put)
	payloadWire, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	payload := put(json.RawMessage(payloadWire))
	request := put(map[string]any{"request_schema": "chorus-review.executor-request.v8"})
	admission := put(map[string]any{"admission_schema": "chorus-review.model-call-admission.v1", "request_ref": request, "structured_value_ref": payload})
	wave := put(map[string]any{"wave_schema": "chorus-review.counsel-wave.v1", "roles": []any{map[string]any{"role_id": "reviewer", "admission_ref": admission, "response_ref": payload, "request_ref": request}}})
	location := func(pointer string) map[string]any { return map[string]any{"payload_ref": payload, "pointer": pointer} }
	presentation := put(map[string]any{
		"schema": "chorus-review.problem-portfolio-brief.v1", "origin": "counsel_wave", "origin_root": wave,
		"contributions": []any{map[string]any{
			"kind": "counsel", "contribution_ref": admission, "payload_ref": payload, "role": "reviewer",
			"items": []any{
				map[string]any{"item_ref": "problem-joint", "kind": "problem", "problem_ref": "problem-joint", "location": location("/items/0")},
				map[string]any{"item_ref": "advice-1", "kind": "advice", "problem_ref": "problem-joint", "location": location("/items/0/advice/0")},
				map[string]any{"item_ref": "problem-repeat", "kind": "problem", "problem_ref": "problem-repeat", "location": location("/items/1")},
				map[string]any{"item_ref": "bundle-1", "kind": "bundle", "location": location("/bundles/0")},
			},
			"problem_origins": []any{map[string]any{"problem_ref": "problem-joint", "field": "resolution_basis", "location": location("/items/0/resolution_basis")}},
			"bundles": []any{map[string]any{
				"bundle_ref": "bundle-1", "item_refs": []string{"problem-joint", "problem-repeat"},
				"rationale": location("/bundles/0/rationale"), "boundaries": location("/bundles/0/boundaries"), "location": location("/bundles/0"),
			}},
		}},
	})
	state := f.state
	state.Steps = append(state.Steps, run.StepState{StepRef: "framing_portfolio", StageRef: "framing", Status: "awaiting_input", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.problem-portfolio-brief.v1", Content: presentation}}, Diagnostics: []run.ArtifactRef{}})
	state.Run.Status = "awaiting_input"
	state.PendingInteraction = &run.PendingInteraction{InteractionRef: "interaction-000001", Brief: presentation}

	t.Run("report", func(t *testing.T) {
		index := collectEvidence(f.snapshot(state, false))
		if index == nil {
			t.Fatal("report evidence index is empty")
		}
		for _, ref := range []store.ContentRef{wave, payload, admission, presentation, support["perspective"], support["item"], support["advice"]} {
			if index.items[blobKey(ref.BlobRef)] == nil {
				t.Errorf("report lost %s", ref.BlobRef)
			}
		}
	})
	t.Run("report-references", func(t *testing.T) {
		index := collectEvidence(f.snapshot(state, false))
		// Every v2 original, support and bundle location stays reachable from
		// the stored sentinel: payload, wave, admission, request, the three
		// bound support blobs, and the bundle/item/origin payload pointers.
		reachable := map[string]bool{}
		for key := range index.items {
			reachable[key[len("blob:"):]] = true
		}
		for name, ref := range map[string]store.ContentRef{"wave": wave, "payload": payload, "admission": admission, "request": request, "support-perspective": support["perspective"], "support-item": support["item"], "support-advice": support["advice"]} {
			if !reachable[ref.BlobRef] {
				t.Errorf("%s location not reachable from the recorded sentinel", name)
			}
		}
		// The sentinel value is stored unchanged: a fresh admission would
		// reject it, so reaching these locations proves no decoder, policy or
		// note-sufficiency gate ran on the path.
		stored, err := f.blobs.ReadBlob(payload)
		if err != nil {
			t.Fatal(err)
		}
		var reloaded deliberate.ProblemCounselV2
		if err := json.Unmarshal(stored, &reloaded); err != nil {
			t.Fatal(err)
		}
		if reloaded.Items[0].FindingRefs[1] != "finding-foreign" || reloaded.Bundles[0].BundleRef != "bundle-1" {
			t.Errorf("stored sentinel changed: %+v", reloaded)
		}
	})
}
