package run

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/normalize"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

// A synthetic recorded Counsel contribution whose items mix resolution bases
// and propose one bundle across two coherent multi-finding items.
const counsel055ValidResponse = `{"perspective":{"item_ref":"perspective","text":"Keep the operator's decision space explicit — Ω.","support_refs":["support-1"]},"items":[{"item_ref":"problem-joint","finding_refs":["finding-1","finding-2"],"resolution_basis":"answer_directed","disposition":{"value":"build","rationale":"The two observations name one correction surface the operator directed."},"priority":{"value":"high","rationale":"The joint correction blocks a user task."},"effort":{"estimate":"unknown","basis":"The affected boundary is identified.","uncertainty":"The two findings may hide a third."},"advice":[{"item_ref":"advice-1","text":"Implement the directed joint correction.","rationale":"The recorded answer settles the direction.","qualifications":["Do not infer approval beyond the recorded answer."],"support_refs":["support-1"]}],"support_refs":["support-1"]},{"item_ref":"problem-standalone","finding_refs":["finding-3"],"resolution_basis":"investigation_led","note":"Kept explicit because the boundary never infers it.","disposition":{"value":"defer","rationale":"No failed user task is evidenced yet."},"priority":{"value":"low","rationale":"The observation is a latent inconsistency."},"effort":{"estimate":"unknown","basis":"No sizing evidence exists.","uncertainty":"The work may grow with scope."},"advice":[{"item_ref":"advice-2","text":"Investigate before proposing work.","rationale":"The remaining direction is not settled.","qualifications":["Report findings without inventing a disposition."],"support_refs":["support-1"]}],"support_refs":["support-1"]}],"bundles":[{"bundle_ref":"bundle-1","item_refs":["problem-joint","problem-standalone"],"rationale":"Both corrections touch the same release boundary.","boundaries":"Each item keeps its own disposition and priority."}]}`

// counsel055Harness builds the captured counsel task, recorded decision and
// envelope for one role's role-local Counsel assignment. It returns the
// reader, assignment row and envelope used by the fresh v2 admission boundary.
func counsel055Harness(t *testing.T) (*store.Store, AssignmentState, request.ExecutorRequestV8, request.CounselTaskInput, []byte) {
	t.Helper()
	reader, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "run"))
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
	location := deliberate.CounselSourceLocation{ContentRef: put(map[string]any{"facts": []string{"captured evidence"}}), Pointer: "/facts/0"}
	limits := map[string]int{"high": 1, "medium": 4, "low": 100}
	findings := []deliberate.FramingFinding{
		{Finding: normalize.Finding{StableFindingRef: "finding-1"}},
		{Finding: normalize.Finding{StableFindingRef: "finding-2"}},
		{Finding: normalize.Finding{StableFindingRef: "finding-3"}},
	}
	task := request.CounselTaskInput{Findings: findings, OwnBallot: &request.SemanticQuestionsBallotInput{Alias: "ballot:reviewer", RoleRef: "reviewer"}, PriorityLimits: limits, SupportAliases: map[string]deliberate.CounselSourceLocation{"support-1": location}}
	taskWire, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	owner := AssignmentV1{AssignmentRef: "assignment-1", StepRef: "framing_counsel", TaskRef: "task-1", RoleID: "reviewer"}
	ownerRef := put(owner)
	decision := put(AssignmentDecisionV1{AssignmentRef: ownerRef})
	row := AssignmentState{AssignmentArtifactRef: ownerRef, DecisionRef: &decision}
	schema, err := productschema.Read("problem-counsel-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	envelope := request.ExecutorRequestV8{RequestSuffixParts: []request.PartV2{{Kind: request.PartKindRoleInstruction, Content: []byte("role")}, {Kind: request.PartKindSourceContent, PartRef: "counsel-task:task-1", Content: taskWire}}, ResponseContract: request.ResponseContract{ArtifactType: catalog.ProblemCounselArtifactType, CanonicalSchema: schema, ModelCallBinding: &request.ModelCallContextBinding{ContextRef: catalog.ContextProblemCounsel}}}
	return reader, row, envelope, task, schema
}

// Test055CounselAdmissionAndReadback admits one Counsel response through the
// v2 boundary, then projects the recorded typed value — mutated into a
// sentinel no fresh admission would accept — without re-invoking the decoder,
// canonical schema or semantic policy: the wave presentation must read the
// stored sentinel, keep its role attribution, item inventory, mixed bases and
// bundle, and preserve the original payload bytes.
func Test055CounselAdmissionAndReadback(t *testing.T) {
	reader, row, envelope, task, schema := counsel055Harness(t)
	put := func(value any) store.ContentRef {
		t.Helper()
		ref, err := putJSON(reader, value)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	// Admit once through the fresh v2 boundary.
	call, err := hydrateCapturedCounselCallV8(reader, row, envelope, put(BundleBindingV1{}), store.ContentRef{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := call.Parse([]byte(counsel055ValidResponse))
	if err != nil {
		t.Fatal(err)
	}
	if err = call.Semantic(admitted); err != nil {
		t.Fatal(err)
	}
	value, ok := admitted.(deliberate.ProblemCounselV2)
	if !ok || len(value.Items) != 2 || len(value.Bundles) != 1 || value.Items[0].ResolutionBasis != "answer_directed" || value.Items[1].ResolutionBasis != "investigation_led" {
		t.Fatalf("admitted decision-space value changed: %+v", admitted)
	}
	// Build a stored sentinel from the admitted typed value: the joint item
	// now claims a finding outside the selected inventory. The stored bytes
	// carry bound support locations, so no fresh admission would accept them.
	sentinel := value
	sentinel.Items[0].FindingRefs = []string{"foreign-finding"}
	sentinelWire, err := json.MarshalIndent(sentinel, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	// Prove the sentinel fails the fresh boundary, so the readback below is
	// not silently re-admitting it.
	if _, err = deliberate.DecodeProblemCounselV2(sentinelWire, schema, task.SupportAliases); err == nil {
		t.Fatal("sentinel must fail fresh admission (its bound locations are not packet aliases)")
	}
	if err = deliberate.ValidateAdmittedProblemCounselV2(sentinel, []string{"finding-1", "finding-2", "finding-3"}, task.PriorityLimits); err == nil || !strings.Contains(err.Error(), "not in the selected inventory") {
		t.Fatalf("sentinel must fail fresh semantic admission: %v", err)
	}
	// Readback: the recorded wave projects the stored sentinel without the
	// boundary, keeping role attribution, the item inventory, the per-item
	// mixed bases and the original bytes.
	admissionRef := put(map[string]string{"role": "reviewer"})
	sentinelRef, err := reader.PutBlob(sentinelWire)
	if err != nil {
		t.Fatal(err)
	}
	waveRef := put(counselWaveResultV8{Schema: "chorus-review.counsel-wave.v1", Roles: []counselRoleResultV8{{RoleID: "reviewer", AdmissionRef: admissionRef, ResponseRef: sentinelRef}}})
	inputRef := put(map[string]any{"findings": []any{map[string]any{"finding": map[string]any{"stable_finding_ref": "finding-1"}}, map[string]any{"finding": map[string]any{"stable_finding_ref": "finding-2"}}, map[string]any{"finding": map[string]any{"stable_finding_ref": "finding-3"}}}})
	selectionRef := put(map[string]any{"recorded": "selection"})
	state := State{Steps: []StepState{{StepRef: "framing_input", StageRef: "framing", Status: "completed", Outputs: []ArtifactRef{{deliberate.FramingInputSchemaV2, inputRef}, {framingInputFamilyV8.ResultType, selectionRef}}}}}
	views, err := presentProblemOriginViewsV8(reader, state, ConfigurationResolutionV8{}, problemOriginCounselV1, waveRef)
	if err != nil {
		t.Fatalf("stored sentinel failed readback projection: %v", err)
	}
	if len(views.Contributions) != 1 {
		t.Fatalf("contributions=%d", len(views.Contributions))
	}
	contribution := views.Contributions[0]
	if contribution.ContributionRef != admissionRef || contribution.Role != "reviewer" || contribution.PayloadRef != sentinelRef || !bytes.Equal(contribution.Payload, sentinelWire) {
		t.Fatal("readback lost role attribution, admission identity or original bytes")
	}
	if len(contribution.Candidate.Problems) != 2 {
		t.Fatalf("readback lost the stored item inventory: %+v", contribution.Candidate)
	}
	if contribution.Candidate.Problems[0].ProblemRef != "problem-joint" || contribution.Candidate.Problems[1].ProblemRef != "problem-standalone" {
		t.Fatal("readback changed stored item identity")
	}
	if !reflect.DeepEqual(contribution.Candidate.Problems[0].FindingRefs, []string{"foreign-finding"}) {
		t.Fatal("readback rewrote the stored finding coverage")
	}
	if contribution.Candidate.Strategy != nil || contribution.Candidate.ProblemCountRationale != nil {
		t.Fatal("readback invented operator portfolio meaning")
	}
	for _, origin := range contribution.ProblemOrigins {
		if origin.Location.PayloadRef != sentinelRef {
			t.Fatal("readback lost original payload locations")
		}
	}
	// The bundle stays in the original bytes — grouping is projected by its
	// own consumer, never dropped or turned into item prose.
	var stored map[string]any
	if err = json.Unmarshal(contribution.Payload, &stored); err != nil {
		t.Fatal(err)
	}
	if len(stored["bundles"].([]any)) != 1 || stored["items"].([]any)[0].(map[string]any)["resolution_basis"] != "answer_directed" || stored["items"].([]any)[1].(map[string]any)["resolution_basis"] != "investigation_led" {
		t.Fatal("readback lost the stored bundle or mixed bases")
	}
	var storedValue deliberate.ProblemCounselV2
	if err = json.Unmarshal(contribution.Payload, &storedValue); err != nil || !reflect.DeepEqual(storedValue.Items[0].SupportRefs, value.Items[0].SupportRefs) {
		t.Fatal("readback lost the stored typed value's bound locations")
	}
	// A second readback from the same recorded wave is stable: the
	// projection consumed nothing.
	again, err := presentProblemOriginViewsV8(reader, state, ConfigurationResolutionV8{}, problemOriginCounselV1, waveRef)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again, views) {
		t.Fatal("readback is not repeatable from the same recorded wave")
	}
}

// Test055CounselRoleIdentity witnesses that two roles' contributions with
// byte-identical payloads remain two separate role-attributed contributions:
// no winner is selected and no merged contribution is invented.
func Test055CounselRoleIdentity(t *testing.T) {
	reader, _, _, task, schema := counsel055Harness(t)
	put := func(value any) store.ContentRef {
		t.Helper()
		ref, err := putJSON(reader, value)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	// Two roles recorded byte-identical admitted payloads: the projection must
	// keep two separate role-attributed contributions, never a winner or a
	// merged one.
	decode, policy := counselAdmissionCallbacksV8(task, schema)
	admitted, err := decode([]byte(counsel055ValidResponse))
	if err != nil {
		t.Fatal(err)
	}
	if err = policy(admitted); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(admitted)
	if err != nil {
		t.Fatal(err)
	}
	payloadRef, err := reader.PutBlob(payload)
	if err != nil {
		t.Fatal(err)
	}
	roles := []counselRoleResultV8{
		{RoleID: "systems_architect", AdmissionRef: put(map[string]string{"role": "systems_architect"}), ResponseRef: payloadRef},
		{RoleID: "product_manager", AdmissionRef: put(map[string]string{"role": "product_manager"}), ResponseRef: payloadRef},
	}
	waveRef := put(counselWaveResultV8{Schema: "chorus-review.counsel-wave.v1", Roles: roles})
	inputRef := put(map[string]any{"findings": []any{map[string]any{"finding": map[string]any{"stable_finding_ref": "finding-1"}}, map[string]any{"finding": map[string]any{"stable_finding_ref": "finding-2"}}, map[string]any{"finding": map[string]any{"stable_finding_ref": "finding-3"}}}})
	selectionRef := put(map[string]any{"recorded": "selection"})
	state := State{Steps: []StepState{{StepRef: "framing_input", StageRef: "framing", Status: "completed", Outputs: []ArtifactRef{{deliberate.FramingInputSchemaV2, inputRef}, {framingInputFamilyV8.ResultType, selectionRef}}}}}
	views, err := presentProblemOriginViewsV8(reader, state, ConfigurationResolutionV8{}, problemOriginCounselV1, waveRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(views.Contributions) != 2 {
		t.Fatalf("equal payload bytes produced %d contributions, want two separate roles", len(views.Contributions))
	}
	if views.Contributions[0].Role != "systems_architect" || views.Contributions[1].Role != "product_manager" {
		t.Fatal("equal-payload contributions lost role attribution")
	}
	if views.Contributions[0].ContributionRef == views.Contributions[1].ContributionRef {
		t.Fatal("equal payload bytes collapsed two admission identities into one")
	}
	if !bytes.Equal(views.Contributions[0].Payload, views.Contributions[1].Payload) {
		t.Fatal("equal payload bytes diverged during projection")
	}
	firstWire, err := json.Marshal(views.Contributions[0].Candidate)
	if err != nil {
		t.Fatal(err)
	}
	secondWire, err := json.Marshal(views.Contributions[1].Candidate)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(firstWire, secondWire) {
		t.Fatal("equal-payload contributions' projected problems diverged")
	}
}

// Test055CounselSupplyCapturedContract exercises the operator-supply boundary
// for decision-space Counsel: one recorded failed call, its exact captured
// request, and a response file with its digest. Unsupported classifications
// and foreign bundle members are diagnosed once without answering; an
// accepted mixed-basis bundle response is later consumed by the recorded
// result path even when the original request and presentation dependencies
// are no longer readable, where the baseline permits.
func Test055CounselSupplyCapturedContract(t *testing.T) {
	reader, row, envelope, _, _ := counsel055Harness(t)
	put := func(value any) store.ContentRef {
		t.Helper()
		ref, err := putJSON(reader, value)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	requestRef := put(envelope)
	attemptRef := put(inferenceAttemptWire{AssignmentRef: row.AssignmentArtifactRef, TargetRef: "target-1", RequestRef: requestRef})
	failure := assignmentRecoveryFailure{AssignmentContent: row.AssignmentArtifactRef, CurrentTarget: "target-1", AttemptRefs: []store.ContentRef{attemptRef}}
	state := State{Steps: []StepState{{StepRef: "framing_counsel", Status: "awaiting_input"}}}
	digest := func(data []byte) string {
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:])
	}
	supply := func(t *testing.T, data []byte) preparedStageSupply {
		t.Helper()
		file := filepath.Join(t.TempDir(), "response.json")
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		result, err := prepareCounselSupplyV8(reader, state, catalog.PreparedConfigurationV3{}, failure, assignmentRecoveryActionV1{ResponsePath: file, ResponseSHA256: digest(data), Preparation: "manual"})
		if err != nil {
			t.Fatalf("supply preparation failed before diagnosis: %v", err)
		}
		return result
	}

	t.Run("unsupported_classification_once", func(t *testing.T) {
		data := []byte(strings.Replace(counsel055ValidResponse, `"resolution_basis":"answer_directed"`, `"resolution_basis":"insufficient_evidence"`, 1))
		result := supply(t, data)
		if !result.Rejected || result.RejectionReason == "" {
			t.Fatalf("unsupported classification was accepted: %+v", result)
		}
		if !strings.Contains(result.RejectionReason, "resolution_basis") {
			t.Fatalf("diagnosis does not name the classification field: %s", result.RejectionReason)
		}
		if result.Parsed != nil {
			t.Fatal("rejected supply produced a typed value")
		}
		// The diagnosis is repeatable and answers nothing: the same failing
		// response is diagnosed again without state consumption.
		again := supply(t, data)
		if !again.Rejected || again.RejectionReason != result.RejectionReason {
			t.Fatal("supply diagnosis was not idempotent for the same failure")
		}
	})

	t.Run("foreign_bundle_member_once", func(t *testing.T) {
		data := []byte(strings.Replace(counsel055ValidResponse, `"bundle_ref":"bundle-1","item_refs":["problem-joint","problem-standalone"]`, `"bundle_ref":"bundle-1","item_refs":["problem-joint","foreign-item"]`, 1))
		result := supply(t, data)
		if !result.Rejected || !strings.Contains(result.RejectionReason, "not an assessed item") {
			t.Fatalf("foreign bundle member was accepted or mis-diagnosed: %+v", result)
		}
		if result.Parsed != nil {
			t.Fatal("rejected supply produced a typed value")
		}
	})

	t.Run("accepted_and_consumed_later", func(t *testing.T) {
		result := supply(t, []byte(counsel055ValidResponse))
		if result.Rejected {
			t.Fatalf("valid decision-space supply rejected: %s", result.RejectionReason)
		}
		value, ok := result.Parsed.(deliberate.ProblemCounselV2)
		if !ok || len(value.Items) != 2 || len(value.Bundles) != 1 || value.Items[0].ResolutionBasis != "answer_directed" || value.Items[1].ResolutionBasis != "investigation_led" {
			t.Fatalf("accepted supply lost the decision-space value: %+v", result.Parsed)
		}
		if result.RequestRef != requestRef {
			t.Fatal("accepted supply did not record its exact captured request")
		}
		// Later consumption: a fresh store holds only the recorded result
		// evidence — the operator response wire, the admission fact and the
		// failed attempt wire — and NOT the request or any presentation
		// dependency. The recorded result path still identifies the role and
		// the selected value; the baseline reads neither blob again.
		later, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "later"))
		if err != nil {
			t.Fatal(err)
		}
		putLater := func(v any) store.ContentRef {
			t.Helper()
			ref, err := putJSON(later, v)
			if err != nil {
				t.Fatal(err)
			}
			return ref
		}
		unavailableRequest := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("c", 64), ByteLength: 999}
		laterOwnerRef := putLater(AssignmentV1{AssignmentRef: "assignment-1", StepRef: "framing_counsel", TaskRef: "task-1", RoleID: "reviewer"})
		laterAttemptRef := putLater(inferenceAttemptWire{AssignmentRef: laterOwnerRef, TargetRef: "target-1", RequestRef: unavailableRequest})
		factRef := putLater(map[string]any{"admission": "recorded"})
		responseRef := putLater(OperatorStageResponseV1{AdmissionFactRef: &factRef, SourceAttemptRefs: []store.ContentRef{laterAttemptRef}})
		valueRef := putLater(json.RawMessage(result.Structured))
		chosen := AssignmentState{AssignmentRef: "assignment-1", AssignmentArtifactRef: laterOwnerRef, Status: "selected", OperatorResponseRef: &responseRef, SelectedValueRef: &valueRef}
		supersededBy := chosen.AssignmentRef
		original := AssignmentState{AssignmentRef: "assignment-0", AssignmentArtifactRef: laterOwnerRef, Status: "superseded", SupersededBy: &supersededBy}
		role := ballotRoleAuthorityV8{}
		role.Role.RoleID = "reviewer"
		consumed, err := admittedOperatorCounselV8(later, StepState{}, original, chosen, role)
		if err != nil {
			t.Fatalf("recorded result path could not consume the accepted supply without its request: %v", err)
		}
		if consumed.RoleID != "reviewer" || consumed.ResponseRef != valueRef || consumed.AdmissionRef != factRef || consumed.AttemptRef != laterAttemptRef || consumed.RequestRef != unavailableRequest {
			t.Fatalf("consumed supply lost lineage: %+v", consumed)
		}
		if _, err := later.ReadBlob(unavailableRequest); err == nil {
			t.Fatal("later store unexpectedly holds the original request")
		}
		// The baseline still guards its own lineage: an operator response
		// without an admission fact is refused.
		noFactRef := putLater(OperatorStageResponseV1{SourceAttemptRefs: []store.ContentRef{laterAttemptRef}})
		chosen.OperatorResponseRef = &noFactRef
		if _, err := admittedOperatorCounselV8(later, StepState{}, original, chosen, role); err == nil || !strings.Contains(err.Error(), "selected lineage") {
			t.Fatalf("lineage guard lost: %v", err)
		}
	})

	t.Run("baseline_guards", func(t *testing.T) {
		// The exact captured request still owns the boundary: a response for
		// another attempt, or one whose file digest does not match, is
		// refused before any admission.
		foreignFailure := failure
		foreignFailure.CurrentTarget = "different-target"
		file := filepath.Join(t.TempDir(), "response.json")
		if err := os.WriteFile(file, []byte(counsel055ValidResponse), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := prepareCounselSupplyV8(reader, state, catalog.PreparedConfigurationV3{}, foreignFailure, assignmentRecoveryActionV1{ResponsePath: file, ResponseSHA256: digest([]byte(counsel055ValidResponse)), Preparation: "manual"}); err == nil {
			t.Fatal("supply for a non-current attempt was accepted")
		}
		if _, err := prepareCounselSupplyV8(reader, state, catalog.PreparedConfigurationV3{}, failure, assignmentRecoveryActionV1{ResponsePath: file, ResponseSHA256: strings.Repeat("0", 64), Preparation: "manual"}); err == nil {
			t.Fatal("supply with a wrong digest was accepted")
		}
	})
}
