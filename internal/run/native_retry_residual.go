package run

import (
	"errors"
	"slices"

	"github.com/wikey/chorus-review/internal/store"
)

// newestSettledScopedResidual selects a presentation coordinate, not a call.
// Keep the current wave's unresolved members first. Otherwise use the newest
// recorded same-owner wave with a still-current member omitted by an accepted
// subset whose retry wave has settled. A menu never spans multiple waves.
func newestSettledScopedResidual(log ReducedRunLog, step *StepState, current store.ContentRef) (store.ContentRef, error) {
	var none store.ContentRef
	if step == nil || step.Status != "running" || log.PendingInteraction != nil || log.PendingAttemptArtifact != "" || !validContentRef(current) {
		return none, nil
	}
	residuals := map[store.ContentRef]bool{}
	for _, answer := range log.Interactions {
		r := answer.Recovery
		choice := answer.ScopedRetry
		if answer.Open || answer.Answer == nil || answer.Capture == nil || answer.Requested == nil || answer.Requested.Stage != step.StageRef || answer.Requested.Step != step.StepRef || r == nil || r.RecoverySchema != scopedRecoveryInteractionSchema || r.RefreshOf != "" || choice == nil || len(choice.Members) == 0 || len(choice.Members)+len(answer.Supplies) >= len(r.Failures) {
			continue
		}
		if !settledScopedWave(log, step, choice.Wave) {
			continue
		}
		for _, failed := range r.Failures {
			if failed.Step != step.StepRef || failed.AssignmentIndex < 0 || failed.AssignmentIndex >= len(log.AssignmentExecution.Assignments) {
				return none, errors.New("scoped subset residual has no recorded member")
			}
			if slices.ContainsFunc(choice.Members, func(m scopedRetryMember) bool { return m.AssignmentIndex == failed.AssignmentIndex }) || slices.ContainsFunc(answer.Supplies, func(s AcceptedRecoverySupply) bool { return s.AssignmentIndex == failed.AssignmentIndex }) {
				continue
			}
			row := log.AssignmentExecution.Assignments[failed.AssignmentIndex]
			if row.AssignmentArtifactRef != failed.Assignment || log.AssignmentWaves[failed.Assignment] != r.Wave {
				return none, errors.New("scoped subset residual differs from its original wave")
			}
			if row.Status == "unresolved" && row.SupersededBy == nil && row.SelectedValueRef == nil {
				residuals[r.Wave] = true
			}
		}
	}
	if len(residuals) == 0 || !settledScopedWave(log, step, current) {
		return none, nil
	}
	// Do not bypass a current failed retry or any still-active wave.
	for _, row := range log.AssignmentExecution.Assignments {
		if row.Status == "unresolved" && log.AssignmentWaves[row.AssignmentArtifactRef] == current {
			return none, nil
		}
	}
	for _, input := range step.Inputs {
		if input.ArtifactType == AssignmentWaveArtifactV1 && !settledScopedWave(log, step, input.Content) {
			return none, nil
		}
	}
	for _, wave := range log.Waves {
		if wave.Step == step.StepRef && wave.Status != "complete" {
			return none, nil
		}
	}
	for _, started := range log.Attempts {
		if started.Step == step.StepRef && started.Status == "running" {
			return none, nil
		}
	}
	for i := len(step.Inputs) - 1; i >= 0; i-- {
		input := step.Inputs[i]
		if input.ArtifactType != AssignmentWaveArtifactV1 || !residuals[input.Content] {
			continue
		}
		if _, digest, err := nativeRetryRiskForWave(log, step.StepRef, input.Content); err != nil || digest == "" {
			return none, errors.Join(errors.New("settled scoped residual lacks its native risk"), err)
		}
		return input.Content, nil
	}
	return none, errors.New("scoped subset residual was not captured by its owning step")
}

func settledScopedWave(log ReducedRunLog, step *StepState, ref store.ContentRef) bool {
	if !validContentRef(ref) || !slices.Contains(step.Inputs, ArtifactRef{AssignmentWaveArtifactV1, ref}) {
		return false
	}
	for _, row := range log.AssignmentExecution.Waves {
		if row.ArtifactRef == ref && row.Status == "complete" {
			wave := log.Waves[row.WaveRef]
			return wave.Step == step.StepRef && wave.Status == "complete"
		}
	}
	return false
}

// Loading an older wave is safe only for a closed member set. No new or
// started work can be eligible through this coordinate.
func readSettledScopedRecoveryWave(reader *store.Store, log ReducedRunLog, step *StepState, ref store.ContentRef, rows map[store.ContentRef]AssignmentState) (AssignmentWaveV1, error) {
	if !settledScopedWave(log, step, ref) {
		return AssignmentWaveV1{}, errors.New("scoped recovery wave is not settled in its recorded owner")
	}
	wave, err := readJSON[AssignmentWaveV1](reader, ref)
	if err != nil {
		return AssignmentWaveV1{}, err
	}
	if len(wave.AssignmentRefs) == 0 {
		return AssignmentWaveV1{}, errors.New("settled scoped recovery wave has no members")
	}
	for _, member := range wave.AssignmentRefs {
		row, ok := rows[member]
		if !ok || log.AssignmentWaves[member] != ref || row.Status != "unresolved" && row.Status != "selected" && row.Status != "superseded" {
			return AssignmentWaveV1{}, errors.New("settled scoped recovery wave has a foreign or open member")
		}
	}
	return wave, nil
}
