package run

import (
	"context"
	"errors"
	"github.com/wikey/chorus-review/internal/store"
)

type StepKind uint8

const (
	StepKindWave StepKind = iota + 1
	StepKindOperator
	StepKindTerminal
)

type StageOutcomeKind uint8

const (
	StageProgress StageOutcomeKind = iota + 1
	StageAwaitingOperator
	StageInterrupted
	StageCompleted
	StageTerminal
	StageRefused
)

type StageOutcome struct {
	Kind              StageOutcomeKind
	State             State
	Interrupted       bool
	FailureCode       string
	FailureDiagnostic string
	Command           string
}

type OperationDescription struct {
	PlanBeforeStart       bool
	Presentation          string
	SharedOutcome         string
	Record                graphRecordedBinding
	Occurrence            stageGraphOccurrence
	ID, StageRef, StepRef string
	Kind                  StepKind
	Wave                  waveRecordedBinding
	Operator              operatorRecordedBinding
	Terminal              terminalRecordedBinding
	StartInputs           stageInputsBinding
	Configuration         *ConfigurationResolutionV8
	SharedOwner           bool
}

type stageInputsBinding interface {
	prepareStageInputs(*store.Store, State, ReducedRunLog) ([]ArtifactRef, error)
}

type waveOccurrenceRecordedBinding interface {
	locateWaveOccurrence(*store.Store, State, ReducedRunLog, stageGraphOccurrence) (wavePosition, error)
}

type wavePreparedEffectsBinding interface {
	projectPreparedWaveEffects(*store.Store, string, *AdmittedRunLogV2) ([]recoveryCommitFactV1, error)
}

type waveRecordedBinding interface {
	locateWave(*store.Store, State, ReducedRunLog) (wavePosition, error)
}

type waveEffectReceiver interface {
	applyWaveAction(*waveRun, OperationDescription, wavePosition, waveAction) (bool, error)
}

type waveRun struct {
	ctx             context.Context
	service         Service
	writer          *store.RunWriter
	reader          *store.Store
	runDir          string
	warnings        []store.Warning
	cue             *waveCueInput
	effects         waveEffectReceiver
	operatorEffects operatorEffectReceiver
	terminalEffects terminalEffectReceiver
	startEffects    stageStartReceiver
	graph           *StageGraph
}

type stageStartReceiver interface {
	applyStageStart(run *waveRun, description OperationDescription) (bool, error)
}

type ordinaryStageStart struct{}

func (ordinaryStageStart) applyStageStart(run *waveRun, description OperationDescription) (bool, error) {
	return applyStageStart(run, description)
}

type acceptedWaveEffectsOnly struct{ next waveEffectReceiver }

func (restricted acceptedWaveEffectsOnly) applyWaveAction(run *waveRun, description OperationDescription, position wavePosition, action waveAction) (bool, error) {
	if action.Kind != waveCompleteAcceptedEffects || restricted.next == nil {
		return false, nil
	}
	return restricted.next.applyWaveAction(run, description, position, action)
}

type waveMemberPosition struct {
	NonEntry        []attemptResultBinding
	Owner           AssignmentV1
	Row             AssignmentState
	Request         store.ContentRef
	Call            *ReducedLogCall
	Attempts        []ReducedLogAttempt
	CapturedAttempt bool
}

type waveSettlementPosition struct {
	WaveRef store.ContentRef
	Wave    AssignmentWaveV1
}

type wavePosition struct {
	Continuations          []waveContinuationPosition
	MissingContinuations   []store.ContentRef
	Settlement             *waveSettlementPosition
	Owner                  *StepState
	WaveRef                store.ContentRef
	Wave                   *AssignmentWaveV1
	WaveStatus             string
	Plan                   *ParallelCallPlanV1
	PlanRef                store.ContentRef
	Members                []waveMemberPosition
	PendingID              string
	Pending                *ReducedLogInteraction
	MissingAcceptedEffects []recoveryCommitFactV1
	PublishedResult        store.ContentRef
	ReadyForOperator       bool
	SelectedResultReady    bool
	ObservedOutcome        StageOutcomeKind
	MissingReaderOutput    string
	OwnerResult            store.ContentRef
	FinalOwningOperation   bool
	CompletionSatisfied    bool
	Completion             *completionPublicationPosition
}

type waveCueInput struct {
	InteractionID string
	Answer        []byte
	Response      assignmentRecoveryResponseV1
}

type waveActionKind uint8

const (
	waveReturnOutcome waveActionKind = iota + 1
	waveCompleteAcceptedEffects
	wavePrepareInitial
	waveCompletePreparation
	waveRepairAttempt
	waveDispatchCaptured
	wavePrepareRecoveryAnswer
	waveSettle
	wavePresentRecovery
	wavePublishResult
	waveFinishOwner
	wavePublishReaderOutput
	waveTransferToOperator
	wavePrepareContinuation
	wavePublishCompletion
	waveRouteToDecision
)

type waveAction struct {
	Kind       waveActionKind
	Members    []store.ContentRef
	Outcome    StageOutcomeKind
	OutputType string
}

// Coordinates select missing work. The effect consumer still checks current
// joins, required bytes and physical obligations before changing the run.
func selectWaveAction(description OperationDescription, position wavePosition, cue *waveCueInput) (waveAction, error) {
	fail := func(message string) (waveAction, error) { return waveAction{}, errors.New(message) }
	if description.Kind != StepKindWave || description.ID == "" || position.Owner == nil || position.Owner.StepRef != description.StepRef || position.Owner.StageRef != description.StageRef {
		return fail("wave lacks its described recorded owner")
	}
	pendingRecovery := position.Pending != nil && position.Pending.Open && position.Pending.Recovery != nil
	if cue != nil {
		if !pendingRecovery || cue.InteractionID == "" || cue.InteractionID != position.PendingID || position.Pending.Answer != nil || len(position.Pending.Recovery.Failures) == 0 || position.Owner.Status != "awaiting_input" {
			return fail("wave cue lacks its current pending recovery")
		}
		return waveAction{Kind: wavePrepareRecoveryAnswer}, nil
	}
	if len(position.MissingAcceptedEffects) != 0 {
		return waveAction{Kind: waveCompleteAcceptedEffects}, nil
	}
	if position.ObservedOutcome != 0 {
		if position.ObservedOutcome != StageTerminal && position.ObservedOutcome != StageAwaitingOperator {
			return fail("wave has unsupported observed-only outcome")
		}
		return waveAction{Kind: waveReturnOutcome, Outcome: position.ObservedOutcome}, nil
	}
	if position.PublishedResult.BlobRef != "" {
		if pendingRecovery {
			return fail("wave result contradicts pending recovery")
		}
		if position.Owner.Status == "completed" {
			return waveAction{Kind: waveReturnOutcome, Outcome: StageCompleted}, nil
		}
		if position.MissingReaderOutput != "" {
			return waveAction{Kind: wavePublishReaderOutput, OutputType: position.MissingReaderOutput}, nil
		}
		if description.SharedOwner && !position.FinalOwningOperation {
			return waveAction{Kind: waveReturnOutcome, Outcome: StageCompleted}, nil
		}
		return waveAction{Kind: waveFinishOwner}, nil
	}
	if position.Owner.Status == "completed" {
		return fail("completed wave owner lacks its selected result")
	}
	if position.Owner.Status == "failed" {
		return waveAction{Kind: waveReturnOutcome, Outcome: StageTerminal}, nil
	}
	if pendingRecovery {
		return waveAction{Kind: waveReturnOutcome, Outcome: StageAwaitingOperator}, nil
	}
	if position.Pending != nil || position.Owner.Status != "running" {
		return fail("wave lacks its open recorded position")
	}
	if len(position.MissingContinuations) != 0 {
		return waveAction{Kind: wavePrepareContinuation, Members: position.MissingContinuations}, nil
	}
	if position.ReadyForOperator {
		if position.Settlement != nil {
			return waveAction{Kind: waveSettle}, nil
		}
		if !description.SharedOwner {
			return fail("Wave readiness lacks its declared shared Operator owner")
		}
		return waveAction{Kind: waveTransferToOperator}, nil
	}
	if position.SelectedResultReady {
		if position.Settlement != nil {
			return waveAction{Kind: waveSettle}, nil
		}
		return waveAction{Kind: wavePublishResult}, nil
	}
	if position.WaveRef.BlobRef == "" {
		if len(position.Members) != 0 {
			return waveAction{Kind: waveCompletePreparation}, nil
		}
		return waveAction{Kind: wavePrepareInitial}, nil
	}
	if position.Wave == nil || len(position.Wave.AssignmentRefs) == 0 || position.WaveStatus != "authorized" && position.WaveStatus != "complete" {
		return fail("wave lacks its current admitted membership")
	}
	if len(position.Members) != len(position.Wave.AssignmentRefs) {
		return fail("wave is missing a recorded member position")
	}
	eligible, repair := []store.ContentRef{}, []store.ContentRef{}
	unresolved := []store.ContentRef{}
	missingRequest := false
	for i, member := range position.Members {
		ref := member.Row.AssignmentArtifactRef
		if ref != position.Wave.AssignmentRefs[i] || member.Owner.StepRef != description.StepRef {
			return fail("wave member differs from its captured position or owner")
		}
		current, leaf, err := currentWaveMember(position, member)
		if err != nil {
			return waveAction{}, err
		}
		member = leaf
		memberRef := member.Row.AssignmentArtifactRef
		if waveMemberHasNonEntryCoordinates(member) {
			eligible = append(eligible, ref)
			continue
		}
		switch member.Row.Status {
		case "selected":
			if member.Row.SupersededBy != nil {
				return fail("selected wave member has a contradictory current descendant")
			}
			if member.Row.SelectedValueRef == nil {
				return fail("selected wave member lacks its admitted value")
			}
		case "superseded":
			if member.Row.SupersededBy == nil {
				return fail("superseded wave member lacks its current descendant")
			}
		case "unresolved":
			unresolved = append(unresolved, ref)
		case "authorized", "running":
			if len(member.Attempts) != 0 {
				closedResult := false
				for _, attempt := range member.Attempts {
					if attempt.Assignment != memberRef || attempt.Wave != current.WaveRef {
						return fail("wave attempt differs from its current member")
					}
					if attempt.Status == "complete" && attempt.ClosedSequence != 0 && (attempt.Outcome != "interrupted" || member.CapturedAttempt) {
						closedResult = true
					}
				}
				if closedResult {
					repair = append(repair, ref)
				} else {
					unresolved = append(unresolved, ref)
				}
				continue
			}
			if len(member.Row.AttemptRefs) != 0 || member.Row.DecisionRef == nil {
				return fail("wave member lacks an unstarted recorded decision")
			}
			if member.Row.Status == "running" && member.Call == nil && !capturedWavePlanMember(current, member) {
				return fail("running wave member lacks captured call authorization")
			}
			if member.Call != nil && (member.Call.Assignment != memberRef || member.Call.Wave != current.WaveRef || member.Call.Step != description.StepRef || member.Call.Request != member.Request) {
				return fail("wave call differs from its captured member request")
			}
			eligible = append(eligible, ref)
			missingRequest = missingRequest || member.Request.BlobRef == ""
		default:
			return fail("wave member has an incompatible current disposition")
		}
	}
	if len(repair) != 0 {
		return waveAction{Kind: waveRepairAttempt, Members: repair}, nil
	}
	if len(eligible) != 0 {
		if position.WaveStatus != "authorized" {
			return fail("settled wave retains unstarted members; replacement wave refused")
		}
		if position.Plan == nil || missingRequest {
			return waveAction{Kind: waveCompletePreparation, Members: eligible}, nil
		}
		if position.Plan.AssignmentWaveRef != position.WaveRef {
			return fail("wave plan differs from its current captured wave")
		}
		return waveAction{Kind: waveDispatchCaptured, Members: eligible}, nil
	}
	if position.WaveStatus == "authorized" || position.Settlement != nil {
		return waveAction{Kind: waveSettle}, nil
	}
	if len(unresolved) != 0 {
		return waveAction{Kind: wavePresentRecovery, Members: unresolved}, nil
	}
	return waveAction{Kind: wavePublishResult}, nil
}

func waveInterruptedMemberClosed(log ReducedRunLog, assignment, wave store.ContentRef) bool {
	found := false
	for _, attempt := range log.Attempts {
		if attempt.Assignment != assignment {
			continue
		}
		if attempt.Wave != wave || attempt.Status != "complete" || attempt.ClosedSequence == 0 || attempt.Outcome != "interrupted" {
			return false
		}
		found = true
	}
	return found
}

func capturedWavePlanMember(position wavePosition, member waveMemberPosition) bool {
	if position.Wave == nil || position.Plan == nil || position.WaveStatus != "authorized" || member.Request.BlobRef == "" || member.Owner.TaskRef == "" || position.Plan.AssignmentWaveRef != position.WaveRef || position.Plan.CallFamilyRef != position.Wave.WaveRef || position.Plan.StageRef != member.Owner.StageRef {
		return false
	}
	matches := 0
	for _, batch := range position.Plan.Batches {
		for _, call := range batch.Calls {
			if call.AssignmentRef == member.Row.AssignmentArtifactRef {
				if call.TaskRef != member.Owner.TaskRef {
					return false
				}
				matches++
			}
		}
	}
	return matches == 1
}
