package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/store"
	terminaldomain "github.com/wikey/chorus-review/internal/terminal"
)

type stageTerminalIntent struct {
	Failed                              bool
	Command, StageRef, StepRef, Outcome string
	Response                            terminaldomain.TerminalResponse
	EventRefs                           []store.ContentRef
	EventFacts                          map[string]any
}

type terminalRecordedBinding interface {
	locateTerminal(*store.Store, State, ReducedRunLog) (terminalPosition, error)
}

type terminalEffectReceiver interface {
	applyTerminalAction(*waveRun, OperationDescription, terminalPosition, terminalAction) (bool, error)
}

type terminalPosition struct {
	Owner     *ReducedLogStep
	RunStatus string
	Pending   bool
	Terminal  *ArtifactRef
	Intent    stageTerminalIntent
}

type terminalAction struct {
	Return bool
}

type preparedTerminalBinding struct {
	Intent stageTerminalIntent
}

func (binding preparedTerminalBinding) locateTerminal(reader *store.Store, state State, log ReducedRunLog) (terminalPosition, error) {
	position := terminalPosition{RunStatus: log.Status, Pending: log.PendingInteraction != nil, Terminal: state.Terminal, Intent: binding.Intent}
	if owner, exists := log.Steps[binding.Intent.StepRef]; exists {
		position.Owner = &owner
	}
	return position, nil
}

func selectTerminalAction(description OperationDescription, position terminalPosition) (terminalAction, error) {
	if description.Kind != StepKindTerminal || description.Terminal == nil || description.ID == "" || description.StageRef != position.Intent.StageRef || description.StepRef != position.Intent.StepRef {
		return terminalAction{}, errors.New("Terminal lacks its current described intent")
	}
	if position.RunStatus == "terminal" {
		if position.Terminal == nil {
			return terminalAction{}, errors.New("terminal run lacks its recorded terminal result")
		}
		return terminalAction{Return: true}, nil
	}
	if position.RunStatus == "failed" && position.Intent.Failed {
		return terminalAction{Return: true}, nil
	}
	owner := position.Owner
	if position.RunStatus != "running" || position.Pending || owner == nil || owner.Stage != description.StageRef || owner.Status != "closed" || owner.Result == nil {
		return terminalAction{}, errors.New("Terminal lacks its actual closed owner")
	}
	published, bound := false, false
	for _, output := range owner.Outputs {
		published = published || output.Content == *owner.Result
	}
	for _, ref := range position.Intent.EventRefs {
		bound = bound || ref == *owner.Result
	}
	if !published || !bound || position.Intent.Command == "" || !position.Intent.Failed && position.Intent.Response.TerminalResponseSchema != terminaldomain.TerminalResponseSchema {
		return terminalAction{}, errors.New("Terminal intent lacks its actual published owner result")
	}
	return terminalAction{}, nil
}

type ordinaryTerminalEffects struct{}

func (ordinaryTerminalEffects) applyTerminalAction(run *waveRun, description OperationDescription, position terminalPosition, action terminalAction) (bool, error) {
	if action.Return {
		return false, nil
	}
	producer, err := runLogProducerFor(run.writer, run.reader, run.runDir)
	if err != nil {
		return false, err
	}
	current, err := description.Terminal.locateTerminal(run.reader, stateFromReducedRunLogV2(producer.state), producer.state)
	if err != nil {
		return false, err
	}
	selected, err := selectTerminalAction(description, current)
	if err != nil || selected != action {
		return false, errors.Join(errors.New("Terminal intent no longer matches its current owner"), err)
	}
	if err := producer.requireNativeNonLaunchBoundary(run.reader); err != nil {
		return false, err
	}
	_, err = run.service.applyStageTerminalIntent(run.writer, run.reader, run.runDir, run.warnings, stateFromReducedRunLogV2(producer.state), current.Intent)
	return true, err
}

func (s Service) applyStageTerminalIntent(writer *store.RunWriter, reader *store.Store, runDir string, warnings []store.Warning, state State, intent stageTerminalIntent) (SingResult, error) {
	if intent.Failed {
		if state.Terminal != nil {
			return SingResult{}, errors.New("failed Terminal has a contradictory structured terminal result")
		}
		state.Run.Status = "failed"
		state.Run.Revision++
		at := s.now()()
		if err := publish(writer, state, at, store.Event{Kind: "run_terminal", StageRef: stringPtr(intent.StageRef), StepRef: stringPtr(intent.StepRef), Outcome: stringPtr("failed"), Refs: intent.EventRefs, Facts: map[string]any{"revision": state.Run.Revision}}); err != nil {
			return SingResult{}, err
		}
		if err := appendAdmittedRunLogV2(writer, reader, runDir, at, "run_terminal", stringPtr(intent.StageRef), stringPtr(intent.StepRef), []store.ContentRef{}, map[string]string{"disposition": "failed", "run_status": "failed"}); err != nil {
			return SingResult{}, err
		}
		return successfulResult(intent.Command, runDir, "failed", nil, false, warnings), nil
	}
	ref, err := putJSON(reader, intent.Response)
	if err != nil {
		return SingResult{}, err
	}
	state.Terminal = &ArtifactRef{ArtifactType: terminaldomain.TerminalResponseSchema, Content: ref}
	state.Run.Status = "terminal"
	state.Run.Revision++
	facts := make(map[string]any, len(intent.EventFacts)+1)
	for key, value := range intent.EventFacts {
		facts[key] = value
	}
	facts["revision"] = state.Run.Revision
	refs := append([]store.ContentRef{ref}, intent.EventRefs...)
	at := s.now()()
	if err = publish(writer, state, at, store.Event{Kind: "run_terminal", StageRef: stringPtr(intent.StageRef), StepRef: stringPtr(intent.StepRef), Outcome: stringPtr(intent.Outcome), Refs: refs, Facts: facts}); err != nil {
		return SingResult{}, err
	}
	if err = appendAdmittedRunLogV2(writer, reader, runDir, at, "run_terminal", stringPtr(intent.StageRef), stringPtr(intent.StepRef), []store.ContentRef{ref}, map[string]any{"disposition": intent.Response.Disposition, "run_status": "terminal", "terminal": *state.Terminal}); err != nil {
		return SingResult{}, err
	}
	return successfulResult(intent.Command, runDir, "terminal", nil, false, warnings), nil
}
