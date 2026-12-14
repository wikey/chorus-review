package run

import (
	"errors"
	"maps"
	"slices"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

// This is the writer-local view of an admitted choice, not a new permission.
// Its supervised map is filled only by the active writer after durable entry.
// On reopen all prior entries are treated as recorded, not still supervised.
type scopedRetryGateKey struct{}

type scopedRetryGate struct {
	interaction, step string
	wave              store.ContentRef
	supervised        map[string]int
}

func newScopedRetryGate(log ReducedRunLog, step string, wave store.ContentRef, plan *ParallelCallPlanV1) (*scopedRetryGate, error) {
	if plan == nil || plan.InteractionRef == nil {
		return nil, nil
	}
	id := *plan.InteractionRef
	admitted := log.Interactions[id]
	if admitted.Recovery == nil || admitted.Recovery.RecoverySchema != scopedRecoveryInteractionSchema {
		return nil, nil
	}
	// Keep the existing recovery mode. Review's recovery producer also uses
	// review_control, and the scoped selection still binds its exact wave and members.
	validMode := plan.Mode == "recovery" || (plan.Mode == "review_control" && step == "review" && plan.StageRef == "review")
	if plan.AssignmentWaveRef != wave || !validContentRef(wave) || !validMode || admitted.ScopedRetry == nil || admitted.ScopedRetry.Wave != wave || admitted.Open || admitted.Answer == nil || admitted.Capture == nil || admitted.AnsweredSequence <= 0 || admitted.Requested == nil || admitted.Requested.Step != step {
		return nil, errors.New("scoped retry plan differs from the exact admitted selection")
	}
	// Every call is part of this exact recorded recovery wave. The existing
	// publication/assignment joins still apply independently before dispatch.
	var calls []store.ContentRef
	for _, batch := range plan.Batches {
		for _, call := range batch.Calls {
			calls = append(calls, call.AssignmentRef)
		}
	}
	if !slices.EqualFunc(calls, admitted.ScopedRetry.Members, func(ref store.ContentRef, m scopedRetryMember) bool { return ref == m.Replacement }) {
		return nil, errors.New("scoped retry plan includes a different ordered retry set")
	}
	currentID, seq := id, admitted.Requested.Sequence
	for key, item := range log.Interactions {
		if item.Recovery != nil && item.Recovery.RefreshOf == id && item.ScopedRetry != nil && item.ScopedRetry.Wave == wave && !item.Open && item.Answer != nil && item.Requested != nil && item.Requested.Sequence > seq {
			currentID, seq = key, item.Requested.Sequence
		}
	}
	return &scopedRetryGate{interaction: currentID, step: step, wave: wave, supervised: map[string]int{}}, nil
}

func (g *scopedRetryGate) checkRisk(log ReducedRunLog) (ReducedLogInteraction, error) {
	accepted := log.Interactions[g.interaction]
	if log.PendingInteraction != nil || log.Status != "running" || accepted.Open || accepted.Answer == nil || accepted.Requested == nil || accepted.Requested.Step != g.step || accepted.Recovery == nil || accepted.ScopedRetry == nil || accepted.ScopedRetry.Wave != g.wave {
		return ReducedLogInteraction{}, errors.New("scoped retry selection is no longer current")
	}
	if accepted.Recovery.RefreshOf == "" && accepted.Capture == nil {
		return ReducedLogInteraction{}, errors.New("scoped retry lost its original admitted capture")
	}
	for id, newer := range log.Interactions {
		if id != g.interaction && newer.Recovery != nil && newer.Requested != nil && newer.Requested.Step == g.step && newer.Requested.Sequence > accepted.Requested.Sequence {
			return ReducedLogInteraction{}, errors.New("scoped retry was superseded by a newer recovery interaction")
		}
	}
	if len(g.supervised) != 0 {
		log.Attempts = maps.Clone(log.Attempts)
		for id, sequence := range g.supervised {
			a := log.Attempts[id]
			if a.Status == "running" && a.Step == g.step && a.Wave == g.wave && a.native != nil && a.start != nil && a.start.Sequence == sequence && slices.ContainsFunc(accepted.ScopedRetry.Members, func(m scopedRetryMember) bool { return m.Replacement == a.Assignment }) {
				delete(log.Attempts, id)
			}
		}
	}
	if err := checkScopedRecoveryRisk(log, accepted.Recovery); err != nil {
		return ReducedLogInteraction{}, err
	}
	return accepted, nil
}

func (g *scopedRetryGate) checkEntry(log ReducedRunLog, entry preparedNativeAttemptStart, assessment inference.LaunchAssessment) error {
	accepted, err := g.checkRisk(log)
	if err != nil {
		return err
	}
	if entry.step != g.step || entry.stage != accepted.Requested.Stage || entry.wave != g.wave || nativeEntryOwnerLabel(entry.catalog, assessment) == "" {
		return errors.New("scoped retry entry differs from its admitted wave or recipe status")
	}
	for _, a := range log.Attempts {
		if a.Assignment == entry.assignment {
			return errors.New("scoped retry replacement already entered")
		}
	}
	position := slices.IndexFunc(accepted.ScopedRetry.Members, func(m scopedRetryMember) bool { return m.Replacement == entry.assignment })
	if position < 0 {
		return errors.New("scoped retry entry was not selected")
	}
	original := accepted.ScopedRetry.Members[position].AssignmentIndex
	idx := slices.IndexFunc(accepted.Recovery.Failures, func(f ComputedRecoveryFailure) bool { return f.AssignmentIndex == original })
	if idx < 0 {
		return errors.New("scoped retry entry lost its original menu member")
	}
	failure := accepted.Recovery.Failures[idx]
	if original < 0 || original >= len(log.AssignmentExecution.Assignments) {
		return errors.New("scoped retry lost its original assignment row")
	}
	priorRow := log.AssignmentExecution.Assignments[original]
	if priorRow.AssignmentArtifactRef != failure.Assignment || priorRow.Status != "superseded" || priorRow.SupersededBy == nil {
		return errors.New("scoped retry lost its admitted supersession")
	}
	if !slices.ContainsFunc(log.AssignmentExecution.Assignments, func(row AssignmentState) bool {
		return row.AssignmentArtifactRef == entry.assignment && row.AssignmentRef == *priorRow.SupersededBy && (row.Status == "authorized" || row.Status == "running") && row.SupersededBy == nil && row.SelectedValueRef == nil && len(row.AttemptRefs) == 0
	}) || log.AssignmentWaves[entry.assignment] != g.wave {
		return errors.New("scoped retry is not the current unentered replacement")
	}
	previous := log.Attempts[failure.AttemptID]
	originWave := accepted.Recovery.Wave
	if accepted.Recovery.RefreshOf != "" {
		originWave = accepted.Recovery.OriginWave
	}
	if entry.target != failure.Target || previous.Target != failure.Target || previous.Wave != originWave || previous.Assignment != failure.Assignment || previous.ClosedSequence != failure.AttemptSequence || previous.native == nil || previous.native.catalog != entry.catalog || previous.native.catalogSubmissionBound != entry.catalogSubmissionBound || previous.native.assessment != assessment {
		return errors.New("scoped retry recipe or target differs from its disclosed original attempt")
	}
	return nil
}
