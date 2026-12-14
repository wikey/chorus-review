package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

const rawBallotWaveV2Type = "chorus-review.raw-ballot-wave.v2"
const rawFindingBallotV2Type = "chorus-review.raw-finding-ballot.v2"

type rawFindingBallotV2 struct {
	Schema            string           `json:"ballot_schema"`
	SelectedInputRef  store.ContentRef `json:"selected_input_ref"`
	SelectionRef      store.ContentRef `json:"selection_ref"`
	ApprovedRosterRef store.ContentRef `json:"approved_roster_ref"`
	RoleID            string           `json:"role_id"`
	AssignmentRef     store.ContentRef `json:"assignment_ref"`
	RequestRef        store.ContentRef `json:"request_ref"`
	AttemptRef        store.ContentRef `json:"attempt_ref"`
	AdmissionRef      store.ContentRef `json:"admission_ref"`
	ResponseRef       store.ContentRef `json:"response_ref"`
}

type rawBallotWaveV2 struct {
	Schema            string             `json:"wave_schema"`
	SelectedInputRef  store.ContentRef   `json:"selected_input_ref"`
	SelectionRef      store.ContentRef   `json:"selection_ref"`
	ApprovedRosterRef store.ContentRef   `json:"approved_roster_ref"`
	AssignmentWaveRef store.ContentRef   `json:"assignment_wave_ref"`
	RoleIDs           []string           `json:"role_ids"`
	BallotRefs        []store.ContentRef `json:"ballot_refs"`
	ResponseRefs      []store.ContentRef `json:"response_refs"`
	AssignmentRefs    []store.ContentRef `json:"assignment_refs"`
	AttemptRefs       []store.ContentRef `json:"attempt_refs"`
	AdmissionRefs     []store.ContentRef `json:"admission_refs"`
}

// A selected response is consumed from its admitted model-call fact, never
// parsed a second time. The role order is frozen before these requests were
// built; no result may be inferred from an unresolved/omitted peer.
func collectAdmittedRawBallotWaveV8(reader *store.Store, state State, selected selectedRawBallotV8, _ []ballotRoleAuthorityV8, _ ConfigurationResolutionV8) (rawBallotWaveV2, []ArtifactRef, error) {
	var zero rawBallotWaveV2
	step := stepByRef(&state, "framing_ballots")
	if step == nil || step.Status != "running" || state.PendingInteraction != nil || reviewAuthorityPinV8(state) == nil {
		return zero, nil, errors.New("raw ballot wave lacks open approved Framing step")
	}
	var waveRef store.ContentRef
	for _, input := range step.Inputs {
		if input.ArtifactType == AssignmentWaveArtifactV1 {
			waveRef = input.Content
			break
		}
	}
	if waveRef.BlobRef == "" || framingWaveStatusV8(state, waveRef) == "" {
		return zero, nil, errors.New("raw ballot wave lacks its recorded assignment wave")
	}
	wave, err := readJSON[AssignmentWaveV1](reader, waveRef)
	if err != nil {
		return zero, nil, err
	}
	if len(wave.AssignmentRefs) == 0 {
		return zero, nil, errors.New("raw ballot wave lacks its recorded members")
	}
	result := rawBallotWaveV2{Schema: rawBallotWaveV2Type, SelectedInputRef: selected.InputRef, SelectionRef: selected.OutcomeRef, ApprovedRosterRef: *reviewAuthorityPinV8(state), AssignmentWaveRef: waveRef, RoleIDs: []string{}, BallotRefs: []store.ContentRef{}, ResponseRefs: []store.ContentRef{}, AssignmentRefs: []store.ContentRef{}, AttemptRefs: []store.ContentRef{}, AdmissionRefs: []store.ContentRef{}}
	values, identities := []store.ContentRef{}, []store.ContentRef{}
	for _, output := range step.Outputs {
		if output.ArtifactType == deliberate.RawFindingBallotResponseV2 {
			values = append(values, output.Content)
		}
		if output.ArtifactType == rawFindingBallotV2Type {
			identities = append(identities, output.Content)
		}
	}
	outputs := []ArtifactRef{}
	for index, original := range wave.AssignmentRefs {
		var identity rawFindingBallotV2
		var identityRef store.ContentRef
		if index < len(identities) {
			identityRef = identities[index]
			identity, err = readJSON[rawFindingBallotV2](reader, identityRef)
		} else {
			owner, e := readJSON[AssignmentV1](reader, original)
			if e != nil {
				return zero, nil, e
			}
			prior, chosen, e := selectedFramingWaveMemberV8(state, original)
			if e != nil {
				return zero, nil, e
			}
			if chosen.OperatorResponseRef != nil {
				role := ballotRoleAuthorityV8{}
				role.Role.RoleID = owner.RoleID
				identity, err = admittedOperatorRawBallotV8(reader, *step, prior, chosen, role, result.ApprovedRosterRef, selected)
			} else {
				var value counselRoleResultV8
				value, err = admittedProviderFramingResultV8(reader, owner.RoleID, chosen)
				identity = rawFindingBallotV2{rawFindingBallotV2Type, selected.InputRef, selected.OutcomeRef, result.ApprovedRosterRef, value.RoleID, value.AssignmentRef, value.RequestRef, value.AttemptRef, value.AdmissionRef, value.ResponseRef}
			}
			if err == nil {
				if index < len(values) {
					identity.ResponseRef = values[index]
				}
				identityRef, err = putJSON(reader, identity)
			}
		}
		if err != nil {
			return zero, nil, err
		}
		result.RoleIDs = append(result.RoleIDs, identity.RoleID)
		result.BallotRefs = append(result.BallotRefs, identityRef)
		result.ResponseRefs = append(result.ResponseRefs, identity.ResponseRef)
		result.AssignmentRefs = append(result.AssignmentRefs, identity.AssignmentRef)
		result.AttemptRefs = append(result.AttemptRefs, identity.AttemptRef)
		result.AdmissionRefs = append(result.AdmissionRefs, identity.AdmissionRef)
		outputs = append(outputs, ArtifactRef{deliberate.RawFindingBallotResponseV2, identity.ResponseRef}, ArtifactRef{rawFindingBallotV2Type, identityRef})
	}
	return result, outputs, nil
}
