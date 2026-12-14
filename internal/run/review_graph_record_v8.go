package run

import "errors"

type reviewCallsGraphRecordV8 struct{}
type reviewDecisionGraphRecordV8 struct{}

func (reviewCallsGraphRecordV8) locateGraphRecord(log ReducedRunLog, occurrence stageGraphOccurrence) (stageGraphRecord, error) {
	id := ""
	var requested *recordedInteractionRequest
	for currentID, interaction := range log.Interactions {
		candidate := interaction.Requested
		if interaction.Presentation != "review-control" || candidate == nil || candidate.Sequence <= occurrence.Sequence {
			continue
		}
		if candidate.Stage != "review" || candidate.Step != "review" || len(candidate.Refs) != 3 || candidate.Sequence < 1 {
			return stageGraphRecord{}, errors.New("Review occurrence lacks its actual requested owner and operands")
		}
		if requested == nil || candidate.Sequence < requested.Sequence {
			id, requested = currentID, candidate
		} else if candidate.Sequence == requested.Sequence {
			return stageGraphRecord{}, errors.New("Review occurrences share a requested coordinate")
		}
	}
	if requested == nil {
		return stageGraphRecord{}, nil
	}
	return stageGraphRecord{Outcome: "decision_ready", Completed: true, Next: stageGraphOccurrence{Sequence: requested.Sequence, InteractionID: id, Operand: requested.Refs[1]}}, nil
}

func (reviewDecisionGraphRecordV8) locateGraphRecord(log ReducedRunLog, occurrence stageGraphOccurrence) (stageGraphRecord, error) {
	interaction, exists := log.Interactions[occurrence.InteractionID]
	requested := interaction.Requested
	if !exists || requested == nil || requested.Stage != "review" || requested.Step != "review" || requested.Sequence != occurrence.Sequence || len(requested.Refs) != 3 || requested.Refs[1] != occurrence.Operand {
		return stageGraphRecord{}, errors.New("Review decision differs from its actual requested occurrence")
	}
	if interaction.Open {
		return stageGraphRecord{}, nil
	}
	if interaction.Answer == nil || interaction.AnsweredSequence <= requested.Sequence || len(interaction.Actions) != 1 {
		return stageGraphRecord{}, errors.New("Review decision lacks its actual later admitted answer")
	}
	action, ok := interaction.Actions[0].(string)
	if !ok {
		return stageGraphRecord{}, errors.New("Review decision lacks one admitted action")
	}
	next := stageGraphOccurrence{Sequence: interaction.AnsweredSequence, InteractionID: occurrence.InteractionID, Operand: *interaction.Answer}
	switch action {
	case "adjust_roles":
		return stageGraphRecord{Outcome: action, Completed: true, Next: next}, nil
	case "approve_review", "stop":
		owner, exists := log.Steps["review"]
		want := "completed"
		if action == "stop" {
			want = "stopped"
		}
		if !exists || owner.Stage != "review" {
			return stageGraphRecord{}, errors.New("Review decision lost its actual persisted owner")
		}
		if owner.Status != "closed" {
			return stageGraphRecord{}, nil
		}
		if owner.Outcome != want || owner.Result == nil {
			return stageGraphRecord{}, errors.New("Review decision closure differs from its admitted choice")
		}
		published := false
		for _, output := range owner.Outputs {
			published = published || output.Content == *owner.Result
		}
		if !published {
			return stageGraphRecord{}, errors.New("Review decision closure lacks its actual published result")
		}
		return stageGraphRecord{Outcome: action, Completed: true, Next: next}, nil
	default:
		return stageGraphRecord{}, errors.New("Review decision has an unsupported admitted action")
	}
}
