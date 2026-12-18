package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

// Fresh admission returns private values. The accepted adjustment's one opaque
// answer ref selects the existing prepared-effect capture; decisions still name
// the unchanged raw Cue, keeping the content graph acyclic.
func prepareReviewControlAnswerV8(reader *store.Store, state State, log ReducedRunLog, header cueHeader, original []byte) (preparedOperatorAnswer, error) {
	fail := func(message string) (preparedOperatorAnswer, error) {
		return preparedOperatorAnswer{}, errors.New(message)
	}
	if len(original) > maxOperatorResponseBytes || header.CueSchema != "chorus-review.cue-response.v2" || state.PendingInteraction == nil || state.PendingInteraction.InteractionRef != header.InteractionRef || state.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 {
		return fail("invalid current Review-control cue")
	}
	prior, exists := log.Interactions[header.InteractionRef]
	owner, owned := log.Steps["review"]
	if !exists || !owned || owner.Stage != "review" || owner.Status != "awaiting_input" || !prior.Open || prior.Answer != nil || prior.Recovery != nil || prior.Presented == nil || *prior.Presented != state.PendingInteraction.Brief || prior.Presentation != "review-control" || prior.Revision != int64(state.Run.Revision) || state.ReviewControl.CurrentCandidateRef == nil {
		return fail("Review-control cue is not current")
	}
	brief, err := readJSON[reviewControlBriefWire](reader, *prior.Presented)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	if brief.Target.InteractionRef != header.InteractionRef || brief.Label.Type != "review_control" || brief.StageRef != "review" || brief.Facts.CurrentCandidateRef != *state.ReviewControl.CurrentCandidateRef || brief.Facts.ConfigurationResolutionRef != state.Configuration.Resolution.Content {
		return fail("invalid current Review-control brief")
	}
	step := reviewStep(&state)
	if step == nil || step.Status != "awaiting_input" {
		return fail("Review-control step is not pending")
	}
	_, responseRef, _, err := interactionContractRefs(reader, state, *step)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	if responseRef != brief.ResponseSchema {
		return fail("Review-control response schema differs from capture")
	}
	shape, err := readOperatorResponseSchema(reader, responseRef)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	var object map[string]any
	if err := header.Response.Decode(&object); err != nil || object == nil {
		return fail("invalid Review-control response mapping")
	}
	responseBytes, err := json.Marshal(object)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	if _, err := responsecontract.Validate(shape, responseBytes); err != nil {
		return preparedOperatorAnswer{}, fmt.Errorf("invalid Review-control cue: %w", err)
	}
	expectedResponseType, err := reviewControlResponseSchemaType(shape)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	answer, err := decodeStrict[reviewControlCueV2](original)
	if err != nil || answer.CueSchema != header.CueSchema || answer.InteractionRef != header.InteractionRef || answer.Response.ResponseSchema != expectedResponseType {
		return preparedOperatorAnswer{}, errors.Join(errors.New("invalid Review-control cue"), err)
	}
	if !containsString(brief.Facts.AvailableActions, answer.Response.Action) {
		return fail("unsupported Review-control action")
	}
	candidateRef := *state.ReviewControl.CurrentCandidateRef
	candidate, err := readJSON[reviewCandidateWire](reader, candidateRef)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	if candidate.CandidateRevision != state.ReviewControl.CandidateRevision || candidate.ConfigurationResolutionRef != state.Configuration.Resolution.Content {
		return fail("invalid current Review Candidate")
	}
	rawRef := framingRecoveryRecordRef(original)
	switch answer.Response.Action {
	case "approve_review":
		if err := validateTerminalReviewResponse(answer.Response, "approve_review"); err != nil || answer.Response.CandidateRef == nil || *answer.Response.CandidateRef != candidateRef || !candidate.Composition.ApprovalReady || candidate.Composition.UnresolvedCount != 0 {
			return preparedOperatorAnswer{}, errors.Join(errors.New("Review Candidate is not approval-ready"), err)
		}
		if _, err := buildApprovedReviewRecordV2(candidate, candidateRef, rawRef); err != nil {
			return preparedOperatorAnswer{}, err
		}
		return preparedOperatorAnswer{RecordRevision: true, Canonical: append([]byte(nil), original...), Action: "approve_review"}, nil
	case "stop":
		if err := validateTerminalReviewResponse(answer.Response, "stop"); err != nil {
			return preparedOperatorAnswer{}, err
		}
		return preparedOperatorAnswer{RecordRevision: true, Canonical: append([]byte(nil), original...), Action: "stop"}, nil
	case "adjust_roles":
	default:
		return fail("unsupported Review-control action")
	}
	if answer.Response.CandidateRef != nil || len(answer.Response.RoleActions) == 0 {
		return fail("adjust_roles requires role actions and no Candidate ref")
	}
	prepared, sources, err := restorePreparedV8(reader, state, *step)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	roles, err := restoreRoleResultsV8(reader, prepared, *step, state.AssignmentExecution.Assignments)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	applyCandidateSelections(roles, candidate)
	facts := map[string]reviewControlRoleFact{}
	for _, fact := range brief.Facts.RoleFacts {
		facts[fact.RoleID] = fact
	}
	seen, omitted := map[string]bool{}, map[string]bool{}
	for _, id := range omittedCandidateRoles(candidate) {
		omitted[id] = true
	}
	dispatched := false
	var newlyOmitted []string
	for _, action := range answer.Response.RoleActions {
		fact, ok := facts[action.RoleID]
		if !ok || seen[action.RoleID] || !containsString(fact.AvailableActions, action.Action) {
			return fail("invalid or duplicate Review role action")
		}
		seen[action.RoleID] = true
		switch action.Action {
		case "dispatch_target":
			if action.TargetRef == "" || !containsString(fact.CompatibleTargetRefs, action.TargetRef) || action.ResponsePath != "" || action.ResponseSHA256 != "" || action.Preparation != "" || action.DownstreamTargetRef != "" {
				return fail("invalid Review dispatch target")
			}
			dispatched = true
		case "omit_role":
			if !canOmitReviewRoleV8(prepared.Profile, candidate, action.RoleID) || action.TargetRef != "" || action.ResponsePath != "" || action.ResponseSHA256 != "" || action.Preparation != "" || action.DownstreamTargetRef != "" {
				return fail("role omission is not composition-safe")
			}
			if !omitted[action.RoleID] {
				newlyOmitted = append(newlyOmitted, action.RoleID)
			}
			omitted[action.RoleID] = true
		default:
			return fail("unknown Review role action")
		}
	}
	if !dispatched {
		remaining := 0
		for _, branch := range candidate.RoleBranches {
			if !omitted[branch.RoleID] && branch.Source != "omitted" && branch.SelectedValueRef != nil {
				remaining++
			}
		}
		if remaining < candidate.Composition.MinSuccessfulRoles {
			return fail("combined Review omissions leave fewer selected roles than the captured quorum")
		}
	}
	private := []wavePreparedBlob{{Ref: rawRef, Wire: append([]byte(nil), original...)}}
	calls := []preparedCall{}
	assignmentValues := map[store.ContentRef]AssignmentV1{}
	number := state.AssignmentExecution.NextAssignmentNumber
	for _, action := range answer.Response.RoleActions {
		if action.Action != "dispatch_target" {
			continue
		}
		index := -1
		for i, role := range prepared.Roles {
			if role.Role.RoleID == action.RoleID {
				index = i
				break
			}
		}
		if index < 0 {
			return fail("Review role is outside captured roster")
		}
		position := -1
		for i, target := range prepared.CapturedTargets {
			if target.TargetRef == action.TargetRef {
				position = i
				break
			}
		}
		if position < 0 {
			return fail("Review target left captured registry")
		}
		priorRef, err := latestAssignmentForRole(reader, state, action.RoleID)
		if err != nil {
			return preparedOperatorAnswer{}, err
		}
		call, blobs, err := prepareReviewCallBytesV8(reader, prepared, sources, state.Configuration.Resolution.Content, index, position, number, len(roles[index].Attempts)+1, prepared.Roles[index].Role, prepared.CapturedTargets[position], answer.InteractionRef, state.Run.RunID+":"+answer.InteractionRef, &priorRef, &reviewCallAuthority{AnswerRef: rawRef, OperatorInputRef: rawRef}, "")
		if err != nil {
			return preparedOperatorAnswer{}, err
		}
		for _, blob := range blobs {
			if blob.Ref == call.AssignmentRef {
				var value AssignmentV1
				if err := json.Unmarshal(blob.Wire, &value); err != nil {
					return preparedOperatorAnswer{}, err
				}
				assignmentValues[blob.Ref] = value
			}
		}
		private = append(private, blobs...)
		calls = append(calls, call)
		number++
	}
	var family preparedReviewFamily
	if len(calls) != 0 {
		order := make([]store.ContentRef, len(calls))
		for i, call := range calls {
			order[i] = call.AssignmentRef
		}
		family, err = prepareReviewFamilyBytes(prepared.Profile.ReviewChorus.MaxParallelCalls, "review-control-"+answer.InteractionRef, calls, order, "review_control", &answer.InteractionRef, time.Now().UTC(), func(ref store.ContentRef) (AssignmentV1, error) {
			value, ok := assignmentValues[ref]
			if !ok {
				return AssignmentV1{}, errors.New("private Review assignment is missing")
			}
			return value, nil
		})
		if err != nil {
			return preparedOperatorAnswer{}, err
		}
		private = append(private, family.Blobs...)
		calls = family.Calls
	}
	capture := recoveryCommitCaptureV1{Schema: recoveryCommitCaptureSchemaV1, RunID: state.Run.RunID, InteractionID: answer.InteractionRef, AnswerRef: rawRef, Stage: "review", Step: "review", PreDispatch: []recoveryCommitFactV1{}}
	add := func(kind string, stage, step *string, refs []store.ContentRef, facts any) error {
		fact, err := captureRecoveryCommitFact(kind, step, stage, refs, facts)
		if err == nil {
			capture.PreDispatch = append(capture.PreDispatch, fact)
		}
		return err
	}
	if err := add("revision_recorded", nil, nil, []store.ContentRef{}, map[string]any{"revision": state.Run.Revision + 1}); err != nil {
		return preparedOperatorAnswer{}, err
	}
	inputs := []ArtifactRef{{"chorus-review.cue-response.v2", rawRef}}
	if len(calls) != 0 {
		inputs = append(inputs, ArtifactRef{ParallelCallPlanArtifactV1, family.PlanRef})
	}
	for i, call := range calls {
		decision := call.AssignmentDecisionRef
		row := AssignmentState{call.AssignmentID, call.AssignmentRef, "authorized", &decision, []store.ContentRef{}, nil, nil, "", nil}
		if err := add("assignment_recorded", nil, nil, assignmentRowRefs(row), map[string]any{"assignment_index": len(state.AssignmentExecution.Assignments) + i, "assignment": row}); err != nil {
			return preparedOperatorAnswer{}, err
		}
		inputs = append(inputs, ArtifactRef{AssignmentArtifactV1, call.AssignmentRef}, ArtifactRef{AssignmentDecisionArtifactV1, call.AssignmentDecisionRef}, ArtifactRef{request.ExecutorRequestSchemaV8, call.RequestRef})
	}
	if len(calls) != 0 {
		row := AssignmentWaveState{"review-control-" + answer.InteractionRef, family.WaveRef, "authorized"}
		if err := add("wave_recorded", nil, nil, []store.ContentRef{family.WaveRef}, map[string]any{"wave_index": len(state.AssignmentExecution.Waves), "wave": row}); err != nil {
			return preparedOperatorAnswer{}, err
		}
		inputs = append(inputs, ArtifactRef{AssignmentWaveArtifactV1, family.WaveRef})
	}
	if err := forEachStepInputBatch(inputs, len(step.Inputs), func(index int, batch []ArtifactRef, refs []store.ContentRef) error {
		return add("step_inputs_recorded", stringPtr("review"), stringPtr("review"), refs, map[string]any{"step": "review", "first_index": index, "inputs": batch})
	}); err != nil {
		return preparedOperatorAnswer{}, err
	}
	if err := capture.validateIdentity(state.Run.RunID, answer.InteractionRef, rawRef); err != nil {
		return preparedOperatorAnswer{}, err
	}
	canonical, err := json.Marshal(capture)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	bodies := make([][]byte, len(private))
	for i, blob := range private {
		bodies[i] = blob.Wire
	}
	return preparedOperatorAnswer{RecordRevision: true, Canonical: canonical, PrivateBlobs: bodies, Action: "adjust_roles", progressOmitted: newlyOmitted}, nil
}
