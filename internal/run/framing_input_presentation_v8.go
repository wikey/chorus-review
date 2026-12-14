package run

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

func (framingInputRecordedBindingV8) prepareOperatorPresentation(reader *store.Store, state State, log ReducedRunLog, description OperationDescription) (preparedOperatorPresentation, error) {
	var result preparedOperatorPresentation
	fail := func(err error) (preparedOperatorPresentation, error) { return preparedOperatorPresentation{}, err }
	resolution, err := operatorPresentationResolution(reader, state, description)
	if err != nil {
		return fail(err)
	}
	step, exists := log.Steps["framing_input"]
	if !exists || len(step.Inputs) < 2 {
		return fail(errors.New("Framing input lacks its actual Review roots"))
	}
	context, input, err := approvedFramingContextV8(reader, state, resolution, *stepByRef(&state, "framing_input"), log)
	if err != nil {
		return fail(err)
	}
	contextBlob, err := prepareWaveJSON(context)
	if err != nil {
		return fail(err)
	}
	input.ReviewContextRef = contextBlob.Ref
	if err := deliberate.ValidateFramingInputV2(input, false); err != nil {
		return fail(err)
	}
	inputBlob, err := prepareWaveJSON(input)
	if err != nil {
		return fail(err)
	}
	var recordRef store.ContentRef
	recordKind := "chorus-review.review-record.v2"
	for _, prior := range step.Inputs {
		if prior.ArtifactType == "chorus-review.review-record.v2" || prior.ArtifactType == ReviewCompletionArtifactV1 {
			recordRef, recordKind = prior.Content, prior.ArtifactType
		}
	}
	needed := []ArtifactRef{{recordKind, recordRef}, {ReviewCandidateArtifactV1, step.Inputs[1].Content}, {deliberate.ReviewContextSchema, contextBlob.Ref}, {deliberate.FramingInputSchemaV2, inputBlob.Ref}, {"chorus-review.normalized-findings.v1", context.NormalizedFindingsRef}, {"chorus-review.review-bundle.v1", resolution.ReviewBundleRef}}
	needed = append(needed, resolution.DeliberationBinding...)
	var display store.ContentRef
	for _, binding := range resolution.PromptBindings {
		if string(binding.PromptKind) == "framing_input_display" {
			display = binding.Content
		}
	}
	if display.BlobRef == "" {
		return fail(errors.New("captured Framing input display is missing"))
	}
	needed = append(needed, ArtifactRef{"chorus-review.prompt-content.v1", display})
	for index, prior := range step.Inputs {
		if index >= len(needed) || prior != needed[index] {
			return fail(errors.New("Framing input roots differ from admitted prefix"))
		}
	}
	_, contextShape, err := capturedForwardSchema(reader, resolution, "review-context-v1")
	if err != nil {
		return fail(err)
	}
	_, inputShape, err := capturedForwardSchema(reader, resolution, "framing-input-v2")
	if err != nil {
		return fail(err)
	}
	for _, item := range []struct{ shape, wire []byte }{{contextShape, contextBlob.Wire}, {inputShape, inputBlob.Wire}} {
		if _, err := responsecontract.Validate(item.shape, item.wire); err != nil {
			return fail(err)
		}
	}
	responseSchema, _, err := capturedForwardSchema(reader, resolution, "framing-input-response-v2")
	if err != nil {
		return fail(err)
	}
	_, briefShape, err := capturedForwardSchema(reader, resolution, "forward-interaction-brief-v1")
	if err != nil {
		return fail(err)
	}
	id := fmt.Sprintf("interaction-%06d", state.Run.NextInteractionNumber)
	facts := framingInputBriefFactsV1{ReviewRecordRef: recordRef, ReviewContextRef: contextBlob.Ref, PresentedInputRef: inputBlob.Ref, ReviewBundleRef: resolution.ReviewBundleRef, FindingRefs: []string{}, Eligible: len(input.Findings) > 0}
	for _, finding := range input.Findings {
		facts.FindingRefs = append(facts.FindingRefs, finding.Finding.StableFindingRef)
	}
	actions := []string{"submit_alternate", "stop"}
	if facts.Eligible {
		actions = append([]string{"use_presented"}, actions...)
	}
	brief := framingInputBriefV1{Schema: forwardInteractionBriefV1, InteractionRef: id, StageRef: "framing", StepRef: "framing_input", Family: "framing_input", Actions: actions, DisplayPrompt: display, ResponseSchema: responseSchema, Facts: facts, Evidence: []ArtifactRef{{deliberate.ReviewContextSchema, contextBlob.Ref}, {deliberate.FramingInputSchemaV2, inputBlob.Ref}, {recordKind, recordRef}}}
	raw, err := json.Marshal(brief)
	if err != nil {
		return fail(err)
	}
	if _, err = responsecontract.Validate(briefShape, raw); err != nil {
		return fail(err)
	}
	briefBlob := wavePreparedBlob{Ref: framingRecoveryRecordRef(raw), Wire: raw}
	result = preparedOperatorPresentation{InteractionID: id, Inputs: needed, Blobs: []wavePreparedBlob{contextBlob, inputBlob, briefBlob}, Brief: briefBlob.Ref}
	return result, nil
}
