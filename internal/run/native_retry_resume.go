package run

import (
	"errors"
	"slices"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

// resumeScopedRecovery runs typed non-launch effects under native uncertainty.
// Wave dispatch still requires its exact retry or onward authority. A newly
// completed operator segment can only present, not use, onward scope.
func resumeScopedRecovery(run waveRun, original error, questionsRepair nativeQuestionsRepairScope) (SingResult, error) {
	if !errors.Is(original, errCleanupCapacityUnestablished) || run.ctx.Err() != nil || run.graph == nil {
		return SingResult{}, original
	}
	p, err := runLogProducerFor(run.writer, run.reader, run.runDir)
	if err != nil {
		return SingResult{}, err
	}
	if err := p.restoredCleanupErrorFor(run.reader, true); err != nil {
		return SingResult{}, original
	}
	risks, _, err := nativeRetryRiskSnapshot(p.state)
	if err != nil {
		return SingResult{}, err
	}
	if len(risks) == 0 {
		return SingResult{}, original
	}
	segment := nativeNonLaunchSegment(0)
	var repairedOptionsWave store.ContentRef
	var repairedOptionsStep string
	for run.ctx.Err() == nil {
		log := p.state
		if pending := log.PendingInteraction; pending != nil {
			interaction := log.Interactions[pending.InteractionRef]
			if questionsRepair.result.BlobRef != "" && interaction.Open && interaction.Requested != nil && interaction.Requested.Stage == "framing" && interaction.Requested.Step == "framing_questions" && interaction.Presentation == "framing_questions" {
				return resultForState("sing", run.reader, run.runDir, stateFromReducedRunLogV2(log), run.warnings, false, log)
			}
			if interaction.Open && ((interaction.Recovery != nil && interaction.Recovery.RecoverySchema == scopedRecoveryInteractionSchema) || interaction.Onward != nil) {
				refreshed, err := invalidateChangedScopedRecovery(run, p, pending.InteractionRef, interaction, run.service.now()())
				if err != nil {
					return SingResult{}, err
				}
				if refreshed {
					continue
				}
				return resultForState("sing", run.reader, run.runDir, stateFromReducedRunLogV2(log), run.warnings, false, log)
			}
			if !interaction.Open || interaction.Requested == nil || nativeRecoveredOperatorCoordinate(interaction.Requested.Stage, interaction.Requested.Step) == 0 {
				return SingResult{}, original
			}
		}
		if questionsRepair.result.BlobRef != "" && log.Steps["framing_questions"].Status == "closed" {
			return resultForState("sing", run.reader, run.runDir, stateFromReducedRunLogV2(log), run.warnings, false, log)
		}
		selected, err := locateGraphOperation(run, log)
		if err != nil {
			return SingResult{}, err
		}
		description := selected.Operation
		optionsRepair := repairedOptionsStep != ""
		if optionsRepair && (description.StepRef != repairedOptionsStep || !nativeOptionsRepairOperation(description) || graphNeedsStart(log, description)) {
			return resultForState("sing", run.reader, run.runDir, stateFromReducedRunLogV2(log), run.warnings, false, log)
		}
		if questionsRepair.wave.BlobRef != "" && (!isNativeQuestionsSharedWave(description) || graphNeedsStart(log, description)) {
			return SingResult{}, original
		}
		operator := nativeRecoveredOperator(description)
		nonLaunchFrontier := segment == nativeFramingSegment && isNativeFramingLaunchFrontier(description) || segment == nativeQuestionsSegment && isNativeQuestionsLaunchFrontier(description)
		if segment != 0 && segment != operator && !isNativeRecoveredOperatorTerminal(description, segment) && !nonLaunchFrontier {
			return SingResult{}, original
		}
		if operator != 0 {
			segment = operator
		}
		operatorBoundary := operator != 0
		if pending := log.PendingInteraction; pending != nil {
			interaction := log.Interactions[pending.InteractionRef]
			if !operatorBoundary || !interaction.Open || interaction.Requested == nil || interaction.Requested.Step != description.StepRef || interaction.Requested.Stage != description.StageRef {
				return SingResult{}, original
			}
		}
		if selected.Outcome != 0 {
			if selected.Outcome == StageTerminal {
				return resultForState("sing", run.reader, run.runDir, stateFromReducedRunLogV2(log), run.warnings, false, log)
			}
			return SingResult{}, original
		}
		if description.Kind == StepKindTerminal {
			position, _, err := locateStagePosition(run, description, log)
			if err != nil {
				return SingResult{}, err
			}
			action, err := selectTerminalAction(description, *position.Terminal)
			if err != nil {
				return SingResult{}, err
			}
			if !action.Return {
				if err := run.writer.SyncReopenedAuthority(); err != nil {
					return SingResult{}, err
				}
				if _, err := (ordinaryTerminalEffects{}).applyTerminalAction(&run, description, *position.Terminal, action); err != nil {
					return SingResult{}, err
				}
			}
			return resultForState(position.Terminal.Intent.Command, run.reader, run.runDir, stateFromReducedRunLogV2(p.state), run.warnings, false, p.state)
		}
		if description.Kind != StepKindWave && !operatorBoundary {
			return SingResult{}, original
		}
		if graphNeedsStart(log, description) {
			if err := p.requireNativeNonLaunchBoundary(run.reader); err != nil {
				return SingResult{}, err
			}
			if err := run.writer.SyncReopenedAuthority(); err != nil {
				return SingResult{}, err
			}
			applied, err := applyStageStart(&run, description)
			if err != nil || !applied || p.state.LastSequence <= log.LastSequence {
				return SingResult{}, errors.Join(errors.New("onward graph start made no recorded progress"), err)
			}
			continue
		}
		position, observed, err := locateStagePosition(run, description, log)
		if err != nil {
			return SingResult{}, err
		}
		// Questions shares the wave's owner. Transfer only over its admitted
		// nonempty successor, with the already published reader presentation.
		if isNativeQuestionsSharedWave(description) && questionsSharedPresentationReady(position.Wave) {
			if questionsRepair.wave.BlobRef != "" && position.Wave.PublishedResult != questionsRepair.result {
				return SingResult{}, original
			}
			selected, err := nextStageAction(description, position, nil)
			if err != nil {
				return SingResult{}, err
			}
			if selected.Wave.Kind == waveReturnOutcome && selected.Wave.Outcome == StageCompleted {
				edge, ok := run.graph.edge(description.ID, "nonempty")
				target, declared := run.graph.operation(edge.To)
				if segment != 0 || !ok || !declared || nativeRecoveredOperator(target) != nativeQuestionsSegment || target.StepRef != description.StepRef || target.StageRef != description.StageRef {
					return SingResult{}, original
				}
				description, operatorBoundary, segment = target, true, nativeQuestionsSegment
				position, observed, err = locateStagePosition(run, description, log)
				if err != nil {
					return SingResult{}, err
				}
			}
		}
		if operatorBoundary {
			if err := p.requireNativeNonLaunchBoundary(run.reader); err != nil {
				return SingResult{}, err
			}
			if observed != 0 || position.Operator == nil {
				return SingResult{}, original
			}
			action, err := selectOperatorAction(description, *position.Operator)
			if err != nil {
				return SingResult{}, err
			}
			if action.Kind == operatorReturnOutcome {
				if action.Outcome != StageAwaitingOperator {
					return SingResult{}, original
				}
				return resultForState("sing", run.reader, run.runDir, stateFromReducedRunLogV2(log), run.warnings, false, log)
			}
			if err := run.writer.SyncReopenedAuthority(); err != nil {
				return SingResult{}, err
			}
			applied, err := (ordinaryOperatorEffects{}).applyOperatorAction(&run, description, *position.Operator, action)
			if err != nil || !applied || p.state.LastSequence <= log.LastSequence {
				return SingResult{}, errors.Join(errors.New("scoped operator made no recorded progress"), err)
			}
			continue
		}
		if observed != 0 || position.Wave == nil {
			return SingResult{}, original
		}
		wave := *position.Wave
		stageAction, err := nextStageAction(description, position, nil)
		if err != nil {
			return SingResult{}, err
		}
		action := stageAction.Wave
		if optionsRepair {
			ref := wave.WaveRef
			if action.Kind == waveSettle && wave.Settlement != nil {
				ref = wave.Settlement.WaveRef
			}
			if ref != repairedOptionsWave {
				return resultForState("sing", run.reader, run.runDir, stateFromReducedRunLogV2(log), run.warnings, false, log)
			}
			switch action.Kind {
			case waveDispatchCaptured:
				// Inspect eligible peers only to present a new decision. This path
				// returns before the graph's dispatch effect, even with a grant.
				if err := offerOptionsRepairOnward(run, p, description, wave, action); err != nil {
					return SingResult{}, errors.Join(original, err)
				}
				return resultForState("sing", run.reader, run.runDir, stateFromReducedRunLogV2(p.state), run.warnings, false, p.state)
			case waveSettle, wavePresentRecovery, wavePublishResult, wavePublishReaderOutput, waveFinishOwner:
			default:
				return resultForState("sing", run.reader, run.runDir, stateFromReducedRunLogV2(log), run.warnings, false, log)
			}
		}
		// A repaired occurrence may publish only its Questions result or
		// scoped recovery. It cannot consume any existing launch grant.
		if questionsRepair.wave.BlobRef != "" {
			if !questionsRepair.permits(wave, action.Kind) {
				return SingResult{}, original
			}
			if action.Kind == wavePublishResult {
				result, _, err := (semanticQuestionRecordedBindingV8{}).deriveWaveResult(run.reader, stateFromReducedRunLogV2(log))
				if err != nil || result.Content != questionsRepair.result {
					return SingResult{}, errors.Join(errors.New("Questions repair would publish a different selected result"), err)
				}
			}
		}
		if nonLaunchFrontier && action.Kind != wavePrepareInitial && action.Kind != waveCompletePreparation && action.Kind != waveDispatchCaptured {
			return SingResult{}, original
		}
		if description.SharedOwner && (action.Kind == waveTransferToOperator || action.Kind == waveReturnOutcome && action.Outcome == StageCompleted) {
			edge, ok := run.graph.edge(description.ID, sharedOwnerGraphOutcome(description))
			completion, declared := run.graph.operation(edge.To)
			if !ok || !declared || !isReviewCompletionPublication(completion) {
				return SingResult{}, original
			}
			completion.Occurrence = description.Occurrence
			follow, observed, err := locateStagePosition(run, completion, log)
			if err != nil || observed != 0 || follow.Wave == nil {
				return SingResult{}, errors.Join(original, err)
			}
			chosen, err := nextStageAction(completion, follow, nil)
			if err != nil || chosen.Wave.Kind != wavePublishCompletion {
				return SingResult{}, errors.Join(original, err)
			}
			description, wave, action = completion, *follow.Wave, chosen.Wave
		}
		switch action.Kind {
		case waveRepairAttempt:
			if optionsRepair || !nativeOptionsRepairOperation(description) || len(action.Members) != 1 {
				return SingResult{}, original
			}
			if err := p.requireNativeNonLaunchBoundary(run.reader); err != nil {
				return SingResult{}, err
			}
			if err := repairNativeOptionsAssignment(run, log, description, wave, action.Members[0]); err != nil {
				return SingResult{}, errors.Join(original, err)
			}
			repairedOptionsWave, repairedOptionsStep = wave.WaveRef, description.StepRef
			continue
		case waveCompleteAcceptedEffects:
			found := false
			for _, item := range log.Interactions {
				found = found || (item.Recovery != nil && item.Recovery.RecoverySchema == scopedRecoveryInteractionSchema && item.Capture != nil && item.Requested != nil && item.Requested.Step == description.StepRef)
			}
			if !found {
				return SingResult{}, original
			}
		case waveDispatchCaptured:
			gate, err := newScopedRetryGate(log, description.StepRef, wave.WaveRef, wave.Plan)
			if err != nil {
				return SingResult{}, err
			}
			if nonLaunchFrontier && gate != nil {
				return SingResult{}, original
			}
			if gate == nil {
				current, err := nativeOnwardScopeForDispatch(run, log, description, wave, action)
				if err != nil {
					return SingResult{}, err
				}
				if current == nil {
					return SingResult{}, original
				}
				onward := newNativeOnwardGate(log, description.StepRef, wave.WaveRef, wave.PlanRef)
				grantMatches := onward != nil && requireOnwardRestoredCleanup(p, run.reader, onward) == nil && onwardScopeContainsRemaining(log.Interactions[onward.interaction].Onward.Scope, *current)
				switch nativeOnwardResumePolicy(nonLaunchFrontier, grantMatches) {
				case nativeOnwardOffer:
					if err := run.writer.SyncReopenedAuthority(); err != nil {
						return SingResult{}, err
					}
					if err := awaitNativeOnwardOverlap(run, p, description, current); err != nil {
						return SingResult{}, err
					}
					continue
				case nativeOnwardRefuse:
					return SingResult{}, original
				case nativeOnwardDispatch:
					// The ordinary scoped-resume path still checks the grant at entry.
				}
			} else {
				accepted := log.Interactions[gate.interaction].ScopedRetry
				remaining := slices.ContainsFunc(accepted.Members, func(member scopedRetryMember) bool { return slices.Contains(action.Members, member.Replacement) })
				blocked := requireRetryRestoredCleanup(p, run.reader, gate)
				if remaining && blocked == nil {
					break
				}
				if e := run.writer.SyncReopenedAuthority(); e != nil {
					return SingResult{}, e
				}
				fresh, e := awaitScopedRetryRefresh(run, p, description, wave)
				if e != nil {
					return SingResult{}, e
				}
				if !fresh {
					return SingResult{}, errors.Join(original, blocked)
				}
				continue
			}
		case waveSettle:
			ref := wave.WaveRef
			if wave.Settlement != nil {
				ref = wave.Settlement.WaveRef
			}
			owned, err := readJSON[AssignmentWaveV1](run.reader, ref)
			if err != nil {
				return SingResult{}, err
			}
			ready, err := nativeLogicalWaveSettlementReady(log, description.StepRef, ref, owned)
			if err != nil {
				return SingResult{}, err
			}
			if !ready {
				return SingResult{}, original
			}
		case wavePrepareInitial, waveCompletePreparation, wavePublishResult, wavePublishReaderOutput, waveFinishOwner, wavePublishCompletion:
			if err := p.requireNativeNonLaunchBoundary(run.reader); err != nil {
				return SingResult{}, err
			}
		case wavePresentRecovery:
			_, digest, err := nativeRetryRiskForWave(log, description.StepRef, wave.WaveRef)
			if err != nil {
				return SingResult{}, err
			}
			if digest == "" || wave.WaveStatus != "complete" {
				return SingResult{}, original
			}
		default:
			return SingResult{}, original
		}
		if err := run.writer.SyncReopenedAuthority(); err != nil {
			return SingResult{}, err
		}
		applied, err := ordinaryWaveEffects{}.applyWaveAction(&run, description, wave, action)
		if err != nil {
			if action.Kind == waveDispatchCaptured && errors.Is(err, errCleanupCapacityUnestablished) && p.state.LastSequence > log.LastSequence {
				_, previous, beforeErr := nativeRetryRiskSnapshot(log)
				_, current, nowErr := nativeRetryRiskSnapshot(p.state)
				if beforeErr == nil && nowErr == nil && current != previous {
					continue
				}
			}
			return SingResult{}, err
		}
		if !applied || p.state.LastSequence <= log.LastSequence {
			return SingResult{}, errors.New("scoped recovery made no recorded progress")
		}
	}
	return SingResult{}, run.ctx.Err()
}

type nativeOnwardResume uint8

const (
	nativeOnwardOffer nativeOnwardResume = iota + 1
	nativeOnwardRefuse
	nativeOnwardDispatch
)

func nativeOnwardResumePolicy(nonLaunchFrontier, grantMatches bool) nativeOnwardResume {
	if !grantMatches {
		return nativeOnwardOffer
	}
	if nonLaunchFrontier {
		// An operator answer cannot consume a separate launch grant.
		return nativeOnwardRefuse
	}
	return nativeOnwardDispatch
}

type nativeNonLaunchSegment uint8

const (
	nativeFramingSegment nativeNonLaunchSegment = iota + 1
	nativeOptionsSegment
	nativeQuestionsSegment
)

// These coordinates are used for non-launch presentation only, not dispatch.
func nativeRecoveredOperatorCoordinate(stage, step string) nativeNonLaunchSegment {
	switch {
	case stage == "framing" && step == "framing_questions":
		return nativeQuestionsSegment
	case stage == "framing" && step == "framing_portfolio", stage == "options" && step == "options_input":
		return nativeFramingSegment
	case stage == "options" && step == "option_choice", stage == "implementation" && step == "implementation_report":
		return nativeOptionsSegment
	default:
		return 0
	}
}

func nativeRecoveredOperator(d OperationDescription) nativeNonLaunchSegment {
	if d.Kind != StepKindOperator || d.SharedOwner {
		return 0
	}
	matches := func(expected OperationDescription) bool {
		return d.ID == expected.ID && d.StageRef == expected.StageRef && d.StepRef == expected.StepRef
	}
	var valid bool
	switch d.Operator.(type) {
	case semanticAnswersRecordedBindingV8:
		valid = matches(semanticAnswersOperationDescription())
	case problemPortfolioRecordedBindingV8:
		valid = matches(problemPortfolioOperationDescription())
	case optionsInputRecordedBindingV8:
		valid = matches(optionsInputOperationDescription())
	case optionChoiceRecordedBindingV8:
		valid = matches(optionChoiceOperationDescription())
	case implementationReportRecordedBindingV8:
		valid = matches(implementationReportOperationDescription())
	}
	if !valid {
		return 0
	}
	return nativeRecoveredOperatorCoordinate(d.StageRef, d.StepRef)
}

func isNativeFramingLaunchFrontier(d OperationDescription) bool {
	wave, ok := d.Wave.(optionsRecordedBindingV8)
	expected := optionsGenerationOperationDescription()
	return ok && wave.stepRef == expected.StepRef && d.Kind == StepKindWave && !d.SharedOwner && d.ID == expected.ID && d.StageRef == expected.StageRef && d.StepRef == expected.StepRef
}

func questionsSharedPresentationReady(w *wavePosition) bool {
	return w != nil && w.Owner != nil && w.Owner.Status == "running" && !w.FinalOwningOperation && w.PublishedResult.BlobRef != "" && w.MissingReaderOutput == ""
}

func isNativeQuestionsSharedWave(d OperationDescription) bool {
	_, ok := d.Wave.(semanticQuestionRecordedBindingV8)
	expected := semanticQuestionOperationDescription()
	return ok && d.Kind == StepKindWave && d.SharedOwner && d.ID == expected.ID && d.StageRef == expected.StageRef && d.StepRef == expected.StepRef
}

func isNativeQuestionsLaunchFrontier(d OperationDescription) bool {
	_, ok := d.Wave.(counselRecordedBindingV8)
	expected := counselOperationDescription()
	return ok && d.Kind == StepKindWave && !d.SharedOwner && d.ID == expected.ID && d.StageRef == expected.StageRef && d.StepRef == expected.StepRef
}

func isNativeRecoveredOperatorTerminal(d OperationDescription, segment nativeNonLaunchSegment) bool {
	if d.Kind != StepKindTerminal || segment == 0 || segment != nativeRecoveredOperatorCoordinate(d.StageRef, d.StepRef) {
		return false
	}
	binding, ok := d.Terminal.(builtinTerminalBindingV8)
	if !ok || binding.Endpoint != d.ID || binding.StageRef != d.StageRef || binding.StepRef != d.StepRef {
		return false
	}
	switch d.StepRef {
	case "framing_questions":
		return d.ID == "questions-answer-stop"
	case "framing_portfolio":
		return d.ID == "problem-authoring-stop" || d.ID == "problem-no-build" || d.ID == "framing-only-completion"
	case "options_input":
		return d.ID == "options-input-stop" || d.ID == "options-input-no-build"
	case "option_choice":
		return d.ID == "option-choice-stop"
	case "implementation_report":
		return d.ID == "implementation-report-terminal"
	default:
		return false
	}
}

func (s Service) resumeScopedRecoveryAfterOpen(run waveRun, state State, graphIdentity string, original error) (SingResult, error) {
	if state.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 || !errors.Is(original, errCleanupCapacityUnestablished) {
		return SingResult{}, original
	}
	p, err := runLogProducerFor(run.writer, run.reader, run.runDir)
	if err != nil {
		return SingResult{}, err
	}
	risks, _, err := nativeRetryRiskSnapshot(p.state)
	if err != nil {
		return SingResult{}, err
	}
	if len(risks) == 0 || p.restoredCleanupErrorFor(run.reader, true) != nil {
		return SingResult{}, original
	}
	resolution, err := readJSON[ConfigurationResolutionV8](run.reader, state.Configuration.Resolution.Content)
	if err != nil {
		return SingResult{}, err
	}
	graph, err := s.newStageGraph(resolution, graphIdentity)
	if err != nil {
		return SingResult{}, err
	}
	if err := closeReopenedNativeRetryEntries(p, run.writer, run.reader, run.runDir, s.now()()); err != nil {
		return SingResult{}, err
	}
	run.graph = &graph
	return resumeScopedRecovery(run, original, nativeQuestionsRepairScope{})
}

// A source-owned interrupted entry is closed semantically only. It keeps its
// exact attempt sequence and possible-start obligation for every later gate.
func closeReopenedNativeRetryEntries(p *runLogProducer, writer *store.RunWriter, reader *store.Store, dir string, at time.Time) error {
	if p.state.PendingAttemptArtifact != "" || p.state.PendingInteraction != nil || p.state.Status != "running" {
		return nil
	}
	if err := writer.SyncReopenedAuthority(); err != nil {
		return err
	}
	for _, pending := range p.restoredCleanup {
		if !pending.native {
			continue
		}
		a := p.state.Attempts[pending.attempt]
		if a.Status != "running" {
			continue
		}
		step := p.state.Steps[a.Step]
		if a.native == nil || a.start == nil || a.start.Sequence != pending.sequence || a.Assignment != pending.assignment || a.Wave != pending.wave || step.Status != "open" {
			return errors.New("interruption lacks its current native entry and owning step")
		}
		if err := appendAdmittedRunLogV2(writer, reader, dir, at, "process_interrupted", &step.Stage, &a.Step, []store.ContentRef{}, map[string]string{"step": a.Step, "attempt_id": pending.attempt, "artifact_capture": "none"}); err != nil {
			return err
		}
	}
	return nil
}
