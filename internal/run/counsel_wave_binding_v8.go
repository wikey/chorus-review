package run

import (
	"errors"
	"slices"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/progress"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

type counselRecordedBindingV8 struct{}

func (counselRecordedBindingV8) progressFamily() progress.Family { return progress.ProblemCounsel }

func counselOperationDescription() OperationDescription {
	return OperationDescription{ID: "problem-counsel", StageRef: "framing", StepRef: "framing_counsel", Kind: StepKindWave, Wave: counselRecordedBindingV8{}}
}

func (counselRecordedBindingV8) locateWave(reader *store.Store, state State, log ReducedRunLog) (wavePosition, error) {
	return locateFramingWaveV8(reader, state, log, "framing_counsel", "chorus-review.counsel-wave.v1")
}

func (counselRecordedBindingV8) initialWave(reader *store.Store, state State) (waveInitialRecipe, error) {
	step := stepByRef(&state, "framing_counsel")
	if step == nil || len(step.Inputs) < 1 {
		return waveInitialRecipe{}, errors.New("counsel initial operands are already partially captured")
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		return waveInitialRecipe{}, err
	}
	if resolution.EffectiveProfile.FramingMaxParallelCalls == nil {
		return waveInitialRecipe{}, errors.New("counsel lacks captured parallel capacity")
	}
	questionShared, err := readCounselTaskSharedV8(reader, state, resolution)
	if err != nil {
		return waveInitialRecipe{}, err
	}
	prepared, sources, err := readFramingConstructionInputsV8(reader, state, resolution)
	if err != nil {
		return waveInitialRecipe{}, err
	}
	roles, err := readBallotRoleAuthoritiesV8(reader, state, prepared, resolution)
	if err != nil {
		return waveInitialRecipe{}, err
	}
	if len(roles) == 0 {
		return waveInitialRecipe{}, errors.New("counsel lacks frozen equal-status role roster")
	}
	// Each role's role-local task is built and validated eagerly, before any
	// member call is prepared: an unavailable own ballot or incomplete shared
	// context is a construction error returned before complete wave or
	// parallel-plan publication, with no peer-body dependency between members.
	// The shared evidence and the ballot wave are read once; construction cost
	// is bounded by each role's own ballot.
	wave, err := readJSON[rawBallotWaveV2](reader, questionShared.WaveRef)
	if err != nil {
		return waveInitialRecipe{}, err
	}
	tasks := map[string]request.CounselTaskInput{}
	for _, role := range roles {
		own, err := selectCounselOwnBallotV8(reader, wave, role.Role.RoleID)
		if err != nil {
			return waveInitialRecipe{}, err
		}
		tasks[role.Role.RoleID] = assembleCounselTaskV8(questionShared, own)
	}
	base := 1
	if questionShared.QuestionContext != nil && len(questionShared.QuestionContext.Questions) != 0 {
		base = 2
	}
	construction := state
	construction.Steps = slices.Clone(state.Steps)
	stepByRef(&construction, "framing_counsel").Inputs = slices.Clone(step.Inputs[:base])
	recipe := waveInitialRecipe{Capacity: *resolution.EffectiveProfile.FramingMaxParallelCalls, Mode: "profile_policy", BaseInputCount: base, RequireCompleteRecordedRoster: true}
	for _, role := range roles {
		role := role
		recipe.Members = append(recipe.Members, waveInitialMember{Role: role.Role.RoleID, Key: role.Role.RoleID, PrefixKey: "counsel:" + role.Role.RoleID, Build: func(number int, decision *store.ContentRef) (waveCallV8, error) {
			return prepareCounselCallWithDecisionV8(reader, construction, resolution, prepared, sources, questionShared.Selected, tasks[role.Role.RoleID], role, number, decision)
		}})
	}
	return recipe, nil
}

func (counselRecordedBindingV8) hydrateWaveMember(reader *store.Store, state State, position wavePosition, member waveMemberPosition) (waveCallV8, error) {
	return readCapturedCounselCallV8(reader, member.Row, position.Owner.Inputs, state.Configuration.BundleBinding.Content, position.WaveRef, nil)
}

func (counselRecordedBindingV8) prepareWaveRetry(reader *store.Store, state State, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1, interaction string, answer store.ContentRef, number int, at time.Time) (preparedWaveRetryMember, error) {
	prepared, err := prepareFramingWaveRetryRecordsV8(reader, state, failure, action, interaction, answer, number, at, "framing_counsel")
	if err != nil {
		return preparedWaveRetryMember{}, err
	}
	if _, err := hydratePreparedCounselRecoveryV8(reader, state.Configuration.BundleBinding.Content, store.ContentRef{}, prepared); err != nil {
		return preparedWaveRetryMember{}, err
	}
	return framingWaveRetryMemberV8(prepared, "counsel:"), nil
}

func (counselRecordedBindingV8) prepareWaveSupply(reader *store.Store, state State, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1) (preparedStageSupply, error) {
	return prepareCounselSupplyV8(reader, state, catalog.PreparedConfigurationV3{}, failure, action)
}

func (counselRecordedBindingV8) recoveryWaveSchemas(_ *store.Store, _ State) (wavePresentationSchemas, error) {
	return framingRecoveryWaveSchemasV8()
}

func (counselRecordedBindingV8) deriveWaveResult(reader *store.Store, state State) (ArtifactRef, []ArtifactRef, error) {
	wave, parts, err := collectAdmittedCounselWaveV8(reader, state, nil)
	if err != nil {
		return ArtifactRef{}, nil, err
	}
	ref, err := putJSON(reader, wave)
	return ArtifactRef{ArtifactType: "chorus-review.counsel-wave.v1", Content: ref}, parts, err
}

func (counselRecordedBindingV8) waveResultPartTypes() []string {
	return []string{catalog.ProblemCounselArtifactType}
}
