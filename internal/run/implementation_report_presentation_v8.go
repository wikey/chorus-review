package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

func (implementationReportRecordedBindingV8) prepareOperatorPresentation(reader *store.Store, state State, log ReducedRunLog, description OperationDescription) (preparedOperatorPresentation, error) {
	fail := func(err error) (preparedOperatorPresentation, error) { return preparedOperatorPresentation{}, err }
	resolution, err := operatorPresentationResolution(reader, state, description)
	if err != nil {
		return fail(err)
	}
	step := stepByRef(&state, "implementation_report")
	if step == nil || len(step.Inputs) < 1 || len(step.Inputs) > 2 {
		return fail(errors.New("implementation report lacks its selected brief input"))
	}
	if step.Status != "running" {
		return fail(errors.New("implementation report is not ready for presentation"))
	}
	input := step.Inputs[0]
	if input.ArtifactType == deliberate.ImplementationBriefV3 {
		return fail(errUnsupportedLegacyBrief)
	}
	if input.ArtifactType != deliberate.ImplementationBriefV4 {
		return fail(errors.New("implementation report lacks a typed v4 brief input"))
	}
	ref := input.Content
	brief, err := readImplementationBriefReportFactsV8(reader, ref)
	if err != nil {
		return fail(err)
	}
	var display store.ContentRef
	for _, binding := range resolution.PromptBindings {
		if binding.PromptKind == catalog.PromptKindImplementationDispositionDisplay {
			if display.BlobRef != "" {
				return fail(errors.New("report display binding is ambiguous"))
			}
			display = binding.Content
		}
	}
	if display.BlobRef == "" {
		return fail(errors.New("report display was not captured"))
	}
	if data, err := reader.ReadBlob(display); err != nil || len(data) == 0 {
		return fail(errors.New("report display bytes unavailable"))
	}
	response, _, err := capturedForwardSchema(reader, resolution, "implementation-report-response-v2")
	if err != nil {
		return fail(err)
	}
	_, shape, err := capturedForwardSchema(reader, resolution, "implementation-report-brief-v2")
	if err != nil {
		return fail(err)
	}
	id := fmt.Sprintf("interaction-%06d", state.Run.NextInteractionNumber)
	pending := implementationReportBriefWireV2{Schema: implementationReportBriefV2, InteractionRef: id, StageRef: "implementation", StepRef: "implementation_report", Family: "implementation_report", ImplementationBriefRef: ref, Obligations: brief.Obligations, Risks: brief.Risks, Actions: []string{"report", "stop"}, DisplayPrompt: display, ResponseSchema: response}
	blob, err := prepareWaveJSON(pending)
	if err != nil {
		return fail(err)
	}
	if _, err := responsecontract.Validate(shape, blob.Wire); err != nil {
		return fail(err)
	}
	return preparedOperatorPresentation{InteractionID: id, Blobs: []wavePreparedBlob{blob}, Brief: blob.Ref}, nil
}
