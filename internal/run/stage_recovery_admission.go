package run

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

type preparedFreshRecoveryCue struct {
	Description                                 OperationDescription
	InteractionID                               string
	Presentation, Configuration, ResponseSchema store.ContentRef
	Revision                                    int64
	RequestSequence                             int
	ResponseIdentity                            string
	NativeRiskDigest                            string
	Members                                     []AssignmentState
	Prepared                                    preparedWaveRecovery
}

// The actual requested event and pending recovery set supply ownership. The
// brief label and captured description are not execution capabilities.
func (s Service) locateFreshRecoveryCue(reader *store.Store, admitted AdmittedRunLogV2, header cueHeader) (*preparedFreshRecoveryCue, error) {
	log := admitted.State
	if log.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 {
		return nil, nil
	}
	interaction, exists := log.Interactions[header.InteractionRef]
	if !exists || interaction.Recovery == nil {
		return nil, nil
	}
	request := interaction.Requested
	if log.PendingInteraction == nil || log.PendingInteraction.InteractionRef != header.InteractionRef || log.Status != "awaiting_input" || !interaction.Open || interaction.Answer != nil || interaction.Presented == nil || *interaction.Presented != log.PendingInteraction.Brief || interaction.Revision != int64(log.RunRevision) || request == nil || request.Sequence < 1 || len(request.Refs) != 2 || request.Refs[0] != *interaction.Presented || request.Refs[1] != interaction.Recovery.Wave || interaction.Recovery.InteractionID != header.InteractionRef || interaction.Recovery.Revision != interaction.Revision || len(interaction.Recovery.Failures) == 0 {
		return nil, errors.New("fresh recovery lacks its actual pending requested owner and revision")
	}
	responseIdentity := recoveryResponseContract(interaction.Recovery)
	if responseIdentity == "" {
		return nil, errors.New("fresh recovery has an unsupported captured generation")
	}
	owner, exists := log.Steps[request.Step]
	if !exists || owner.Stage != request.Stage || owner.Status != "awaiting_input" {
		return nil, errors.New("fresh recovery lacks its actual awaiting owner")
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, log.Configuration.Resolution.Content)
	if err != nil {
		return nil, err
	}
	graph, err := s.newStageGraph(resolution, log.CapturedGraphIdentity)
	if err != nil {
		return nil, err
	}
	var result *preparedFreshRecoveryCue
	for _, description := range graph.Operations {
		if description.Kind != StepKindWave || description.StageRef != request.Stage || description.StepRef != request.Step {
			continue
		}
		if result != nil {
			return nil, errors.New("fresh recovery has multiple described current owners")
		}
		result = &preparedFreshRecoveryCue{Description: description, InteractionID: header.InteractionRef, Presentation: *interaction.Presented, Configuration: log.Configuration.Resolution.Content, Revision: interaction.Revision, RequestSequence: request.Sequence, ResponseIdentity: responseIdentity, NativeRiskDigest: interaction.Recovery.NativeRiskDigest}
	}
	if result == nil {
		return nil, errors.New("fresh recovery lacks its actual closed-kind Wave description")
	}
	for _, failure := range interaction.Recovery.Failures {
		if failure.Step != request.Step || failure.AssignmentIndex < 0 || failure.AssignmentIndex >= len(log.AssignmentExecution.Assignments) {
			return nil, errors.New("fresh recovery failure differs from its actual requested owner")
		}
		row := log.AssignmentExecution.Assignments[failure.AssignmentIndex]
		if interaction.Recovery.RefreshOf != "" {
			if row.AssignmentArtifactRef != failure.Assignment || row.Status != "superseded" || row.DecisionRef == nil || row.SupersededBy == nil {
				return nil, errors.New("retry refresh lost the original predecessor")
			}
			result.Members = append(result.Members, row)
			continue
		}
		if row.AssignmentArtifactRef != failure.Assignment || row.Status != "unresolved" || row.DecisionRef == nil || row.SupersededBy != nil || row.SelectedValueRef != nil || row.OperatorResponseRef != nil {
			return nil, errors.New("fresh recovery lost its actual unresolved member")
		}
		result.Members = append(result.Members, row)
	}
	return result, nil
}

// Everything, including every external response file and every new request,
// remains private before all opener repair and before the first PutBlob.
func (s Service) prepareFreshRecoveryCue(reader *store.Store, dir string, header cueHeader, original []byte, at time.Time) (*preparedFreshRecoveryCue, error) {
	admitted, err := ReadReducedRunLogV2(reader, dir)
	if err != nil {
		return nil, err
	}
	if admitted.FirstUnreadable != nil {
		return nil, admitted.FirstUnreadable
	}
	prepared, err := s.locateFreshRecoveryCue(reader, admitted, header)
	if err != nil || prepared == nil {
		return prepared, err
	}
	if len(original) > maxOperatorResponseBytes {
		return nil, errors.New("recovery answer exceeds accepted input limit")
	}
	state := stateFromReducedRunLogV2(admitted.State)
	if err := continuationBundleValidator(reader, state); err != nil {
		return nil, err
	}
	brief, err := readJSON[genericBrief](reader, prepared.Presentation)
	if err != nil {
		return nil, err
	}
	if brief.InteractionSchema != InteractionBriefArtifactV2 || brief.Target.InteractionRef != header.InteractionRef || brief.Label.Type != "assignment_recovery" || brief.StageRef != prepared.Description.StageRef || brief.ResponseSchema.BlobRef == "" {
		return nil, errors.New("recovery brief differs from its actual selected interaction")
	}
	prepared.ResponseSchema = brief.ResponseSchema
	shape, err := readOperatorResponseSchema(reader, brief.ResponseSchema)
	if err != nil {
		return nil, err
	}
	var object map[string]any
	if err := header.Response.Decode(&object); err != nil || object == nil {
		return nil, errors.New("invalid recovery response mapping")
	}
	responseBytes, err := json.Marshal(object)
	if err != nil {
		return nil, err
	}
	if _, err := responsecontract.Validate(shape, responseBytes); err != nil {
		return nil, err
	}
	cue, err := decodeStrict[capturedAssignmentRecoveryCue](original)
	if err != nil || cue.CueSchema != header.CueSchema || cue.InteractionRef != header.InteractionRef || cue.Response.ResponseSchema != prepared.ResponseIdentity {
		return nil, errors.Join(errors.New("invalid captured recovery answer"), err)
	}
	if cue.Response.Action != "stop" {
		if err := checkScopedRecoveryRisk(admitted.State, admitted.State.Interactions[cue.InteractionRef].Recovery); err != nil {
			return nil, err
		}
	}
	view := admitted.State.Interactions[cue.InteractionRef].Recovery
	if view.RefreshOf != "" {
		prepared.Prepared, err = prepareScopedRetryRefreshAnswer(admitted.State, view, cue.Response, original, at)
		if err != nil {
			return nil, err
		}
		return prepared, nil
	}
	position, err := prepared.Description.Wave.locateWave(reader, state, admitted.State)
	if err != nil {
		return nil, err
	}
	if err := validateSelectedCapturedPlanWire(reader, position); err != nil {
		return nil, err
	}
	prepared.Prepared, err = prepareWaveRecoveryAnswer(reader, prepared.Description, state, position, waveCueInput{InteractionID: cue.InteractionRef, Answer: original, Response: cue.Response}, at)
	if err != nil {
		return nil, err
	}
	return prepared, nil
}

func (s Service) publishPreparedFreshRecoveryCue(writer *store.RunWriter, reader *store.Store, dir string, warnings []store.Warning, prepared preparedFreshRecoveryCue) (SingResult, error) {
	admitted, err := ReadReducedRunLogV2(reader, dir)
	if err != nil {
		return SingResult{}, err
	}
	if admitted.FirstUnreadable != nil {
		return SingResult{}, admitted.FirstUnreadable
	}
	current, err := s.locateFreshRecoveryCue(reader, admitted, cueHeader{InteractionRef: prepared.InteractionID})
	if err != nil {
		return SingResult{}, err
	}
	if current == nil || current.Description.ID != prepared.Description.ID || current.Presentation != prepared.Presentation || current.Configuration != prepared.Configuration || current.Revision != prepared.Revision || current.RequestSequence != prepared.RequestSequence || current.ResponseIdentity != prepared.ResponseIdentity || current.NativeRiskDigest != prepared.NativeRiskDigest || len(current.Members) != len(prepared.Members) {
		return SingResult{}, errors.New("prepared recovery answer lost its actual current binding")
	}
	if !prepared.Prepared.Stop {
		if err := checkScopedRecoveryRisk(admitted.State, admitted.State.Interactions[current.InteractionID].Recovery); err != nil {
			return SingResult{}, err
		}
	}
	answer := prepared.Prepared.Answer
	if answer.InteractionRef != current.InteractionID || !validContentRef(answer.AnswerRef) {
		return SingResult{}, errors.New("prepared recovery answer lost its actual interaction and raw answer binding")
	}
	rawPresent, capturePresent := false, false
	for _, blob := range prepared.Prepared.Blobs {
		if framingRecoveryRecordRef(blob.Wire) != blob.Ref {
			return SingResult{}, errors.New("prepared recovery bytes differ from their private reference")
		}
		rawPresent = rawPresent || blob.Ref == answer.AnswerRef
		capturePresent = capturePresent || blob.Ref == prepared.Prepared.Capture.Ref
	}
	if !rawPresent {
		return SingResult{}, errors.New("prepared recovery lacks its actual private raw answer bytes")
	}
	refresh := admitted.State.Interactions[current.InteractionID].Recovery.RefreshOf != ""
	if refresh {
		if len(prepared.Prepared.Blobs) != 1 || len(answer.Supplies) != 0 || prepared.Prepared.Capture.Ref.BlobRef != "" {
			return SingResult{}, errors.New("retry refresh carries new prepared effects")
		}
	} else if prepared.Prepared.Stop {
		if prepared.Prepared.Capture.Ref.BlobRef != "" || len(prepared.Prepared.Capture.Wire) != 0 || len(answer.Supplies) != 0 {
			return SingResult{}, errors.New("prepared recovery Stop has contradictory resolve capture data")
		}
	} else {
		capture := prepared.Prepared.Capture
		if !capturePresent || !validContentRef(capture.Ref) || framingRecoveryRecordRef(capture.Wire) != capture.Ref {
			return SingResult{}, errors.New("prepared recovery lost its own private capture bytes")
		}
		var value recoveryCommitCaptureV1
		if err := json.Unmarshal(capture.Wire, &value); err != nil {
			return SingResult{}, err
		}
		if err := value.validateIdentity(admitted.State.RunID, current.InteractionID, answer.AnswerRef); err != nil {
			return SingResult{}, err
		}
		if value.Stage != current.Description.StageRef || value.Step != current.Description.StepRef || value.PreDispatch == nil {
			return SingResult{}, errors.New("prepared recovery capture differs from its actual requested owner")
		}
	}
	for i, row := range current.Members {
		prior := prepared.Members[i]
		if row.AssignmentArtifactRef != prior.AssignmentArtifactRef || row.AssignmentRef != prior.AssignmentRef || row.DecisionRef == nil || prior.DecisionRef == nil || *row.DecisionRef != *prior.DecisionRef || !slices.Equal(row.AttemptRefs, prior.AttemptRefs) {
			return SingResult{}, errors.New("prepared recovery answer lost its actual member decision or result")
		}
	}
	if refresh {
		if err := commitScopedRetryRefresh(writer, reader, dir, current.Description, prepared.Prepared); err != nil {
			return SingResult{}, err
		}
	} else if err := commitPreparedWaveRecovery(&waveRun{service: s, writer: writer, reader: reader, runDir: dir, warnings: warnings}, current.Description, prepared.Prepared); err != nil {
		return SingResult{}, err
	}
	producer, err := runLogProducerFor(writer, reader, dir)
	if err != nil {
		return SingResult{}, err
	}
	result, err := resultForState("cue", reader, dir, stateFromReducedRunLogV2(producer.state), warnings, false, producer.state)
	result.continueAfterCue = err == nil && producer.state.Status == "running"
	return result, err
}
