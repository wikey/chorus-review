package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/store"
)

type stageGraphEdge struct {
	From, Outcome, To string
}

type StageGraph struct {
	Entry      string
	Operations []OperationDescription
	Edges      []stageGraphEdge
}

// Occurrences are actual admitted operands, never a persisted execution cursor.
type stageGraphOccurrence struct {
	Sequence      int
	InteractionID string
	Operand       store.ContentRef
}

type stageGraphRecord struct {
	Outcome   string
	Completed bool
	Next      stageGraphOccurrence
}

type graphRecordedBinding interface {
	locateGraphRecord(ReducedRunLog, stageGraphOccurrence) (stageGraphRecord, error)
}

type stageGraphPosition struct {
	Operation OperationDescription
	Outcome   StageOutcomeKind
}

func (graph StageGraph) operation(id string) (OperationDescription, bool) {
	for _, description := range graph.Operations {
		if description.ID == id {
			return description, true
		}
	}
	return OperationDescription{}, false
}

func (graph StageGraph) edge(id, outcome string) (stageGraphEdge, bool) {
	for _, edge := range graph.Edges {
		if edge.From == id && edge.Outcome == outcome {
			return edge, true
		}
	}
	return stageGraphEdge{}, false
}

func (graph StageGraph) validateDeclarations() error {
	ids := map[string]bool{}
	for _, description := range graph.Operations {
		if description.ID == "" || ids[description.ID] || description.StageRef == "" || description.StepRef == "" || description.Kind < StepKindWave || description.Kind > StepKindTerminal {
			return errors.New("graph has an invalid or duplicated logical operation")
		}
		if description.Kind == StepKindWave && description.Wave == nil || description.Kind == StepKindOperator && description.Operator == nil || description.Kind == StepKindTerminal && description.Terminal == nil {
			return errors.New("graph operation lacks its actual kind binding")
		}
		ids[description.ID] = true
	}
	if !ids[graph.Entry] {
		return errors.New("graph lacks its declared entry operation")
	}
	edges := map[string]bool{}
	for _, edge := range graph.Edges {
		key := edge.From + "\x00" + edge.Outcome
		if !ids[edge.From] || !ids[edge.To] || edge.Outcome == "" || edges[key] {
			return errors.New("graph has an invalid or duplicated outcome edge")
		}
		edges[key] = true
	}
	return nil
}

func recordedGraphOperationOutcome(log ReducedRunLog, description OperationDescription) (string, bool, error) {
	if description.Record != nil {
		record, err := description.Record.locateGraphRecord(log, description.Occurrence)
		return record.Outcome, record.Completed, err
	}
	if description.Kind == StepKindTerminal {
		return "", false, nil
	}
	owner, exists := log.Steps[description.StepRef]
	if !exists {
		return "", false, nil
	}
	if owner.Stage != description.StageRef {
		return "", false, errors.New("graph operation differs from its recorded owner")
	}
	if description.ID == semanticQuestionOperationDescription().ID {
		contextPublished := false
		for _, output := range owner.Outputs {
			contextPublished = contextPublished || output.ArtifactType == semanticQuestionPresentationV1
		}
		normal := false
		for _, interaction := range log.Interactions {
			if interaction.Presentation == "framing_questions" {
				normal = true
			}
		}
		if normal {
			if !contextPublished {
				return "", false, errors.New("Questions interaction lacks its required published domain context")
			}
			return "nonempty", true, nil
		}
		if owner.Status == "closed" && owner.Outcome == "completed" {
			if !contextPublished || owner.Result == nil {
				return "", false, errors.New("empty Questions lacks its completed reader publication")
			}
			return "empty", true, nil
		}
		return "", false, nil
	}
	if description.ID == semanticAnswersOperationDescription().ID {
		answered := false
		for _, interaction := range log.Interactions {
			answered = answered || interaction.Presentation == "framing_questions" && interaction.Answer != nil && !interaction.Open
		}
		if !answered {
			return "", false, nil
		}
	}
	if owner.Status != "closed" {
		return "", false, nil
	}
	if owner.Result == nil {
		return "", false, errors.New("closed graph operation lacks its recorded result")
	}
	published := false
	for _, output := range owner.Outputs {
		published = published || output.Content == *owner.Result
	}
	if !published {
		return "", false, errors.New("closed graph operation result lacks its actual output publication")
	}
	return owner.Outcome, true, nil
}

func selectGraphOperation(graph StageGraph, log ReducedRunLog) (stageGraphPosition, error) {
	if err := graph.validateDeclarations(); err != nil {
		return stageGraphPosition{}, err
	}
	if log.Status == "terminal" {
		return stageGraphPosition{Outcome: StageTerminal}, nil
	}
	id := graph.Entry
	occurrence := stageGraphOccurrence{}
	type visit struct {
		ID         string
		Occurrence stageGraphOccurrence
	}
	visited := map[visit]bool{}
	for {
		key := visit{id, occurrence}
		if visited[key] {
			return stageGraphPosition{}, errors.New("graph completion revisits an unchanged logical operation")
		}
		visited[key] = true
		description, found := graph.operation(id)
		if !found {
			return stageGraphPosition{}, errors.New("graph lost its selected operation")
		}
		description.Occurrence = occurrence
		outcome, completed, err := "", false, error(nil)
		nextOccurrence := occurrence
		if description.Record != nil {
			record, readErr := description.Record.locateGraphRecord(log, occurrence)
			outcome, completed, err, nextOccurrence = record.Outcome, record.Completed, readErr, record.Next
		} else {
			outcome, completed, err = recordedGraphOperationOutcome(log, description)
		}
		if err != nil {
			return stageGraphPosition{}, err
		}
		if !completed {
			return stageGraphPosition{Operation: description}, nil
		}
		edge, exists := graph.edge(id, outcome)
		if !exists {
			return stageGraphPosition{}, fmt.Errorf("graph operation %s has no edge for admitted outcome %s", id, outcome)
		}
		id, occurrence = edge.To, nextOccurrence
	}
}

type stageEngineAction struct {
	Description      OperationDescription
	Position         stagePosition
	Action           stageAction
	Start            bool
	SharedCompletion bool
}

func graphNeedsStart(log ReducedRunLog, description OperationDescription) bool {
	if description.StartInputs == nil || description.Kind == StepKindTerminal {
		return false
	}
	owner, exists := log.Steps[description.StepRef]
	return !exists || !owner.Started || len(owner.Inputs) < owner.ExpectedInputs
}

func sharedOwnerGraphOutcome(description OperationDescription) string {
	if description.SharedOutcome != "" {
		return description.SharedOutcome
	}
	return "nonempty"
}

func nextGraphAction(graph StageGraph, log ReducedRunLog, selected stageGraphPosition, position stagePosition, follow, followDecision *stagePosition, cue *waveCueInput) (stageEngineAction, error) {
	description := selected.Operation
	result := stageEngineAction{Description: description, Position: position}
	if graphNeedsStart(log, description) {
		result.Start = true
		return result, nil
	}
	action, err := nextStageAction(description, position, cue)
	if err != nil {
		return result, err
	}
	result.Action = action
	if description.Kind == StepKindWave && isReviewCompletionPublication(description) && action.Wave.Kind == waveRouteToDecision {
		// The walk-selected completion node routes an unresolved composition
		// to the retained decision surface with its own carried occurrence.
		routed, err := reviewCompletionDecisionAction(graph, description, followDecision, description.Occurrence)
		if err != nil {
			return result, err
		}
		return routed, nil
	}
	if description.Kind == StepKindWave && description.SharedOwner && (action.Wave.Kind == waveTransferToOperator || action.Wave.Kind == waveReturnOutcome && action.Wave.Outcome == StageCompleted && position.Wave.Owner.Status != "completed") {
		edge, exists := graph.edge(description.ID, sharedOwnerGraphOutcome(description))
		target, declared := graph.operation(edge.To)
		if !exists || !declared || follow == nil {
			return result, errors.New("shared Wave completion lacks its actual answer Operator edge")
		}
		target.Occurrence = description.Occurrence
		if target.Kind == StepKindWave && isReviewCompletionPublication(target) {
			// Under the completion identity the settled wave's shared-owner
			// successor is the completion publication node: it publishes the
			// factual record from the admitted candidate, or routes an
			// unresolved composition to the retained decision surface with the
			// same settled occurrence.
			completionAction, err := nextStageAction(target, *follow, nil)
			if err != nil {
				return result, err
			}
			switch completionAction.Wave.Kind {
			case wavePublishCompletion:
				return stageEngineAction{Description: target, Position: *follow, Action: completionAction, SharedCompletion: true}, nil
			case waveRouteToDecision:
				routed, err := reviewCompletionDecisionAction(graph, target, followDecision, description.Occurrence)
				if err != nil {
					return result, err
				}
				return routed, nil
			default:
				return result, errors.New("settled Review completion lacks its publication or routing action")
			}
		}
		if target.Kind != StepKindOperator || target.StepRef != description.StepRef {
			return result, errors.New("shared Wave completion lacks its actual answer Operator edge")
		}
		target.Occurrence = description.Occurrence
		action, err = nextStageAction(target, *follow, nil)
		if err != nil {
			return result, err
		}
		result = stageEngineAction{Description: target, Position: *follow, Action: action, SharedCompletion: true}
	}
	return result, nil
}

// reviewCompletionDecisionAction replaces a completion routing action with
// the retained decision surface's own action. The decision position must
// have been located by the engine; this selection reads no log and no blob.
func reviewCompletionDecisionAction(graph StageGraph, completion OperationDescription, followDecision *stagePosition, occurrence stageGraphOccurrence) (stageEngineAction, error) {
	if followDecision == nil {
		return stageEngineAction{}, errors.New("Review completion routing lacks its located decision surface")
	}
	edge, exists := graph.edge(completion.ID, "unresolved")
	if !exists {
		return stageEngineAction{}, errors.New("Review completion lacks its unresolved decision edge")
	}
	decision, declared := graph.operation(edge.To)
	if !declared || decision.Kind != StepKindOperator {
		return stageEngineAction{}, errors.New("Review completion lacks its decision surface operation")
	}
	decision.Occurrence = occurrence
	action, err := nextStageAction(decision, *followDecision, nil)
	if err != nil {
		return stageEngineAction{}, err
	}
	return stageEngineAction{Description: decision, Position: *followDecision, Action: action, SharedCompletion: true}, nil
}

type stagePosition struct {
	Wave     *wavePosition
	Operator *operatorPosition
	Terminal *terminalPosition
}

type stageAction struct {
	Wave     waveAction
	Operator operatorAction
	Terminal terminalAction
}

func nextStageAction(description OperationDescription, position stagePosition, cue *waveCueInput) (stageAction, error) {
	switch description.Kind {
	case StepKindWave:
		if position.Wave == nil || position.Operator != nil || position.Terminal != nil {
			return stageAction{}, errors.New("Wave lacks its exclusive recorded position")
		}
		if binding, ok := description.Wave.(reviewCompletionPublicationBindingV8); ok {
			// The completion publication node owns its own action mapping: its
			// position may precede its step, and no captured plan or wave
			// membership applies to a factual publication.
			action, err := binding.selectCompletionAction(*position.Wave)
			return stageAction{Wave: action}, err
		}
		action, err := selectWaveAction(description, *position.Wave, cue)
		return stageAction{Wave: action}, err
	case StepKindOperator:
		if position.Operator == nil || position.Wave != nil || position.Terminal != nil || cue != nil {
			return stageAction{}, errors.New("Operator lacks its exclusive recorded position")
		}
		action, err := selectOperatorAction(description, *position.Operator)
		return stageAction{Operator: action}, err
	case StepKindTerminal:
		if position.Terminal == nil || position.Wave != nil || position.Operator != nil || cue != nil {
			return stageAction{}, errors.New("Terminal lacks its exclusive recorded position")
		}
		action, err := selectTerminalAction(description, *position.Terminal)
		return stageAction{Terminal: action}, err
	default:
		return stageAction{}, errors.New("stage action lacks its supported lifecycle kind")
	}
}
