package run

import (
	"errors"
	"slices"
	"sort"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

// This projected snapshot contains recorded evidence only. In particular, no
// missing receipt or unjoined supervision proves that a process is alive.
type nativeRetryRisk struct {
	Stage         string                     `json:"stage"`
	Step          string                     `json:"step"`
	Wave          store.ContentRef           `json:"wave"`
	Assignment    store.ContentRef           `json:"assignment"`
	Attempt       string                     `json:"attempt"`
	EntrySequence int                        `json:"entry_sequence"`
	Target        string                     `json:"target"`
	Outcome       string                     `json:"outcome"`
	Assessment    inference.LaunchAssessment `json:"assessment"`
	Observation   string                     `json:"observation"`
	Supervision   string                     `json:"supervision"`
}

func nativeRetryRiskSnapshot(log ReducedRunLog) ([]nativeRetryRisk, string, error) {
	risks := []nativeRetryRisk{}
	for id, a := range log.Attempts {
		if a.native == nil || nativeOrdinaryCoverage(log.RunID, a) {
			continue
		}
		// Never silently drop a malformed native obligation from a snapshot.
		if a.start == nil || a.start.Attempt != id || a.start.Sequence != a.native.sequence || !a.native.assessment.Valid() || !validContentRef(a.Wave) || !validContentRef(a.Assignment) {
			return nil, "", errors.New("native recovery risk lacks its exact admitted entry")
		}
		risk := nativeRetryRisk{Stage: log.Steps[a.Step].Stage, Step: a.Step, Wave: a.Wave, Assignment: a.Assignment, Attempt: id, EntrySequence: a.start.Sequence, Target: a.Target, Outcome: a.Outcome, Assessment: a.native.assessment, Observation: "possibly_active", Supervision: "unestablished"}
		if a.nativeScope != nil {
			binding, ok := nativeScopeBinding(log.RunID, a)
			if !ok || !a.nativeScope.matches(binding) {
				return nil, "", errors.New("native recovery risk has a mismatched observation")
			}
			if a.nativeScope.SupervisionJoined {
				risk.Observation, risk.Supervision = "standing_scope_limit", "joined"
			} else {
				risk.Observation = "owned_group_sample_supervision_unestablished"
			}
		}
		risks = append(risks, risk)
	}
	sort.Slice(risks, func(i, j int) bool { return risks[i].EntrySequence < risks[j].EntrySequence })
	for i := 1; i < len(risks); i++ {
		if risks[i-1].EntrySequence == risks[i].EntrySequence {
			return nil, "", errors.New("native recovery risk has conflicting entry positions")
		}
	}
	blob, err := prepareWaveJSON(risks)
	if err != nil {
		return nil, "", err
	}
	return risks, blob.Ref.BlobRef, nil
}

func nativeRetryRiskForWave(log ReducedRunLog, step string, wave store.ContentRef) ([]nativeRetryRisk, string, error) {
	risks, digest, err := nativeRetryRiskSnapshot(log)
	if err != nil {
		return nil, "", err
	}
	if !slices.ContainsFunc(risks, func(r nativeRetryRisk) bool { return r.Step == step && r.Wave == wave }) {
		return nil, "", nil
	}
	return risks, digest, nil
}

func nativeRetryEligible(a ReducedLogAttempt) bool {
	return a.native != nil && nativeEntryOwnerLabel(a.native.catalog, a.native.assessment) != ""
}

func checkScopedRecoveryRisk(log ReducedRunLog, recovery *ComputedRecoveryInteraction) error {
	if recovery == nil || recovery.RecoverySchema != scopedRecoveryInteractionSchema {
		return nil
	}
	risks, digest, err := nativeRetryRiskSnapshot(log)
	if err != nil {
		return err
	}
	if len(risks) == 0 || recovery.NativeRiskDigest != digest {
		return errors.New("scoped recovery risk differs from its captured disclosure")
	}
	return nil
}
