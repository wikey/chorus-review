package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

type reviewCallsRecordedBindingV8 struct{}

func reviewCallsOperationDescription() OperationDescription {
	return OperationDescription{ID: "review-calls", StageRef: "review", StepRef: "review", Kind: StepKindWave, Wave: reviewCallsRecordedBindingV8{}, Record: reviewCallsGraphRecordV8{}, SharedOwner: true, SharedOutcome: "decision_ready"}
}

// Captured execution needs the recorded roster/target/limit, not the files or
// prompt/schema constructors that originally rendered its request.
func readCapturedReviewExecutionV8(reader *store.Store, state State) (catalog.PreparedConfigurationV3, error) {
	var prepared catalog.PreparedConfigurationV3
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		return prepared, err
	}
	prepared.Profile.ProfileID = resolution.EffectiveProfile.ProfileID
	prepared.Profile.ReviewChorus.MaxParallelCalls = resolution.EffectiveProfile.ReviewMaxParallelCalls
	prepared.FixtureExecutionBinding = resolution.FixtureExecutionBinding
	targets := map[string]catalog.ResolvedTarget{}
	for _, captured := range resolution.CapturedTargetRegistry {
		target, err := readJSON[catalog.ResolvedTarget](reader, captured.ResolvedTargetRef)
		if err != nil {
			return prepared, err
		}
		if target.TargetRef != captured.TargetRef || target.WiringKind != captured.WiringKind {
			return prepared, errors.New("Review captured target differs from its recorded registry")
		}
		targets[target.TargetRef] = target
		prepared.CapturedTargets = append(prepared.CapturedTargets, target)
	}
	for _, captured := range resolution.ResolvedRoles {
		role := catalog.PreparedRole{Role: catalog.Role{RoleID: captured.RoleID, OrderedTargetAliases: append([]string(nil), captured.OrderedTargetAliases...)}}
		for _, ref := range captured.OrderedTargetRefs {
			target, exists := targets[ref]
			if !exists {
				return prepared, errors.New("Review captured role target is absent")
			}
			role.Targets = append(role.Targets, target)
		}
		prepared.Roles = append(prepared.Roles, role)
	}
	return prepared, nil
}

func readReviewProjectionOperandsV8(reader *store.Store, state State) (catalog.PreparedConfigurationV3, []catalog.MaterializedSource, error) {
	prepared, err := readCapturedReviewExecutionV8(reader, state)
	if err != nil {
		return prepared, nil, err
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		return prepared, nil, err
	}
	prepared.Profile, err = readCapturedV8ProfilePolicy(reader, resolution.EffectiveProfile)
	if err != nil {
		return prepared, nil, err
	}
	if prepared.Profile.ProfileID != resolution.EffectiveProfile.ProfileID {
		return prepared, nil, errors.New("Review projection profile differs from its captured identity")
	}
	sources := []catalog.MaterializedSource{}
	for _, record := range state.SourcePackage.SourceRecords {
		source := catalog.MaterializedSource{SourceRef: record.SourceRef, RequestAlias: record.RequestAlias, ArtifactRole: record.ArtifactRole}
		if record.Materialization.Content != nil {
			source.Content, err = reader.ReadBlob(*record.Materialization.Content)
			if err != nil {
				return prepared, nil, err
			}
		}
		sources = append(sources, source)
	}
	return prepared, sources, nil
}

func (binding reviewCallsRecordedBindingV8) locateWave(reader *store.Store, state State, log ReducedRunLog) (wavePosition, error) {
	return binding.locateWaveOccurrence(reader, state, log, stageGraphOccurrence{})
}

func (reviewCallsRecordedBindingV8) projectPreparedWaveEffects(reader *store.Store, dir string, prefix *AdmittedRunLogV2) ([]recoveryCommitFactV1, error) {
	if prefix == nil {
		return projectMissingReviewAdjustmentEffects(reader, dir)
	}
	if prefix.FirstUnreadable != nil {
		return nil, prefix.FirstUnreadable
	}
	return projectMissingCapturedEffects(reader, *prefix, func(step string) bool { return step == "review" }, true)
}

func (reviewCallsRecordedBindingV8) locateWaveOccurrence(reader *store.Store, state State, log ReducedRunLog, occurrence stageGraphOccurrence) (wavePosition, error) {
	step := reviewStep(&state)
	if step == nil {
		return wavePosition{}, errors.New("Review Wave lacks its actual owner")
	}
	position := wavePosition{Owner: step}
	if state.PendingInteraction != nil {
		position.PendingID = state.PendingInteraction.InteractionRef
		pending := log.Interactions[position.PendingID]
		position.Pending = &pending
		if pending.Presentation == "review-control" && pending.Requested != nil && len(pending.Requested.Refs) == 3 {
			position.PublishedResult = pending.Requested.Refs[1]
			return position, nil
		}
	}
	mode := "profile_policy"
	if occurrence.Sequence != 0 {
		interaction, exists := log.Interactions[occurrence.InteractionID]
		if !exists || interaction.Recovery != nil || interaction.Answer == nil || *interaction.Answer != occurrence.Operand || interaction.AnsweredSequence != occurrence.Sequence || len(interaction.Actions) != 1 || interaction.Actions[0] != "adjust_roles" {
			return position, errors.New("Review Wave lacks its actual admitted adjustment occurrence")
		}
		mode = "review_control"
	}
	selectedPriority := -1
	for _, input := range step.Inputs {
		if input.ArtifactType != ParallelCallPlanArtifactV1 {
			continue
		}
		plan, err := readJSON[ParallelCallPlanV1](reader, input.Content)
		if err != nil {
			return position, err
		}
		if plan.StageRef != "review" {
			continue
		}
		priority := -1
		if position.Pending != nil && position.Pending.Recovery != nil {
			if plan.AssignmentWaveRef == position.Pending.Recovery.Wave {
				priority = 0
			}
		} else {
			if plan.Mode == mode && (mode != "review_control" || plan.InteractionRef != nil && *plan.InteractionRef == occurrence.InteractionID) {
				priority = 0
			}
			if plan.InteractionRef != nil {
				accepted, exists := log.Interactions[*plan.InteractionRef]
				if exists && accepted.Recovery != nil && !accepted.Open && accepted.Answer != nil && accepted.Capture != nil && accepted.Requested != nil && accepted.Requested.Stage == "review" && accepted.Requested.Step == "review" && accepted.AnsweredSequence > occurrence.Sequence && len(accepted.Actions) == 1 && accepted.Actions[0] == "resolve_assignments" {
					priority = accepted.AnsweredSequence
				}
			}
		}
		if priority < 0 || priority < selectedPriority {
			continue
		}
		if priority == selectedPriority {
			return position, errors.New("Review occurrence has multiple captured plans at its actual selected coordinate")
		}
		position.Plan, position.PlanRef, selectedPriority = &plan, input.Content, priority
	}
	if position.Plan == nil {
		if mode == "review_control" {
			cue, raw, err := readAdmittedReviewControlCue(reader, occurrence.Operand)
			if err != nil {
				return position, err
			}
			rooted := false
			for _, input := range step.Inputs {
				rooted = rooted || input.ArtifactType == "chorus-review.cue-response.v2" && input.Content == raw
			}
			if !rooted || cue.InteractionRef != occurrence.InteractionID {
				return position, errors.New("Review all-omission adjustment lacks its admitted raw input coordinate")
			}
			for _, action := range cue.Response.RoleActions {
				if action.Action != "omit_role" {
					return position, errors.New("Review dispatch adjustment lacks its prepared captured family")
				}
			}
			position.ReadyForOperator = true
			return position, nil
		}
		return position, errors.New("Review Wave lacks its captured original plan")
	}
	wave, err := readJSON[AssignmentWaveV1](reader, position.Plan.AssignmentWaveRef)
	if err != nil {
		return position, err
	}
	position.Wave, position.WaveRef = &wave, position.Plan.AssignmentWaveRef
	for _, row := range log.AssignmentExecution.Waves {
		if row.ArtifactRef == position.WaveRef {
			position.WaveStatus = row.Status
		}
	}
	rows := map[store.ContentRef]AssignmentState{}
	for _, row := range log.AssignmentExecution.Assignments {
		if _, exists := rows[row.AssignmentArtifactRef]; exists {
			return position, errors.New("Review has duplicate current assignment rows")
		}
		rows[row.AssignmentArtifactRef] = row
	}
	for _, ref := range wave.AssignmentRefs {
		row, exists := rows[ref]
		if !exists {
			return position, errors.New("Review Wave lacks its recorded member")
		}
		owner, err := readJSON[AssignmentV1](reader, ref)
		if err != nil {
			return position, err
		}
		member := waveMemberPosition{Owner: owner, Row: row}
		for _, call := range log.Calls {
			if call.Assignment == ref {
				copy := call
				member.Call = &copy
				member.Request = call.Request
			}
		}
		for _, attempt := range log.Attempts {
			if attempt.Assignment == ref {
				member.Attempts = append(member.Attempts, attempt)
			}
		}
		if len(row.AttemptRefs) != 0 {
			member.CapturedAttempt = true
		}
		position.Members = append(position.Members, member)
	}
	needsRequest := false
	for _, member := range position.Members {
		needsRequest = needsRequest || member.Call == nil && member.Request.BlobRef == "" && (member.Row.Status == "authorized" || member.Row.Status == "running") && len(member.Row.AttemptRefs) == 0
	}
	if needsRequest {
		prepared, err := readCapturedReviewExecutionV8(reader, state)
		if err != nil {
			return position, err
		}
		calls, err := restoreReviewPlanCallsV8(reader, state, prepared, *position.Plan)
		if err != nil {
			return position, err
		}
		for i := range position.Members {
			for _, call := range calls {
				if call.AssignmentRef == position.Members[i].Row.AssignmentArtifactRef && position.Members[i].Call == nil {
					position.Members[i].Request = call.RequestRef
				}
			}
		}
	}
	if err := locateReviewContinuationsV8(reader, state, log, &position); err != nil {
		return position, err
	}
	return position, nil
}

func (reviewCallsRecordedBindingV8) hydrateWaveMember(reader *store.Store, state State, position wavePosition, member waveMemberPosition) (waveCallV8, error) {
	prepared, err := readCapturedReviewExecutionV8(reader, state)
	if err != nil {
		return waveCallV8{}, err
	}
	if position.Plan == nil {
		return waveCallV8{}, errors.New("Review captured member lacks its designated plan")
	}
	calls, err := restoreReviewPlanCallsV8(reader, state, prepared, *position.Plan)
	if err != nil {
		return waveCallV8{}, err
	}
	for _, call := range calls {
		if call.AssignmentRef != member.Row.AssignmentArtifactRef {
			continue
		}
		if len(call.Envelope.ResponseContract.CanonicalSchema) == 0 {
			return waveCallV8{}, errors.New("Review captured request lacks its response contract")
		}
		work := stageCall{TaskRef: member.Owner.TaskRef, StageRef: "review", Role: member.Owner.RoleID, Target: call.Target, Contract: call.Envelope.ResponseContract.CanonicalSchema, AssignmentID: call.AssignmentID, AssignmentRef: call.AssignmentRef, DecisionRef: call.AssignmentDecisionRef, WaveRef: call.WaveRef, CompatibleTargetRefs: append([]string(nil), member.Owner.CompatibleRegistryTargetRefs...), ResolvedTargetRef: call.Envelope.ResolvedTargetRef, BundleBinding: call.BundleBinding}
		return waveCallV8{Review: &call, call: work, envelope: call.Envelope, wire: call.Canonical, requestRef: call.RequestRef}, nil
	}
	return waveCallV8{}, errors.New("Review member lacks its actual captured request")
}

func resolveCapturedReviewAuthorityV8(reader *store.Store, log ReducedRunLog, description OperationDescription, position wavePosition, member waveMemberPosition, work waveCallV8, decision AssignmentDecisionV1) (*stageRecoveryAuthority, error) {
	owner := member.Owner
	if owner.TargetPolicySource == "recovery_pin" {
		return resolveCapturedReviewAdjustmentV8(reader, log, description, position, member, work, decision)
	}
	if description.StageRef != "review" || description.StepRef != "review" || position.Plan == nil || owner.StageRef != "review" || owner.StepRef != "review" || owner.TargetPolicySource != "profile_order" {
		return nil, errors.New("Review original call lacks its captured profile-order decision")
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, log.Configuration.Resolution.Content)
	if err != nil {
		return nil, err
	}
	index := -1
	for i, role := range resolution.ResolvedRoles {
		if role.RoleID == owner.RoleID {
			index = i
			break
		}
	}
	if index < 0 {
		return nil, errors.New("Review call is outside its captured role roster")
	}
	role := resolution.ResolvedRoles[index]
	if owner.PredecessorAssignmentRef != nil {
		if err := resolveReviewAutomaticContinuationV8(reader, log, position, member, work, decision, role, resolution); err != nil {
			return nil, err
		}
	} else if position.Plan.Mode != "profile_policy" || len(position.Wave.AssignmentRefs) != len(resolution.ResolvedRoles) || position.Wave.AssignmentRefs[index] != member.Row.AssignmentArtifactRef || owner.AutomaticTargetPosition == nil || *owner.AutomaticTargetPosition != 0 || len(role.OrderedTargetRefs) == 0 || role.OrderedTargetRefs[0] != work.call.Target.TargetRef || decision.Source != "profile_policy" || decision.Action != "dispatch_profile_target" || decision.AnswerRef != nil || decision.OperatorInputRef != nil || decision.PredecessorAssignmentRef != nil {
		return nil, errors.New("Review original roster or target differs from its captured positions")
	}
	if owner.RoleInstructionRef != role.ReviewInstructionRef || owner.CanonicalResponseContractRef != resolution.ReviewConstructionBinding.CanonicalReviewSchemaRef || decision.SelectedTargetRef != work.call.Target.TargetRef {
		return nil, errors.New("Review original target, instruction or contract differs from its captured role")
	}
	required := map[ArtifactRef]bool{{AssignmentArtifactV1, member.Row.AssignmentArtifactRef}: false, {AssignmentDecisionArtifactV1, *member.Row.DecisionRef}: false, {request.ExecutorRequestSchemaV8, work.requestRef}: false, {AssignmentWaveArtifactV1, position.WaveRef}: false, {ParallelCallPlanArtifactV1, position.PlanRef}: false}
	for _, input := range position.Owner.Inputs {
		if _, needed := required[input]; needed {
			required[input] = true
		}
	}
	for _, present := range required {
		if !present {
			return nil, errors.New("Review original call lacks its actual published preparation coordinate")
		}
	}
	return nil, nil
}
