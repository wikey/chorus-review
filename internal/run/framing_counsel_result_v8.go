package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// These refs identify admitted peer advice. They never pick a portfolio for
// the operator; F2a must select a complete work product explicitly.
type counselRoleResultV8 struct {
	RoleID        string           `json:"role_id"`
	AssignmentRef store.ContentRef `json:"assignment_ref"`
	RequestRef    store.ContentRef `json:"request_ref"`
	AttemptRef    store.ContentRef `json:"attempt_ref"`
	AdmissionRef  store.ContentRef `json:"admission_ref"`
	ResponseRef   store.ContentRef `json:"response_ref"`
}

type counselWaveResultV8 struct {
	Schema    string            `json:"wave_schema"`
	FactsRef  store.ContentRef  `json:"questions_facts_ref"`
	PacketRef *store.ContentRef `json:"answer_packet_ref,omitempty"`
	// QuestionContext is the shared captured Questions view snapshotted once
	// at wave collection: the presented questions in recorded order with the
	// operator's verbatim answers, read from the captured presentation and
	// answer-packet roots. It is nil when Questions were disabled (the key
	// stays absent) and non-nil with an empty question list when Questions
	// ran and presented none. Later presentations project this captured copy
	// and never re-read the questionnaire or answer packet documents.
	QuestionContext   *request.CounselSemanticContext `json:"question_context,omitempty"`
	ApprovedRosterRef store.ContentRef                `json:"approved_roster_ref"`
	AssignmentWaveRef store.ContentRef                `json:"assignment_wave_ref"`
	Roles             []counselRoleResultV8           `json:"roles"`
}

func collectAdmittedCounselWaveV8(reader *store.Store, state State, _ []ballotRoleAuthorityV8) (counselWaveResultV8, []ArtifactRef, error) {
	var zero counselWaveResultV8
	step := stepByRef(&state, "framing_counsel")
	if step == nil || step.Status != "running" || state.PendingInteraction != nil || reviewAuthorityPinV8(state) == nil || len(step.Inputs) < 2 {
		return zero, nil, errors.New("counsel wave lacks directly rooted Questions and approved roster")
	}
	var waveRef store.ContentRef
	for _, item := range step.Inputs {
		if item.ArtifactType == AssignmentWaveArtifactV1 {
			waveRef = item.Content
			break
		}
	}
	if waveRef.BlobRef == "" || framingWaveStatusV8(state, waveRef) == "" {
		return zero, nil, errors.New("counsel lacks its recorded assignment wave")
	}
	wave, err := readJSON[AssignmentWaveV1](reader, waveRef)
	if err != nil {
		return zero, nil, err
	}
	if len(wave.AssignmentRefs) == 0 {
		return zero, nil, errors.New("counsel wave lacks its recorded members")
	}
	result := counselWaveResultV8{Schema: "chorus-review.counsel-wave.v1", FactsRef: step.Inputs[0].Content, ApprovedRosterRef: *reviewAuthorityPinV8(state), AssignmentWaveRef: waveRef, Roles: []counselRoleResultV8{}}
	if step.Inputs[1].ArtifactType == deliberate.SemanticAnswerPacketV1Schema {
		packet := step.Inputs[1].Content
		result.PacketRef = &packet
	}
	if step.Inputs[0].ArtifactType == semanticQuestionPresentationV1 && len(step.Inputs) > 1 && step.Inputs[1].ArtifactType == deliberate.SemanticAnswerPacketV1Schema {
		presentation, err := readJSON[semanticQuestionPresentationWireV1](reader, step.Inputs[0].Content)
		if err != nil {
			return zero, nil, err
		}
		context, _, err := counselCapturedQuestionContextV8(reader, presentation, step.Inputs[1].Content)
		if err != nil {
			return zero, nil, err
		}
		result.QuestionContext = context
	}
	published := []store.ContentRef{}
	for _, output := range step.Outputs {
		if output.ArtifactType == catalog.ProblemCounselArtifactType {
			published = append(published, output.Content)
		}
	}
	outputs := []ArtifactRef{}
	for index, original := range wave.AssignmentRefs {
		owner, err := readJSON[AssignmentV1](reader, original)
		if err != nil {
			return zero, nil, err
		}
		prior, chosen, err := selectedFramingWaveMemberV8(state, original)
		if err != nil {
			return zero, nil, err
		}
		var value counselRoleResultV8
		if chosen.OperatorResponseRef != nil {
			role := ballotRoleAuthorityV8{}
			role.Role.RoleID = owner.RoleID
			value, err = admittedOperatorCounselV8(reader, *step, prior, chosen, role)
		} else {
			value, err = admittedProviderFramingResultV8(reader, owner.RoleID, chosen)
		}
		if err != nil {
			return zero, nil, err
		}
		if index < len(published) {
			value.ResponseRef = published[index]
		}
		result.Roles = append(result.Roles, value)
		outputs = append(outputs, ArtifactRef{catalog.ProblemCounselArtifactType, value.ResponseRef})
	}
	return result, outputs, nil
}
