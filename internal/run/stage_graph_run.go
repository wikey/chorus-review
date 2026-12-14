package run

import (
	"context"
	"errors"

	"github.com/wikey/chorus-review/internal/store"
)

func (s Service) newStageGraph(resolution ConfigurationResolutionV8, capturedGraphIdentity string) (StageGraph, error) {
	constructor := s.StageGraph
	if constructor == nil {
		// The captured graph identity is the sole flow discriminator: a run
		// created under the completion identity gets the completion graph
		// shape, a run without it keeps its earlier captured graph exactly,
		// and an unknown identity is refused rather than guessed.
		switch capturedGraphIdentity {
		case "":
			constructor = builtinRunStageGraphV8
		case RunReviewCompletionGraphIdentityV1:
			constructor = builtinReviewCompletionStageGraphV8
		case RunChosenAnswersGraphIdentityV1:
			constructor = builtinChosenAnswersStageGraphV8
		default:
			return StageGraph{}, errors.New("run graph lacks its supported captured identity")
		}
	}
	graph, err := constructor(resolution)
	if err != nil {
		return StageGraph{}, err
	}
	if err := graph.validateDeclarations(); err != nil {
		return StageGraph{}, err
	}
	return graph, nil
}

func (s Service) runBuiltinStageGraph(ctx context.Context, writer *store.RunWriter, reader *store.Store, dir string, warnings []store.Warning, resolution ConfigurationResolutionV8, capturedGraphIdentity string, cue *waveCueInput) (SingResult, error) {
	graph, err := s.newStageGraph(resolution, capturedGraphIdentity)
	if err != nil {
		return SingResult{}, err
	}
	run := waveRun{ctx: ctx, service: s, writer: writer, reader: reader, runDir: dir, warnings: warnings, effects: ordinaryWaveEffects{}, operatorEffects: ordinaryOperatorEffects{}, terminalEffects: ordinaryTerminalEffects{}, cue: cue, graph: &graph}
	outcome, err := runStageEngine(run, OperationDescription{})
	if err != nil {
		return resumeScopedRecovery(run, err, nativeQuestionsRepairScope{})
	}
	producer, err := runLogProducerFor(writer, reader, dir)
	if err != nil {
		return SingResult{}, err
	}
	return resultForStageOutcome(reader, dir, warnings, outcome, producer.state)
}

func resultForStageOutcome(reader *store.Store, dir string, warnings []store.Warning, outcome StageOutcome, admitted ...ReducedRunLog) (SingResult, error) {
	if outcome.FailureCode != "" {
		if outcome.FailureCode == "operator_response_rejected" && outcome.State.PendingInteraction != nil {
			for _, step := range outcome.State.Steps {
				if step.Status == "awaiting_input" && (step.StepRef == "options_generate" || step.StepRef == "options_evaluate") {
					return SingResult{}, errors.New("Options operator supply failed captured response or selected semantic admission")
				}
			}
		}
		result := FailedCommandResult("cue", outcome.FailureCode)
		result.FailureDiagnostic = outcome.FailureDiagnostic
		return result, nil
	}
	command := outcome.Command
	if command == "" {
		command = "sing"
	}
	return resultForState(command, reader, dir, outcome.State, warnings, outcome.Interrupted, admitted...)
}
