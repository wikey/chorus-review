package run

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/schemas"
)

// prepareRetiredApprovalPresentation settles a genuine completion-identity
// Review journey and cuts the durable log just before its completion
// publications, leaving the settled wave under the retained decision
// surface's own presentation preparation. A fresh S2 run reaches this
// preparation only through the routing replacement or a presented
// coordinate (S3 owns fresh-run surface reachability), so this witness
// drives the preparation directly on the committed capture.
func prepareRetiredApprovalPresentation(t *testing.T) (string, reviewControlBriefWire, reviewControlFactsWire, []byte) {
	t.Helper()
	path, _, brief, facts, responseBytes := prepareCompletionPresentationArtifacts(t)
	return path, brief, facts, responseBytes
}

// prepareCompletionPresentationArtifacts is prepareRetiredApprovalPresentation
// with the raw prepared presentation retained, so label and schema witnesses
// can inspect the exact prepared bytes and outputs.
func prepareCompletionPresentationArtifacts(t *testing.T) (string, preparedOperatorPresentation, reviewControlBriefWire, reviewControlFactsWire, []byte) {
	t.Helper()
	path, _, _ := reviewCompletionJourneyFixture(t)
	if _, err := executeReviewCompletionGraph(t, path); err != nil {
		t.Fatal(err)
	}
	cutReviewCompletionLog(t, path, "artifact_published", "review", "chorus-review.normalized-findings.v1")
	state := readRunState(t, path)
	description := reviewDecisionOperationDescription()
	prepared, err := (reviewDecisionRecordedBindingV8{}).prepareOperatorPresentation(mustReader(t, path), state, reviewCompletionLog(t, path).State, description)
	if err != nil {
		t.Fatal(err)
	}
	var brief reviewControlBriefWire
	var facts reviewControlFactsWire
	for _, blob := range prepared.Blobs {
		switch blob.Ref {
		case prepared.Brief:
			if err := json.Unmarshal(blob.Wire, &brief); err != nil {
				t.Fatal(err)
			}
		case prepared.RequestedRefs[2]:
			if err := json.Unmarshal(blob.Wire, &facts); err != nil {
				t.Fatal(err)
			}
		}
	}
	if brief.InteractionSchema == "" || facts.FactsSchema == "" {
		t.Fatalf("prepared presentation lost its brief or facts: %+v %+v", brief, facts)
	}
	responseBytes, err := capturedReviewControlResponseSchema(t, path, state)
	if err != nil {
		t.Fatal(err)
	}
	return path, prepared, brief, facts, responseBytes
}

// capturedReviewControlResponseSchema reads the response contract member the
// run actually captured for its review-control interaction.
func capturedReviewControlResponseSchema(t *testing.T, path string, state State) ([]byte, error) {
	t.Helper()
	for _, step := range state.Steps {
		for _, input := range step.Inputs {
			if input.ArtifactType == "chorus-review.review-control-response-schema.v1" {
				return mustReader(t, path).ReadBlob(input.Content)
			}
		}
	}
	return nil, os.ErrNotExist
}

// TestReviewControlCompletionPresentationRetiresApprovalFromItsAdvertisedContract
// is the US1-AC5.5 witness: a run created under the completion capture
// identity presents its retained decision surface with facts, response
// contract, and display instructions that all omit the retired final
// approval requirement, even for a composition whose candidate satisfies
// the completion predicate, while the surface keeps adjust and stop.
func TestReviewControlCompletionPresentationRetiresApprovalFromItsAdvertisedContract(t *testing.T) {
	path, brief, facts, responseBytes := prepareRetiredApprovalPresentation(t)
	if !facts.Composition.ApprovalReady {
		t.Fatal("witness lost its approval-ready composition: the retirement must hold for ready candidates too")
	}
	if facts.FactsSchema != "chorus-review.review-control-facts.v3" {
		t.Fatalf("newly governed presentation kept its retained facts contract: %q", facts.FactsSchema)
	}
	raw, err := json.Marshal(facts)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if _, exists := fields["approval_available"]; exists {
		t.Fatal("newly governed facts still advertise the retired approval availability")
	}
	want := []string{"adjust_roles", "stop"}
	if strings.Join(facts.AvailableActions, ",") != strings.Join(want, ",") {
		t.Fatalf("newly governed actions = %v, want %v", facts.AvailableActions, want)
	}
	if strings.Join(brief.Facts.AvailableActions, ",") != strings.Join(want, ",") {
		t.Fatalf("newly governed brief actions = %v, want %v", brief.Facts.AvailableActions, want)
	}
	for _, choice := range brief.Choices {
		if choice.ChoiceRef == "approve_review" {
			t.Fatal("newly governed brief still offers the retired approval choice")
		}
		value, ok := choice.ResponseValue.(map[string]any)
		if !ok {
			t.Fatalf("choice %s lost its response value", choice.ChoiceRef)
		}
		if value["response_schema"] != "chorus-review.review-control-response.v2" {
			t.Fatalf("choice %s carries response schema %v", choice.ChoiceRef, value["response_schema"])
		}
	}
	if strings.Contains(string(responseBytes), "approve_review") {
		t.Fatal("captured response contract still admits the retired approval action")
	}
	if !strings.Contains(string(responseBytes), "chorus-review.review-control-response.v2") {
		t.Fatal("captured response contract lost its completion generation type")
	}
	// The captured display instructions omit the retired approval requirement
	// and present the completed Review as a processing fact with its derived
	// roster and attribution.
	if brief.DisplayPrompt.BlobRef == "" {
		t.Fatal("captured brief lost its display prompt")
	}
	displayBytes, err := mustReader(t, path).ReadBlob(brief.DisplayPrompt)
	if err != nil {
		t.Fatal(err)
	}
	display := string(displayBytes)
	_, control := split072Display(t, displayBytes)
	if strings.Contains(control, "resolve_assignments") {
		t.Fatal("actual Review Control acquired assignment-recovery answer meaning")
	}
	if strings.Contains(display, "approve_review") {
		t.Fatal("captured display instructions still advertise the retired approval action")
	}
	for _, required := range []string{"adjust_roles", "stop", "processing fact"} {
		if !strings.Contains(display, required) {
			t.Fatalf("captured display instructions lost %q", required)
		}
	}
}

// TestReviewControlCompletionResponseContractRefusesItsRetiredApprovalAnswer
// witnesses the admission layer of the retirement: the completion
// generation's response contract refuses a final approval answer under its
// own generation type, while the retained family contract kept for supported
// pending captures still admits one under its own bytes (US3-AC4 surface).
func TestReviewControlCompletionResponseContractRefusesItsRetiredApprovalAnswer(t *testing.T) {
	candidateRef := map[string]any{"blob_ref": "sha256:" + strings.Repeat("0", 64), "byte_length": 1}
	completion, err := schemas.Read("review-control-response-v2.schema.json")
	if err != nil {
		t.Fatalf("completion generation response contract is not installed: %v", err)
	}
	encoded, err := json.Marshal(map[string]any{"response_schema": "chorus-review.review-control-response.v2", "action": "approve_review", "candidate_ref": candidateRef})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := responsecontract.Validate(completion, encoded); err == nil {
		t.Fatal("completion generation response contract admitted the retired approval answer")
	}
	retained, err := schemas.Read("review-control-response-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	legacyEncoded, err := json.Marshal(map[string]any{"response_schema": "chorus-review.review-control-response.v1", "action": "approve_review", "candidate_ref": candidateRef})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := responsecontract.Validate(retained, legacyEncoded); err != nil {
		t.Fatalf("retained family response contract refused a supported pending approval: %v", err)
	}
}

// TestReviewControlCompletionPresentationCarriesItsGenerationLabels is the
// IFR-007 N-1 witness: the completion identity's presentation records its
// facts blob under the generation's own artifact type, and the prepared
// brief validates against the interaction-brief schema that carries the
// completion generation's facts branch.
func TestReviewControlCompletionPresentationCarriesItsGenerationLabels(t *testing.T) {
	_, prepared, _, _, _ := prepareCompletionPresentationArtifacts(t)
	factsLabel := ""
	for _, output := range prepared.Outputs {
		if output.Content == prepared.RequestedRefs[2] {
			factsLabel = output.ArtifactType
		}
	}
	if factsLabel != ReviewControlFactsArtifactV3 {
		t.Fatalf("completion presentation recorded its facts under %q, want its generation type %q", factsLabel, ReviewControlFactsArtifactV3)
	}
	var briefBytes []byte
	for _, blob := range prepared.Blobs {
		if blob.Ref == prepared.Brief {
			briefBytes = blob.Wire
		}
	}
	if briefBytes == nil {
		t.Fatal("prepared presentation lost its brief bytes")
	}
	var briefValue any
	if err := json.Unmarshal(briefBytes, &briefValue); err != nil {
		t.Fatal(err)
	}
	validateSchema(t, "../../schemas/interaction-brief-v2.schema.json", briefValue)
}
