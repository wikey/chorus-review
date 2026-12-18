package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/progress"
	"github.com/wikey/chorus-review/internal/store"
)

type operatorRecordedBinding interface {
	locateOperator(*store.Store, State, ReducedRunLog) (operatorPosition, error)
	prepareOperatorOutputs(*store.Store, State, ReducedRunLog, operatorPosition, []operatorOutputSlot) ([]ArtifactRef, []wavePreparedBlob, error)
}

type preparedOperatorPresentation struct {
	Presentation   string
	RequestedRefs  []store.ContentRef
	Outputs        []ArtifactRef
	RecordRevision bool
	InteractionID  string
	Inputs         []ArtifactRef
	Blobs          []wavePreparedBlob
	Brief          store.ContentRef
}

type operatorPresentationBinding interface {
	prepareOperatorPresentation(*store.Store, State, ReducedRunLog, OperationDescription) (preparedOperatorPresentation, error)
}

func admittedCueInputCount(inputs []ArtifactRef, answer store.ContentRef) int {
	count := 0
	for _, input := range inputs {
		if input.ArtifactType == "chorus-review.cue-response.v2" && input.Content == answer {
			count++
		}
	}
	return count
}

type operatorSuccessorInputsBinding interface {
	prepareOperatorInputs(*store.Store, State, ReducedRunLog) ([]ArtifactRef, error)
}

type operatorOccurrenceRecordedBinding interface {
	locateOperatorOccurrence(*store.Store, State, ReducedRunLog, stageGraphOccurrence) (operatorPosition, error)
}

type operatorEffectReceiver interface {
	applyOperatorAction(*waveRun, OperationDescription, operatorPosition, operatorAction) (bool, error)
}

type operatorPosition struct {
	PresentationOutputs   []ArtifactRef
	PresentationUnsettled bool
	Owner                 *ReducedLogStep
	InteractionID         string
	Interaction           ReducedLogInteraction
	InputSuffix           []ArtifactRef
	OutputTypes           []string
	ResultType            string
	FinishOutcome         string
	PublishTogether       bool
	Pending               bool
	InputProgress         progress.Milestone
	ClosureProgress       progress.Milestone
}

type operatorActionKind uint8

const (
	operatorReturnOutcome operatorActionKind = iota + 1
	operatorRootInputs
	operatorPublishOutput
	operatorFinishOwner
	operatorStartOwner
	operatorPresent
	operatorRepairInputs
	operatorCompletePresentation
)

type operatorOutputSlot struct {
	ArtifactType string
	Occurrence   int
}

type operatorAction struct {
	Kind    operatorActionKind
	Outputs []operatorOutputSlot
	Outcome StageOutcomeKind
}

func selectOperatorAction(description OperationDescription, position operatorPosition) (operatorAction, error) {
	fail := func(message string) (operatorAction, error) { return operatorAction{}, errors.New(message) }
	if description.Kind != StepKindOperator || description.Operator == nil {
		return fail("Operator lacks its current started owner")
	}
	if position.Owner == nil {
		_, inputs := description.Operator.(operatorSuccessorInputsBinding)
		_, presentation := description.Operator.(operatorPresentationBinding)
		if !inputs || !presentation || position.Pending || position.Interaction.Answer != nil {
			return fail("Operator lacks its typed selected-predecessor startup")
		}
		return operatorAction{Kind: operatorPresent}, nil
	}
	if position.Owner.Stage != description.StageRef {
		return fail("Operator lacks its current started owner")
	}
	if position.Interaction.Answer == nil {
		if _, supported := description.Operator.(operatorPresentationBinding); !supported {
			return fail("Operator lacks its fresh presentation construction")
		}
		if position.Pending {
			if !position.Interaction.Open || position.Interaction.Presented == nil {
				return fail("Operator pending interaction lacks its actual presentation")
			}
			if len(position.PresentationOutputs) != 0 || position.PresentationUnsettled {
				return operatorAction{Kind: operatorCompletePresentation}, nil
			}
			return operatorAction{Kind: operatorReturnOutcome, Outcome: StageAwaitingOperator}, nil
		}
		if !position.Owner.Started {
			if position.Owner.Status != "pending" {
				return fail("Operator planned start lacks its actual input prefix")
			}
			if len(position.Owner.Inputs) < position.Owner.ExpectedInputs {
				if _, supported := description.Operator.(operatorSuccessorInputsBinding); !supported {
					return fail("Operator planned start lacks its actual input prefix")
				}
				return operatorAction{Kind: operatorPresent}, nil
			}
			return operatorAction{Kind: operatorStartOwner}, nil
		}
		if position.Owner.Status != "open" {
			return fail("Operator lacks its open presentation owner")
		}
		if len(position.Owner.Inputs) < position.Owner.ExpectedInputs {
			if _, supported := description.Operator.(operatorSuccessorInputsBinding); supported {
				return operatorAction{Kind: operatorRepairInputs}, nil
			}
		}
		return operatorAction{Kind: operatorPresent}, nil
	}
	if !position.Owner.Started {
		return fail("admitted Operator lacks its started owner")
	}
	if position.InteractionID == "" || position.Interaction.Open || position.Interaction.Answer == nil || len(position.Interaction.Actions) != 1 {
		return fail("Operator lacks its closed admitted answer")
	}
	if admittedCueInputCount(position.Owner.Inputs, *position.Interaction.Answer) > 1 {
		return fail("Operator has duplicate admitted Cue input occurrences")
	}
	if position.Owner.Status != "open" && position.Owner.Status != "closed" {
		return fail("Operator owner has an incompatible disposition")
	}
	if len(position.InputSuffix) != 0 {
		if position.Owner.Status == "closed" {
			return fail("closed Operator retains missing admitted inputs")
		}
		return operatorAction{Kind: operatorRootInputs}, nil
	}
	missing := []operatorOutputSlot{}
	occurrences := map[string]int{}
	for _, kind := range position.OutputTypes {
		slot := operatorOutputSlot{ArtifactType: kind, Occurrence: occurrences[kind]}
		occurrences[kind]++
		_, present := publishedOperatorOutput(position, slot)
		if !present {
			if position.Owner.Status == "closed" {
				return fail("closed Operator retains missing result publications")
			}
			missing = append(missing, slot)
			if !position.PublishTogether {
				break
			}
		}
	}
	if len(missing) != 0 {
		return operatorAction{Kind: operatorPublishOutput, Outputs: missing}, nil
	}
	var result store.ContentRef
	for _, output := range position.Owner.Outputs {
		if output.ArtifactType == position.ResultType {
			if result.BlobRef != "" {
				return fail("Operator has duplicate published completion results")
			}
			result = output.Content
		}
	}
	if result.BlobRef == "" || position.FinishOutcome == "" {
		return fail("Operator lacks its admitted completion result")
	}
	if position.Owner.Status == "open" {
		return operatorAction{Kind: operatorFinishOwner}, nil
	}
	if position.Owner.Result == nil || *position.Owner.Result != result || position.Owner.Outcome != position.FinishOutcome {
		return fail("closed Operator differs from its published completion result")
	}
	return operatorAction{Kind: operatorReturnOutcome, Outcome: StageCompleted}, nil
}

func publishedOperatorOutput(position operatorPosition, slot operatorOutputSlot) (store.ContentRef, bool) {
	occurrence := 0
	for _, output := range position.Owner.Outputs {
		if output.ArtifactType != slot.ArtifactType {
			continue
		}
		if occurrence == slot.Occurrence {
			return output.Content, true
		}
		occurrence++
	}
	return store.ContentRef{}, false
}

func operatorPresentationResolution(reader *store.Store, state State, description OperationDescription) (ConfigurationResolutionV8, error) {
	if description.Configuration != nil {
		return *description.Configuration, nil
	}
	return readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
}

type ordinaryOperatorEffects struct{}

func (ordinaryOperatorEffects) applyOperatorAction(run *waveRun, description OperationDescription, position operatorPosition, action operatorAction) (bool, error) {
	producer, err := runLogProducerFor(run.writer, run.reader, run.runDir)
	if err != nil {
		return false, err
	}
	state := stateFromReducedRunLogV2(producer.state)
	switch action.Kind {
	case operatorStartOwner:
		return true, ensureStageStartedRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), description.StageRef, description.StepRef, position.Owner.Inputs...)
	case operatorRepairInputs:
		binding, supported := description.Operator.(operatorSuccessorInputsBinding)
		if !supported || position.Owner == nil || !position.Owner.Started || position.Owner.Status != "open" {
			return false, errors.New("Operator lacks its recorded partial input owner")
		}
		roots, err := binding.prepareOperatorInputs(run.reader, state, producer.state)
		if err != nil {
			return false, err
		}
		if len(roots) != position.Owner.ExpectedInputs || len(roots) <= len(position.Owner.Inputs) {
			return false, errors.New("Operator selected predecessor lacks its missing input suffix")
		}
		return true, emitAddedStepInputsRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), description.StageRef, description.StepRef, len(position.Owner.Inputs), roots[len(position.Owner.Inputs):])
	case operatorCompletePresentation:
		return true, completeOperatorPresentation(run, description, position.PresentationOutputs)
	case operatorPresent:
		if description.SharedOwner {
			if err := requireRestoredCleanup(run.writer, run.reader, run.runDir); err != nil {
				return false, err
			}
			if _, err := prepareSharedPresentationWaves(run.reader, state, description); err != nil {
				return false, err
			}
		}
		binding, supported := description.Operator.(operatorPresentationBinding)
		if !supported {
			return false, errors.New("Operator lacks its fresh presentation builder")
		}
		prepared, err := binding.prepareOperatorPresentation(run.reader, state, producer.state, description)
		if err != nil {
			return false, err
		}
		if prepared.Brief.BlobRef == "" || prepared.InteractionID != fmt.Sprintf("interaction-%06d", state.Run.NextInteractionNumber) {
			return false, errors.New("Operator presentation differs from its current interaction coordinate")
		}
		if prepared.Inputs != nil && position.Owner != nil {
			for i, input := range position.Owner.Inputs {
				if i >= len(prepared.Inputs) || prepared.Inputs[i] != input {
					return false, errors.New("Operator presentation inputs differ from their recorded prefix")
				}
			}
		}
		for _, blob := range prepared.Blobs {
			ref, err := run.reader.PutBlob(blob.Wire)
			if err != nil {
				return false, err
			}
			if ref != blob.Ref {
				return false, errors.New("Operator presentation bytes differ from their prepared reference")
			}
		}
		inputCount := 0
		if position.Owner != nil {
			inputCount = len(position.Owner.Inputs)
		}
		if position.Owner == nil || !position.Owner.Started {
			roots := prepared.Inputs
			if position.Owner != nil && len(position.Owner.Inputs) >= position.Owner.ExpectedInputs {
				roots = position.Owner.Inputs
			}
			if len(roots) == 0 {
				return false, errors.New("Operator startup lacks its selected predecessor inputs")
			}
			if err := ensureStageStartedRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), description.StageRef, description.StepRef, roots...); err != nil {
				return false, err
			}
			inputCount = len(roots)
		}
		if len(prepared.Inputs) > inputCount {
			if err := emitAddedStepInputsRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), description.StageRef, description.StepRef, inputCount, prepared.Inputs[inputCount:]); err != nil {
				return false, err
			}
		}
		presentation := description.Presentation
		if presentation == "" {
			presentation = description.StepRef
		}
		if prepared.Presentation != "" && prepared.Presentation != presentation {
			return false, errors.New("Operator presentation differs from its declared identity")
		}
		refs := prepared.RequestedRefs
		if refs == nil {
			refs = []store.ContentRef{prepared.Brief}
		}
		if len(refs) == 0 || refs[0] != prepared.Brief {
			return false, errors.New("Operator requested refs lack its prepared brief")
		}
		at := run.service.now()()
		if prepared.RecordRevision {
			state.Run.Revision++
			if err := appendAdmittedRunLogV2(run.writer, run.reader, run.runDir, at, "revision_recorded", nil, nil, []store.ContentRef{}, map[string]any{"revision": state.Run.Revision}); err != nil {
				return false, err
			}
		}
		if err := appendAdmittedRunLogV2(run.writer, run.reader, run.runDir, at, "interaction_requested", stringPtr(description.StageRef), stringPtr(description.StepRef), refs, map[string]any{"interaction_id": prepared.InteractionID, "revision": state.Run.Revision, "presentation": presentation}); err != nil {
			return false, err
		}
		if len(prepared.Outputs) != 0 || description.SharedOwner {
			return true, completeOperatorPresentation(run, description, prepared.Outputs)
		}
		return true, nil
	case operatorRootInputs:
		return true, emitAddedStepInputsRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), description.StageRef, description.StepRef, len(position.Owner.Inputs), position.InputSuffix)
	case operatorPublishOutput:
		outputs, blobs, err := description.Operator.prepareOperatorOutputs(run.reader, state, producer.state, position, action.Outputs)
		if err != nil {
			return false, err
		}
		if len(outputs) != len(action.Outputs) {
			return false, errors.New("Operator outputs differ from their selected publication slots")
		}
		for i, output := range outputs {
			if output.ArtifactType != action.Outputs[i].ArtifactType || output.Content.BlobRef == "" {
				return false, errors.New("Operator output differs from its selected publication slot")
			}
		}
		for _, blob := range blobs {
			ref, err := run.reader.PutBlob(blob.Wire)
			if err != nil {
				return false, err
			}
			if ref != blob.Ref {
				return false, errors.New("Operator prepared bytes differ from their captured reference")
			}
		}
		err = emitAddedStepOutputsRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), description.StageRef, description.StepRef, len(position.Owner.Outputs), outputs)
		if err == nil && position.InputProgress.Kind != 0 {
			AttachedProgress(run.ctx).Mark(position.InputProgress)
		}
		return true, err
	case operatorFinishOwner:
		var result store.ContentRef
		for _, output := range position.Owner.Outputs {
			if output.ArtifactType == position.ResultType {
				result = output.Content
			}
		}
		err := appendAdmittedRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), "stage_finished", stringPtr(description.StageRef), stringPtr(description.StepRef), []store.ContentRef{result}, map[string]string{"stage": description.StageRef, "step": description.StepRef, "outcome": position.FinishOutcome})
		if err == nil && position.ClosureProgress.Kind != 0 {
			AttachedProgress(run.ctx).Mark(position.ClosureProgress)
		}
		return true, err
	default:
		return false, errors.New("Operator effect lacks its selected action")
	}
}

// Requested refs already root the private presentation. Only its missing
// address suffix and shared-owner Wave rows remain; no builder is called here.
func completeOperatorPresentation(run *waveRun, description OperationDescription, outputs []ArtifactRef) error {
	producer, err := runLogProducerFor(run.writer, run.reader, run.runDir)
	if err != nil {
		return err
	}
	state := stateFromReducedRunLogV2(producer.state)
	if state.PendingInteraction == nil {
		return errors.New("presentation completion lacks its actual pending interaction")
	}
	interaction := producer.state.Interactions[state.PendingInteraction.InteractionRef]
	if !interaction.Open || interaction.Requested == nil || interaction.Requested.Stage != description.StageRef || interaction.Requested.Step != description.StepRef {
		return errors.New("presentation completion lost its actual requested owner")
	}
	if description.SharedOwner {
		if err := requireRestoredCleanup(run.writer, run.reader, run.runDir); err != nil {
			return err
		}
		after, err := prepareSharedPresentationWaves(run.reader, state, description)
		if err != nil {
			return err
		}
		if err := emitExecutionMutationRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), state.AssignmentExecution, after); err != nil {
			return err
		}
	}
	if len(outputs) == 0 {
		return nil
	}
	for _, output := range outputs {
		if output.Content.BlobRef == "" || output.ArtifactType == "" {
			return errors.New("presentation suffix lacks a recorded output operand")
		}
	}
	step := producer.state.Steps[description.StepRef]
	return emitAddedStepOutputsRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), description.StageRef, description.StepRef, len(step.Outputs), outputs)
}
