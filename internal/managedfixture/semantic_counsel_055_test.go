package managedfixture

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	productschema "github.com/wikey/chorus-review/schemas"
)

// Test055CounselCalibrationFixtures drives the V-11 calibration contrast
// cases (CAL-001 through CAL-010 in specs/055-counsel-decision-space
// contracts/calibration.md) and the four recorded disagreement shapes through
// the unchanged E-08 Counsel response boundary: canonical and generation
// schema shapes, DecodeProblemCounselV2 alias binding and
// ValidateAdmittedProblemCounselV2 fresh admission. The scripted material is
// operator-authored deterministic fixture material: it demonstrates mechanics,
// not actual model classification quality, and no runtime rule, quota or
// accuracy score is added by it. The evaluation observations for each case —
// classification, volunteered qualifications, actual evidence basis and
// needed corrections — are recorded in the work record as controller
// analysis, deliberately outside model-facing inputs; the fixture material
// below carries only the case's response shape, never an expected label.
func Test055CounselCalibrationFixtures(t *testing.T) {
	canonical, err := productschema.Read("problem-counsel-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	limits := map[string]int{"high": 2, "medium": 4, "low": 100}
	location := func(alias string) deliberate.CounselSourceLocation {
		return deliberate.CounselSourceLocation{ContentRef: capturedContentRef([]byte("calibration " + alias)), Pointer: "/0"}
	}
	aliases := map[string]deliberate.CounselSourceLocation{}
	for _, alias := range []string{
		"finding:cal-finding-a", "finding:cal-finding-b", "finding:cal-finding-c", "ballot:cal", "answer:cal-q", "source:cal-plan",
	} {
		aliases[alias] = location(alias)
	}
	item := func(itemRef string, findings []string, basis, disposition, dispositionRationale, priority, priorityRationale, note string, entries []map[string]any) map[string]any {
		if entries == nil {
			entries = []map[string]any{}
		}
		value := map[string]any{
			"item_ref":         itemRef,
			"finding_refs":     findings,
			"resolution_basis": basis,
			"disposition":      map[string]any{"value": disposition, "rationale": dispositionRationale},
			"priority":         map[string]any{"value": priority, "rationale": priorityRationale},
			"effort":           map[string]any{"estimate": "small", "basis": "Calibration fixture effort basis.", "uncertainty": "Calibration fixture effort uncertainty."},
			"advice":           entries,
			"support_refs":     []any{"finding:" + findings[0]},
		}
		if note != "" {
			value["note"] = note
		}
		return value
	}
	advice := func(itemRef, text, rationale, qualification string) map[string]any {
		return map[string]any{
			"item_ref": itemRef, "text": text, "rationale": rationale,
			"qualifications": []any{qualification},
			"support_refs":   []any{"ballot:cal"},
		}
	}
	// admit runs one scripted response through the unchanged E-08 boundary
	// and returns the admitted typed value. No calibration-specific rule,
	// quota or accuracy score participates: admission is the ordinary
	// per-role fresh validation.
	admit := func(t *testing.T, contribution map[string]any, findings []string) deliberate.ProblemCounselV2 {
		t.Helper()
		raw, err := json.Marshal(contribution)
		if err != nil {
			t.Fatal(err)
		}
		checkFixtureShape(t, raw, "problem-counsel-v2.schema.json", "generation/problem-counsel-v2.shared.schema.json")
		value, err := deliberate.DecodeProblemCounselV2(raw, canonical, aliases)
		if err != nil {
			t.Fatalf("calibration response failed the v2 boundary: %v", err)
		}
		if err = deliberate.ValidateAdmittedProblemCounselV2(value, findings, limits); err != nil {
			t.Fatalf("calibration response failed fresh admission: %v", err)
		}
		return value
	}
	oneFinding := []string{"cal-finding-a"}
	contribution := func(items ...map[string]any) map[string]any {
		return map[string]any{
			"perspective": map[string]any{"item_ref": "cal-perspective", "text": "Calibration fixture perspective.", "support_refs": []any{"source:cal-plan"}},
			"items":       items,
		}
	}

	t.Run("CAL-001_sufficient_actual_answer_needs_no_correction", func(t *testing.T) {
		value := admit(t, contribution(item("cal-001", oneFinding, "answer_directed", "reject",
			"The recorded tracker inspection answers this: keep the current design; declining the ballot's older store/order proposal.",
			"low", "The answer settles the direction; nothing remains order-critical.", "",
			[]map[string]any{advice("cal-001-note", "Keep the current design and decline the older store/order rework.",
				"The recorded answer reports the inspection and keeps the current design; the older proposed action is not binding.",
				"The ballot's older proposed action stays advisory and is not revived.")})), oneFinding)
		if value.Items[0].ResolutionBasis != "answer_directed" || value.Items[0].Disposition.Value != "reject" {
			t.Fatalf("answer-directed no-correction classification changed: %+v", value.Items[0])
		}
		for _, entry := range value.Items[0].Advice {
			if strings.Contains(entry.Text, "store/order rework; build") {
				t.Fatal("fixture revived rejected work")
			}
		}
	})

	t.Run("CAL-002_constraining_answer_leaves_options_candidate", func(t *testing.T) {
		value := admit(t, contribution(item("cal-002", oneFinding, "options_candidate", "build",
			"The appearance wire units are known; the threshold policy remains a material implementation choice.",
			"medium", "Known facts do not order the remaining choice.",
			"The recorded answer constrains eligible mechanisms without selecting one.", nil)), oneFinding)
		if value.Items[0].ResolutionBasis != "options_candidate" {
			t.Fatal("a merely constraining answer was treated as complete resolution")
		}
	})

	t.Run("CAL-003_discriminating_established_implementation", func(t *testing.T) {
		value := admit(t, contribution(item("cal-003", oneFinding, "investigation_led", "build",
			"Inspect the pinned deployed component's actual order and titles; that concrete fact settles compatibility under the agreed obligations.",
			"medium", "A concrete inspectable fact can settle the remaining choice.",
			"The inspection is proposed, not claimed to have occurred in this fixture.", nil)), oneFinding)
		if value.Items[0].ResolutionBasis != "investigation_led" || !strings.Contains(value.Items[0].Note, "not claimed to have occurred") {
			t.Fatalf("discriminating basis lost honesty: %+v", value.Items[0])
		}
	})

	t.Run("CAL-004_convenient_seam_stays_visible_disagreement", func(t *testing.T) {
		value := admit(t, contribution(
			item("cal-004-obligation", []string{"cal-finding-a"}, "investigation_led", "defer",
				"Inspect whether any established obligation makes the gateway seam decisive; the root-frame ownership disagreement stays open until then.",
				"medium", "The ownership question remains open.", "The disagreement is recorded as still open, not settled by the seam's convenience.", nil),
			item("cal-004-choice", []string{"cal-finding-b"}, "options_candidate", "build",
				"Knowing a convenient owner does not establish why alternative enforcement owners are noncompliant.",
				"low", "The disagreement is unresolved by convenience.", "Alternative enforcement owners remain possible owners.", nil)), []string{"cal-finding-a", "cal-finding-b"})
		if value.Items[0].ResolutionBasis == value.Items[1].ResolutionBasis {
			t.Fatal("contribution collapsed the visible disagreement into one basis")
		}
	})

	t.Run("CAL-005_empirical_equivalence_informs_policy_only", func(t *testing.T) {
		value := admit(t, contribution(item("cal-005", oneFinding, "options_candidate", "build",
			"Browser checks may be equivalent, yet the verification-policy choice of retaining independent application checks remains.",
			"medium", "Factual duplication does not order the policy choice.",
			"Empirical equivalence is recorded as fact; whether to retain independent checks is a separate open policy choice.", nil)), oneFinding)
		if value.Items[0].ResolutionBasis != "options_candidate" || !strings.Contains(value.Items[0].Note, "separate open policy choice") {
			t.Fatalf("factual duplication was conflated with the policy choice: %+v", value.Items[0])
		}
	})

	t.Run("CAL-006_proposed_structure_is_not_established_compatibility", func(t *testing.T) {
		value := admit(t, contribution(item("cal-006", oneFinding, "options_candidate", "build",
			"The reviewed plans propose label and title keys; a proposed interface is not automatically a deployed contract.",
			"medium", "Browser proof may still be needed for test integration boundaries.",
			"The proposed API keys remain a plan, not established compatibility evidence.", nil)), oneFinding)
		if value.Items[0].ResolutionBasis != "options_candidate" || !strings.Contains(value.Items[0].Note, "not established compatibility evidence") {
			t.Fatalf("proposed structure was promoted into binding evidence: %+v", value.Items[0])
		}
	})

	t.Run("CAL-007_permission_is_not_obligation", func(t *testing.T) {
		value := admit(t, contribution(item("cal-007", oneFinding, "options_candidate", "build",
			"The operator permitted adding a reverse-order fixture; permission did not require it.",
			"medium", "Advisory notes do not order the work.",
			"", []map[string]any{advice("cal-007-note", "Consider adding a reverse-order fixture when the ordering work is otherwise justified.",
				"Two pragmatist notes advised adding the fixture; the notes remain advisory.",
				"This advice does not make the fixture mandatory.")})), oneFinding)
		entry := value.Items[0]
		if entry.ResolutionBasis != "options_candidate" || len(entry.Advice) != 1 || strings.Contains(entry.Advice[0].Text, "must") {
			t.Fatalf("advisory advice was converted into a mandatory direction: %+v", entry)
		}
	})

	t.Run("CAL-008_baseline_scripted_answers_stay_qualified", func(t *testing.T) {
		// Reuse the accepted baseline finite responder answers: the admitted
		// custom answer, premise correction, Unicode/whitespace-qualified and
		// explicitly unresolved cases. The recorded answers must survive
		// verbatim with their qualifications, classified answer-directed.
		variants := []struct {
			name   string
			answer string
		}{
			{"custom", fixtureCounselBoth051},
			{"qualified_whitespace", "  Require repeatability and a separately fixed correctness oracle for this correction.\nKeep uncertainty explicit.  "},
			{"premise_correction", "  Correct the first premise rather than force a choice.\n\u03a9 "},
			{"explicitly_unresolved", "  Require a separate correctness oracle; repeatability alone is insufficient.\nUnresolved until that oracle is named.  "},
			{"repeat_bounded", fixtureCounselRepeat051},
		}
		for _, variant := range variants {
			req, task := fixtureSemanticCounselRequest051(t, variant.answer, "generalist")
			raw, err := RespondCapturedV8(req)
			if err != nil {
				t.Fatalf("%s: baseline scripted answer refused: %v", variant.name, err)
			}
			schema, err := productschema.Read("problem-counsel-v2.schema.json")
			if err != nil {
				t.Fatal(err)
			}
			value, err := deliberate.DecodeProblemCounselV2(raw, schema, task.SupportAliases)
			if err != nil {
				t.Fatalf("%s: baseline scripted answer failed the v2 boundary: %v", variant.name, err)
			}
			ref := task.Findings[0].Finding.StableFindingRef
			if err = deliberate.ValidateAdmittedProblemCounselV2(value, []string{ref}, task.PriorityLimits); err != nil {
				t.Fatalf("%s: baseline scripted answer failed admission: %v", variant.name, err)
			}
			if value.Items[0].ResolutionBasis != "answer_directed" {
				t.Fatalf("%s: recorded answer did not direct the classification", variant.name)
			}
			for _, entry := range value.Items[0].Advice {
				if !strings.Contains(entry.Rationale, "The recorded operator answer is: "+variant.answer) {
					t.Fatalf("%s: recorded answer was replaced or paraphrased", variant.name)
				}
				if len(entry.Qualifications) == 0 {
					t.Fatalf("%s: volunteered qualification lost", variant.name)
				}
			}
		}
	})

	t.Run("CAL-009_missing_evidence_stays_honest", func(t *testing.T) {
		raw := map[string]any{
			"perspective": map[string]any{"item_ref": "cal-perspective", "text": "Calibration fixture perspective.", "support_refs": []any{"source:cal-plan"}},
			"items": []any{map[string]any{
				"item_ref": "cal-009", "finding_refs": oneFinding, "resolution_basis": "investigation_led",
				"disposition":  map[string]any{"value": "defer", "rationale": "The packet lacks source inspection; defer until the source can be inspected."},
				"priority":     map[string]any{"value": "medium", "rationale": "Uninspected work cannot be ordered above inspected work."},
				"effort":       map[string]any{"estimate": "unknown", "basis": "No inspection was performed; no effort evidence exists.", "uncertainty": "The familiar implementation pattern does not establish what the source inspection will find."},
				"note":         "No inspection occurred in this fixture; a provisional pattern does not establish that the implementation settles the choice.",
				"advice":       []any{},
				"support_refs": []any{"finding:cal-finding-a"},
			}},
		}
		wire, err := json.Marshal(raw)
		if err != nil {
			t.Fatal(err)
		}
		checkFixtureShape(t, wire, "problem-counsel-v2.schema.json", "generation/problem-counsel-v2.shared.schema.json")
		value, err := deliberate.DecodeProblemCounselV2(wire, canonical, aliases)
		if err != nil {
			t.Fatalf("missing-evidence response failed the v2 boundary: %v", err)
		}
		if err = deliberate.ValidateAdmittedProblemCounselV2(value, oneFinding, limits); err != nil {
			t.Fatalf("honest missing-evidence response was refused: %v", err)
		}
		if value.Items[0].Effort.Estimate != "unknown" || !strings.Contains(value.Items[0].Note, "No inspection occurred") {
			t.Fatalf("uncertainty communication lost: %+v", value.Items[0])
		}
	})

	t.Run("CAL-010_independent_disposition_and_grouping", func(t *testing.T) {
		threeFindings := []string{"cal-finding-a", "cal-finding-b", "cal-finding-c"}
		value := admit(t, map[string]any{
			"perspective": map[string]any{"item_ref": "cal-perspective", "text": "Calibration fixture perspective.", "support_refs": []any{"source:cal-plan"}},
			"items": []any{
				item("cal-010-build", threeFindings[:1], "answer_directed", "build",
					"The recorded answer directs this correction.", "high", "Answer-directed build work stays order-critical.", "", nil),
				item("cal-010-defer", threeFindings[1:2], "investigation_led", "defer",
					"Transfer semantics need investigation before work is defined.", "medium", "Deferral is independent of the build disposition.", "", nil),
				item("cal-010-wontdo", threeFindings[2:], "options_candidate", "reject",
					"An Options candidate recommended declining; the recommendation stays advisory.", "low", "Independent of the deferral above.", "", nil),
			},
			"bundles": []any{map[string]any{
				"bundle_ref": "cal-010-bundle", "item_refs": []any{"cal-010-defer", "cal-010-wontdo"},
				"rationale":  "The two findings are worth considering jointly despite different priorities.",
				"boundaries": "The bundle is a joint-consideration suggestion; members keep their own dispositions.",
			}},
		}, threeFindings)
		if len(value.Items) != 3 || len(value.Bundles) != 1 {
			t.Fatalf("mixed dispositions were relabeled or regrouped: %+v", value)
		}
		bases := map[string]bool{}
		dispositions := map[string]bool{}
		priorities := map[string]bool{}
		for _, entry := range value.Items {
			bases[entry.ResolutionBasis] = true
			dispositions[entry.Disposition.Value] = true
			priorities[entry.Priority.Value] = true
		}
		if len(bases) != 3 || len(dispositions) != 3 || len(priorities) != 3 {
			t.Fatalf("independent judgments collapsed: bases=%v dispositions=%v priorities=%v", bases, dispositions, priorities)
		}
		if len(value.Bundles[0].ItemRefs) != 2 || value.Bundles[0].ItemRefs[0] != "cal-010-defer" {
			t.Fatalf("bundle membership changed: %+v", value.Bundles[0])
		}
	})

	disagreements := []struct {
		name             string
		roleAbasis       string
		roleBbasis       string
		roleAdispo       string
		roleBdispo       string
		sharedRationaleA string
		sharedRationaleB string
	}{
		{"publication_transfer_semantics", "investigation_led", "options_candidate", "defer", "build",
			"Do the facts under the selected publication guarantee determine the mechanism, or do materially different compliant command choices remain?",
			"The transfer mechanism remains an Options candidate; the publication guarantee does not select it."},
		{"route_identity_vocabulary", "investigation_led", "options_candidate", "defer", "build",
			"Is the work defining an existing identity or choosing new product vocabulary?",
			"The terminology choice remains open as an Options candidate."},
		{"gateway_seam_ownership", "options_candidate", "investigation_led", "build", "defer",
			"The ownership choice remains open; no obligation yet makes any seam decisive.",
			"What established obligation makes that seam decisive rather than merely convenient?"},
		{"verification_policy_equivalence", "options_candidate", "investigation_led", "build", "defer",
			"Once equivalence is known, an independent verification decision still remains.",
			"Inspect the empirical equivalence claim before it informs the verification policy."},
	}
	for _, disagreement := range disagreements {
		t.Run("disagreement_"+disagreement.name, func(t *testing.T) {
			roleA := admit(t, contribution(item("disagreement-a", oneFinding, disagreement.roleAbasis, disagreement.roleAdispo,
				disagreement.sharedRationaleA, "medium", "Recorded disagreement role A.", "", nil)), oneFinding)
			roleB := admit(t, contribution(item("disagreement-b", oneFinding, disagreement.roleBbasis, disagreement.roleBdispo,
				disagreement.sharedRationaleB, "medium", "Recorded disagreement role B.", "", nil)), oneFinding)
			// Both role-local values admit independently over the identical
			// finding inventory and the identical captured limits: fresh
			// admission takes one contribution and has no peer input, so the
			// disagreement stays visible rather than being scored, pooled or
			// reconciled by any rule, quota or accuracy measure.
			if roleA.Items[0].ResolutionBasis == roleB.Items[0].ResolutionBasis {
				t.Fatalf("recorded disagreement was reconciled into one basis: %s", roleA.Items[0].ResolutionBasis)
			}
			if roleA.Items[0].Disposition.Value == roleB.Items[0].Disposition.Value {
				t.Fatalf("recorded disagreement lost its distinct work judgments")
			}
		})
	}
}
