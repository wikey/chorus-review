package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/progress"
	"github.com/wikey/chorus-review/internal/store"
)

// reviewCompletionOperationDescription returns the completion publication
// node. It owns the review_completion step: the node publishes the factual
// completion record from the admitted candidate and closes the step, or it
// routes an unresolved composition to the retained decision surface. It has
// no StartInputs: the publication effect owns its step's whole lifecycle so
// an unresolved composition leaves no started step behind, and its Record is
// the graph-generic step outcome — a closed step with its result and published
// outputs is treated as done.
func reviewCompletionOperationDescription() OperationDescription {
	return OperationDescription{ID: "review-completion", StageRef: "review", StepRef: reviewCompletionStepRef, Kind: StepKindWave, Wave: reviewCompletionPublicationBindingV8{}}
}

func isReviewCompletionPublication(description OperationDescription) bool {
	_, ok := description.Wave.(reviewCompletionPublicationBindingV8)
	return ok
}

// completionPublicationPosition is the completion node's located derivation:
// the admitted candidate material the record references, prepared exactly as
// the retained decision presentation prepares it, plus the record itself. The
// effect publishes what the position prepared; a restart re-derives the same
// content-addressed bytes from the reduced state.
type completionPublicationPosition struct {
	Normalized wavePreparedBlob
	Candidate  wavePreparedBlob
	Record     ReviewCompletionRecordV1
	Progress   progress.Milestone
}

// reviewCompletionPublicationBindingV8 reads the settled calls' admitted
// per-role values and derives the candidate the same way the retained
// decision presentation does, so the completion predicate reuses the recorded
// composition without a new certification layer. It performs no publication of
// its own.
type reviewCompletionPublicationBindingV8 struct{}

func (binding reviewCompletionPublicationBindingV8) locateWave(reader *store.Store, state State, log ReducedRunLog) (wavePosition, error) {
	return binding.locateWaveOccurrence(reader, state, log, stageGraphOccurrence{})
}

func (reviewCompletionPublicationBindingV8) locateWaveOccurrence(reader *store.Store, state State, log ReducedRunLog, occurrence stageGraphOccurrence) (wavePosition, error) {
	position := wavePosition{}
	step := stepByRef(&state, "review")
	if step == nil || step.StageRef != "review" || step.Status != "running" && step.Status != "awaiting_input" {
		return position, errors.New("Review completion lacks its settled Review step")
	}
	// Derive the admitted candidate exactly as the retained presentation
	// does: the same operands, the same role restoration, the same
	// normalization and candidate builders. Unreadable admitted material is
	// a read fault: publication is refused and the run stays under operator
	// authority, distinct from the unresolved-composition routing.
	prepared, sources, err := readReviewProjectionOperandsV8(reader, state)
	if err != nil {
		return position, err
	}
	roles, err := restoreRoleResultsV8(reader, prepared, *step, state.AssignmentExecution.Assignments)
	if err != nil {
		return position, err
	}
	omitted := map[string]bool{}
	var previous *store.ContentRef
	if occurrence.Sequence != 0 {
		// The occurrence is the answered coordinate the re-settled calls
		// carries. The reconstruction is the retained presentation's shared
		// derivation: the admitted adjust cue, the prior candidate's
		// omissions, the admitted omit actions, the stale-selection clearing
		// for admitted re-dispatches, and the uncovered required-role refusal
		// — one derivation, no second candidate semantics.
		var operands admittedReviewAdjustmentV8
		roles, operands, err = admittedReviewAdjustmentOperandsV8(reader, state, log, prepared, roles, occurrence, "completion")
		if err != nil {
			return position, err
		}
		omitted, previous = operands.Omitted, operands.Previous
	}
	normalized := normalizeReviewFromRoles(prepared.Roles, sources, roles)
	if previous != nil {
		normalized = normalizeAdjustedReviewFromRoles(prepared.Roles, sources, roles, omitted)
	}
	normal, err := prepareWaveJSON(normalized)
	if err != nil {
		return position, err
	}
	number := state.Run.NextInteractionNumber
	candidate := buildReviewCandidateV8(prepared, roles, normal.Ref, state.Configuration.Resolution.Content, number)
	if previous != nil {
		candidate = buildAdjustedReviewCandidateV8(prepared, roles, normal.Ref, state.Configuration.Resolution.Content, number, *previous, omitted, "adjusted_wave")
	}
	selected, err := prepareWaveJSON(candidate)
	if err != nil {
		return position, err
	}
	position.CompletionSatisfied = reviewCandidateCompletesReview(candidate)
	record := newReviewCompletionRecordV1(selected.Ref)
	position.Completion = &completionPublicationPosition{
		Normalized: normal, Candidate: selected, Record: record,
		Progress: progress.Milestone{Kind: progress.ReviewComplete, Accepted: candidate.Composition.SelectedCount, Total: len(candidate.RoleBranches), Omitted: candidate.Composition.OmittedCount},
	}
	completionStep := stepByRef(&state, reviewCompletionStepRef)
	if completionStep == nil {
		return position, nil
	}
	if completionStep.StageRef != "review" {
		return position, errors.New("Review completion step differs from its captured stage")
	}
	position.Owner = completionStep
	for _, output := range completionStep.Outputs {
		if output.ArtifactType == ReviewCompletionArtifactV1 {
			if position.PublishedResult.BlobRef != "" {
				return position, errors.New("Review completion step has excess published records")
			}
			position.PublishedResult = output.Content
		}
	}
	return position, nil
}

// selectCompletionAction maps the recorded position to the publication or the
// unresolved routing. It reads no log and no blob, so routing re-derives
// deterministically from what locateWaveOccurrence already admitted.
func (reviewCompletionPublicationBindingV8) selectCompletionAction(position wavePosition) (waveAction, error) {
	if position.Owner == nil {
		if position.CompletionSatisfied {
			return waveAction{Kind: wavePublishCompletion}, nil
		}
		return waveAction{Kind: waveRouteToDecision}, nil
	}
	if position.Owner.Status == "completed" {
		return waveAction{}, errors.New("completed Review publication has no further recorded action")
	}
	if !position.CompletionSatisfied {
		return waveAction{}, errors.New("Review completion contradicts its settled composition")
	}
	// An open publication step resumes its own progress: the effect skips
	// what already committed and finishes the missing successor publications.
	return waveAction{Kind: wavePublishCompletion}, nil
}

// reviewCompletionCallsGraphRecordV8 completes the calls operation for runs
// under the S2 capture identity. A presented review-control interaction still
// completes decision_ready with its presented coordinate exactly as the
// retained graph does, so the retained decision node owns every answer state
// machine: the presented surface awaits there, an admitted adjust_roles answer
// re-enters the calls with its answered occurrence, and an admitted stop closes
// through the retained decision machinery. With no newer presented
// interaction, the completion publication node owns the settled wave's
// disposition: an absent step leaves the calls incomplete so the shared-owner
// follow derives the completion after each settle, an open step hands the walk
// its carried occurrence so an interrupted publication resumes its exact
// derivation, and a closed published step follows the completion successor.
type reviewCompletionCallsGraphRecordV8 struct{}

func (reviewCompletionCallsGraphRecordV8) locateGraphRecord(log ReducedRunLog, occurrence stageGraphOccurrence) (stageGraphRecord, error) {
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
	if requested != nil {
		return stageGraphRecord{Outcome: "decision_ready", Completed: true, Next: stageGraphOccurrence{Sequence: requested.Sequence, InteractionID: id, Operand: requested.Refs[1]}}, nil
	}
	step, exists := log.Steps[reviewCompletionStepRef]
	if !exists {
		return stageGraphRecord{}, nil
	}
	if step.Stage != "review" {
		return stageGraphRecord{}, errors.New("Review completion step differs from its captured stage")
	}
	if step.Status != "closed" {
		// An interrupted publication resumes through the completion node with
		// the occurrence the walk carried, so an adjusted completion re-derives
		// its exact adjusted candidate and a clean completion its clean one.
		return stageGraphRecord{Outcome: "publication_ready", Completed: true, Next: occurrence}, nil
	}
	if step.Outcome != "completed" || step.Result == nil {
		return stageGraphRecord{}, errors.New("closed Review completion differs from its admitted publication")
	}
	published := false
	for _, output := range step.Outputs {
		published = published || output.Content == *step.Result
	}
	if !published {
		return stageGraphRecord{}, errors.New("closed Review completion lacks its actual published result")
	}
	return stageGraphRecord{Outcome: "publication_ready", Completed: true}, nil
}

// builtinReviewCompletionStageGraphV8 wires the completion graph for runs
// created under the S2 capture identity. The retained decision surface keeps
// its decision_ready entry, adjust, and stop edges, and owns every answer
// state machine exactly as before; approve_review has no edge and no action.
// The completion publication node owns the settled wave's disposition through
// the shared-owner follow and the publication_ready record outcome.
func builtinReviewCompletionStageGraphV8(resolution ConfigurationResolutionV8) (StageGraph, error) {
	var graph StageGraph
	var err error
	downstream := resolution.EffectiveProfile.FramingStrategy != ""
	if downstream {
		graph, err = builtinDownstreamStageGraph(resolution)
		if err != nil {
			return graph, err
		}
		for i := range graph.Operations {
			if graph.Operations[i].ID == "framing-input" {
				graph.Operations[i].StartInputs = builtinStageInputsV8{StepRef: "framing_input"}
				graph.Operations[i].PlanBeforeStart = true
			}
		}
	} else if resolution.EffectiveProfile.OptionsMaxParallelCalls != nil {
		return graph, errors.New("run graph lacks captured Framing for enabled Options")
	}
	calls := reviewCallsOperationDescription()
	completion := reviewCompletionOperationDescription()
	decision := reviewDecisionOperationDescription()
	calls.Record = reviewCompletionCallsGraphRecordV8{}
	// The settled wave's shared-owner successor is the completion publication
	// node; the retained decision surface stays reachable through the
	// decision_ready record outcome instead.
	calls.SharedOutcome = "publication_ready"
	calls.Configuration, completion.Configuration, decision.Configuration = &resolution, &resolution, &resolution
	graph.Entry = calls.ID
	graph.Operations = append([]OperationDescription{calls, completion, decision}, graph.Operations...)
	terminal := func(id, stepRef string) string {
		graph.Operations = append(graph.Operations, OperationDescription{ID: id, StageRef: "review", StepRef: stepRef, Kind: StepKindTerminal, Configuration: &resolution, Terminal: builtinTerminalBindingV8{Endpoint: id, StageRef: "review", StepRef: stepRef}})
		return id
	}
	stop := terminal("review-stop", "review")
	completed := "framing-input"
	if !downstream {
		completed = terminal("review-only-completion", reviewCompletionStepRef)
	}
	graph.Edges = append(graph.Edges,
		stageGraphEdge{From: calls.ID, Outcome: "decision_ready", To: decision.ID},
		stageGraphEdge{From: calls.ID, Outcome: "publication_ready", To: completion.ID},
		stageGraphEdge{From: completion.ID, Outcome: "completed", To: completed},
		// The unresolved edge declares the retained decision surface for the
		// completion node's routing replacement; the walk never consumes it as
		// a step outcome.
		stageGraphEdge{From: completion.ID, Outcome: "unresolved", To: decision.ID},
		stageGraphEdge{From: decision.ID, Outcome: "adjust_roles", To: calls.ID},
		stageGraphEdge{From: decision.ID, Outcome: "stop", To: stop},
	)
	return graph, graph.validateDeclarations()
}

func builtinChosenAnswersStageGraphV8(resolution ConfigurationResolutionV8) (StageGraph, error) {
	graph, err := builtinReviewCompletionStageGraphV8(resolution)
	if err != nil || resolution.EffectiveProfile.FramingStrategy == "" {
		return graph, err
	}
	graph.Edges = append(graph.Edges, stageGraphEdge{From: optionsInputOperationDescription().ID, Outcome: "brief_ready", To: implementationReportOperationDescription().ID})
	return graph, graph.validateDeclarations()
}
