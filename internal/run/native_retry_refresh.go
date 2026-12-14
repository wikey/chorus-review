package run

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

// A refresh names pending positions in an already prepared wave. Its original
// answer, assignments, requests and batch plan stay immutable.
func scopedRetryRefreshView(log ReducedRunLog, root, stage, step, id string, wave store.ContentRef, revision int64) (*ComputedRecoveryInteraction, error) {
	origin := log.Interactions[root]
	if origin.Recovery == nil || origin.Recovery.RecoverySchema != scopedRecoveryInteractionSchema || origin.Recovery.RefreshOf != "" || origin.Open || origin.Answer == nil || origin.Capture == nil || origin.ScopedRetry == nil || origin.ScopedRetry.Wave != wave || origin.Requested == nil || origin.Requested.Step != step || origin.Requested.Stage != stage {
		return nil, errors.New("retry refresh lacks its original admitted retry wave")
	}
	if !slices.ContainsFunc(log.AssignmentExecution.Waves, func(row AssignmentWaveState) bool { return row.ArtifactRef == wave && row.Status == "authorized" }) {
		return nil, errors.New("retry refresh lacks a current authorized wave")
	}
	risks, digest, err := nativeRetryRiskSnapshot(log)
	if err != nil {
		return nil, err
	}
	if len(risks) == 0 {
		return nil, errors.New("retry refresh lacks material native risk")
	}
	view := &ComputedRecoveryInteraction{RecoverySchema: scopedRecoveryInteractionSchema, InteractionID: id, Revision: revision, Wave: wave, OriginWave: origin.Recovery.Wave, RefreshOf: root, NativeRiskDigest: digest, NativeRisks: risks}
	for _, member := range origin.ScopedRetry.Members {
		if slices.ContainsFunc(log.Calls, func(c ReducedLogCall) bool { return c.Assignment == member.Replacement && c.Wave != wave }) {
			return nil, errors.New("retry refresh member has a conflicting wave")
		}
		entered := false
		for _, a := range log.Attempts {
			if a.Assignment == member.Replacement {
				entered = true
				break
			}
		}
		if entered {
			continue
		}
		if member.AssignmentIndex < 0 || member.AssignmentIndex >= len(log.AssignmentExecution.Assignments) {
			return nil, errors.New("retry refresh lost the predecessor assignment")
		}
		old := log.AssignmentExecution.Assignments[member.AssignmentIndex]
		if old.Status != "superseded" || old.SupersededBy == nil {
			return nil, errors.New("retry refresh lost its admitted supersession")
		}
		if !slices.ContainsFunc(log.AssignmentExecution.Assignments, func(row AssignmentState) bool {
			return row.AssignmentArtifactRef == member.Replacement && row.AssignmentRef == *old.SupersededBy && (row.Status == "authorized" || row.Status == "running") && row.SupersededBy == nil && row.SelectedValueRef == nil && len(row.AttemptRefs) == 0
		}) {
			return nil, errors.New("retry refresh has a changed replacement")
		}
		index := slices.IndexFunc(origin.Recovery.Failures, func(f ComputedRecoveryFailure) bool { return f.AssignmentIndex == member.AssignmentIndex })
		if index < 0 || origin.Recovery.Failures[index].Assignment != old.AssignmentArtifactRef {
			return nil, errors.New("retry refresh lost the original failed member")
		}
		failure := origin.Recovery.Failures[index]
		failure.Actions = []string{"retry", "stop"}
		view.Failures = append(view.Failures, failure)
	}
	return view, nil
}

func newlyScopedRetryRefreshView(log ReducedRunLog, root, stage, step, id string, wave store.ContentRef, revision int64) (*ComputedRecoveryInteraction, error) {
	view, err := scopedRetryRefreshView(log, root, stage, step, id, wave, revision)
	if err != nil || len(view.Failures) == 0 {
		return nil, err
	}
	previous := log.Interactions[root]
	for _, item := range log.Interactions {
		if item.Recovery != nil && item.Recovery.RefreshOf == root && item.Requested != nil && item.Requested.Sequence > previous.Requested.Sequence {
			previous = item
		}
	}
	if previous.Recovery.NativeRiskDigest == view.NativeRiskDigest && previous.RejectionReason != "native_risk_changed" && !scopedRefreshOmissionsOnly(log, previous) {
		return nil, nil
	}
	return view, nil
}

// A completed partial refresh can leave still-unentered positions in the root
// wave. They get no authority from the prior selection even when its risk
// digest is unchanged.
func scopedRefreshOmissionsOnly(log ReducedRunLog, previous ReducedLogInteraction) bool {
	if previous.Recovery == nil || previous.Recovery.RefreshOf == "" || previous.Open || previous.Answer == nil || previous.ScopedRetry == nil || len(previous.ScopedRetry.Members) == 0 {
		return false
	}
	for _, member := range previous.ScopedRetry.Members {
		closed := false
		for _, attempt := range log.Attempts {
			if attempt.Assignment != member.Replacement {
				continue
			}
			if attempt.Wave != previous.ScopedRetry.Wave || attempt.Status != "complete" || attempt.ClosedSequence <= 0 {
				return false
			}
			closed = true
		}
		if !closed {
			return false
		}
	}
	return true
}

func awaitScopedRetryRefresh(run waveRun, p *runLogProducer, desc OperationDescription, position wavePosition) (bool, error) {
	if position.Plan == nil || position.Plan.InteractionRef == nil {
		return false, nil
	}
	state := stateFromReducedRunLogV2(p.state)
	step := stepByRef(&state, desc.StepRef)
	if step == nil {
		return false, errors.New("retry refresh has no owning step")
	}
	id := fmt.Sprintf("interaction-%06d", state.Run.NextInteractionNumber)
	view, err := newlyScopedRetryRefreshView(p.state, *position.Plan.InteractionRef, desc.StageRef, desc.StepRef, id, position.WaveRef, int64(p.state.RunRevision)+1)
	if err != nil || view == nil {
		return false, err
	}
	facts := assignmentRecoveryFactsV1{FactsSchema: scopedAssignmentRecoveryFacts, InteractionRef: id, WaveRef: position.Plan.CallFamilyRef, Unresolved: []assignmentRecoveryAssignmentFactsV1{}, AvailableActions: []string{"retry_same_target"}, StopAvailable: true}
	evidence := []ArtifactRef{}
	choices := []interactionChoice{}
	for _, failure := range view.Failures {
		row := p.state.AssignmentExecution.Assignments[failure.AssignmentIndex]
		facts.Unresolved = append(facts.Unresolved, assignmentRecoveryAssignmentFactsV1{AssignmentID: row.AssignmentRef, AssignmentRef: failure.Assignment, Reason: failure.Reason, SourceAttemptRefs: append([]store.ContentRef{}, row.AttemptRefs...), CurrentTargetRef: failure.Target, CompatibleTargetRefs: []string{failure.Target}, AvailableActions: []string{"retry_same_target"}})
		ref := ArtifactRef{AssignmentArtifactV1, failure.Assignment}
		evidence = append(evidence, ref)
		for _, attempt := range row.AttemptRefs {
			kind := "chorus-review.inference-attempt.v2"
			if desc.StageRef == "review" {
				kind = ReviewAttemptArtifactV3
			}
			evidence = append(evidence, ArtifactRef{kind, attempt})
		}
		choices = append(choices, interactionChoice{ChoiceRef: "retry-" + row.AssignmentRef, Label: "Retry " + row.AssignmentRef + " on its current target", ResponseValue: assignmentRecoveryResponseV1{ResponseSchema: scopedAssignmentRecoveryResponse, Action: "resolve_assignments", AssignmentActions: []assignmentRecoveryActionV1{{AssignmentRef: failure.Assignment, Action: "retry_same_target"}}}, EvidenceRefs: []ArtifactRef{ref}})
	}
	choices = append(choices, interactionChoice{ChoiceRef: "stop", Label: "Stop and preserve evidence", ResponseValue: assignmentRecoveryResponseV1{ResponseSchema: scopedAssignmentRecoveryResponse, Action: "stop"}, EvidenceRefs: []ArtifactRef{}})
	display, err := capturedPromptContentRef(run.reader, state, catalog.PromptKindReviewControlDisplay)
	if err != nil {
		return false, err
	}
	factsSchema, responseSchema, err := captureScopedRecoverySchemas(run.reader)
	if err != nil {
		return false, err
	}
	ref, _, err := publishGenericBrief(run.reader, &state, step, "assignment_recovery", scopedAssignmentRecoveryFactsV2{assignmentRecoveryFactsV1: facts, NativeRisks: view.NativeRisks, MayOverlap: true, MayIncurCost: true}, choices, factsSchema, responseSchema, display, evidence)
	if err != nil {
		return false, err
	}
	return true, appendAdmittedRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), "interaction_requested", &desc.StageRef, &desc.StepRef, []store.ContentRef{ref, view.Wave}, map[string]any{"interaction_id": id, "revision": view.Revision, "presentation": "recovery", "recovery_schema": scopedRecoveryInteractionSchema, "brief_output_index": len(step.Outputs) - 1, "refresh_of": view.RefreshOf, "native_risk_digest": view.NativeRiskDigest})
}

func prepareScopedRetryRefreshAnswer(log ReducedRunLog, view *ComputedRecoveryInteraction, answer assignmentRecoveryResponseV1, wire []byte, at time.Time) (preparedWaveRecovery, error) {
	selected, err := selectScopedRetrySubset(view.Failures, answer)
	if err != nil {
		return preparedWaveRecovery{}, err
	}
	out := preparedWaveRecovery{Timestamp: at, Stop: answer.Action == "stop"}
	ref := framingRecoveryRecordRef(wire)
	out.Answer = stageRecoveryAnswerTransition{InteractionRef: view.InteractionID, AnswerRef: ref}
	out.Blobs = []wavePreparedBlob{{Ref: ref, Wire: wire}}
	if out.Stop {
		return out, nil
	}
	root := log.Interactions[view.RefreshOf]
	if root.ScopedRetry == nil {
		return preparedWaveRecovery{}, errors.New("refresh choice lost its original scope")
	}
	choice := &acceptedScopedRetry{Wave: view.Wave, Members: []scopedRetryMember{}}
	for _, member := range selected {
		idx := slices.IndexFunc(root.ScopedRetry.Members, func(m scopedRetryMember) bool { return m.AssignmentIndex == member.member.AssignmentIndex })
		if idx < 0 || member.action.Action != "retry_same_target" {
			return preparedWaveRecovery{}, errors.New("refresh choice does not name a pending retry")
		}
		choice.Members = append(choice.Members, root.ScopedRetry.Members[idx])
	}
	out.Answer.ScopedRetry = choice
	return out, nil
}

func commitScopedRetryRefresh(writer *store.RunWriter, reader *store.Store, dir string, desc OperationDescription, prepared preparedWaveRecovery) error {
	p, err := runLogProducerFor(writer, reader, dir)
	if err != nil {
		return err
	}
	answer := prepared.Answer
	pending := p.state.Interactions[answer.InteractionRef]
	if pending.Recovery == nil || pending.Recovery.RefreshOf == "" || !pending.Open || pending.Requested == nil || pending.Requested.Step != desc.StepRef || len(prepared.Blobs) != 1 || prepared.Blobs[0].Ref != answer.AnswerRef {
		return errors.New("retry refresh answer is not current")
	}
	if !prepared.Stop {
		if err := checkScopedRecoveryRisk(p.state, pending.Recovery); err != nil {
			return err
		}
		if answer.ScopedRetry == nil {
			return errors.New("retry refresh has no exact selection")
		}
		if _, err := validateAcceptedScopedRefresh(&p.state, pending, *answer.ScopedRetry); err != nil {
			return err
		}
	}
	ref, err := reader.PutBlob(prepared.Blobs[0].Wire)
	if err != nil {
		return err
	}
	if ref != answer.AnswerRef {
		return errors.New("retry refresh bytes changed before commit")
	}
	if prepared.Stop {
		return emitAnsweredInteractionRunLogV2(writer, reader, dir, prepared.Timestamp, desc.StageRef, desc.StepRef, answer.InteractionRef, "stop", ref)
	}
	return appendAdmittedRunLogV2(writer, reader, dir, prepared.Timestamp, "interaction_answered", &desc.StageRef, &desc.StepRef, []store.ContentRef{ref}, map[string]any{
		"interaction_id": answer.InteractionRef, "revision": pending.Revision, "actions": []string{"resolve_assignments"}, "answer_input_index": len(p.state.Steps[desc.StepRef].Inputs), "supply_failure_indexes": []int{}, "scoped_retry": answer.ScopedRetry,
	})
}
