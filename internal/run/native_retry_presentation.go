package run

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

const scopedAssignmentRecoveryFacts = "chorus-review.assignment-recovery-facts.v2"

type scopedAssignmentRecoveryFactsV2 struct {
	assignmentRecoveryFactsV1
	NativeRisks  []nativeRetryRisk `json:"native_risks"`
	MayOverlap   bool              `json:"may_overlap_earlier_local_or_provider_work"`
	MayIncurCost bool              `json:"may_incur_additional_provider_cost"`
}

func scopedRecoveryPresentation(log ReducedRunLog, stage, step, id string, wave store.ContentRef, links []recoveryFailureLinkV1) (*ComputedRecoveryInteraction, error) {
	_, risk, err := nativeRetryRiskForWave(log, step, wave)
	if err != nil || risk == "" {
		return nil, err
	}
	revision := int64(log.RunRevision) + 1
	facts, err := json.Marshal(map[string]any{"recovery_schema": scopedRecoveryInteractionSchema, "native_risk_digest": risk, "failures": links})
	if err != nil {
		return nil, err
	}
	// Derive the operator view before publishing any brief. Only the second
	// provisional ref is consumed here. The actual brief is appended later.
	entry, err := store.NewRunLogEntryV2(log.LastSequence+1, time.Unix(0, 0), "interaction_requested", &step, &stage, []store.ContentRef{wave, wave}, facts, "")
	if err != nil {
		return nil, err
	}
	return computeRecoveryFromPresentation(&log, entry, step, id, revision)
}

// Logical settlement closes the captured set, not the process domain. An
// unentered member retains its pending dispatch position and prevents this
// recovery-only close. It cannot be converted into an unsuccessful attempt.
func nativeLogicalWaveSettlementReady(log ReducedRunLog, step string, ref store.ContentRef, wave AssignmentWaveV1) (bool, error) {
	risks, _, err := nativeRetryRiskSnapshot(log)
	if err != nil || len(risks) == 0 {
		return false, err
	}
	localRisk := slices.ContainsFunc(risks, func(r nativeRetryRisk) bool { return r.Step == step && r.Wave == ref })
	if log.Status != "running" || log.PendingInteraction != nil || log.PendingAttemptArtifact != "" || len(wave.AssignmentRefs) == 0 {
		return false, nil
	}
	rows := map[store.ContentRef]AssignmentState{}
	for _, row := range log.AssignmentExecution.Assignments {
		rows[row.AssignmentArtifactRef] = row
	}
	closed := map[store.ContentRef]bool{}
	native := false
	for _, attempt := range log.Attempts {
		if attempt.Wave == ref && attempt.Step == step {
			if attempt.Status != "complete" || attempt.ClosedSequence <= 0 {
				return false, nil
			}
			closed[attempt.Assignment] = true
			native = native || attempt.native != nil
		}
	}
	failure := false
	seen := map[store.ContentRef]bool{}
	for _, member := range wave.AssignmentRefs {
		if seen[member] || log.AssignmentWaves[member] != ref || !closed[member] {
			return false, nil
		}
		seen[member] = true
		row, ok := rows[member]
		if !ok {
			return false, nil
		}
		switch row.Status {
		case "selected":
			if row.SelectedValueRef == nil {
				return false, nil
			}
		case "unresolved":
			failure = true
		case "authorized", "running":
			if !waveInterruptedMemberClosed(log, member, ref) {
				return false, nil
			}
			failure = true
		default:
			return false, nil
		}
	}
	// If every member is selected, earlier uncertainty must not prevent
	// this purely logical close. A failure still needs its own scoped
	// recovery path rather than inheriting an earlier wave's authority.
	return (localRisk && failure) || (native && !failure), nil
}

func (p *runLogProducer) appendNativeLogicalWaveSettlement(writer *store.RunWriter, reader *store.Store, at time.Time, stage, step string, ref store.ContentRef, wave AssignmentWaveV1, index int) error {
	ready, err := nativeLogicalWaveSettlementReady(p.state, step, ref, wave)
	if err != nil {
		return err
	}
	if !ready || index < 0 || index >= len(p.state.AssignmentExecution.Waves) {
		return errors.New("native logical settlement lacks its exact closed wave")
	}
	prior := p.state.AssignmentExecution.Waves[index]
	if prior.ArtifactRef != ref || prior.WaveRef != wave.WaveRef || prior.Status != "authorized" || p.state.Steps[step].Stage != stage {
		return errors.New("native logical settlement differs from its current wave row")
	}
	if err := p.restoredCleanupErrorFor(reader, true); err != nil {
		return err
	}
	appendFact := func(kind string, stage, step *string, refs []store.ContentRef, facts any) error {
		raw, err := json.Marshal(facts)
		if err != nil {
			return err
		}
		entry, err := store.NewRunLogEntryV2(p.state.LastSequence+1, at, kind, step, stage, refs, raw, "")
		if err != nil {
			return err
		}
		return p.appendChecked(writer, entry)
	}
	if existing := p.state.Waves[wave.WaveRef]; existing.Status != "complete" {
		if err := appendFact("wave_settled", &stage, &step, []store.ContentRef{}, map[string]string{"step": step, "wave_ref": wave.WaveRef}); err != nil {
			return err
		}
	} else if existing.Step != step {
		return errors.New("native logical settlement has a different recorded step")
	}
	prior.Status = "complete"
	return appendFact("wave_recorded", nil, nil, []store.ContentRef{ref}, map[string]any{"wave_index": index, "wave": prior})
}

func captureScopedRecoverySchemas(reader *store.Store) (facts, response store.ContentRef, err error) {
	for _, item := range []struct {
		name string
		out  *store.ContentRef
	}{
		{"assignment-recovery-facts-v2.schema.json", &facts},
		{"assignment-recovery-response-v2.schema.json", &response},
	} {
		wire, err := productschema.Read(item.name)
		if err != nil {
			return facts, response, err
		}
		*item.out, err = reader.PutBlob(wire)
		if err != nil {
			return facts, response, err
		}
	}
	return facts, response, nil
}
