package request

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
)

// Test051FramedOptionsGenerationAndEvaluationPair projects the retained
// generation/evaluation pair from complete submitted Problem inputs and
// captured construction values. The submitted work, assigned direction,
// peers and rubric were admitted at their first boundaries; construction
// renders them verbatim, keeps the request prefix and role lens, and the
// external decoder re-reads the resulting captured envelopes.
func Test051FramedOptionsGenerationAndEvaluationPair(t *testing.T) {
	construction, location := t051OptionsConstruction(t, catalog.ContextOptionCandidatesFramedGeneralV2)
	input := OptionsGenerationInputV8{UnitRef: "p1", Content: t051ProblemOptionsInput(), SourceLocations: []OptionsSourceLocationV8{location}, MaximumCandidates: 2}
	first, wire, err := BuildFramedOptionsGenerationV8(construction, input)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeExecutorRequestV8(wire)
	if err != nil {
		t.Fatal(err)
	}
	reencoded, err := json.Marshal(decoded)
	if err != nil || !bytes.Equal(wire, reencoded) {
		t.Fatal("captured Options generation envelope did not roundtrip", err)
	}
	if first.ResponseContract.ModelCallBinding.ContextRef != catalog.ContextOptionCandidatesFramedGeneralV2 || first.OptionsRoleInstructionRef == nil || first.EffectiveReviewInstructionRef == nil || *first.OptionsRoleInstructionRef == *first.EffectiveReviewInstructionRef {
		t.Fatal("Options lens, provenance, or explicit context was lost")
	}
	if !bytes.Contains(first.RenderedRequest, []byte(construction.Role.Instruction)) || bytes.Contains(first.RenderedRequest, []byte(construction.Role.ReviewInstruction)) {
		t.Fatal("selected Options request used Review-only lens or omitted downstream role")
	}
	if !bytes.Equal(first.ReusablePrefixParts[0].Content, construction.Prompt.Bytes) {
		t.Fatal("Options request prefix lost the captured stage prompt")
	}
	// The complete submitted input survives the task projection verbatim,
	// including qualifications, provenance, exclusions and empty arrays.
	task := decoded.RequestSuffixParts[1].Content
	var projected OptionsGenerationInputV8
	if err = json.Unmarshal(bytes.TrimSpace(task), &projected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(projected, input) {
		t.Fatal("complete submitted Problem input was not projected verbatim")
	}
	for _, witness := range []string{`"guidance":[`, `"counsel_refs":[{`, `"qualifications":[`, `"exclusions":[{`, `"counsel_refs":[]`, `"instructions":"`} {
		if !bytes.Contains(task, []byte(witness)) {
			t.Fatalf("task wire lost the submitted input witness %s: %s", witness, task)
		}
	}

	// A second member of the same stage shares the reusable prefix but keeps
	// its distinct selected-member suffix.
	construction.TaskRef = "options-p1-member-2"
	secondInput := input
	secondInput.MaximumCandidates = 1
	second, _, err := BuildFramedOptionsGenerationV8(construction, secondInput)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.RenderedReusablePrefix, second.RenderedReusablePrefix) || bytes.Equal(first.RenderedRequest, second.RenderedRequest) {
		t.Fatal("Options selected-member suffix is not distinct from shared stage prompt")
	}
	construction.TaskRef = "options-p1-member-1"

	// The assigned member selects the distinct captured context and carries
	// its directed problem/guidance pair.
	assignedConstruction, assignedLocation := t051OptionsConstruction(t, catalog.ContextOptionCandidatesFramedAssignedV2)
	assigned := input
	assigned.AssignedTilt = &deliberate.ProblemDirectionRef{ProblemRef: "p1", GuidanceRef: "g1"}
	assigned.SourceLocations = []OptionsSourceLocationV8{assignedLocation}
	assignedReq, assignedWire, err := BuildFramedOptionsGenerationV8(assignedConstruction, assigned)
	if err != nil {
		t.Fatal(err)
	}
	if assignedReq.ResponseContract.ModelCallBinding.ContextRef != catalog.ContextOptionCandidatesFramedAssignedV2 || bytes.Equal(wire, assignedWire) {
		t.Fatal("assigned context and directed pair were lost")
	}
	var assignedTask OptionsGenerationInputV8
	if err = json.Unmarshal(bytes.TrimSpace(assignedReq.RequestSuffixParts[1].Content), &assignedTask); err != nil {
		t.Fatal(err)
	}
	if assignedTask.AssignedTilt == nil || assignedTask.AssignedTilt.ProblemRef != "p1" || assignedTask.AssignedTilt.GuidanceRef != "g1" {
		t.Fatal("directed problem/guidance pair was not projected")
	}

	// Evaluation projects the submitted input beside its admitted peers and
	// the recorded rubric.
	evaluationConstruction, evaluationLocation := t051OptionsConstruction(t, catalog.ContextOptionEvaluationsV2)
	peer := OptionsEvaluationPeerV8{CandidateRef: "candidate-a", UnitRef: "p1", Content: json.RawMessage(`{"title":"Candidate A","approach":"Choose the selected path","implementation_commitments":["Make the change"],"verification_expectations":["Run the check"],"tradeoffs":[],"residual_risks":[],"source_refs":["selected-problem"]}`)}
	evaluation := OptionsEvaluationInputV8{UnitRef: "p1", Content: t051ProblemOptionsInput(), SourceLocations: []OptionsSourceLocationV8{evaluationLocation}, PeerCandidates: []OptionsEvaluationPeerV8{peer}, Criteria: OptionsEvaluationCriteriaV8()}
	evaluationReq, evaluationWire, err := BuildFramedOptionsEvaluationV8(evaluationConstruction, evaluation)
	if err != nil {
		t.Fatal(err)
	}
	if evaluationReq.ResponseContract.ModelCallBinding.ContextRef != catalog.ContextOptionEvaluationsV2 || !bytes.Contains(evaluationReq.RenderedRequest, []byte("candidate-a")) {
		t.Fatal("evaluation did not present the admitted same-Problem peer")
	}
	evaluationDecoded, err := DecodeExecutorRequestV8(evaluationWire)
	if err != nil {
		t.Fatal(err)
	}
	var evaluationTask OptionsEvaluationInputV8
	if err = json.Unmarshal(bytes.TrimSpace(evaluationDecoded.RequestSuffixParts[1].Content), &evaluationTask); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(evaluationTask.Criteria, OptionsEvaluationCriteriaV8()) || len(evaluationTask.PeerCandidates) != 1 || !bytes.Equal(evaluationTask.PeerCandidates[0].Content, peer.Content) {
		t.Fatal("evaluation did not project the admitted peers and rubric verbatim")
	}

	// Optional freeze capture for external evidence custody; disabled by
	// default so ordinary runs write nothing.
	if dir := os.Getenv("SPEC051_T002H_FREEZE_DIR"); dir != "" {
		if err = os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		generalContract, err := catalog.GenerationContractForContext(catalog.FramedOptionCandidatesArtifactTypeV2, catalog.ContextOptionCandidatesFramedGeneralV2)
		if err != nil {
			t.Fatal(err)
		}
		assignedContract, err := catalog.GenerationContractForContext(catalog.FramedOptionCandidatesArtifactTypeV2, catalog.ContextOptionCandidatesFramedAssignedV2)
		if err != nil {
			t.Fatal(err)
		}
		evaluationContract, err := catalog.GenerationContractForContext(catalog.FramedOptionEvaluationsArtifactTypeV2, catalog.ContextOptionEvaluationsV2)
		if err != nil {
			t.Fatal(err)
		}
		for name, data := range map[string][]byte{
			"options-general-p1.v8.json": wire, "options-assigned-p1.v8.json": assignedWire,
			"options-general-rendered.bin": first.RenderedRequest, "options-assigned-rendered.bin": assignedReq.RenderedRequest,
			"options-general-stage-prompt.txt": construction.Prompt.Bytes, "options-assigned-stage-prompt.txt": assignedConstruction.Prompt.Bytes,
			"options-selected-role-lens.txt": []byte(construction.Role.Instruction), "options-response-authority.txt": construction.ResponseAuthority,
			"options-evaluation-p1.v8.json": evaluationWire, "options-evaluation-rendered.bin": evaluationReq.RenderedRequest,
			"options-evaluation-stage-prompt.txt": evaluationConstruction.Prompt.Bytes,
			"options-general-projection.json":     generalContract.ProjectionBytes, "options-assigned-projection.json": assignedContract.ProjectionBytes,
			"options-evaluation-projection.json": evaluationContract.ProjectionBytes,
		} {
			if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
