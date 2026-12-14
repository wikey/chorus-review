package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
	terminaldomain "github.com/wikey/chorus-review/internal/terminal"
)

type builtinTerminalBindingV8 struct {
	Endpoint, StageRef, StepRef string
}

func (binding builtinTerminalBindingV8) locateTerminal(reader *store.Store, state State, log ReducedRunLog) (terminalPosition, error) {
	intent := stageTerminalIntent{Command: "sing", StageRef: binding.StageRef, StepRef: binding.StepRef, Failed: binding.Endpoint == "review-stop"}
	if intent.Failed {
		intent.Command = "cue"
	}
	position := terminalPosition{RunStatus: log.Status, Pending: log.PendingInteraction != nil, Terminal: state.Terminal, Intent: intent}
	owner, exists := log.Steps[binding.StepRef]
	if log.Status == "terminal" || log.Status == "failed" && intent.Failed {
		return position, nil
	}
	if !exists || owner.Stage != binding.StageRef || owner.Status != "closed" || owner.Result == nil || log.PendingInteraction != nil {
		return position, errors.New("graph Terminal lacks its actual completed domain owner")
	}
	position.Owner = &owner
	ref := *owner.Result
	intent.Outcome = "cancelled"
	intent.EventRefs = []store.ContentRef{ref}
	intent.EventFacts = map[string]any{"forward_outcome_ref": ref}
	response := terminaldomain.TerminalResponse{TerminalResponseSchema: terminaldomain.TerminalResponseSchema, Disposition: "cancelled", AcceptedRiskRefs: []string{}, EvidenceRefs: []terminaldomain.TypedArtifactRef{}}
	evidence := func(kind string, ref store.ContentRef) {
		response.EvidenceRefs = append(response.EvidenceRefs, terminaldomain.TypedArtifactRef{ArtifactType: kind, Content: ref})
	}
	stop := binding.Endpoint == "framing-input-stop" || binding.Endpoint == "questions-answer-stop" || binding.Endpoint == "problem-authoring-stop" || binding.Endpoint == "options-input-stop" || binding.Endpoint == "option-choice-stop"
	if stop && owner.Outcome != "stopped" {
		return position, errors.New("graph Stop Terminal lacks its actual stopped result")
	}
	switch binding.Endpoint {
	case "review-stop":
		if owner.Outcome != "stopped" || state.NextStepRef != nil {
			return position, errors.New("Review Stop lacks its actual stopped closed owner")
		}
		record, err := readJSON[ReviewRecordV2](reader, ref)
		if err != nil {
			return position, err
		}
		if record.Outcome != "stopped" || record.RosterFrozen {
			return position, errors.New("Review Stop lacks its actual stopped record")
		}
	case "review-only-completion":
		if owner.Outcome != "completed" || state.NextStepRef != nil {
			return position, errors.New("Review-only Terminal lacks its actual completed closed owner")
		}
		if binding.StepRef == reviewCompletionStepRef {
			// Under the completion capture identity the terminal seam reads the
			// factual completion record the publication node committed.
			record, err := readJSON[ReviewCompletionRecordV1](reader, ref)
			if err != nil {
				return position, err
			}
			if record.CompletionSchema != ReviewCompletionArtifactV1 || record.ProcessingOutcome != reviewCompletionProcessingOutcome {
				return position, errors.New("Review-only Terminal lacks its completed Review result")
			}
			intent.Outcome = "completed"
			response.Disposition = "completed"
			response.Rationale = "The selected Review completed and its factual result is the final enabled-stage result."
			evidence(ReviewCompletionArtifactV1, ref)
			if err := terminaldomain.ValidateTerminal(response, []string{}, response.EvidenceRefs); err != nil {
				return position, err
			}
			intent.EventFacts = map[string]any{"accepted_risk_refs": []string{}, "review_output_ref": ref}
			break
		}
		record, err := readJSON[ReviewRecordV2](reader, ref)
		if err != nil {
			return position, err
		}
		if record.Outcome != "approved" || !record.RosterFrozen {
			return position, errors.New("Review-only Terminal lacks its approved published record")
		}
		intent.Outcome = "completed"
		response.Disposition = "completed"
		response.Rationale = "The selected Review completed and its approved output is the final enabled-stage result."
		evidence("chorus-review.review-record.v2", ref)
		if err := terminaldomain.ValidateTerminal(response, []string{}, response.EvidenceRefs); err != nil {
			return position, err
		}
		intent.EventFacts = map[string]any{"accepted_risk_refs": []string{}, "review_output_ref": ref}
	case "framing-input-stop":
		if state.NextStepRef != nil {
			return position, errors.New("forward Stop has no closed Framing input")
		}
		outcome, err := readJSON[interactionOutcomeV2](reader, ref)
		if err != nil || outcome.Schema != framingInputFamilyV8.ResultType || outcome.Result != "stopped" || outcome.Action != "stop" || len(outcome.ResultRefs) != 0 {
			return position, errors.Join(errors.New("forward Stop lacks its actual stopped outcome"), err)
		}
		response.Rationale = "The operator stopped the selected Framing input before production."
		evidence(framingInputFamilyV8.ResultType, ref)
		if err := terminaldomain.ValidateTerminal(response, []string{}, response.EvidenceRefs); err != nil {
			return position, err
		}
	case "questions-answer-stop":
		if state.NextStepRef != nil {
			return position, errors.New("Questions Stop lacks its closed step")
		}
		response.Rationale = "The operator stopped after seeing Framing questions."
		evidence(semanticQuestionOutcomeV1, ref)
		intent.EventFacts = nil
	case "problem-authoring-stop":
		intent.Command = "cue"
		response.Rationale = "The operator stopped the Problem portfolio choice before selecting work."
		evidence(problemPortfolioOutcomeV1, ref)
	case "problem-no-build", "framing-only-completion":
		intent.Outcome = "completed"
		response.Disposition = "completed"
		response.Rationale = "Framing is complete. The selected Problem portfolio is the final result because Options is disabled."
		if binding.Endpoint == "problem-no-build" {
			if owner.Outcome != "no_build" {
				return position, errors.New("Problem no-build Terminal lacks its actual no-build result")
			}
			intent.Outcome = "no_build"
			response.Rationale = "The selected Problem portfolio contains no build work. The run is complete."
		} else if owner.Outcome != "completed" {
			return position, errors.New("Framing-only Terminal lacks its actual completed result")
		}
		evidence(framingOutputV2, ref)
		intent.EventFacts = map[string]any{"framing_output_ref": ref, "accepted_risk_refs": []string{}}
	case "options-input-stop":
		intent.Command = "cue"
		response.Rationale = "The operator stopped at the Options input choice before authorizing generation."
		evidence(problemOptionsOutcomeV1, ref)
	case "options-input-no-build":
		if owner.Outcome != "no_build" {
			return position, errors.New("Options no-build Terminal lacks its actual no-build result")
		}
		frameRef, exists := publishedStepOutput(stepByRef(&state, "options_input"), optionsFrameV2)
		if !exists {
			return position, errors.New("Options no-build lacks its empty selected frame")
		}
		frame, err := readJSON[optionsFrameWireV2](reader, frameRef)
		if err != nil {
			return position, err
		}
		if _, err := readJSON[interactionOutcomeV2](reader, ref); err != nil {
			return position, err
		}
		intent.Outcome = "no_build"
		response.Disposition = "completed"
		response.Rationale = "The operator's selected Options input contains zero build Problems; the immutable framing output and empty selected frame close this run before generation."
		evidence(optionsFrameV2, frameRef)
		intent.EventRefs = []store.ContentRef{frameRef, ref}
		intent.EventFacts = map[string]any{"options_frame_ref": frameRef, "framing_output_ref": frame.FramingOutputRef, "accepted_risk_refs": []string{}}
	case "option-choice-stop":
		intent.Command = "cue"
		response.Rationale = "The operator stopped at the Options solution choice after generation."
		evidence(optionChoiceOutcomeV3, ref)
	case "implementation-report-terminal":
		position, err := admittedOperatorPosition(log, "implementation", "implementation_report")
		if err != nil {
			return terminalPosition{}, err
		}
		_, answer, err := readAdmittedImplementationReportV8(reader, position)
		if err != nil {
			return terminalPosition{}, err
		}
		intent.Command = "cue"
		response.Rationale = "The operator stopped before reporting implementation."
		if answer.Action == "report" {
			response.Disposition, response.Rationale = answer.TerminalDisposition, answer.Rationale
			response.AcceptedRiskRefs = append([]string{}, answer.AcceptedRiskRefs...)
			report, exists := publishedOperatorOutput(position, operatorOutputSlot{ArtifactType: deliberate.ImplementationReportV2})
			if !exists {
				return terminalPosition{}, errors.New("report Terminal lacks its actual published report")
			}
			evidence(deliberate.ImplementationReportV2, report)
		}
		intent.Outcome = response.Disposition
		evidence(implementationReportOutcomeV2, ref)
	default:
		return position, errors.New("graph Terminal lacks its domain endpoint")
	}
	intent.Response = response
	position.Intent = intent
	return position, nil
}
