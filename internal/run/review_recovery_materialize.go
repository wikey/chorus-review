package run

import (
	"github.com/wikey/chorus-review/internal/review"
	"github.com/wikey/chorus-review/internal/store"
)

// Review contributes its result parse and selected-output artifacts to the
// shared model-call recovery. Answer admission and routing live in the shared
// recovery path, not in Review-control role adjustment.
type OperatorStageResponseV1 struct {
	OperatorResponseSchema       string                 `json:"operator_response_schema"`
	AssignmentRef                store.ContentRef       `json:"assignment_ref"`
	InteractionRef               string                 `json:"interaction_ref"`
	Preparation                  string                 `json:"preparation"`
	AnswerRef                    store.ContentRef       `json:"answer_ref"`
	SourceAttemptRefs            []store.ContentRef     `json:"source_attempt_refs"`
	ExactResponseRef             store.ContentRef       `json:"exact_response_ref"`
	CanonicalResponseContractRef store.ContentRef       `json:"canonical_response_contract_ref"`
	StructuredValueRef           *store.ContentRef      `json:"structured_value_ref"`
	ParseFactRef                 store.ContentRef       `json:"parse_fact_ref"`
	AdmissionFactRef             *store.ContentRef      `json:"admission_fact_ref,omitempty"`
	SelectedTargetRef            string                 `json:"selected_target_ref,omitempty"`
	StageSummary                 operatorStageSummaryV1 `json:"stage_summary"`
}
type operatorStageSummaryV1 struct {
	State     string `json:"state"`
	ItemCount int    `json:"item_count"`
}

type admittedReviewRepair struct {
	action         reviewControlRoleAction
	exact          []byte
	fact           review.ParseFact
	parsed         *review.Response
	sourceAttempts []store.ContentRef
	assignmentRef  store.ContentRef
	admission      modelCallAdmissionResult
}
