package run

import (
	"errors"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

func disclosedNativeRisk(interaction ReducedLogInteraction) string {
	if interaction.Onward != nil {
		return interaction.Onward.Scope.RiskDigest
	}
	if interaction.Recovery != nil && interaction.Recovery.RecoverySchema == scopedRecoveryInteractionSchema {
		return interaction.Recovery.NativeRiskDigest
	}
	return ""
}

// Invalidation is not a response. It closes precisely one stale scoped menu
// and leaves all selected, unresolved and unentered work as it was.
func reduceScopedRecoveryInvalidated(state *ReducedRunLog, e store.RunLogEntryV2) error {
	if err := refCount(e, 0, 0); err != nil {
		return err
	}
	id, rev, err := interactionFacts(e)
	if err != nil {
		return err
	}
	digest, err := factString(e, "current_risk_digest", false)
	if err != nil {
		return err
	}
	old := state.Interactions[id]
	if len(e.Facts) != 3 || e.StageRef == nil || e.StepRef == nil || state.PendingInteraction == nil || state.PendingInteraction.InteractionRef != id || state.Status != "awaiting_input" || !old.Open || old.Answer != nil || old.Revision != rev || old.Requested == nil || old.Requested.Stage != *e.StageRef || old.Requested.Step != *e.StepRef || disclosedNativeRisk(old) == "" {
		return errors.New("invalidation does not name the current unanswered scoped recovery")
	}
	_, current, err := nativeRetryRiskSnapshot(*state)
	if err != nil {
		return err
	}
	if digest != current || digest == disclosedNativeRisk(old) {
		return errors.New("invalidation lacks the changed current native disclosure")
	}
	step := state.Steps[*e.StepRef]
	if step.Status != "awaiting_input" || step.Stage != *e.StageRef || (old.StepPriorStatus != "open" && old.StepPriorStatus != "pending") {
		return errors.New("invalidation lost its current owner")
	}
	old.Open = false
	old.RejectionReason = "native_risk_changed"
	state.Interactions[id] = old
	step.Status = old.StepPriorStatus
	state.Steps[*e.StepRef] = step
	state.PendingInteraction = nil
	state.Status = "running"
	return nil
}

func invalidateChangedScopedRecovery(run waveRun, p *runLogProducer, id string, interaction ReducedLogInteraction, at time.Time) (bool, error) {
	_, digest, err := nativeRetryRiskSnapshot(p.state)
	if err != nil {
		return false, err
	}
	if digest == disclosedNativeRisk(interaction) {
		return false, nil
	}
	if interaction.Requested == nil {
		return false, errors.New("stale recovery lacks its owning request")
	}
	if err := run.writer.SyncReopenedAuthority(); err != nil {
		return false, err
	}
	owner := interaction.Requested
	if err := appendAdmittedRunLogV2(run.writer, run.reader, run.runDir, at, "interaction_invalidated", &owner.Stage, &owner.Step, []store.ContentRef{}, map[string]any{"interaction_id": id, "revision": interaction.Revision, "current_risk_digest": digest}); err != nil {
		return false, err
	}
	return true, nil
}
