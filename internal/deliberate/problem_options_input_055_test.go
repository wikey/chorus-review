package deliberate

import (
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// Test055SelectedGuidanceIngress verifies the E-14 ingress oracles: a newly
// submitted Options-input answer binds its guidance and exclusion provenance
// to qualified presented item and bundle references — a foreign item, a
// foreign contribution (another role's) or an unlisted reference is refused
// without materializing work — the submitted inputs cover the resulting build
// Problems exactly once in portfolio order, and assigned-mode exploration
// scarcity demands distinct guidance references.
func Test055SelectedGuidanceIngress(t *testing.T) {
	contribution := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("c", 64)}
	foreign := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("f", 64)}
	// The presented inventory after a classified v2 presentation: every
	// assessed item, its advice, and the bundle identities that joined the
	// inventory so submitted bundle provenance resolves.
	presented := []CounselItemRef{
		{ContributionRef: contribution, ItemRef: "perspective"},
		{ContributionRef: contribution, ItemRef: "problem-joint"},
		{ContributionRef: contribution, ItemRef: "advice-1"},
		{ContributionRef: contribution, ItemRef: "problem-standalone"},
		{ContributionRef: contribution, ItemRef: "advice-2"},
		{ContributionRef: contribution, ItemRef: "bundle-1"},
	}
	complete := ProblemV1{ProblemRef: "problem-joint", Purpose: "purpose", Outcome: "outcome", Boundaries: "boundaries", FindingRefs: []string{"finding-1", "finding-2"}, Disposition: "build", DispositionRationale: "why"}
	response := func(inputs []ProblemOptionsInputV1) ProblemOptionsInputResponseV1 {
		return ProblemOptionsInputResponseV1{Action: "authorize_complete_options_input", ProblemPortfolioMaterializationInput: ProblemPortfolioMaterializationInput{Portfolio: &ProblemPortfolioV1{Strategy: "Resolve each selected finding with an explicitly scoped verification correction.", ProblemCountRationale: "One Problem per independent finding.", Problems: []ProblemV1{complete}}}, Inputs: inputs}
	}
	submitted := ProblemOptionsInputV1{Problem: complete, Guidance: []ProblemGuidanceSelection{
		{GuidanceRef: "guidance-1", ProblemRef: "problem-joint", Text: "The operator's guidance.", Qualifications: []string{"Do not infer approval beyond the recorded answer."}, Use: "exploration", CounselRefs: []CounselItemRef{{ContributionRef: contribution, ItemRef: "problem-joint"}, {ContributionRef: contribution, ItemRef: "bundle-1"}}},
		{GuidanceRef: "guidance-2", ProblemRef: "problem-joint", Text: "The operator's second guidance.", Use: "direction", CounselRefs: []CounselItemRef{{ContributionRef: contribution, ItemRef: "advice-1"}}},
	}, Exclusions: []ProblemExclusion{{ExclusionRef: "e-1", ProblemRef: "problem-joint", ExcludedMeaning: "Exclude the optional caching experiment.", CounselRefs: []CounselItemRef{{ContributionRef: contribution, ItemRef: "problem-standalone"}}}}}

	t.Run("qualified_item_and_bundle_references_survive", func(t *testing.T) {
		_, inputs, err := MaterializeProblemOptionsInputs(response([]ProblemOptionsInputV1{submitted}), nil, nil, []string{"finding-1", "finding-2"}, presented)
		if err != nil {
			t.Fatal(err)
		}
		if len(inputs) != 1 || inputs[0].Guidance[0].CounselRefs[1].ItemRef != "bundle-1" {
			t.Fatalf("qualified provenance lost: %+v", inputs)
		}
		if inputs[0].Exclusions[0].ExcludedMeaning != "Exclude the optional caching experiment." {
			t.Errorf("submitted exclusion wording changed: %+v", inputs[0].Exclusions)
		}
	})

	t.Run("foreign_item_refused", func(t *testing.T) {
		bad := submitted
		bad.Guidance = []ProblemGuidanceSelection{{GuidanceRef: "guidance-1", ProblemRef: "problem-joint", Text: "guidance", Use: "explore", CounselRefs: []CounselItemRef{{ContributionRef: contribution, ItemRef: "unlisted-item"}}}}
		if _, _, err := MaterializeProblemOptionsInputs(response([]ProblemOptionsInputV1{bad}), nil, nil, []string{"finding-1", "finding-2"}, presented); err == nil || !strings.Contains(err.Error(), "not a presented counsel item") {
			t.Fatalf("foreign item accepted: %v", err)
		}
	})

	t.Run("foreign_contribution_refused", func(t *testing.T) {
		// The same item identity under another role's contribution ref is a
		// foreign provenance pair, not the operator's role-local source.
		bad := submitted
		bad.Guidance = []ProblemGuidanceSelection{{GuidanceRef: "guidance-1", ProblemRef: "problem-joint", Text: "guidance", Use: "explore", CounselRefs: []CounselItemRef{{ContributionRef: foreign, ItemRef: "problem-joint"}}}}
		if _, _, err := MaterializeProblemOptionsInputs(response([]ProblemOptionsInputV1{bad}), nil, nil, []string{"finding-1", "finding-2"}, presented); err == nil || !strings.Contains(err.Error(), "not a presented counsel item") {
			t.Fatalf("foreign contribution accepted: %v", err)
		}
	})

	t.Run("inputs_cover_builds_once_in_order", func(t *testing.T) {
		if _, _, err := MaterializeProblemOptionsInputs(response(nil), nil, nil, []string{"finding-1", "finding-2"}, presented); err == nil || !strings.Contains(err.Error(), "exactly once") {
			t.Fatalf("missing input accepted: %v", err)
		}
	})

	t.Run("assigned_scarcity_demands_distinct_refs", func(t *testing.T) {
		allocated, err := AllocateProblemOptionsAssignedTilts(submitted, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(allocated) != 1 || allocated[0].GuidanceRef != "guidance-1" {
			t.Fatalf("allocated=%+v", allocated)
		}
		repeated := submitted
		repeated.Guidance = []ProblemGuidanceSelection{
			{GuidanceRef: "guidance-1", ProblemRef: "problem-joint", Text: "first", Use: "exploration"},
			{GuidanceRef: "guidance-1", ProblemRef: "problem-joint", Text: "second", Use: "exploration"},
		}
		if _, err := AllocateProblemOptionsAssignedTilts(repeated, 2); err == nil || !strings.Contains(err.Error(), "distinct") {
			t.Fatalf("repeated reference accepted: %v", err)
		}
	})
}
