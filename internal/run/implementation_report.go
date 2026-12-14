package run

import (
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

const implementationReportBriefV2 = "chorus-review.implementation-report-brief.v2"
const implementationReportOutcomeV2 = "chorus-review.implementation-report-outcome.v2"

type implementationReportBriefWireV2 struct {
	Schema                 string                         `json:"schema"`
	InteractionRef         string                         `json:"interaction_ref"`
	StageRef               string                         `json:"stage_ref"`
	StepRef                string                         `json:"step_ref"`
	Family                 string                         `json:"family"`
	ImplementationBriefRef store.ContentRef               `json:"implementation_brief_ref"`
	Obligations            []deliberate.BriefObligationV3 `json:"obligations"`
	Risks                  []deliberate.BriefRiskV3       `json:"risks"`
	Actions                []string                       `json:"actions"`
	DisplayPrompt          store.ContentRef               `json:"display_prompt"`
	ResponseSchema         store.ContentRef               `json:"response_schema"`
}
