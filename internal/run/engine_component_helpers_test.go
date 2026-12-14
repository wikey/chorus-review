package run

import (
	"context"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// Synthetic projection units select one actual production component. There is
// no test progression loop, successor policy, admission or scheduler here.
// Public native graph tests separately own whole-command behavior and custody.
func runStageComponent051(t *testing.T, service Service, ctx context.Context, writer *store.RunWriter, reader *store.Store, dir string, warnings []store.Warning, _ State, resolution ConfigurationResolutionV8, description OperationDescription) (SingResult, error) {
	t.Helper()
	description.Configuration = &resolution
	outcome, err := runStageEngine(waveRun{ctx: ctx, service: service, writer: writer, reader: reader, runDir: dir, warnings: warnings, effects: ordinaryWaveEffects{}, operatorEffects: ordinaryOperatorEffects{}, terminalEffects: ordinaryTerminalEffects{}}, description)
	if err != nil {
		return SingResult{}, err
	}
	return resultForStageOutcome(reader, dir, warnings, outcome)
}

func terminalComponent051(endpoint, stage, step string) OperationDescription {
	return OperationDescription{ID: endpoint, StageRef: stage, StepRef: step, Kind: StepKindTerminal, Terminal: builtinTerminalBindingV8{Endpoint: endpoint, StageRef: stage, StepRef: step}}
}

func choiceComponent051(cross bool) OperationDescription {
	description := optionChoiceOperationDescription()
	description.Operator = optionChoiceRecordedBindingV8{CrossScored: cross}
	return description
}

// The test explicitly selects this start effect. Its actual production
// selector and receiver preserve the recorded prefix before any missing link.
func applyStartComponent051(t *testing.T, service Service, writer *store.RunWriter, reader *store.Store, dir string, description OperationDescription) {
	t.Helper()
	producer, err := runLogProducerFor(writer, reader, dir)
	if err != nil {
		t.Fatal(err)
	}
	description.StartInputs = builtinStageInputsV8{StepRef: description.StepRef}
	if graphNeedsStart(producer.state, description) {
		run := waveRun{ctx: context.Background(), service: service, writer: writer, reader: reader, runDir: dir}
		if _, err := applyStageStart(&run, description); err != nil {
			t.Fatal(err)
		}
	}
}
