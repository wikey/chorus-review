package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/store"
)

func (reviewDecisionRecordedBindingV8) prepareOperatorPresentation(reader *store.Store, state State, log ReducedRunLog, description OperationDescription) (preparedOperatorPresentation, error) {
	step := reviewStep(&state)
	if step == nil || step.Status != "running" || state.PendingInteraction != nil {
		return preparedOperatorPresentation{}, errors.New("Review presentation lacks its completed model-work boundary")
	}
	prepared, sources, err := readReviewProjectionOperandsV8(reader, state)
	if err != nil {
		return preparedOperatorPresentation{}, err
	}
	roles, err := restoreRoleResultsV8(reader, prepared, *step, state.AssignmentExecution.Assignments)
	if err != nil {
		return preparedOperatorPresentation{}, err
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		return preparedOperatorPresentation{}, err
	}
	omitted := map[string]bool{}
	var previous *store.ContentRef
	if description.Occurrence.Sequence != 0 {
		var operands admittedReviewAdjustmentV8
		roles, operands, err = admittedReviewAdjustmentOperandsV8(reader, state, log, prepared, roles, description.Occurrence, "presentation")
		if err != nil {
			return preparedOperatorPresentation{}, err
		}
		omitted, previous = operands.Omitted, operands.Previous
	}
	for _, id := range prepared.Profile.ReviewChorus.RequiredRoles {
		index := -1
		for i, role := range prepared.Roles {
			if role.Role.RoleID == id {
				index = i
				break
			}
		}
		if index < 0 || roles[index].Selected == nil && roles[index].Operator == nil {
			return preparedOperatorPresentation{}, errors.New("Review presentation retains an uncovered required role")
		}
	}
	normalized := normalizeReviewFromRoles(prepared.Roles, sources, roles)
	if previous != nil {
		normalized = normalizeAdjustedReviewFromRoles(prepared.Roles, sources, roles, omitted)
	}
	normal, err := prepareWaveJSON(normalized)
	if err != nil {
		return preparedOperatorPresentation{}, err
	}
	number := state.Run.NextInteractionNumber
	candidate := buildReviewCandidateV8(prepared, roles, normal.Ref, state.Configuration.Resolution.Content, number)
	if previous != nil {
		candidate = buildAdjustedReviewCandidateV8(prepared, roles, normal.Ref, state.Configuration.Resolution.Content, number, *previous, omitted, "adjusted_wave")
	}
	selected, err := prepareWaveJSON(candidate)
	if err != nil {
		return preparedOperatorPresentation{}, err
	}
	factsSchema, responseSchema, display, err := interactionContractRefs(reader, state, *step)
	if err != nil {
		return preparedOperatorPresentation{}, err
	}
	generation, err := reviewControlContractGenerationFor(log.CapturedGraphIdentity)
	if err != nil {
		return preparedOperatorPresentation{}, err
	}
	actions := []string{"adjust_roles"}
	if generation.AdvertiseApprove && candidate.Composition.ApprovalReady {
		actions = append(actions, "approve_review")
	}
	actions = append(actions, "stop")
	id := fmt.Sprintf("interaction-%06d", number)
	facts := buildReviewControlFactsV8(reader, prepared, resolution, state, candidate, selected.Ref, id, actions, generation)
	factsBlob, err := prepareWaveJSON(facts)
	if err != nil {
		return preparedOperatorPresentation{}, err
	}
	brief := buildReviewControlBrief(facts, factsSchema, responseSchema, display, selected.Ref, append([]ArtifactRef(nil), step.Attempts...), number, generation)
	briefBlob, err := prepareWaveJSON(brief)
	if err != nil {
		return preparedOperatorPresentation{}, err
	}
	return preparedOperatorPresentation{Presentation: "review-control", RequestedRefs: []store.ContentRef{briefBlob.Ref, selected.Ref, factsBlob.Ref}, Outputs: []ArtifactRef{{"chorus-review.normalized-findings.v1", normal.Ref}, {ReviewCandidateArtifactV1, selected.Ref}, {generation.FactsType, factsBlob.Ref}, {InteractionBriefArtifactV2, briefBlob.Ref}}, RecordRevision: true, InteractionID: id, Blobs: []wavePreparedBlob{normal, selected, factsBlob, briefBlob}, Brief: briefBlob.Ref}, nil
}
