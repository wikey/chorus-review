package run

import (
	"errors"
	"fmt"
)

func runStageEngine(run waveRun, description OperationDescription) (StageOutcome, error) {
	if run.reader == nil || run.writer == nil || run.ctx == nil {
		return StageOutcome{Kind: StageRefused}, errors.New("stage engine lacks its ordinary construction")
	}
	if run.graph != nil {
		if err := run.graph.validateDeclarations(); err != nil {
			return StageOutcome{Kind: StageRefused}, err
		}
	} else if description.Kind == StepKindWave && (description.Wave == nil || run.effects == nil) || description.Kind == StepKindOperator && (description.Operator == nil || run.operatorEffects == nil) || description.Kind == StepKindTerminal && (description.Terminal == nil || run.terminalEffects == nil) || description.Kind != StepKindWave && description.Kind != StepKindOperator && description.Kind != StepKindTerminal {
		return StageOutcome{Kind: StageRefused}, errors.New("stage engine lacks its described kind construction")
	}
	for {
		producer, err := runLogProducerFor(run.writer, run.reader, run.runDir)
		if err != nil {
			return StageOutcome{Kind: StageRefused}, err
		}
		state := stateFromReducedRunLogV2(producer.state)
		selected := stageGraphPosition{Operation: description}
		if run.graph != nil {
			selected, err = locateGraphOperation(run, producer.state)
			if err != nil {
				return StageOutcome{Kind: StageRefused, State: state}, err
			}
			if selected.Outcome != 0 {
				return StageOutcome{Kind: selected.Outcome, State: state}, nil
			}
			description = selected.Operation
		}
		if run.graph != nil && graphNeedsStart(producer.state, description) {
			next, err := nextGraphAction(*run.graph, producer.state, selected, stagePosition{}, nil, nil, run.cue)
			if err != nil || !next.Start {
				return StageOutcome{Kind: StageRefused, State: state}, errors.Join(errors.New("graph lost its selected start"), err)
			}
			if run.ctx.Err() != nil {
				return StageOutcome{Kind: StageInterrupted, State: state, Interrupted: true}, nil
			}
			sequence := producer.state.LastSequence
			start := run.startEffects
			if start == nil {
				start = ordinaryStageStart{}
			}
			applied, err := start.applyStageStart(&run, description)
			if err != nil {
				return StageOutcome{Kind: StageRefused, State: state}, err
			}
			if !applied {
				return StageOutcome{Kind: StageRefused, State: state}, fmt.Errorf("graph start of step %s (operation %s) made no applied progress", description.StepRef, description.ID)
			}
			if producer.state.LastSequence == sequence {
				return StageOutcome{Kind: StageRefused, State: state}, errors.New("graph start made no recorded progress")
			}
			continue
		}
		position, observed, err := locateStagePosition(run, description, producer.state)
		if err != nil {
			return StageOutcome{Kind: StageRefused, State: state}, err
		}
		if observed != 0 {
			return StageOutcome{Kind: observed, State: state}, nil
		}
		var action stageAction
		if run.graph != nil {
			var follow, followDecision *stagePosition
			if position.Wave != nil && description.SharedOwner && (position.Wave.ReadyForOperator || position.Wave.PublishedResult.BlobRef != "" && position.Wave.MissingReaderOutput == "" && !position.Wave.FinalOwningOperation && position.Wave.Owner.Status != "completed") {
				if edge, exists := run.graph.edge(description.ID, sharedOwnerGraphOutcome(description)); exists {
					if target, declared := run.graph.operation(edge.To); declared {
						target.Occurrence = description.Occurrence
						located, _, err := locateStagePosition(run, target, producer.state)
						if err != nil {
							return StageOutcome{Kind: StageRefused, State: state}, err
						}
						follow = &located
						// When the settled wave's shared-owner successor is the
						// completion publication node, an unresolved composition
						// routes to the retained decision surface: locate that
						// surface's position up front with the settled occurrence.
						if target.Kind == StepKindWave && isReviewCompletionPublication(target) {
							followDecision, err = locateReviewCompletionDecision(run, *run.graph, target, description.Occurrence, producer.state)
							if err != nil {
								return StageOutcome{Kind: StageRefused, State: state}, err
							}
						}
					}
				}
			}
			if position.Wave != nil && description.Kind == StepKindWave && isReviewCompletionPublication(description) {
				// The walk-selected completion node may route an unresolved
				// composition to the decision surface with its carried occurrence.
				var err error
				followDecision, err = locateReviewCompletionDecision(run, *run.graph, description, description.Occurrence, producer.state)
				if err != nil {
					return StageOutcome{Kind: StageRefused, State: state}, err
				}
			}
			next, err := nextGraphAction(*run.graph, producer.state, selected, position, follow, followDecision, run.cue)
			if err != nil {
				return StageOutcome{Kind: StageRefused, State: state}, err
			}
			if next.SharedCompletion {
				if err := requireRestoredCleanup(run.writer, run.reader, run.runDir); err != nil {
					return StageOutcome{Kind: StageRefused, State: state}, err
				}
			}
			description, position, action = next.Description, next.Position, next.Action
		} else {
			action, err = nextStageAction(description, position, run.cue)
			if err != nil {
				return StageOutcome{Kind: StageRefused, State: state}, err
			}
		}
		if description.Kind == StepKindTerminal {
			if action.Terminal.Return {
				return StageOutcome{Kind: StageTerminal, State: state, Command: position.Terminal.Intent.Command}, nil
			}
		} else if description.Kind == StepKindOperator {
			if action.Operator.Kind == operatorReturnOutcome {
				return StageOutcome{Kind: action.Operator.Outcome, State: state}, nil
			}
			if run.ctx.Err() != nil && position.Operator.Interaction.Answer == nil {
				return StageOutcome{Kind: StageInterrupted, State: state, Interrupted: true}, nil
			}
		} else {
			if action.Wave.Kind == waveReturnOutcome {
				if action.Wave.Outcome == StageCompleted && description.SharedOwner && position.Wave.Owner.Status != "completed" {
					if err := requireRestoredCleanup(run.writer, run.reader, run.runDir); err != nil {
						return StageOutcome{Kind: StageRefused, State: state}, err
					}
				}
				return StageOutcome{Kind: action.Wave.Outcome, State: state}, nil
			}
			if run.ctx.Err() != nil && action.Wave.Kind != waveCompleteAcceptedEffects && action.Wave.Kind != wavePrepareRecoveryAnswer {
				return StageOutcome{Kind: StageInterrupted, State: state, Interrupted: true}, nil
			}
		}
		sequence := producer.state.LastSequence
		var applied bool
		switch description.Kind {
		case StepKindWave:
			if run.effects == nil {
				return StageOutcome{Kind: StageRefused, State: state}, errors.New("graph Wave lacks its ordinary effect receiver")
			}
			applied, err = run.effects.applyWaveAction(&run, description, *position.Wave, action.Wave)
		case StepKindOperator:
			if run.operatorEffects == nil {
				return StageOutcome{Kind: StageRefused, State: state}, errors.New("graph Operator lacks its ordinary effect receiver")
			}
			applied, err = run.operatorEffects.applyOperatorAction(&run, description, *position.Operator, action.Operator)
		case StepKindTerminal:
			if run.terminalEffects == nil {
				return StageOutcome{Kind: StageRefused, State: state}, errors.New("graph Terminal lacks its ordinary effect receiver")
			}
			applied, err = run.terminalEffects.applyTerminalAction(&run, description, *position.Terminal, action.Terminal)
		}
		if err != nil {
			var rejected *waveAnswerRejected
			if description.Kind == StepKindWave && action.Wave.Kind == wavePrepareRecoveryAnswer && errors.As(err, &rejected) {
				return StageOutcome{Kind: StageRefused, State: state, FailureCode: "operator_response_rejected", FailureDiagnostic: rejected.diagnostic}, nil
			}
			return StageOutcome{Kind: StageRefused, State: state}, err
		}
		if !applied {
			if description.Kind == StepKindWave {
				if _, restricted := run.effects.(acceptedWaveEffectsOnly); run.graph == nil && restricted {
					// The composed restricted engine finishes permitted admitted
					// effects and then declines fresh work: internal progress, zero
					// dispatch, no successor construction.
					return StageOutcome{Kind: StageProgress, State: state}, nil
				}
			}
			return StageOutcome{Kind: StageRefused, State: state}, fmt.Errorf("selected stage effect for step %s (operation %s) made no applied progress", description.StepRef, description.ID)
		}
		if description.Kind == StepKindWave && action.Wave.Kind == wavePrepareRecoveryAnswer {
			run.cue = nil
		}
		if producer.state.LastSequence == sequence {
			if run.ctx.Err() != nil {
				return StageOutcome{Kind: StageInterrupted, State: stateFromReducedRunLogV2(producer.state), Interrupted: true}, nil
			}
			return StageOutcome{Kind: StageRefused, State: state}, errors.New("stage effect made no recorded progress")
		}
		if description.Kind == StepKindTerminal {
			return StageOutcome{Kind: StageTerminal, State: stateFromReducedRunLogV2(producer.state), Command: position.Terminal.Intent.Command}, nil
		}
	}
}

// locateReviewCompletionDecision locates the retained decision surface's
// position for a completion node's unresolved routing. The completion node's
// occurrence is the coordinate the routing presents or awaits.
func locateReviewCompletionDecision(run waveRun, graph StageGraph, completion OperationDescription, occurrence stageGraphOccurrence, log ReducedRunLog) (*stagePosition, error) {
	edge, exists := graph.edge(completion.ID, "unresolved")
	if !exists {
		return nil, errors.New("Review completion lacks its unresolved decision edge")
	}
	decision, declared := graph.operation(edge.To)
	if !declared || decision.Kind != StepKindOperator {
		return nil, errors.New("Review completion lacks its decision surface operation")
	}
	decision.Occurrence = occurrence
	located, _, err := locateStagePosition(run, decision, log)
	if err != nil {
		return nil, err
	}
	return &located, nil
}
