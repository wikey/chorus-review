package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/store"
)

func admittedOperatorRawBallotV8(reader *store.Store, _ StepState, original, chosen AssignmentState, role ballotRoleAuthorityV8, approved store.ContentRef, selected selectedRawBallotV8) (rawFindingBallotV2, error) {
	fail := func() (rawFindingBallotV2, error) {
		return rawFindingBallotV2{}, errors.New("operator ballot lacks selected lineage or recorded result evidence")
	}
	if original.Status != "superseded" || original.SupersededBy == nil || *original.SupersededBy != chosen.AssignmentRef || chosen.Status != "selected" || chosen.AssignmentArtifactRef.BlobRef == "" || chosen.OperatorResponseRef == nil || chosen.SelectedValueRef == nil || chosen.SelectedValueRef.BlobRef == "" {
		return fail()
	}
	wire, err := readJSON[OperatorStageResponseV1](reader, *chosen.OperatorResponseRef)
	if err != nil {
		return rawFindingBallotV2{}, err
	}
	if wire.AdmissionFactRef == nil || wire.AdmissionFactRef.BlobRef == "" || len(wire.SourceAttemptRefs) == 0 {
		return fail()
	}
	attemptRef := wire.SourceAttemptRefs[len(wire.SourceAttemptRefs)-1]
	source, err := readJSON[inferenceAttemptWire](reader, attemptRef)
	if err != nil {
		return rawFindingBallotV2{}, err
	}
	if source.RequestRef.BlobRef == "" {
		return fail()
	}
	return rawFindingBallotV2{Schema: rawFindingBallotV2Type, SelectedInputRef: selected.InputRef, SelectionRef: selected.OutcomeRef, ApprovedRosterRef: approved, RoleID: role.Role.RoleID, AssignmentRef: chosen.AssignmentArtifactRef, RequestRef: source.RequestRef, AttemptRef: attemptRef, AdmissionRef: *wire.AdmissionFactRef, ResponseRef: *chosen.SelectedValueRef}, nil
}
