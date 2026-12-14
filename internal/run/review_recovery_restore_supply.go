package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/review"
	"github.com/wikey/chorus-review/internal/store"
)

type capturedAssignmentRecoveryCue struct {
	CueSchema      string                       `json:"cue_schema" yaml:"cue_schema"`
	InteractionRef string                       `json:"interaction_ref" yaml:"interaction_ref"`
	Response       assignmentRecoveryResponseV1 `json:"response" yaml:"response"`
}

func restoreReviewOperatorStageV8(reader *store.Store, p catalog.PreparedConfigurationV3, roles []roleResult, ref store.ContentRef) (*operatorResult, string, error) {
	index := func(id string) int {
		for i, role := range p.Roles {
			if role.Role.RoleID == id {
				return i
			}
		}
		return -1
	}
	supports := func(ref string, projections []string) bool {
		for _, target := range p.CapturedTargets {
			if target.TargetRef != ref {
				continue
			}
			for _, projection := range projections {
				if !containsString(target.SupportedProjectionRefs, projection) {
					return false
				}
			}
			return true
		}
		return false
	}
	return restoreReviewOperatorStageWithRoute(reader, roles, ref, index, supports)
}
func restoreReviewOperatorStageWithRoute(reader *store.Store, roles []roleResult, ref store.ContentRef, index func(string) int, supports func(string, []string) bool) (*operatorResult, string, error) {
	wire, err := readJSON[OperatorStageResponseV1](reader, ref)
	if err != nil || wire.OperatorResponseSchema != "chorus-review.operator-stage-response.v1" {
		return nil, "", errors.New("invalid captured Review operator response")
	}
	assignment, err := readJSON[AssignmentV1](reader, wire.AssignmentRef)
	if err != nil || wire.StageSummary.State != "selected" || assignment.StageRef != "review" || wire.CanonicalResponseContractRef != assignment.CanonicalResponseContractRef {
		return nil, "", errors.New("invalid Review repair assignment")
	}
	roleIndex := index(assignment.RoleID)
	if roleIndex < 0 || len(wire.SourceAttemptRefs) == 0 || assignment.PredecessorAssignmentRef == nil || !supports(wire.SelectedTargetRef, assignment.RequiredDownstreamProjectionRefs) {
		return nil, "", errors.New("Review repair source or pin mismatch")
	}
	first, err := readJSON[reviewAttemptWire](reader, wire.SourceAttemptRefs[0])
	if err != nil || first.Role != assignment.RoleID {
		return nil, "", errors.New("Review repair source attempt is invalid")
	}
	predecessor, err := readJSON[AssignmentV1](reader, first.AssignmentRef)
	if err != nil || predecessor.AssignmentRef != *assignment.PredecessorAssignmentRef || predecessor.RoleID != assignment.RoleID {
		return nil, "", errors.New("Review repair source assignment differs from predecessor")
	}
	assignmentAttempts := []store.ContentRef{}
	for _, attempt := range roles[roleIndex].Attempts {
		if attempt.Attempt.AssignmentRef == first.AssignmentRef {
			assignmentAttempts = append(assignmentAttempts, attempt.Ref)
		}
	}
	if len(wire.SourceAttemptRefs) != len(assignmentAttempts) {
		return nil, "", errors.New("Review repair source or pin mismatch")
	}
	for i, attempt := range assignmentAttempts {
		if wire.SourceAttemptRefs[i] != attempt {
			return nil, "", errors.New("Review repair attempt closure mismatch")
		}
	}
	answerBytes, err := reader.ReadBlob(wire.AnswerRef)
	if err != nil {
		return nil, "", err
	}
	shared, err := decodeStrict[capturedAssignmentRecoveryCue](answerBytes)
	if err != nil {
		return nil, "", errors.New("Review operator output lacks shared recovery authority")
	}
	switch shared.Response.ResponseSchema {
	case "chorus-review.assignment-recovery-response.v1", scopedAssignmentRecoveryResponse:
	default:
		return nil, "", errors.New("Review operator output lacks shared recovery authority")
	}
	return restoreSharedReviewSupplyWithRoute(reader, supports, ref, wire, assignment, shared)
}

// This is restoration of an already admitted typed value, not a second parse
// of the operator's exact response. The Review route is the failed call's
// captured target; the answer carries no new routing authority.
func restoreSharedReviewSupplyWithRoute(reader *store.Store, supports func(string, []string) bool, outputRef store.ContentRef, wire OperatorStageResponseV1, assignment AssignmentV1, answer capturedAssignmentRecoveryCue) (*operatorResult, string, error) {
	fail := func(reason string) (*operatorResult, string, error) {
		return nil, "", fmt.Errorf("accepted Review supply: %s", reason)
	}
	if answer.CueSchema != "chorus-review.cue-response.v2" || answer.InteractionRef != wire.InteractionRef || answer.Response.Action != "resolve_assignments" || wire.AdmissionFactRef == nil || wire.StructuredValueRef == nil || assignment.PredecessorAssignmentRef == nil {
		return fail("missing logged answer or assignment authority")
	}
	sourceRef := store.ContentRef{}
	matches := 0
	for _, action := range answer.Response.AssignmentActions {
		if action.Action == "operator_supply_response" && action.Preparation == wire.Preparation && action.TargetRef == "" && action.ResponseSHA256 != "" && action.AssignmentRef.BlobRef != "" {
			prior, readErr := readJSON[AssignmentV1](reader, action.AssignmentRef)
			if readErr == nil && prior.AssignmentRef == *assignment.PredecessorAssignmentRef {
				sourceRef = action.AssignmentRef
				matches++
			}
		}
	}
	if matches != 1 {
		return fail("answer has no unique supplied source")
	}
	predecessor, err := readJSON[AssignmentV1](reader, sourceRef)
	if err != nil || predecessor.AssignmentRef != *assignment.PredecessorAssignmentRef || predecessor.RoleID != assignment.RoleID {
		return fail("source assignment differs from selected repair")
	}
	if len(wire.SourceAttemptRefs) == 0 {
		return fail("failed source attempt missing")
	}
	last, err := readJSON[reviewAttemptWire](reader, wire.SourceAttemptRefs[len(wire.SourceAttemptRefs)-1])
	if err != nil || last.AssignmentRef != sourceRef || last.TargetRef != wire.SelectedTargetRef || !supports(last.TargetRef, assignment.RequiredDownstreamProjectionRefs) {
		return fail("captured call route differs from supplied response")
	}
	admission, err := readJSON[ModelCallAdmissionV1](reader, *wire.AdmissionFactRef)
	if err != nil || validateModelCallAdmission(admission) != nil || admission.Authorship != "operator" || admission.Outcome != "accepted" || admission.RequestRef != last.RequestRef || admission.DesignatedContentRef == nil || *admission.DesignatedContentRef != wire.ExactResponseRef || admission.StructuredValueRef == nil || *admission.StructuredValueRef != *wire.StructuredValueRef {
		return fail("selected response lacks its original operator admission")
	}
	structured, err := readJSON[review.Response](reader, *wire.StructuredValueRef)
	if err != nil || wire.StageSummary.ItemCount != len(structured.Findings) {
		return fail("stored structured Review value is not selected")
	}
	fact, err := readJSON[review.ParseFact](reader, wire.ParseFactRef)
	if err != nil || !fact.Parsed || fact.FindingCount != len(structured.Findings) {
		return fail("selected Review parse fact differs from stored value")
	}
	for _, action := range answer.Response.AssignmentActions {
		if action.AssignmentRef == sourceRef && action.Action == "operator_supply_response" && admission.DesignatedContentRef.BlobRef == "sha256:"+action.ResponseSHA256 {
			matches--
		}
	}
	if matches != 0 {
		return fail("operator digest or action differs from admitted content")
	}
	copy := structured
	return &operatorResult{Role: assignment.RoleID, InteractionRef: wire.InteractionRef, Ref: outputRef, SourceAttemptRefs: append([]store.ContentRef{}, wire.SourceAttemptRefs...), Preparation: wire.Preparation, DownstreamTargetRef: last.TargetRef, ExactResponseRef: wire.ExactResponseRef, ResponseContractRef: wire.CanonicalResponseContractRef, StructuredValueRef: *wire.StructuredValueRef, ParseFactRef: wire.ParseFactRef, FindingCount: len(copy.Findings), Parsed: &copy}, assignment.RoleID, nil
}
