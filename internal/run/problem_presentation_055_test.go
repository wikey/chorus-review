package run

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/normalize"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// counsel055ProjectionFixture builds the recorded state a classified
// presentation projects from: one admitted Counsel wave (carrying its captured
// shared Questions view), the original response bytes, and the Framing input
// with each finding's captured canonical concern. It is a synthetic admitted
// capture: it does not qualify a target or replace native journey evidence.
func counsel055ProjectionFixture(t *testing.T) (*store.Store, State, store.ContentRef, []byte, deliberate.ProblemCounselV2) {
	t.Helper()
	reader, _, err := store.OpenWriter(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	put := func(value any) store.ContentRef {
		t.Helper()
		ref, err := putJSON(reader, value)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	support := deliberate.CounselSourceLocation{ContentRef: put(map[string]any{"facts": []string{"captured evidence"}}), Pointer: "/facts/0"}
	payload := deliberate.ProblemCounselV2{
		Perspective: deliberate.ProblemCounselPerspective{ItemRef: "perspective", Text: "Keep the operator's decision space explicit.", SupportRefs: []deliberate.CounselSourceLocation{support}},
		Items: []deliberate.ProblemCounselItem{
			{
				ItemRef:         "problem-joint",
				FindingRefs:     []string{"finding-1", "finding-2"},
				ResolutionBasis: "answer_directed",
				Disposition:     deliberate.CounselAssessment{Value: "build", Rationale: "The two observations name one correction surface the operator directed."},
				Priority:        deliberate.CounselAssessment{Value: "high", Rationale: "The joint correction blocks a user task."},
				Effort:          deliberate.CounselEffort{Estimate: "unknown", Basis: "The affected boundary is identified.", Uncertainty: "The two findings may hide a third."},
				Advice:          []deliberate.ProblemCounselAdvice{{ItemRef: "advice-1", Text: "Implement the directed joint correction.", Rationale: "The recorded answer settles the direction.", Qualifications: []string{"Do not infer approval beyond the recorded answer."}, SupportRefs: []deliberate.CounselSourceLocation{support}}},
				SupportRefs:     []deliberate.CounselSourceLocation{support},
			},
			{
				ItemRef:         "problem-standalone",
				FindingRefs:     []string{"finding-3"},
				ResolutionBasis: "investigation_led",
				Note:            "Kept explicit because the boundary never infers it.",
				Disposition:     deliberate.CounselAssessment{Value: "defer", Rationale: "No failed user task is evidenced yet."},
				Priority:        deliberate.CounselAssessment{Value: "low", Rationale: "The observation is a latent inconsistency."},
				Effort:          deliberate.CounselEffort{Estimate: "unknown", Basis: "No sizing evidence exists.", Uncertainty: "The work may grow with scope."},
				Advice:          []deliberate.ProblemCounselAdvice{{ItemRef: "advice-2", Text: "Investigate before proposing work.", Rationale: "The remaining direction is not settled.", Qualifications: []string{"Report findings without inventing a disposition."}, SupportRefs: []deliberate.CounselSourceLocation{support}}},
				SupportRefs:     []deliberate.CounselSourceLocation{support},
			},
		},
		Bundles: []deliberate.ProblemCounselBundle{{BundleRef: "bundle-1", ItemRefs: []string{"problem-joint", "problem-standalone"}, Rationale: "Both corrections touch the same release boundary.", Boundaries: "Each item keeps its own disposition and priority."}},
	}
	original, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	responseRef, err := reader.PutBlob(original)
	if err != nil {
		t.Fatal(err)
	}
	requestRef := put(request.ExecutorRequestV8{})
	admission := put(map[string]string{"role": "reviewer"})
	answers := []deliberate.SemanticTextAnswer{{QuestionRef: "question-1", Text: "Require repeatability and a separately fixed correctness oracle for this correction."}}
	questions := []request.CounselSemanticQuestion{{QuestionRef: "question-1", Text: "Which correction property must the plan settle?", FindingRefs: []string{"finding-1"}, OfferedOutcomes: []deliberate.SemanticQuestionOutcome{{OutcomeRef: "outcome-1", Stance: "A fixed expected result governs closure."}}}}
	context := &request.CounselSemanticContext{Questions: questions, Answers: answers}
	waveRef := put(counselWaveResultV8{Schema: "chorus-review.counsel-wave.v1", Roles: []counselRoleResultV8{{RoleID: "reviewer", AssignmentRef: admission, RequestRef: requestRef, AdmissionRef: admission, ResponseRef: responseRef}}, QuestionContext: context})
	concern := func(text string) normalize.Finding {
		return normalize.Finding{StableFindingRef: text[:9], CanonicalizedFields: map[string]any{"concern": text}}
	}
	input := deliberate.FramingInputV2{Schema: deliberate.FramingInputSchemaV2, Findings: []deliberate.FramingFinding{
		{Finding: concern("finding-1 concern text.")},
		{Finding: concern("finding-2 concern text.")},
		{Finding: concern("finding-3 concern text.")},
	}}
	inputRef := put(input)
	selectionRef := put(map[string]string{"recorded": "selection"})
	state := State{Run: RunState{NextInteractionNumber: 1}, Steps: []StepState{
		{StepRef: "framing_counsel", StageRef: "framing", Status: "completed", Outputs: []ArtifactRef{{"chorus-review.counsel-wave.v1", waveRef}}},
		{StepRef: "framing_input", StageRef: "framing", Status: "completed", Outputs: []ArtifactRef{{deliberate.FramingInputSchemaV2, inputRef}, {framingInputFamilyV8.ResultType, selectionRef}}},
	}}
	return reader, state, waveRef, original, payload
}

// Test055ClassifiedPresentationProjection verifies the E-11 projection: the
// admitted assessment is presented in place of mandatory Problems with every
// assessed item kept in the scaffold regardless of disposition, bundles
// distinguishable from their members with original payload pointers, advice
// self-identity by nesting, covered concerns carried per finding, the wave's
// captured Questions view projected without re-reading its roots, no
// classification or advice becoming Problem fields, and no fresh admission in
// presentation — a stored sentinel that fresh admission would refuse still
// projects. Missing bytes stay an availability failure.
func Test055ClassifiedPresentationProjection(t *testing.T) {
	reader, state, waveRef, _, payload := counsel055ProjectionFixture(t)
	views, err := presentProblemOriginViewsV8(reader, state, ConfigurationResolutionV8{}, problemOriginCounselV1, waveRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(views.Contributions) != 1 {
		t.Fatalf("contributions=%d", len(views.Contributions))
	}
	c := views.Contributions[0]
	t.Run("all_item_incomplete_scaffold", func(t *testing.T) {
		// Both the build item and the defer item stay candidates; neither is
		// filtered by disposition and neither carries invented prose.
		if len(c.Candidate.Problems) != len(payload.Items) {
			t.Fatalf("candidate items=%d, want every assessed item %d", len(c.Candidate.Problems), len(payload.Items))
		}
		for i, problem := range c.Candidate.Problems {
			want := payload.Items[i]
			if problem.ProblemRef != want.ItemRef || problem.Purpose != nil || problem.Outcome != nil || problem.Boundaries != nil || problem.Disposition != want.Disposition.Value || problem.DispositionRationale == nil || *problem.DispositionRationale != want.Disposition.Rationale {
				t.Errorf("candidate %d filtered, invented prose or changed: %+v", i, problem)
			}
			if !reflect.DeepEqual(problem.FindingRefs, want.FindingRefs) {
				t.Errorf("candidate %d lost its finding coverage: %+v", i, problem)
			}
		}
	})
	t.Run("bundles_separate_from_members", func(t *testing.T) {
		if len(c.Bundles) != 1 {
			t.Fatalf("bundle view=%+v", c.Bundles)
		}
		bundle := c.Bundles[0]
		if bundle.BundleRef != "bundle-1" || !reflect.DeepEqual(bundle.ItemRefs, []string{"problem-joint", "problem-standalone"}) {
			t.Errorf("bundle identity or members differ: %+v", bundle)
		}
		for _, located := range []struct {
			name string
			loc  problemFieldLocationV1
			want string
		}{{"location", bundle.Location, "/bundles/0"}, {"rationale", bundle.Rationale, "/bundles/0/rationale"}, {"boundaries", bundle.Boundaries, "/bundles/0/boundaries"}} {
			if located.loc.PayloadRef != c.PayloadRef || located.loc.Pointer != located.want {
				t.Errorf("bundle %s pointer differs: %+v", located.name, located.loc)
			}
		}
		// Member priorities, effort estimates and dispositions stay
		// attributable to the members: the bundle view carries no rating.
		var inventory []string
		for _, item := range c.Items {
			inventory = append(inventory, item.Kind+":"+item.ItemRef)
		}
		if !reflect.DeepEqual(inventory, []string{"perspective:perspective", "problem:problem-joint", "advice:advice-1", "problem:problem-standalone", "advice:advice-2", "bundle:bundle-1"}) {
			t.Errorf("item inventory=%v", inventory)
		}
	})
	t.Run("advice_self_identity_parent_by_nesting", func(t *testing.T) {
		for _, item := range c.Items {
			if item.Kind == "advice" && item.ProblemRef == "" {
				t.Errorf("advice %s lost its parent item", item.ItemRef)
			}
			if item.Kind != "advice" && item.Kind != "problem" && item.ProblemRef != "" {
				t.Errorf("non-advice item %s invented a parent", item.ItemRef)
			}
		}
	})
	t.Run("covered_concerns_carried", func(t *testing.T) {
		want := []problemPresentedFindingV1{
			{FindingRef: "finding-1", Concern: "finding-1 concern text."},
			{FindingRef: "finding-2", Concern: "finding-2 concern text."},
			{FindingRef: "finding-3", Concern: "finding-3 concern text."},
		}
		if !reflect.DeepEqual(views.PresentedFindings, want) {
			t.Errorf("presented findings=%+v", views.PresentedFindings)
		}
	})
	t.Run("captured_question_view_projected", func(t *testing.T) {
		if views.QuestionContext == nil || len(views.QuestionContext.Questions) != 1 || len(views.QuestionContext.Answers) != 1 {
			t.Fatalf("question context=%+v", views.QuestionContext)
		}
		answer := views.QuestionContext.Answers[0]
		if answer.Text != "Require repeatability and a separately fixed correctness oracle for this correction." {
			t.Errorf("verbatim answer or qualification lost: %+v", answer)
		}
		if !reflect.DeepEqual(views.QuestionContext.Questions[0].FindingRefs, []string{"finding-1"}) {
			t.Errorf("question-to-finding navigation links lost: %+v", views.QuestionContext.Questions[0])
		}
	})
	t.Run("classification_stays_in_payload_pointers", func(t *testing.T) {
		// The resolution basis, note, priority and effort stay addressed by
		// field origins into the original payload; none becomes a Problem
		// field or candidate prose.
		var fields []string
		for _, origin := range c.ProblemOrigins {
			fields = append(fields, origin.Field)
		}
		for _, required := range []string{"resolution_basis", "priority", "effort", "disposition"} {
			if !containsString(fields, required) {
				t.Errorf("problem origins lost the %s field pointer", required)
			}
		}
	})
	t.Run("sentinel_projects_without_fresh_admission", func(t *testing.T) {
		// A stored value that fresh semantic admission would refuse (a
		// foreign finding reference) still projects: presentation reads the
		// recorded typed value only and never re-runs the decoder, canonical
		// schema or semantic policy.
		sentinel := payload
		sentinel.Items = append([]deliberate.ProblemCounselItem{}, sentinel.Items...)
		sentinel.Items[0].FindingRefs = []string{"foreign-finding"}
		encoded, err := json.Marshal(sentinel)
		if err != nil {
			t.Fatal(err)
		}
		ref, err := reader.PutBlob(encoded)
		if err != nil {
			t.Fatal(err)
		}
		waveBytes, err := json.Marshal(counselWaveResultV8{Schema: "chorus-review.counsel-wave.v1", Roles: []counselRoleResultV8{{RoleID: "reviewer", AdmissionRef: c.ContributionRef, ResponseRef: ref}}})
		if err != nil {
			t.Fatal(err)
		}
		wave2Ref, err := reader.PutBlob(waveBytes)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := presentProblemOriginViewsV8(reader, state, ConfigurationResolutionV8{}, problemOriginCounselV1, wave2Ref); err != nil {
			t.Fatalf("sentinel projection failed (fresh admission leaked into presentation): %v", err)
		}
	})
	t.Run("missing_original_bytes_fail_availability", func(t *testing.T) {
		path, err := reader.BlobPath(c.PayloadRef)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.WriteFile(path, raw, 0600) })
		if _, err := presentProblemOriginViewsV8(reader, state, ConfigurationResolutionV8{}, problemOriginCounselV1, waveRef); err == nil {
			t.Fatal("missing original bytes hidden")
		}
	})
}
