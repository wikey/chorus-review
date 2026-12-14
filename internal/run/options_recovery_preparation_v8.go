package run

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func prepareOptionsRecoveryRecordsV8(envelope request.ExecutorRequestV8, retry stageRetryV8, number int, at time.Time) (preparedFramingRecoveryRecordsV8, string, error) {
	fail := func(err error) (preparedFramingRecoveryRecordsV8, string, error) {
		return preparedFramingRecoveryRecordsV8{}, "", err
	}
	if number < 1 || retry.AnswerRef.BlobRef == "" || len(envelope.RequestSuffixParts) < 2 {
		return fail(errors.New("Options recovery lacks its call identity, answer or captured task"))
	}
	if retry.Prior.StepRef != "options_generate" && retry.Prior.StepRef != "options_evaluate" {
		return fail(errors.New("Options recovery lacks its native owning step"))
	}
	var task struct {
		UnitRef string `json:"unit_ref"`
	}
	if err := json.Unmarshal(envelope.RequestSuffixParts[1].Content, &task); err != nil {
		return fail(err)
	}
	if task.UnitRef == "" {
		return fail(errors.New("Options recovery captured task lacks its Problem reference"))
	}
	prepared, err := prepareStageRecoveryRecordsV8(envelope, retry, number, at, strings.ReplaceAll(retry.Prior.StepRef, "_", "-"), "options-task:", 1)
	if err != nil {
		return fail(err)
	}
	return prepared, task.UnitRef, nil
}

func hydratePreparedOptionsRecoveryV8(reader *store.Store, bundleRef store.ContentRef, prepared preparedFramingRecoveryRecordsV8) (waveCallV8, error) {
	row := AssignmentState{AssignmentRef: prepared.Assignment.AssignmentRef, AssignmentArtifactRef: prepared.AssignmentRef, DecisionRef: &prepared.DecisionRef}
	call, err := hydrateOptionsCallFromOwnerV8(reader, row, prepared.Assignment, prepared.Envelope, bundleRef)
	if err != nil {
		return waveCallV8{}, err
	}
	call.Recovery = &prepared.Recovery
	return waveCallV8{call: call, envelope: prepared.Envelope, wire: prepared.RequestWire, requestRef: prepared.RequestRef}, nil
}
