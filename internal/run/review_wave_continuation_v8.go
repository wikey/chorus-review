package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

func (reviewCallsRecordedBindingV8) waveContinuationAvailable(reader *store.Store, state State, member waveMemberPosition) (bool, error) {
	return reviewFallbackAvailableV8(reader, state, member)
}

func reviewFallbackAvailableV8(reader *store.Store, state State, member waveMemberPosition) (bool, error) {
	if member.Row.Status != "unresolved" || member.Owner.TargetPolicySource != "profile_order" || member.Owner.AutomaticTargetPosition == nil || len(member.Row.AttemptRefs) == 0 {
		return false, nil
	}
	attempt, err := readJSON[reviewAttemptWire](reader, member.Row.AttemptRefs[len(member.Row.AttemptRefs)-1])
	if err != nil {
		return false, err
	}
	if attempt.AssignmentRef != member.Row.AssignmentArtifactRef {
		return false, errors.New("Review fallback result belongs to another assignment")
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		return false, err
	}
	_, available := nextUnavailableTarget(attempt.PreInferenceFailure != "", *member.Owner.AutomaticTargetPosition, len(member.Owner.AutomaticTargetRefs), resolution.EffectiveProfile.AutomaticFallbackTolerance)
	return available, nil
}

func (reviewCallsRecordedBindingV8) prepareWaveContinuation(reader *store.Store, state State, position wavePosition, member waveMemberPosition, result *stageResult) (*preparedWaveContinuation, error) {
	available, err := reviewFallbackAvailableV8(reader, state, member)
	if err != nil || !available {
		return nil, err
	}
	prior, err := readJSON[reviewAttemptWire](reader, member.Row.AttemptRefs[len(member.Row.AttemptRefs)-1])
	if err != nil {
		return nil, err
	}
	if member.Row.DecisionRef == nil || prior.AssignmentWaveRef != position.WaveRef || prior.RequestRef != member.Request || prior.AssignmentDecisionRef != *member.Row.DecisionRef {
		return nil, errors.New("Review fallback lost its actual parent request/decision/result")
	}
	if result != nil && (result.Review == nil || result.Review.Attempt.PreInferenceFailure != prior.PreInferenceFailure) {
		return nil, errors.New("Review fallback differs from its published terminal cause")
	}
	prepared, sources, err := restorePreparedV8(reader, state, *position.Owner)
	if err != nil {
		return nil, err
	}
	index := -1
	for i, role := range prepared.Roles {
		if role.Role.RoleID == member.Owner.RoleID {
			index = i
			break
		}
	}
	if index < 0 {
		return nil, errors.New("Review fallback parent is outside its captured roster")
	}
	role := prepared.Roles[index]
	next, available := nextUnavailableTarget(prior.PreInferenceFailure != "", *member.Owner.AutomaticTargetPosition, len(role.Targets), *prepared.Profile.ReviewChorus.AutomaticFallbackTolerance)
	if !available {
		return nil, errors.New("Review fallback captured target chain differs from its actual parent")
	}
	call, blobs, err := prepareReviewCallBytesV8(reader, prepared, sources, state.Configuration.Resolution.Content, index, next, state.AssignmentExecution.NextAssignmentNumber, next+1, role.Role, role.Targets[next], "", "", &prior.AssignmentRef, nil, prior.PreInferenceFailure)
	if err != nil {
		return nil, err
	}
	readAssignment := func(ref store.ContentRef) (AssignmentV1, error) {
		for _, blob := range blobs {
			if blob.Ref == ref {
				var value AssignmentV1
				err := json.Unmarshal(blob.Wire, &value)
				return value, err
			}
		}
		return AssignmentV1{}, errors.New("Review private fallback lacks its prepared assignment")
	}
	family, err := prepareReviewFamilyBytes(prepared.Profile.ReviewChorus.MaxParallelCalls, fmt.Sprintf("review-wave-%04d", len(state.AssignmentExecution.Waves)+1), []preparedCall{call}, nil, "automatic_fallback", nil, time.Now().UTC(), readAssignment)
	if err != nil {
		return nil, err
	}
	var wave AssignmentWaveV1
	for _, blob := range family.Blobs {
		if blob.Ref == family.WaveRef {
			if err := json.Unmarshal(blob.Wire, &wave); err != nil {
				return nil, err
			}
		}
	}
	call = family.Calls[0]
	work := stageCall{TaskRef: fmt.Sprintf("review-%s-%04d", call.Role.RoleID, call.AttemptNumber), StageRef: "review", Role: call.Role.RoleID, Target: call.Target, Contract: call.Envelope.ResponseContract.CanonicalSchema, AssignmentID: call.AssignmentID, AssignmentRef: call.AssignmentRef, DecisionRef: call.AssignmentDecisionRef, WaveRef: call.WaveRef, ResolvedTargetRef: call.Envelope.ResolvedTargetRef, BundleBinding: call.BundleBinding}
	work.CompatibleTargetRefs = append([]string{}, call.CompatibleTargetRefs...)
	// Publication/dispatch will rehydrate and join this data to actual rows.
	return &preparedWaveContinuation{Call: waveCallV8{Review: &call, call: work, envelope: call.Envelope, wire: call.Canonical, requestRef: call.RequestRef}, Wave: wave, WaveRef: family.WaveRef, PlanRef: family.PlanRef, Plan: *family.Plan, Blobs: append(blobs, family.Blobs...)}, nil
}

func resolveReviewAutomaticContinuationV8(reader *store.Store, log ReducedRunLog, position wavePosition, member waveMemberPosition, work waveCallV8, decision AssignmentDecisionV1, role ResolvedRoleV8, resolution ConfigurationResolutionV8) error {
	owner := member.Owner
	if position.Plan.Mode != "automatic_fallback" || len(position.Wave.AssignmentRefs) != 1 || owner.PredecessorAssignmentRef == nil || decision.PredecessorAssignmentRef == nil || decision.Source != "profile_policy" || decision.Action != "automatic_fallback" || decision.AnswerRef != nil || decision.OperatorInputRef != nil || owner.AutomaticTargetPosition == nil || owner.TargetPolicySource != "profile_order" {
		return errors.New("Review fallback lacks its actual profile-policy predecessor decision")
	}
	var parent *AssignmentState
	for i := range log.AssignmentExecution.Assignments {
		row := &log.AssignmentExecution.Assignments[i]
		if row.AssignmentArtifactRef == *decision.PredecessorAssignmentRef {
			if parent != nil {
				return errors.New("Review fallback has duplicate parent rows")
			}
			parent = row
		}
	}
	if parent == nil || parent.AssignmentRef != *owner.PredecessorAssignmentRef || parent.Status != "superseded" || parent.SupersededBy == nil || *parent.SupersededBy != owner.AssignmentRef || len(parent.AttemptRefs) == 0 {
		return errors.New("Review fallback lost its current parent supersession")
	}
	prior, err := readJSON[AssignmentV1](reader, parent.AssignmentArtifactRef)
	if err != nil {
		return err
	}
	attempt, err := readJSON[reviewAttemptWire](reader, parent.AttemptRefs[len(parent.AttemptRefs)-1])
	if err != nil {
		return err
	}
	if prior.RoleID != owner.RoleID || prior.TargetPolicySource != "profile_order" || prior.AutomaticTargetPosition == nil || attempt.AssignmentRef != parent.AssignmentArtifactRef || attempt.PreInferenceFailure == "" {
		return errors.New("Review fallback parent lacks its actual unavailable result")
	}
	next, available := nextUnavailableTarget(true, *prior.AutomaticTargetPosition, len(role.OrderedTargetRefs), resolution.EffectiveProfile.AutomaticFallbackTolerance)
	if !available || next != *owner.AutomaticTargetPosition || role.OrderedTargetRefs[next] != work.call.Target.TargetRef || owner.AdvanceCause != "automatic" || owner.AdvanceTrigger != attempt.PreInferenceFailure || owner.AdvanceFromPosition == nil || *owner.AdvanceFromPosition != next-1 || owner.AdvanceToPosition == nil || *owner.AdvanceToPosition != next {
		return errors.New("Review fallback target or cause differs from its captured parent policy")
	}
	return nil
}

func locateReviewContinuationsV8(reader *store.Store, state State, log ReducedRunLog, position *wavePosition) error {
	byID := map[string]AssignmentState{}
	plans := map[store.ContentRef]ParallelCallPlanV1{}
	for _, row := range log.AssignmentExecution.Assignments {
		if _, duplicate := byID[row.AssignmentRef]; duplicate {
			return errors.New("Review continuation has duplicate assignment IDs")
		}
		byID[row.AssignmentRef] = row
	}
	for _, input := range position.Owner.Inputs {
		if input.ArtifactType != ParallelCallPlanArtifactV1 {
			continue
		}
		plan, err := readJSON[ParallelCallPlanV1](reader, input.Content)
		if err != nil {
			return err
		}
		if plan.Mode != "automatic_fallback" {
			continue
		}
		for _, batch := range plan.Batches {
			for _, call := range batch.Calls {
				if _, duplicate := plans[call.AssignmentRef]; duplicate {
					return errors.New("Review continuation has duplicate captured plans")
				}
				plans[call.AssignmentRef] = plan
			}
		}
	}
	ready := len(position.Members) != 0
	for _, root := range position.Members {
		leaf := root
		current := *position
		parent := store.ContentRef{}
		seen := map[string]bool{root.Row.AssignmentRef: true}
		for leaf.Row.SupersededBy != nil {
			next, exists := byID[*leaf.Row.SupersededBy]
			if !exists || seen[next.AssignmentRef] {
				return errors.New("Review continuation has a missing or cyclic current descendant")
			}
			seen[next.AssignmentRef] = true
			if next.Status == "selected" && next.OperatorResponseRef != nil && next.SelectedValueRef != nil {
				owner, err := readJSON[AssignmentV1](reader, next.AssignmentArtifactRef)
				if err != nil {
					return err
				}
				if owner.PredecessorAssignmentRef == nil || *owner.PredecessorAssignmentRef != leaf.Row.AssignmentRef || owner.RoleID != root.Owner.RoleID || owner.StageRef != "review" || owner.StepRef != "review" || owner.TargetPolicySource != "recovery_pin" {
					return errors.New("Review supplied leaf differs from its actual current predecessor")
				}
				leaf = waveMemberPosition{Owner: owner, Row: next}
				parent = store.ContentRef{}
				break
			}
			plan, exists := plans[next.AssignmentArtifactRef]
			if !exists {
				return errors.New("Review continuation lacks its actual captured fallback plan")
			}
			nextPosition, err := readCurrentContinuationPosition(reader, state, log, reviewCallsOperationDescription(), plan)
			if err != nil {
				return err
			}
			if len(nextPosition.Members) != 1 {
				return errors.New("Review fallback has more than its captured one-member family")
			}
			member := nextPosition.Members[0]
			if member.Owner.PredecessorAssignmentRef == nil || *member.Owner.PredecessorAssignmentRef != leaf.Row.AssignmentRef {
				return errors.New("Review continuation predecessor differs from its actual chain")
			}
			parent = leaf.Row.AssignmentArtifactRef
			current, leaf = nextPosition, member
		}
		if parent.BlobRef != "" {
			copy := current
			position.Continuations = append(position.Continuations, waveContinuationPosition{RootAssignment: root.Row.AssignmentArtifactRef, ParentAssignment: parent, Position: &copy})
		}
		available, err := reviewFallbackAvailableV8(reader, state, leaf)
		if err != nil {
			return err
		}
		if available {
			position.MissingContinuations = append(position.MissingContinuations, root.Row.AssignmentArtifactRef)
		}
		ready = ready && leaf.Row.Status == "selected" && leaf.Row.SelectedValueRef != nil && !available
	}
	position.ReadyForOperator = ready
	actualRecovery := false
	if position.Plan != nil && position.Plan.InteractionRef != nil {
		interaction, exists := log.Interactions[*position.Plan.InteractionRef]
		actualRecovery = exists && interaction.Recovery != nil && !interaction.Open && interaction.Answer != nil && interaction.Capture != nil
	}
	if !ready || actualRecovery {
		for _, row := range state.AssignmentExecution.Waves {
			if row.Status != "authorized" {
				continue
			}
			wave, err := readJSON[AssignmentWaveV1](reader, row.ArtifactRef)
			if err != nil {
				return err
			}
			owned := len(wave.AssignmentRefs) != 0
			for _, ref := range wave.AssignmentRefs {
				owner, err := readJSON[AssignmentV1](reader, ref)
				if err != nil {
					return err
				}
				owned = owned && owner.StageRef == "review" && owner.StepRef == "review"
			}
			if owned {
				position.Settlement = &waveSettlementPosition{WaveRef: row.ArtifactRef, Wave: wave}
				break
			}
		}
	}
	return nil
}

// Only a genuinely new presentation constructs schema bytes. Once requested,
// fresh admission and completion select its actual captured brief/schema refs.
func (reviewCallsRecordedBindingV8) recoveryWaveSchemas(_ *store.Store, _ State) (wavePresentationSchemas, error) {
	return framingRecoveryWaveSchemasV8()
}

func resolveCapturedReviewAdjustmentV8(reader *store.Store, log ReducedRunLog, description OperationDescription, position wavePosition, member waveMemberPosition, work waveCallV8, decision AssignmentDecisionV1) (*stageRecoveryAuthority, error) {
	owner := member.Owner
	if description.StageRef != "review" || description.StepRef != "review" || position.Plan == nil || position.Plan.Mode != "review_control" || position.Plan.InteractionRef == nil || owner.TargetPolicySource != "recovery_pin" || owner.PredecessorAssignmentRef == nil || owner.ApprovedDownstreamPinRef == nil || decision.Source != "operator_cue" || decision.Action != "dispatch_target" || decision.PredecessorAssignmentRef == nil || decision.AnswerRef == nil || decision.OperatorInputRef == nil || *decision.AnswerRef != *decision.OperatorInputRef || *owner.ApprovedDownstreamPinRef != *decision.AnswerRef {
		return nil, errors.New("Review adjustment lacks its actual answer/decision/predecessor operands")
	}
	id := *position.Plan.InteractionRef
	interaction, exists := log.Interactions[id]
	if !exists || interaction.Open || interaction.Recovery != nil || interaction.Presentation != "review-control" || interaction.Requested == nil || interaction.Requested.Stage != "review" || interaction.Requested.Step != "review" || interaction.Answer == nil || len(interaction.Actions) != 1 || interaction.Actions[0] != "adjust_roles" || interaction.AnsweredSequence <= interaction.Requested.Sequence {
		return nil, errors.New("Review adjustment lacks its actual admitted normal interaction")
	}
	cue, raw, err := readAdmittedReviewControlCue(reader, *interaction.Answer)
	if err != nil {
		return nil, err
	}
	if cue.InteractionRef != id || cue.Response.Action != "adjust_roles" || raw != *decision.AnswerRef {
		return nil, errors.New("Review adjustment request differs from its actual admitted raw answer")
	}
	chosen := false
	for _, action := range cue.Response.RoleActions {
		if action.RoleID == owner.RoleID && action.Action == "dispatch_target" && action.TargetRef == work.call.Target.TargetRef {
			if chosen {
				return nil, errors.New("Review adjustment duplicates its accepted role choice")
			}
			chosen = true
		}
	}
	if !chosen {
		return nil, errors.New("Review adjustment target is outside its actual accepted role choice")
	}
	state := stateFromReducedRunLogV2(log)
	latest, err := latestAssignmentForRole(reader, state, owner.RoleID)
	if err != nil {
		return nil, err
	}
	if latest != member.Row.AssignmentArtifactRef {
		return nil, errors.New("Review adjustment is not its current role leaf")
	}
	var prior *AssignmentState
	for i := range log.AssignmentExecution.Assignments {
		row := &log.AssignmentExecution.Assignments[i]
		if row.AssignmentArtifactRef == member.Row.AssignmentArtifactRef {
			break
		}
		value, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if err != nil {
			return nil, err
		}
		if value.StageRef == "review" && value.StepRef == "review" && value.RoleID == owner.RoleID {
			prior = row
		}
	}
	if prior == nil || prior.AssignmentArtifactRef != *decision.PredecessorAssignmentRef || prior.AssignmentRef != *owner.PredecessorAssignmentRef || prior.Status != "selected" || prior.SupersededBy != nil || prior.SelectedValueRef == nil {
		return nil, errors.New("Review adjustment lost its actual latest selected predecessor")
	}
	capture, err := readJSON[recoveryCommitCaptureV1](reader, *interaction.Answer)
	if err != nil {
		return nil, err
	}
	if err := capture.validateIdentity(log.RunID, id, raw); err != nil {
		return nil, err
	}
	waveIndex := -1
	for i, row := range log.AssignmentExecution.Waves {
		if row.ArtifactRef == position.WaveRef {
			waveIndex = i
		}
	}
	if err := acceptedPreparedPublicationJoins(reader, log, description, position, member, work.requestRef, waveIndex, *interaction.Answer); err != nil {
		return nil, err
	}
	return &stageRecoveryAuthority{InteractionRef: id, Action: decision.Action, AnswerRef: raw, OperatorInputRef: raw, PredecessorAssignmentRef: *decision.PredecessorAssignmentRef, PredecessorAssignmentID: prior.AssignmentRef, TargetChanged: prior.SelectedTargetRef != "" && prior.SelectedTargetRef != decision.SelectedTargetRef}, nil
}

func (reviewCallsRecordedBindingV8) waveRecoveryFailures(reader *store.Store, state State) ([]assignmentRecoveryFailure, error) {
	prepared, err := readCapturedReviewExecutionV8(reader, state)
	if err != nil {
		return nil, err
	}
	step := reviewStep(&state)
	if step == nil {
		return nil, errors.New("Review recovery lacks its actual recorded owner")
	}
	roles, err := restoreRoleResultsV8(reader, prepared, *step, state.AssignmentExecution.Assignments)
	if err != nil {
		return nil, err
	}
	return reviewUncoveredFailures(reader, state, roles)
}
