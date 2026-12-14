package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

type waveContinuationPosition struct {
	RootAssignment, ParentAssignment store.ContentRef
	Position                         *wavePosition
}

type preparedWaveContinuation struct {
	Call             waveCallV8
	Wave             AssignmentWaveV1
	WaveRef, PlanRef store.ContentRef
	Plan             ParallelCallPlanV1
	Blobs            []wavePreparedBlob
}

type waveContinuationBinding interface {
	waveContinuationAvailable(*store.Store, State, waveMemberPosition) (bool, error)
	prepareWaveContinuation(*store.Store, State, wavePosition, waveMemberPosition, *stageResult) (*preparedWaveContinuation, error)
}

func currentWaveMember(position wavePosition, root waveMemberPosition) (wavePosition, waveMemberPosition, error) {
	var selected *wavePosition
	for _, slot := range position.Continuations {
		if slot.RootAssignment != root.Row.AssignmentArtifactRef {
			continue
		}
		if selected != nil || slot.Position == nil || slot.Position.Plan == nil || slot.ParentAssignment.BlobRef == "" || root.Row.Status != "superseded" || root.Row.SupersededBy == nil || len(slot.Position.Members) != 1 || slot.Position.Plan.Mode != "automatic_fallback" {
			return position, root, errors.New("Wave original slot lacks one captured current continuation")
		}
		selected = slot.Position
	}
	if selected == nil {
		return position, root, nil
	}
	return *selected, selected.Members[0], nil
}

// This is an address projection, not construction or execution authority.
func readCurrentContinuationPosition(reader *store.Store, state State, log ReducedRunLog, description OperationDescription, plan ParallelCallPlanV1) (wavePosition, error) {
	position := wavePosition{Owner: stepByRef(&state, description.StepRef), Plan: &plan, WaveRef: plan.AssignmentWaveRef}
	if position.Owner == nil {
		return position, errors.New("Wave continuation lacks its actual owner")
	}
	for _, input := range position.Owner.Inputs {
		if input.ArtifactType != ParallelCallPlanArtifactV1 {
			continue
		}
		value, err := readJSON[ParallelCallPlanV1](reader, input.Content)
		if err != nil {
			return position, err
		}
		if value.PlanRef == plan.PlanRef && value.AssignmentWaveRef == plan.AssignmentWaveRef {
			if position.PlanRef.BlobRef != "" {
				return position, errors.New("Wave continuation has duplicate plan coordinates")
			}
			position.PlanRef = input.Content
		}
	}
	wave, err := readJSON[AssignmentWaveV1](reader, position.WaveRef)
	if err != nil {
		return position, err
	}
	position.Wave = &wave
	for _, row := range state.AssignmentExecution.Waves {
		if row.ArtifactRef == position.WaveRef {
			position.WaveStatus = row.Status
		}
	}
	for _, ref := range wave.AssignmentRefs {
		var member waveMemberPosition
		found := false
		for _, row := range state.AssignmentExecution.Assignments {
			if row.AssignmentArtifactRef == ref {
				if found {
					return position, errors.New("Wave continuation has duplicate assignment rows")
				}
				member.Row = row
				found = true
			}
		}
		if !found {
			return position, errors.New("Wave continuation lacks its current member")
		}
		member.Owner, err = readJSON[AssignmentV1](reader, ref)
		if err != nil {
			return position, err
		}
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
		member.CapturedAttempt = len(member.Row.AttemptRefs) != 0
		position.Members = append(position.Members, member)
	}
	if err := validateSelectedCapturedPlanWire(reader, position); err != nil {
		return position, err
	}
	if err := projectWaveNonEntryCoordinates(reader, log, description, &position); err != nil {
		return position, err
	}
	return position, nil
}

func publishWaveContinuation(run *waveRun, description OperationDescription, position wavePosition, member waveMemberPosition, result *stageResult, state *State) (*parallelCapturedContinuation, error) {
	if member.Row.Status == "selected" {
		return nil, nil
	}
	binding, ok := description.Wave.(waveContinuationBinding)
	if !ok {
		return nil, errors.New("Wave lacks its private continuation data binding")
	}
	producer, err := runLogProducerFor(run.writer, run.reader, run.runDir)
	if err != nil {
		return nil, err
	}
	// A callback's prepared data is not permission. The current admitted parent
	// must have the completed result selected by this exact publication row.
	var actual *AssignmentState
	for i := range producer.state.AssignmentExecution.Assignments {
		row := &producer.state.AssignmentExecution.Assignments[i]
		if row.AssignmentArtifactRef == member.Row.AssignmentArtifactRef {
			if actual != nil {
				return nil, errors.New("Wave continuation has duplicate parent rows")
			}
			actual = row
		}
	}
	if actual == nil || actual.Status != "unresolved" || actual.SupersededBy != nil || actual.SelectedValueRef != nil || len(actual.AttemptRefs) == 0 {
		return nil, errors.New("Wave continuation lacks its current closed unresolved parent")
	}
	closed := false
	for _, attempt := range producer.state.Attempts {
		if attempt.Assignment == actual.AssignmentArtifactRef && attempt.Wave == position.WaveRef && attempt.Status == "complete" && attempt.ClosedSequence > 0 {
			closed = true
		}
	}
	if !closed {
		return nil, errors.New("Wave continuation parent has no admitted closed attempt")
	}
	if result != nil && (result.Review == nil || result.Review.Attempt.AssignmentRef != actual.AssignmentArtifactRef || result.Review.Attempt.AssignmentWaveRef != position.WaveRef || result.Review.Ref != actual.AttemptRefs[len(actual.AttemptRefs)-1]) {
		return nil, errors.New("Wave continuation completion differs from its actual published parent result")
	}
	member.Row = *actual
	available, err := binding.waveContinuationAvailable(run.reader, *state, member)
	if err != nil || !available {
		return nil, err
	}
	if err := transitionFault("successor-persist"); err != nil {
		return nil, err
	}
	prepared, err := binding.prepareWaveContinuation(run.reader, *state, position, member, result)
	if err != nil || prepared == nil {
		return nil, err
	}
	next := prepared.Call
	if next.Review == nil || len(prepared.Wave.AssignmentRefs) != 1 || prepared.Wave.AssignmentRefs[0] != next.call.AssignmentRef || prepared.Plan.AssignmentWaveRef != prepared.WaveRef || prepared.Plan.Mode != "automatic_fallback" || prepared.Plan.ConfiguredMaxParallelCalls != position.Plan.ConfiguredMaxParallelCalls {
		return nil, errors.New("prepared Wave continuation differs from its captured member or capacity")
	}
	for _, blob := range prepared.Blobs {
		if framingRecoveryRecordRef(blob.Wire) != blob.Ref {
			return nil, errors.New("private Wave continuation bytes differ from their prepared references")
		}
	}
	for _, blob := range prepared.Blobs {
		ref, err := run.reader.PutBlob(blob.Wire)
		if err != nil {
			return nil, err
		}
		if ref != blob.Ref {
			return nil, errors.New("private Wave continuation changed before storage")
		}
	}
	updated := stateFromReducedRunLogV2(producer.state)
	before := captureExecutionBeforeMutation(updated.AssignmentExecution)
	updated.AssignmentExecution = captureExecutionBeforeMutation(updated.AssignmentExecution)
	for i := range updated.AssignmentExecution.Assignments {
		row := &updated.AssignmentExecution.Assignments[i]
		if row.AssignmentArtifactRef == actual.AssignmentArtifactRef {
			row.Status = "superseded"
			row.SupersededBy = stringPtr(next.call.AssignmentID)
		}
	}
	decision := next.call.DecisionRef
	updated.AssignmentExecution.Assignments = append(updated.AssignmentExecution.Assignments, AssignmentState{AssignmentRef: next.call.AssignmentID, AssignmentArtifactRef: next.call.AssignmentRef, Status: "authorized", DecisionRef: &decision, AttemptRefs: []store.ContentRef{}})
	updated.AssignmentExecution.Waves = append(updated.AssignmentExecution.Waves, AssignmentWaveState{WaveRef: prepared.Wave.WaveRef, ArtifactRef: prepared.WaveRef, Status: "authorized"})
	updated.AssignmentExecution.NextAssignmentNumber++
	step := stepByRef(&updated, description.StepRef)
	first := len(step.Inputs)
	step.Inputs = append(append([]ArtifactRef(nil), step.Inputs...), ArtifactRef{AssignmentArtifactV1, next.call.AssignmentRef}, ArtifactRef{AssignmentDecisionArtifactV1, next.call.DecisionRef}, ArtifactRef{request.ExecutorRequestSchemaV8, next.requestRef}, ArtifactRef{AssignmentWaveArtifactV1, prepared.WaveRef}, ArtifactRef{ParallelCallPlanArtifactV1, prepared.PlanRef})
	if err := validateParallelPlanAuthorityWithLimit(run.reader, updated, *step, prepared.Plan.ConfiguredMaxParallelCalls, prepared.Plan); err != nil {
		return nil, err
	}
	updated.Run.Revision++
	if err := transitionFault("fallback-publish"); err != nil {
		return nil, err
	}
	at := run.service.now()()
	publication := func(err error) (*parallelCapturedContinuation, error) {
		return nil, parallelContinuationPublicationError{Err: err}
	}
	if err := publish(run.writer, updated, at, store.Event{Kind: "stage_started", StageRef: &description.StageRef, StepRef: &description.StepRef, SubjectRef: &prepared.Wave.WaveRef, Outcome: stringPtr("fallback"), Refs: []store.ContentRef{next.requestRef, prepared.WaveRef}, Facts: map[string]any{"revision": updated.Run.Revision, "role": next.call.Role}}); err != nil {
		return publication(err)
	}
	if err := emitExecutionMutationRunLogV2(run.writer, run.reader, run.runDir, at, before, updated.AssignmentExecution); err != nil {
		return publication(err)
	}
	if err := emitAddedStepInputsRunLogV2(run.writer, run.reader, run.runDir, at, description.StageRef, description.StepRef, first, step.Inputs[first:]); err != nil {
		return publication(err)
	}
	if err := appendAdmittedRunLogV2(run.writer, run.reader, run.runDir, at, "call_authorized", nil, &description.StepRef, []store.ContentRef{next.requestRef, next.call.AssignmentRef, prepared.WaveRef}, map[string]any{"step": description.StepRef, "role": next.call.Role, "target": next.call.Target.TargetRef, "compatible_targets": next.call.CompatibleTargetRefs}); err != nil {
		return publication(err)
	}
	*state = updated
	if err := transitionFault("fallback-published"); err != nil {
		return nil, err
	}
	return &parallelCapturedContinuation{ParentAssignment: actual.AssignmentArtifactRef, PlanRef: prepared.PlanRef, Plan: prepared.Plan}, nil
}
