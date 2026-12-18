package run

import (
	"errors"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/progress"
	"github.com/wikey/chorus-review/internal/store"
)

type semanticQuestionRecordedBindingV8 struct{}

func (semanticQuestionRecordedBindingV8) progressFamily() progress.Family { return progress.Questions }

func semanticQuestionOperationDescription() OperationDescription {
	return OperationDescription{ID: "semantic-questions", StageRef: "framing", StepRef: "framing_questions", Kind: StepKindWave, Wave: semanticQuestionRecordedBindingV8{}, SharedOwner: true}
}

func semanticQuestionRequestsForMembersV8(inputs []ArtifactRef, members []waveMemberPosition) []ArtifactRef {
	result := []ArtifactRef{}
	for _, member := range members {
		if (member.Row.Status == "authorized" || member.Row.Status == "running") && len(member.Attempts) == 0 {
			result = append(result, semanticQuestionCallInputsV8(inputs, member.Row.AssignmentArtifactRef)...)
		}
	}
	return result
}

func (semanticQuestionRecordedBindingV8) locateWave(reader *store.Store, state State, log ReducedRunLog) (wavePosition, error) {
	position, err := locateFramingWaveV8(reader, state, log, "framing_questions", catalog.SemanticQuestionsArtifactType, semanticQuestionRequestsForMembersV8)
	if err != nil {
		return position, err
	}
	if position.PublishedResult.BlobRef != "" {
		if position.Owner.Status == "completed" {
			return position, nil
		}
		ref, present := publishedStepOutput(position.Owner, semanticQuestionPresentationV1)
		if !present {
			position.MissingReaderOutput = semanticQuestionPresentationV1
			return position, nil
		}
		facts, err := readJSON[semanticQuestionPresentationWireV1](reader, ref)
		if err != nil {
			return wavePosition{}, err
		}
		position.FinalOwningOperation = len(facts.PresentedQuestionRefs) == 0
		if position.FinalOwningOperation {
			position.OwnerResult = ref
		}
		return position, nil
	}
	for _, member := range position.Members {
		for _, artifact := range position.Owner.Attempts {
			if artifact.ArtifactType != "chorus-review.inference-attempt.v2" {
				continue
			}
			rank, recorded := log.AttemptRanks[artifact.Content]
			if !recorded || rank < 0 || rank >= len(state.AssignmentExecution.Assignments) || state.AssignmentExecution.Assignments[rank].AssignmentArtifactRef != member.Row.AssignmentArtifactRef {
				continue
			}
			if _, err := readJSON[inferenceAttemptWire](reader, artifact.Content); err != nil {
				return wavePosition{}, err
			}
		}
	}
	return position, nil
}

func (semanticQuestionRecordedBindingV8) initialWave(reader *store.Store, state State) (waveInitialRecipe, error) {
	step := stepByRef(&state, "framing_questions")
	if step == nil {
		return waveInitialRecipe{}, errors.New("Questions lacks its recorded initial operand roots")
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		return waveInitialRecipe{}, err
	}
	if resolution.EffectiveProfile.FramingMaxParallelCalls == nil {
		return waveInitialRecipe{}, errors.New("Questions lacks captured parallel capacity")
	}
	operands, err := readSemanticQuestionOperandsV8(reader, state)
	if err != nil {
		return waveInitialRecipe{}, err
	}
	baseInputCount := 4 + len(operands.task.Ballots)
	if len(step.Inputs) < baseInputCount {
		return waveInitialRecipe{}, errors.New("Questions lacks its complete recorded initial operand roots")
	}
	principal, captured, err := capturedSemanticQuestionPrincipalV8(reader, state, resolution)
	if err != nil {
		return waveInitialRecipe{}, err
	}
	if !captured {
		principal, err = readSemanticQuestionPrincipalV8(reader, state, resolution)
		if err != nil {
			return waveInitialRecipe{}, err
		}
	}
	recipe := waveInitialRecipe{Capacity: *resolution.EffectiveProfile.FramingMaxParallelCalls, Mode: "profile_policy", BaseInputCount: baseInputCount, RequireCompleteRecordedRoster: true}
	recipe.Members = []waveInitialMember{{Role: principal.Role.RoleID, Key: principal.Role.RoleID, PrefixKey: "semantic-questions", Build: func(number int, decision *store.ContentRef) (waveCallV8, error) {
		work, err := prepareSemanticQuestionCallV8(reader, state, resolution, operands, principal, number, decision)
		return waveCallV8{call: work.call, envelope: work.envelope, wire: work.wire, requestRef: work.requestRef}, err
	}}}
	return recipe, nil
}

func (semanticQuestionRecordedBindingV8) hydrateWaveMember(reader *store.Store, state State, position wavePosition, member waveMemberPosition) (waveCallV8, error) {
	inputs := semanticQuestionCallInputsV8(position.Owner.Inputs, member.Row.AssignmentArtifactRef)
	envelope, wire, ref, err := readCapturedFramingRequestV8(reader, member.Row.AssignmentArtifactRef, inputs)
	if err != nil {
		return waveCallV8{}, err
	}
	call, err := hydrateSemanticQuestionCallFromOwnerV8(reader, member.Row, member.Owner, envelope, state.Configuration.BundleBinding.Content, position.WaveRef, nil)
	return waveCallV8{call: call, envelope: envelope, wire: wire, requestRef: ref}, err
}

func (semanticQuestionRecordedBindingV8) prepareWaveRetry(reader *store.Store, state State, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1, interaction string, answer store.ContentRef, number int, at time.Time) (preparedWaveRetryMember, error) {
	step := stepByRef(&state, "framing_questions")
	if step == nil {
		return preparedWaveRetryMember{}, errors.New("Questions retry lost its current owner")
	}
	inputs := semanticQuestionCallInputsV8(step.Inputs, failure.AssignmentContent)
	prepared, err := prepareFramingWaveRetryFromInputsV8(reader, state, failure, action, interaction, answer, number, at, inputs)
	if err != nil {
		return preparedWaveRetryMember{}, err
	}
	row := AssignmentState{AssignmentRef: prepared.Assignment.AssignmentRef, AssignmentArtifactRef: prepared.AssignmentRef, DecisionRef: &prepared.DecisionRef}
	if _, err := hydrateSemanticQuestionCallFromOwnerV8(reader, row, prepared.Assignment, prepared.Envelope, state.Configuration.BundleBinding.Content, store.ContentRef{}, &prepared.Recovery); err != nil {
		return preparedWaveRetryMember{}, err
	}
	result := framingWaveRetryMemberV8(prepared, "")
	result.PrefixKey = "semantic-questions"
	return result, nil
}

func (semanticQuestionRecordedBindingV8) prepareWaveSupply(reader *store.Store, state State, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1) (preparedStageSupply, error) {
	return prepareSemanticQuestionSupplyV8(reader, state, failure, action)
}

func (semanticQuestionRecordedBindingV8) recoveryWaveSchemas(_ *store.Store, _ State) (wavePresentationSchemas, error) {
	return framingRecoveryWaveSchemasV8()
}

func (semanticQuestionRecordedBindingV8) deriveWaveResult(reader *store.Store, state State) (ArtifactRef, []ArtifactRef, error) {
	step := stepByRef(&state, "framing_questions")
	if step == nil {
		return ArtifactRef{}, nil, errors.New("Questions result lacks its current owner")
	}
	if result, present := publishedStepOutput(step, catalog.SemanticQuestionsArtifactType); present {
		return ArtifactRef{catalog.SemanticQuestionsArtifactType, result}, nil, nil
	}
	for _, input := range step.Inputs {
		if input.ArtifactType != AssignmentWaveArtifactV1 {
			continue
		}
		wave, err := readJSON[AssignmentWaveV1](reader, input.Content)
		if err != nil {
			return ArtifactRef{}, nil, err
		}
		if len(wave.AssignmentRefs) == 0 {
			return ArtifactRef{}, nil, errors.New("Questions wave lacks its recorded member")
		}
		prior, selected, err := selectedFramingWaveMemberV8(state, wave.AssignmentRefs[0])
		if err != nil {
			return ArtifactRef{}, nil, err
		}
		owner, err := readJSON[AssignmentV1](reader, selected.AssignmentArtifactRef)
		if err != nil {
			return ArtifactRef{}, nil, err
		}
		var result counselRoleResultV8
		if selected.OperatorResponseRef != nil {
			result, err = admittedOperatorCounselV8(reader, *step, prior, selected, ballotRoleAuthorityV8{Role: catalog.Role{RoleID: owner.RoleID}})
		} else {
			result, err = admittedProviderFramingResultV8(reader, owner.RoleID, selected)
		}
		return ArtifactRef{catalog.SemanticQuestionsArtifactType, result.ResponseRef}, nil, err
	}
	return ArtifactRef{}, nil, errors.New("Questions result lacks its recorded original wave")
}

func (semanticQuestionRecordedBindingV8) waveResultPartTypes() []string { return nil }
