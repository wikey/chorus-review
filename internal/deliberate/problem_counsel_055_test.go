package deliberate

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// The v2 decision space: multi-finding items partition the selected finding
// inventory exactly once, resolution bases may mix within one bundle,
// overlapping bundles are legal, the bundle collection is optional, the
// resolution basis is independent of disposition and priority, and the
// boundary never judges whether a rationale supports its classification.
func Test055CounselDecisionSpaceAdmission(t *testing.T) {
	// counsel055SpaceResponse covers three findings with two coherent items:
	// the first two findings share one correction surface, the third stands
	// alone. Bases and bundles are per-case.
	spaceResponse := func(firstBasis, secondBasis string, bundles []any) map[string]any {
		return map[string]any{
			"perspective": map[string]any{"item_ref": "perspective", "text": "Keep the operator's decision space explicit.", "support_refs": []any{"source"}},
			"items": []any{
				map[string]any{
					"item_ref": "joint-item", "finding_refs": []any{"finding-0", "finding-1"}, "resolution_basis": firstBasis,
					"disposition":  map[string]any{"value": "build", "rationale": "The two observations name one correction surface."},
					"priority":     map[string]any{"value": "high", "rationale": "The joint correction blocks a user task."},
					"effort":       map[string]any{"estimate": "unknown", "basis": "The extent is unmeasured.", "uncertainty": "The two findings may hide a third."},
					"support_refs": []any{"source"},
				},
				map[string]any{
					"item_ref": "standalone-item", "finding_refs": []any{"finding-2"}, "resolution_basis": secondBasis,
					"disposition":  map[string]any{"value": "defer", "rationale": "No failed user task is evidenced yet."},
					"priority":     map[string]any{"value": "low", "rationale": "The observation is a latent inconsistency."},
					"effort":       map[string]any{"estimate": "unknown", "basis": "No sizing evidence exists.", "uncertainty": "The work may grow with translation scope."},
					"note":         "Kept explicit because the boundary never infers it.",
					"support_refs": []any{"source"},
				},
			},
			"bundles": bundles,
		}
	}
	admit := func(t *testing.T, value map[string]any) ProblemCounselV2 {
		t.Helper()
		data := counsel051Wire(t, value)
		decoded, err := DecodeProblemCounselV2(data, counsel051Schema(t), counsel051Sources())
		if err != nil {
			t.Fatalf("decision-space Counsel rejected before semantic policy: %v", err)
		}
		if err := ValidateAdmittedProblemCounselV2(decoded, []string{"finding-0", "finding-1", "finding-2"}, map[string]int{"high": 2, "medium": 4, "low": 100}); err != nil {
			t.Fatalf("admitted decision-space Counsel rejected: %v", err)
		}
		return decoded
	}
	oneBundle := []any{map[string]any{"bundle_ref": "joint-bundle", "item_refs": []any{"joint-item", "standalone-item"}, "rationale": "Both corrections touch the same release boundary.", "boundaries": "Each item keeps its own disposition and priority."}}
	overlapping := append(oneBundle, map[string]any{"bundle_ref": "second-bundle", "item_refs": []any{"joint-item", "standalone-item"}, "rationale": "A different joint-consideration reason for the same pair.", "boundaries": "Groupings never carry a bundle-wide rating."})

	t.Run("multi_finding_items", func(t *testing.T) {
		decoded := admit(t, spaceResponse("options_candidate", "investigation_led", oneBundle))
		if !reflect.DeepEqual(decoded.Items[0].FindingRefs, []string{"finding-0", "finding-1"}) || !reflect.DeepEqual(decoded.Items[1].FindingRefs, []string{"finding-2"}) {
			t.Fatalf("multi-finding coverage lost: %+v", decoded.Items)
		}
	})

	t.Run("mixed_bases_one_bundle", func(t *testing.T) {
		decoded := admit(t, spaceResponse("answer_directed", "investigation_led", oneBundle))
		if decoded.Items[0].ResolutionBasis != "answer_directed" || decoded.Items[1].ResolutionBasis != "investigation_led" || decoded.Items[0].Disposition.Value != "build" || decoded.Items[1].Disposition.Value != "defer" {
			t.Fatalf("mixed bases or dispositions lost: %+v", decoded.Items)
		}
	})

	t.Run("overlapping_bundles", func(t *testing.T) {
		decoded := admit(t, spaceResponse("options_candidate", "options_candidate", overlapping))
		if len(decoded.Bundles) != 2 {
			t.Fatalf("overlapping bundles were merged or dropped: %+v", decoded.Bundles)
		}
	})

	t.Run("bundles_optional", func(t *testing.T) {
		absent := spaceResponse("options_candidate", "answer_directed", nil)
		delete(absent, "bundles")
		withEmpty := admit(t, spaceResponse("options_candidate", "answer_directed", []any{}))
		decodedAbsent, err := DecodeProblemCounselV2(counsel051Wire(t, absent), counsel051Schema(t), counsel051Sources())
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateAdmittedProblemCounselV2(decodedAbsent, []string{"finding-0", "finding-1", "finding-2"}, map[string]int{"high": 2, "medium": 4, "low": 100}); err != nil {
			t.Fatalf("absent bundle collection rejected: %v", err)
		}
		if !reflect.DeepEqual(decodedAbsent.Bundles, withEmpty.Bundles) {
			t.Fatalf("absent and empty bundle collections differ: %+v vs %+v", decodedAbsent.Bundles, withEmpty.Bundles)
		}
		absentWire, emptyWire := counsel051Wire(t, decodedAbsent), counsel051Wire(t, withEmpty)
		if string(absentWire) != string(emptyWire) {
			t.Fatal("typed values with no bundles did not re-serialize to the same wire shape")
		}
		var reopened map[string]any
		if err := json.Unmarshal(absentWire, &reopened); err != nil {
			t.Fatal(err)
		}
		if reopened["bundles"] == nil {
			t.Fatal("stored value lost the bundles collection key")
		}
	})

	t.Run("basis_independence", func(t *testing.T) {
		for _, basis := range []string{"answer_directed", "investigation_led", "options_candidate"} {
			for _, disposition := range []string{"build", "defer", "reject"} {
				value := spaceResponse(basis, "options_candidate", nil)
				value["items"].([]any)[0].(map[string]any)["disposition"] = map[string]any{"value": disposition, "rationale": "The disposition is independent of how the resolution will be settled."}
				delete(value, "bundles")
				decoded := admit(t, value)
				if decoded.Items[0].ResolutionBasis != basis || decoded.Items[0].Disposition.Value != disposition {
					t.Fatalf("basis %s with disposition %s was constrained: %+v", basis, disposition, decoded.Items[0])
				}
			}
		}
	})

	t.Run("classification_is_a_proposal", func(t *testing.T) {
		// A thin classification rationale and an operator-free note are
		// admitted verbatim: the boundary never judges how well a rationale
		// supports its resolution basis, and no judge rewrites the proposal.
		value := spaceResponse("investigation_led", "options_candidate", nil)
		delete(value, "bundles")
		decoded := admit(t, value)
		if decoded.Items[0].ResolutionBasis != "investigation_led" {
			t.Fatal("thin classification was rewritten or rejected")
		}
		if decoded.Items[1].Note != "Kept explicit because the boundary never infers it." {
			t.Fatalf("note lost: %q", decoded.Items[1].Note)
		}
	})

	// Bundle-member faults are diagnosed at admission: a member outside
	// this contribution's assessed items, a repeated member, and a grouping
	// below the two-member minimum are all refused.
	t.Run("bundle_member_faults", func(t *testing.T) {
		faults := map[string]map[string]any{
			"foreign_member":  {"bundle_ref": "bundle-1", "item_refs": []any{"joint-item", "foreign-item"}, "rationale": "Both corrections touch the same release boundary.", "boundaries": "Each item keeps its own disposition and priority."},
			"repeated_member": {"bundle_ref": "bundle-1", "item_refs": []any{"joint-item", "joint-item"}, "rationale": "Both corrections touch the same release boundary.", "boundaries": "Each item keeps its own disposition and priority."},
			"single_member":   {"bundle_ref": "bundle-1", "item_refs": []any{"joint-item"}, "rationale": "Both corrections touch the same release boundary.", "boundaries": "Each item keeps its own disposition and priority."},
		}
		for name, bundle := range faults {
			t.Run(name, func(t *testing.T) {
				data := counsel051Wire(t, spaceResponse("options_candidate", "investigation_led", []any{bundle}))
				decoded, err := DecodeProblemCounselV2(data, counsel051Schema(t), counsel051Sources())
				if name != "foreign_member" {
					// The canonical contract itself refuses repeated and
					// one-member groupings before the typed policy runs.
					if err == nil || !strings.Contains(err.Error(), map[string]string{"repeated_member": "are equal", "single_member": "minItems"}[name]) {
						t.Fatalf("bundle-member fault %s was not refused by the canonical contract: %v", name, err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				err = ValidateAdmittedProblemCounselV2(decoded, []string{"finding-0", "finding-1", "finding-2"}, map[string]int{"high": 2, "medium": 4, "low": 100})
				if err == nil {
					t.Fatal("bundle-member fault was admitted")
				}
				want := map[string]string{"foreign_member": "not an assessed item", "repeated_member": "repeats member", "single_member": "at least two distinct members"}
				if !strings.Contains(err.Error(), want[name]) {
					t.Fatalf("bundle-member fault %s was mis-diagnosed: %v", name, err)
				}
			})
		}
	})
}
