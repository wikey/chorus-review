package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/store"
)

type optionsResultEvidenceV8 struct {
	AttemptRef, RequestRef, AdmissionRef store.ContentRef
	Authorship                           string
	OperatorResponseRef                  *store.ContentRef
}

// The selected row identifies provider output or a recorded operator supply.
// Project its attribution without reopening admission or recovery decisions.
func optionsSelectedResultEvidenceV8(reader *store.Store, log ReducedRunLog, state State, step StepState, row AssignmentState, context, stepRef, role string) (optionsResultEvidenceV8, error) {
	if row.Status != "selected" || row.SelectedValueRef == nil {
		return optionsResultEvidenceV8{}, errors.New("Options result has no selected value")
	}
	evidence := optionsResultEvidenceV8{Authorship: "provider"}
	if row.OperatorResponseRef != nil {
		operator, err := readJSON[OperatorStageResponseV1](reader, *row.OperatorResponseRef)
		if err != nil {
			return optionsResultEvidenceV8{}, err
		}
		if len(operator.SourceAttemptRefs) == 0 || operator.AdmissionFactRef == nil {
			return optionsResultEvidenceV8{}, errors.New("Options operator result lacks its source attempt or admission reference")
		}
		evidence = optionsResultEvidenceV8{AttemptRef: operator.SourceAttemptRefs[0], AdmissionRef: *operator.AdmissionFactRef, Authorship: "operator", OperatorResponseRef: row.OperatorResponseRef}
	} else {
		if len(row.AttemptRefs) == 0 {
			return optionsResultEvidenceV8{}, errors.New("Options provider result lacks its recorded attempt")
		}
		evidence.AttemptRef = row.AttemptRefs[0]
	}
	attempt, err := readJSON[inferenceAttemptWire](reader, evidence.AttemptRef)
	if err != nil {
		return optionsResultEvidenceV8{}, err
	}
	if row.OperatorResponseRef == nil {
		if attempt.AdmissionFactRef == nil {
			return optionsResultEvidenceV8{}, errors.New("Options provider result lacks its admission reference")
		}
		evidence.AdmissionRef = *attempt.AdmissionFactRef
	}
	if attempt.RequestRef.BlobRef == "" || evidence.AdmissionRef.BlobRef == "" {
		return optionsResultEvidenceV8{}, errors.New("Options result lacks its request or admission reference")
	}
	evidence.RequestRef = attempt.RequestRef
	return evidence, nil
}
