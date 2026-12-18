package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/store"
)

type preparedOperatorAnswer struct {
	RecordRevision  bool
	Canonical       []byte
	PrivateBlobs    [][]byte
	Action          string
	RootInput       bool
	progressOmitted []string // roles in this fresh admitted Review adjustment only
}

type operatorAnswerBinding interface {
	prepareOperatorAnswer(*store.Store, State, ReducedRunLog, cueHeader, []byte) (preparedOperatorAnswer, error)
}

type preparedOperatorCue struct {
	Description     OperationDescription
	InteractionID   string
	Presentation    store.ContentRef
	Configuration   store.ContentRef
	Revision        int64
	RequestSequence int
	Answer          preparedOperatorAnswer
}

func readOperatorResponseSchema(reader *store.Store, ref store.ContentRef) ([]byte, error) {
	body, actual, err := reader.ResolveBlobBounded(ref.BlobRef, ref.ByteLength)
	if err != nil {
		return nil, fmt.Errorf("operator response schema custody: %w", err)
	}
	if actual != ref {
		return nil, fmt.Errorf("operator response schema custody: %w", store.ErrPresentedBlobMismatch)
	}
	return body, nil
}

// The actual requested event supplies ownership. Presentation metadata alone
// cannot attach a fresh answer to another open step.
func (s Service) locateFreshOperatorCue(reader *store.Store, admitted AdmittedRunLogV2, header cueHeader) (*preparedOperatorCue, error) {
	log := admitted.State
	if log.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 {
		return nil, nil
	}
	if log.PendingInteraction == nil || log.PendingInteraction.InteractionRef != header.InteractionRef || log.Status != "awaiting_input" {
		return nil, errors.New("cue interaction is not currently pending")
	}
	interaction, exists := log.Interactions[header.InteractionRef]
	if !exists || !interaction.Open || interaction.Answer != nil || interaction.Presented == nil || *interaction.Presented != log.PendingInteraction.Brief || interaction.Revision != int64(log.RunRevision) {
		return nil, errors.New("cue differs from current recorded interaction")
	}
	if interaction.Recovery != nil {
		return nil, nil
	}
	for i := len(admitted.Entries) - 1; i >= 0; i-- {
		entry := admitted.Entries[i]
		if entry.Kind != "interaction_requested" {
			continue
		}
		id, revision, err := interactionFacts(entry)
		if err != nil {
			return nil, err
		}
		if id != header.InteractionRef {
			continue
		}
		if entry.StageRef == nil || entry.StepRef == nil || len(entry.Refs) == 0 || entry.Refs[0] != *interaction.Presented || revision != interaction.Revision {
			return nil, errors.New("current cue lacks its actual requested owner")
		}
		descriptions := builtinOperatorDescriptionsV8()
		if s.StageGraph != nil {
			resolution, err := readJSON[ConfigurationResolutionV8](reader, log.Configuration.Resolution.Content)
			if err != nil {
				return nil, err
			}
			graph, err := s.newStageGraph(resolution, log.CapturedGraphIdentity)
			if err != nil {
				return nil, err
			}
			descriptions = graph.Operations
		}
		for _, description := range descriptions {
			if description.Kind != StepKindOperator {
				continue
			}
			if description.StageRef != *entry.StageRef || description.StepRef != *entry.StepRef {
				continue
			}
			owner, exists := log.Steps[description.StepRef]
			presentation := description.Presentation
			if presentation == "" {
				presentation = description.StepRef
			}
			if !exists || owner.Stage != description.StageRef || owner.Status != "awaiting_input" || interaction.Presentation != presentation {
				return nil, errors.New("fresh Operator lacks its current awaiting owner")
			}
			return &preparedOperatorCue{Description: description, InteractionID: id, Presentation: *interaction.Presented, Configuration: log.Configuration.Resolution.Content, Revision: revision, RequestSequence: entry.Sequence}, nil
		}
		return nil, nil
	}
	return nil, errors.New("cue lacks its requested event")
}

// Preparation runs under writer custody before any opener repair. Typed
// bindings return private data and never publish or choose successors.
func (s Service) prepareFreshOperatorCue(reader *store.Store, runDir string, header cueHeader, original []byte) (*preparedOperatorCue, error) {
	admitted, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil {
		return nil, err
	}
	if admitted.FirstUnreadable != nil {
		return nil, admitted.FirstUnreadable
	}
	prepared, err := s.locateFreshOperatorCue(reader, admitted, header)
	if err != nil || prepared == nil {
		return prepared, err
	}
	if len(original) > maxOperatorResponseBytes {
		return nil, errors.New("Operator answer exceeds accepted input limit")
	}
	state := stateFromReducedRunLogV2(admitted.State)
	if err := continuationBundleValidator(reader, state); err != nil {
		return nil, err
	}
	binding, found := prepared.Description.Operator.(operatorAnswerBinding)
	if !found {
		return nil, errors.New("Operator has no fresh answer binding")
	}
	answer, err := binding.prepareOperatorAnswer(reader, state, admitted.State, header, original)
	if err != nil {
		return nil, err
	}
	prepared.Answer = answer
	return prepared, nil
}

func (s Service) publishPreparedOperatorCue(writer *store.RunWriter, reader *store.Store, runDir string, warnings []store.Warning, state State, prepared preparedOperatorCue) (SingResult, error) {
	admitted, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil {
		return SingResult{}, err
	}
	if admitted.FirstUnreadable != nil {
		return SingResult{}, admitted.FirstUnreadable
	}
	current, err := s.locateFreshOperatorCue(reader, admitted, cueHeader{InteractionRef: prepared.InteractionID})
	if err != nil {
		return SingResult{}, err
	}
	if current == nil || current.Description.ID != prepared.Description.ID || current.Presentation != prepared.Presentation || current.Configuration != prepared.Configuration || current.Revision != prepared.Revision || current.RequestSequence != prepared.RequestSequence || prepared.Answer.Action == "" || len(prepared.Answer.Canonical) == 0 {
		return SingResult{}, errors.New("prepared Operator answer lost its actual current binding")
	}
	for _, body := range prepared.Answer.PrivateBlobs {
		if _, err = reader.PutBlob(body); err != nil {
			return SingResult{}, err
		}
	}
	answerRef, err := reader.PutBlob(prepared.Answer.Canonical)
	if err != nil {
		return SingResult{}, err
	}
	description := current.Description
	if prepared.Answer.RecordRevision {
		state.Run.Revision++
		if err = appendAdmittedRunLogV2(writer, reader, runDir, s.now()(), "revision_recorded", nil, nil, []store.ContentRef{}, map[string]any{"revision": state.Run.Revision}); err != nil {
			return SingResult{}, err
		}
	}
	if err = emitAnsweredInteractionRunLogV2(writer, reader, runDir, s.now()(), description.StageRef, description.StepRef, current.InteractionID, prepared.Answer.Action, answerRef); err != nil {
		return SingResult{}, err
	}
	if prepared.Answer.RootInput {
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			return SingResult{}, err
		}
		if err = emitAddedStepInputsRunLogV2(writer, reader, runDir, s.now()(), description.StageRef, description.StepRef, len(producer.state.Steps[description.StepRef].Inputs), []ArtifactRef{{"chorus-review.cue-response.v2", answerRef}}); err != nil {
			return SingResult{}, err
		}
	}
	result := successfulResult("cue", runDir, "running", nil, false, warnings)
	result.continueAfterCue = true
	return result, nil
}
