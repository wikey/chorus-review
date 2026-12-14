package run

import (
	"errors"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

var semanticQuestionAttemptPublicationFault func(string) error

func semanticQuestionAttemptArtifacts(ref store.ContentRef, wire inferenceAttemptWire) []ArtifactRef {
	artifacts := []ArtifactRef{{"chorus-review.inference-attempt.v2", ref}}
	if wire.ProcessObservationRef != nil {
		artifacts = append(artifacts, ArtifactRef{InferenceProcessArtifactV2, *wire.ProcessObservationRef})
	}
	if wire.WrapperObservationRef != nil {
		artifacts = append(artifacts, ArtifactRef{InferenceObservationArtifactV2, *wire.WrapperObservationRef})
	}
	if wire.StructuredValueRef != nil {
		artifacts = append(artifacts, ArtifactRef{"chorus-review.stage-structured-value.v1", *wire.StructuredValueRef})
	}
	return append(artifacts, ArtifactRef{"chorus-review.stage-parse-fact.v1", wire.ParseFactRef})
}

func completeSemanticQuestionAttemptCaptureV8(writer *store.RunWriter, reader *store.Store, dir string, at time.Time, observed ...stageResult) error {
	producer, err := runLogProducerFor(writer, reader, dir)
	if err != nil {
		return err
	}
	for id, logged := range producer.state.Attempts {
		if logged.Step != "framing_questions" || logged.Status != "running" && producer.state.PendingAttemptArtifact != id {
			continue
		}
		index := -1
		for i, row := range producer.state.AssignmentExecution.Assignments {
			if row.AssignmentArtifactRef == logged.Assignment && len(row.AttemptRefs) != 0 {
				index = i
				break
			}
		}
		if index < 0 {
			if producer.state.PendingAttemptArtifact == id {
				return errors.New("Questions closure lacks its recorded attempt root")
			}
			continue
		}
		row := producer.state.AssignmentExecution.Assignments[index]
		if row.Status != "selected" && row.Status != "unresolved" || producer.state.AssignmentWaves[row.AssignmentArtifactRef] != logged.Wave || producer.state.Steps[logged.Step].Status != "open" {
			return errors.New("Questions attempt publication lacks its current row and wave")
		}
		ref := row.AttemptRefs[len(row.AttemptRefs)-1]
		wire, err := readJSON[inferenceAttemptWire](reader, ref)
		if err != nil {
			return err
		}
		artifacts := semanticQuestionAttemptArtifacts(ref, wire)
		if logged.Status == "running" {
			parse, err := readJSON[struct {
				Interrupted bool `json:"interrupted"`
			}](reader, wire.ParseFactRef)
			if err != nil {
				return err
			}
			if parse.Interrupted {
				if err := appendAdmittedRunLogV2(writer, reader, dir, at, "process_interrupted", nil, &logged.Step, []store.ContentRef{}, map[string]string{"step": logged.Step, "attempt_id": id, "artifact_capture": "required"}); err != nil {
					return err
				}
			} else {
				if wire.AdmissionFactRef == nil {
					return errors.New("Questions attempt publication lacks its recorded outcome")
				}
				admission, err := readJSON[ModelCallAdmissionV1](reader, *wire.AdmissionFactRef)
				if err != nil {
					return err
				}
				runOutcome := ""
				if admission.Outcome == "absent" {
					if wire.ProcessObservationRef == nil {
						return errors.New("Questions absent result lacks its process outcome")
					}
					process, err := readJSON[inferenceProcessRecordV2](reader, *wire.ProcessObservationRef)
					if err != nil {
						return err
					}
					runOutcome = process.Evidence.Outcome
				}
				outcome, diagnostic, err := attemptOutcomeV2(attemptResult{AdmissionOutcome: admission.Outcome, RunOutcome: runOutcome})
				if err != nil {
					return err
				}
				cleanup := inference.CleanupObservation{}
				if len(observed) == 1 {
					live := observed[0]
					if live.Attempt.AttemptRef == wire.AttemptRef && live.Attempt.AssignmentRef == logged.Assignment && live.Attempt.AssignmentWaveRef == logged.Wave && logged.Request != nil && live.Attempt.RequestRef == *logged.Request {
						cleanup = live.Cleanup
					}
				}
				diagnostic = cleanupResultDiagnostic(diagnostic, cleanup)
				refs := []store.ContentRef{}
				if wire.ProviderContentRef != nil {
					refs = append(refs, *wire.ProviderContentRef)
				}
				if err := appendAdmittedRunLogV2(writer, reader, dir, at, "attempt_finished", stringPtr("framing"), &logged.Step, refs, map[string]string{"step": logged.Step, "attempt_id": id, "outcome": outcome, "diagnostic": diagnostic, "artifact_capture": "required"}); err != nil {
					return err
				}
			}
			if semanticQuestionAttemptPublicationFault != nil {
				if err := semanticQuestionAttemptPublicationFault("closed"); err != nil {
					return err
				}
			}
		}
		if err := emitAttemptArtifactsRunLogV2(writer, reader, dir, at, "framing", logged.Step, id, index, artifacts); err != nil {
			return err
		}
	}
	return nil
}
