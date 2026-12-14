package run

import (
	"encoding/json"
	"errors"

	"github.com/wikey/chorus-review/internal/store"
)

type reviewDecisionRecordedBindingV8 struct{}

func reviewDecisionOperationDescription() OperationDescription {
	return OperationDescription{ID: "review-decision", StageRef: "review", StepRef: "review", Presentation: "review-control", Kind: StepKindOperator, Operator: reviewDecisionRecordedBindingV8{}, Record: reviewDecisionGraphRecordV8{}, SharedOwner: true}
}

func (binding reviewDecisionRecordedBindingV8) locateOperator(reader *store.Store, state State, log ReducedRunLog) (operatorPosition, error) {
	return binding.locateOperatorOccurrence(reader, state, log, stageGraphOccurrence{})
}

func (reviewDecisionRecordedBindingV8) locateOperatorOccurrence(reader *store.Store, state State, log ReducedRunLog, occurrence stageGraphOccurrence) (operatorPosition, error) {
	owner, exists := log.Steps["review"]
	if !exists || owner.Stage != "review" {
		return operatorPosition{}, errors.New("Review decision lacks its actual owner")
	}
	position := operatorPosition{Owner: &owner, OutputTypes: []string{"chorus-review.review-record.v2"}, ResultType: "chorus-review.review-record.v2", PublishTogether: true}
	id := occurrence.InteractionID
	if interaction, exists := log.Interactions[id]; !exists || interaction.Requested == nil || interaction.Requested.Sequence != occurrence.Sequence {
		id = ""
		if log.PendingInteraction != nil {
			current := log.Interactions[log.PendingInteraction.InteractionRef]
			if current.Presentation == "review-control" {
				id = log.PendingInteraction.InteractionRef
			}
		}
	}
	if id == "" {
		return position, nil
	}
	interaction := log.Interactions[id]
	requested := interaction.Requested
	if requested == nil || requested.Stage != "review" || requested.Step != "review" || len(requested.Refs) != 3 || interaction.Presentation != "review-control" {
		return position, errors.New("Review decision lacks its actual requested operands")
	}
	position.InteractionID, position.Interaction = id, interaction
	position.Pending = log.PendingInteraction != nil && log.PendingInteraction.InteractionRef == id && interaction.Open
	if position.Pending {
		first := requested.OutputIndex
		if first < 0 || len(owner.Outputs) < first || len(owner.Outputs) > first+4 {
			return position, errors.New("Review presentation lacks its recorded output addresses")
		}
		if len(owner.Outputs) < first+4 {
			var normalized store.ContentRef
			if len(owner.Outputs) > first {
				normalized = owner.Outputs[first].Content
			} else {
				candidate, err := readJSON[reviewCandidateWire](reader, requested.Refs[1])
				if err != nil {
					return position, err
				}
				if candidate.NormalizedPreviewRef == nil {
					return position, errors.New("Review presentation lacks its selected normalized findings")
				}
				normalized = *candidate.NormalizedPreviewRef
			}
			generation, err := reviewControlContractGenerationFor(log.CapturedGraphIdentity)
			if err != nil {
				return position, err
			}
			all := []ArtifactRef{{"chorus-review.normalized-findings.v1", normalized}, {ReviewCandidateArtifactV1, requested.Refs[1]}, {generation.FactsType, requested.Refs[2]}, {InteractionBriefArtifactV2, requested.Refs[0]}}
			position.PresentationOutputs = all[len(owner.Outputs)-first:]
		}
		for _, input := range owner.Inputs {
			if input.ArtifactType != AssignmentWaveArtifactV1 {
				continue
			}
			for _, row := range log.AssignmentExecution.Waves {
				if row.ArtifactRef == input.Content && row.Status == "authorized" {
					position.PresentationUnsettled = true
				}
			}
		}
		return position, nil
	}
	if interaction.Open || interaction.Answer == nil || len(interaction.Actions) != 1 {
		return position, errors.New("Review decision lacks its actual admitted answer")
	}
	action, _ := interaction.Actions[0].(string)
	if action != "approve_review" && action != "stop" {
		return position, errors.New("adjustment belongs to its declared Review Wave occurrence")
	}
	position.FinishOutcome = "completed"
	if action == "stop" {
		position.FinishOutcome = "stopped"
	}
	rawRef := *interaction.Answer
	found := false
	for _, input := range owner.Inputs {
		found = found || input.ArtifactType == "chorus-review.cue-response.v2" && input.Content == rawRef
	}
	if !found {
		position.InputSuffix = []ArtifactRef{{"chorus-review.cue-response.v2", rawRef}}
	}
	return position, nil
}

func (reviewDecisionRecordedBindingV8) prepareOperatorOutputs(reader *store.Store, state State, log ReducedRunLog, position operatorPosition, slots []operatorOutputSlot) ([]ArtifactRef, []wavePreparedBlob, error) {
	if len(slots) != 1 || slots[0].ArtifactType != "chorus-review.review-record.v2" || slots[0].Occurrence != 0 || position.Interaction.Answer == nil || position.Interaction.Requested == nil || len(position.Interaction.Requested.Refs) != 3 {
		return nil, nil, errors.New("Review result lacks its actual admitted completion slot")
	}
	candidateRef := position.Interaction.Requested.Refs[1]
	candidate, err := readJSON[reviewCandidateWire](reader, candidateRef)
	if err != nil {
		return nil, nil, err
	}
	answer := *position.Interaction.Answer
	var record ReviewRecordV2
	if position.FinishOutcome == "completed" {
		record, err = buildApprovedReviewRecordV2(candidate, candidateRef, answer)
	} else {
		record = buildStoppedReviewRecordV2(candidate, candidateRef, answer)
	}
	if err != nil {
		return nil, nil, err
	}
	blob, err := prepareWaveJSON(record)
	if err != nil {
		return nil, nil, err
	}
	return []ArtifactRef{{"chorus-review.review-record.v2", blob.Ref}}, []wavePreparedBlob{blob}, nil
}

func (reviewDecisionRecordedBindingV8) prepareOperatorAnswer(reader *store.Store, state State, log ReducedRunLog, header cueHeader, original []byte) (preparedOperatorAnswer, error) {
	return prepareReviewControlAnswerV8(reader, state, log, header, original)
}

func readAdmittedReviewControlCue(reader *store.Store, ref store.ContentRef) (reviewControlCueV2, store.ContentRef, error) {
	body, err := reader.ReadBlob(ref)
	if err != nil {
		return reviewControlCueV2{}, store.ContentRef{}, err
	}
	current, rawErr := decodeStrict[reviewControlCueV2](body)
	if rawErr == nil && current.CueSchema == "chorus-review.cue-response.v2" && isReviewControlResponseType(current.Response.ResponseSchema) {
		return current, ref, nil
	}
	var tag struct{ Schema string }
	if err := json.Unmarshal(body, &tag); err != nil {
		return reviewControlCueV2{}, store.ContentRef{}, err
	}
	raw := ref
	if tag.Schema == recoveryCommitCaptureSchemaV1 {
		var capture recoveryCommitCaptureV1
		if err := json.Unmarshal(body, &capture); err != nil {
			return reviewControlCueV2{}, store.ContentRef{}, err
		}
		raw = capture.AnswerRef
		body, err = reader.ReadBlob(raw)
		if err != nil {
			return reviewControlCueV2{}, store.ContentRef{}, err
		}
	}
	cue, err := decodeStrict[reviewControlCueV2](body)
	if err != nil || cue.CueSchema != "chorus-review.cue-response.v2" || !isReviewControlResponseType(cue.Response.ResponseSchema) {
		return cue, raw, errors.Join(errors.New("admitted Review value lacks its typed raw Cue"), err)
	}
	return cue, raw, nil
}
