package run

import (
	"errors"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/progress"

	"github.com/wikey/chorus-review/internal/deliberate"

	"github.com/wikey/chorus-review/internal/store"
)

type rawBallotRecordedBindingV8 struct{}

func (rawBallotRecordedBindingV8) progressFamily() progress.Family { return progress.RawBallots }

func (rawBallotRecordedBindingV8) initialWave(reader *store.Store, state State) (waveInitialRecipe, error) {
	step := stepByRef(&state, "framing_ballots")
	if step == nil || len(step.Inputs) < 2 {
		return waveInitialRecipe{}, errors.New("ballot initial operands are already partially captured")
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		return waveInitialRecipe{}, err
	}
	if resolution.EffectiveProfile.FramingMaxParallelCalls == nil {
		return waveInitialRecipe{}, errors.New("ballot wave lacks captured Framing capacity")
	}
	selected, err := readSelectedBallotInputV8(reader, state)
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
	recipe := waveInitialRecipe{Capacity: *resolution.EffectiveProfile.FramingMaxParallelCalls, Mode: "profile_policy", BaseInputCount: 2}
	for _, role := range roles {
		role := role
		recipe.Members = append(recipe.Members, waveInitialMember{Role: role.Role.RoleID, Key: role.Role.RoleID, PrefixKey: "ballot:" + role.Role.RoleID, Build: func(number int, decision *store.ContentRef) (waveCallV8, error) {
			call, envelope, wire, ref, err := prepareBallotCallWithDecisionV8(reader, state, prepared, sources, resolution, selected, role, number, decision)
			return waveCallV8{call: call, envelope: envelope, wire: wire, requestRef: ref}, err
		}})
	}
	return recipe, nil
}

func (rawBallotRecordedBindingV8) prepareWaveRetry(reader *store.Store, state State, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1, interaction string, answer store.ContentRef, number int, at time.Time) (preparedWaveRetryMember, error) {
	prepared, err := prepareFramingWaveRetryRecordsV8(reader, state, failure, action, interaction, answer, number, at, "framing_ballots")
	if err != nil {
		return preparedWaveRetryMember{}, err
	}
	if _, err := hydratePreparedBallotRecoveryV8(reader, state.Configuration.BundleBinding.Content, store.ContentRef{}, prepared); err != nil {
		return preparedWaveRetryMember{}, err
	}
	return framingWaveRetryMemberV8(prepared, "ballot:"), nil
}

func (rawBallotRecordedBindingV8) prepareWaveSupply(reader *store.Store, state State, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1) (preparedStageSupply, error) {
	return prepareRawBallotSupplyV8(reader, state, catalog.PreparedConfigurationV3{}, failure, action)
}

// This constructs a genuinely new presentation. Pending/accepted interactions
// consume the refs admitted by that presentation, never this description again.
func (rawBallotRecordedBindingV8) recoveryWaveSchemas(_ *store.Store, _ State) (wavePresentationSchemas, error) {
	return framingRecoveryWaveSchemasV8()
}

func (rawBallotRecordedBindingV8) hydrateWaveMember(reader *store.Store, state State, position wavePosition, member waveMemberPosition) (waveCallV8, error) {
	return readCapturedBallotCallV8(reader, member.Row, position.Owner.Inputs, state.Configuration.BundleBinding.Content, position.WaveRef)
}

func (rawBallotRecordedBindingV8) deriveWaveResult(reader *store.Store, state State) (ArtifactRef, []ArtifactRef, error) {
	selected, err := readSelectedBallotInputV8(reader, state)
	if err != nil {
		return ArtifactRef{}, nil, err
	}
	wave, parts, err := collectAdmittedRawBallotWaveV8(reader, state, selected, nil, ConfigurationResolutionV8{})
	if err != nil {
		return ArtifactRef{}, nil, err
	}
	ref, err := putJSON(reader, wave)
	return ArtifactRef{ArtifactType: rawBallotWaveV2Type, Content: ref}, parts, err
}

func (rawBallotRecordedBindingV8) waveResultPartTypes() []string {
	return []string{deliberate.RawFindingBallotResponseV2, rawFindingBallotV2Type}
}

func rawBallotOperationDescription() OperationDescription {
	return OperationDescription{ID: "raw-ballots", StageRef: "framing", StepRef: "framing_ballots", Kind: StepKindWave, Wave: rawBallotRecordedBindingV8{}}
}

func (rawBallotRecordedBindingV8) locateWave(reader *store.Store, state State, log ReducedRunLog) (wavePosition, error) {
	return locateFramingWaveV8(reader, state, log, "framing_ballots", rawBallotWaveV2Type)
}
