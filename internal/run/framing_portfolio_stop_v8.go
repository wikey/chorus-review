package run

import (
	"github.com/wikey/chorus-review/internal/store"
)

type problemPortfolioStopWireV1 struct {
	Schema      string             `json:"outcome_schema"`
	Action      string             `json:"action"`
	Result      string             `json:"result"`
	FactsRef    store.ContentRef   `json:"facts_ref"`
	ResponseRef store.ContentRef   `json:"response_ref"`
	ResultRefs  []store.ContentRef `json:"result_refs"`
}
