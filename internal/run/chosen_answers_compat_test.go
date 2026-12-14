package run

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func TestChosenAnswersLegacyBriefBoundaries(t *testing.T) {
	_, reader, _ := choiceRunFixture(t)
	const legacyPayload = "legacy brief private payload"
	assertLegacyDiagnostic := func(t *testing.T, err error) {
		t.Helper()
		if !errors.Is(err, errUnsupportedLegacyBrief) || !strings.Contains(err.Error(), "require implementation brief v4") || strings.Contains(err.Error(), legacyPayload) {
			t.Fatalf("unexpected legacy brief diagnostic: %v", err)
		}
	}
	briefRef, err := putJSON(reader, deliberate.ImplementationBriefV3Wire{Schema: deliberate.ImplementationBriefV3, BriefRef: legacyPayload})
	if err != nil {
		t.Fatal(err)
	}
	legacyAnswer, err := putJSON(reader, optionChoiceAcceptedAnswerV8{Response: json.RawMessage(`{"action":"select"}`), AdmittedUnits: []deliberate.BriefOptionUnitV3{{UnitRef: "legacy-work"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name  string
		slots []operatorOutputSlot
	}{
		{"before brief publication", []operatorOutputSlot{{ArtifactType: deliberate.ImplementationBriefV3}, {ArtifactType: optionChoiceOutcomeV3}}},
		{"after brief publication", []operatorOutputSlot{{ArtifactType: optionChoiceOutcomeV3}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			owner := ReducedLogStep{Stage: "options", Status: "open"}
			if len(test.slots) == 1 {
				owner.Outputs = []ArtifactRef{{deliberate.ImplementationBriefV3, briefRef}}
			}
			position := operatorPosition{Owner: &owner}
			position.Interaction.Answer = &legacyAnswer
			position.Interaction.Actions = []any{"select"}
			// These are the different missing-output lists returned by the
			// same recorded slot planner; neither operation may advance v3.
			outputs, blobs, err := completeAcceptedOptionChoiceV8(reader, State{}, ReducedRunLog{CapturedGraphIdentity: RunReviewCompletionGraphIdentityV1}, position, test.slots)
			assertLegacyDiagnostic(t, err)
			if len(outputs) != 0 || len(blobs) != 0 {
				t.Fatalf("legacy Choice attempted publication: %v %v", outputs, blobs)
			}
		})
	}

	shape, err := productschema.Read("implementation-report-response-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	schemaRef, err := reader.PutBlob(shape)
	if err != nil {
		t.Fatal(err)
	}
	presentation, err := putJSON(reader, implementationReportBriefWireV2{ImplementationBriefRef: briefRef, ResponseSchema: schemaRef, Actions: []string{"report", "stop"}})
	if err != nil {
		t.Fatal(err)
	}
	const id = "interaction-000001"
	// The immutable presentation and its captured response schema bind an
	// existing cue; they need not be reconstructed to admit Stop.
	state := State{PendingInteraction: &PendingInteraction{InteractionRef: id, Brief: presentation}}
	log := ReducedRunLog{CapturedGraphIdentity: RunReviewCompletionGraphIdentityV1, Interactions: map[string]ReducedLogInteraction{id: {Open: true, Presented: &presentation, Presentation: "implementation_report"}}}
	respond := func(action string, ref store.ContentRef) (preparedOperatorAnswer, error) {
		t.Helper()
		body := map[string]any{"response_schema": deliberate.ImplementationReportResponseV2, "action": action, "implementation_brief_ref": ref}
		if action == "report" {
			body["report"] = map[string]any{"summary": "No changes made.", "preparation": "manual", "obligations": []any{}, "original_risks": []any{}, "new_risks": []any{}}
			body["terminal_disposition"] = "deferred"
			body["rationale"] = "Legacy evidence is preserved."
			body["accepted_risk_refs"] = []any{}
		}
		header, wire := choiceCue(t, body)
		return (implementationReportRecordedBindingV8{}).prepareOperatorAnswer(reader, state, log, header, wire)
	}
	_, err = respond("report", briefRef)
	assertLegacyDiagnostic(t, err)
	// Stop still binds the presented ref even when the brief body is unavailable.
	blobPath, err := reader.BlobPath(briefRef)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(blobPath); err != nil {
		t.Fatal(err)
	}
	if _, err := respond("stop", presentation); err == nil {
		t.Fatal("Stop accepted another brief reference")
	}
	if answer, err := respond("stop", briefRef); err != nil || answer.Action != "stop" {
		t.Fatalf("pending report could not stop: %+v %v", answer, err)
	}
}
