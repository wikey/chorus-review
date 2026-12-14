package run

// stateFromReducedRunLogV2 projects the pure, admitted v2 log into the
// executor's established State vocabulary. It performs no content reads; the
// opener applies captured-content validation before admitting execution.
// StateFromReducedRunLogV2 projects an already admitted prefix for read-only
// clients; it neither decodes a log again nor reads stored state.
func StateFromReducedRunLogV2(computed ReducedRunLog) State {
	return stateFromReducedRunLogV2(computed)
}

func stateFromReducedRunLogV2(computed ReducedRunLog) State {
	candidate := State{StateSchema: StateSchemaV5, Run: RunState{RunID: computed.RunID, Status: computed.Status, Origin: Origin{Kind: "root"}, Revision: computed.RunRevision, NextInteractionNumber: computed.NextInteractionNumber}, Terminal: computed.Terminal, Configuration: computed.Configuration, ReviewControl: computed.ReviewControl, AssignmentExecution: computed.AssignmentExecution, SourcePackage: computed.SourcePackage, Steps: []StepState{}, NextStepRef: computed.NextStepRef, PendingInteraction: computed.PendingInteraction}
	for _, ref := range computed.StepOrder {
		item := computed.Steps[ref]
		status := item.Status
		switch status {
		case "open":
			status = "running"
		case "closed":
			status = "completed"
		}
		candidate.Steps = append(candidate.Steps, StepState{StepRef: ref, StageRef: item.Stage, Status: status, Inputs: item.Inputs, Attempts: append([]ArtifactRef{}, item.Attempts...), Outputs: append([]ArtifactRef{}, item.Outputs...), Diagnostics: []ArtifactRef{}})
	}
	return candidate
}
