package run

import "github.com/wikey/chorus-review/internal/store"

// assignmentRecoveryBriefV1 is a test-only typed decoder for the generic
// interaction brief. Production recovery emits genericBrief, not a separate
// stage-owned brief type.
type assignmentRecoveryBriefV1 struct {
	InteractionSchema string `json:"interaction_schema"`
	Label             struct {
		Type   string `json:"type"`
		Number int    `json:"number"`
	} `json:"label"`
	Target struct {
		InteractionRef string `json:"interaction_ref"`
	} `json:"target"`
	StageRef       string                    `json:"stage_ref"`
	FactsSchema    store.ContentRef          `json:"facts_schema"`
	Facts          assignmentRecoveryFactsV1 `json:"facts"`
	Choices        []interactionChoice       `json:"choices"`
	ResponseSchema store.ContentRef          `json:"response_schema"`
	EvidenceRefs   []ArtifactRef             `json:"evidence_refs"`
	DisplayPrompt  store.ContentRef          `json:"display_prompt"`
}
