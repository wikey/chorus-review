package run

import "fmt"

// AdvanceDispatchLine is the typed "new dispatch" projection of one
// automatic advance, derived from the successor assignment alone (spec 031
// FR-014). The report's §3 sub-line and focus-owned human packets (issue
// #13) both render from this projection, never from prose or adjacency.
type AdvanceDispatchLine struct {
	Role                     string
	TargetRef                string
	Cause                    string
	Trigger                  string
	FromPosition             int
	ToPosition               int
	UnitsConsumed            int
	UnitsRemaining           int
	PredecessorAssignmentRef string
}

// advanceFailureLine is the typed "model failure" projection of the failed
// attempt, keyed on the wire pre_inference_failure field (the canonical
// trigger source; the observation error_code is evidence only). AttemptRef
// names the source attempt artifact so the failure event can always be
// traced to its evidence.
type advanceFailureLine struct {
	Role          string
	TargetRef     string
	ChainPosition int
	Trigger       string
	AttemptRef    string
}

// ProjectAdvanceDispatch derives the new-dispatch line from a successor
// assignment. ok is false for ordinary dispatches.
func ProjectAdvanceDispatch(assignment AssignmentV1) (AdvanceDispatchLine, bool) {
	if assignment.AdvanceCause == "" {
		return AdvanceDispatchLine{}, false
	}
	line := AdvanceDispatchLine{
		Role:           assignment.RoleID,
		Cause:          assignment.AdvanceCause,
		Trigger:        assignment.AdvanceTrigger,
		UnitsConsumed:  assignment.FallbackUnitsConsumed,
		UnitsRemaining: assignment.FallbackUnitsRemaining,
	}
	if assignment.AdvanceFromPosition != nil {
		line.FromPosition = *assignment.AdvanceFromPosition
	}
	if assignment.AdvanceToPosition != nil {
		line.ToPosition = *assignment.AdvanceToPosition
		if line.ToPosition < len(assignment.AutomaticTargetRefs) {
			line.TargetRef = assignment.AutomaticTargetRefs[line.ToPosition]
		}
	}
	if assignment.PredecessorAssignmentRef != nil {
		line.PredecessorAssignmentRef = *assignment.PredecessorAssignmentRef
	}
	return line, true
}

func projectAdvanceFailure(attempt reviewAttemptWire) (advanceFailureLine, bool) {
	if attempt.PreInferenceFailure == "" {
		return advanceFailureLine{}, false
	}
	return advanceFailureLine{Role: attempt.Role, TargetRef: attempt.TargetRef, ChainPosition: attempt.TargetPosition, Trigger: attempt.PreInferenceFailure, AttemptRef: attempt.AttemptRef}, true
}

// FormatAdvanceDispatch renders the dispatch line's report text.
func FormatAdvanceDispatch(line AdvanceDispatchLine) string {
	return fmt.Sprintf("Auto-advance: pre_inference_failure `%q`; chain %d→%d; fallback units `%q` of `%q` consumed; predecessor `%q`",
		line.Trigger, line.FromPosition, line.ToPosition,
		fmt.Sprintf("%d", line.UnitsConsumed), fmt.Sprintf("%d", line.UnitsConsumed+line.UnitsRemaining),
		line.PredecessorAssignmentRef)
}
