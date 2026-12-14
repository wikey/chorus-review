package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/store"
)

func admittedOperatorCounselV8(reader *store.Store, _ StepState, original, chosen AssignmentState, role ballotRoleAuthorityV8) (counselRoleResultV8, error) {
	fail := func() (counselRoleResultV8, error) {
		return counselRoleResultV8{}, errors.New("operator counsel lacks selected lineage or recorded result evidence")
	}
	if original.Status != "superseded" || original.SupersededBy == nil || *original.SupersededBy != chosen.AssignmentRef || chosen.Status != "selected" || chosen.AssignmentArtifactRef.BlobRef == "" || chosen.OperatorResponseRef == nil || chosen.SelectedValueRef == nil || chosen.SelectedValueRef.BlobRef == "" {
		return fail()
	}
	wire, err := readJSON[OperatorStageResponseV1](reader, *chosen.OperatorResponseRef)
	if err != nil {
		return counselRoleResultV8{}, err
	}
	if wire.AdmissionFactRef == nil || wire.AdmissionFactRef.BlobRef == "" || len(wire.SourceAttemptRefs) == 0 {
		return fail()
	}
	attemptRef := wire.SourceAttemptRefs[len(wire.SourceAttemptRefs)-1]
	source, err := readJSON[inferenceAttemptWire](reader, attemptRef)
	if err != nil {
		return counselRoleResultV8{}, err
	}
	if source.RequestRef.BlobRef == "" {
		return fail()
	}
	return counselRoleResultV8{role.Role.RoleID, chosen.AssignmentArtifactRef, source.RequestRef, attemptRef, *wire.AdmissionFactRef, *chosen.SelectedValueRef}, nil
}
