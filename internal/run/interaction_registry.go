package run

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/catalog"
)

type InteractionDefinition struct {
	Label, Class, FactsArtifact, ResponseArtifact, AnswerArtifact string
	CompleteRepair, ProductOwnedChoice                            bool
}

var InteractionRegistry = []InteractionDefinition{
	{"assignment_recovery", "recovery", "chorus-review.assignment-recovery-facts.v1", "chorus-review.assignment-recovery-response.v1", "chorus-review.cue-response.v2", true, false},
	{nativeOnwardPresentation, "operator_choice", nativeOnwardFactsSchema, nativeOnwardResponseSchema, "chorus-review.cue-response.v2", false, true},
	{"review_control", "recovery", "chorus-review.review-control-facts.v2", "chorus-review.review-control-response.v1", "chorus-review.cue-response.v2", true, false},
	{"decision_frame", "operator_choice", "chorus-review.framing-interaction-facts.v1", "chorus-review.decision-frame-response.v1", "chorus-review.cue-response.v2", false, true},
	{"option_choice", "operator_choice", "chorus-review.option-choice-facts.v1", "chorus-review.option-choice-response.v1", "chorus-review.cue-response.v2", false, true},
	{"implementation_disposition", "operator_choice", "chorus-review.implementation-disposition-facts.v1", "chorus-review.disposition-response.v1", "chorus-review.cue-response.v2", false, true},
	{"terminal_response", "operator_choice", "chorus-review.terminal-response-facts.v1", "chorus-review.terminal-response.v1", "chorus-review.cue-response.v2", false, true},
}

// reviewControlContractGeneration names one captured generation of the
// retained review_control interaction contract. The generation is selected
// at capture time by the run's captured graph identity, the sole flow
// discriminator: the completion identity's generation retires the final
// approval requirement from the presentation actions, facts, response
// contract, and display instructions, while runs captured under the earlier
// identity keep the retained family contract unchanged for their supported
// pending interactions.
type reviewControlContractGeneration struct {
	FactsType        string
	ResponseType     string
	AdvertiseApprove bool
}

func reviewControlContractGenerationFor(graphIdentity string) (reviewControlContractGeneration, error) {
	switch graphIdentity {
	case RunReviewCompletionGraphIdentityV1, RunChosenAnswersGraphIdentityV1:
		return reviewControlContractGeneration{FactsType: ReviewControlFactsArtifactV3, ResponseType: ReviewControlResponseV2}, nil
	case "":
		return reviewControlContractGeneration{FactsType: ReviewControlFactsArtifactV1, ResponseType: ReviewControlResponseV1, AdvertiseApprove: true}, nil
	default:
		return reviewControlContractGeneration{}, fmt.Errorf("captured graph identity %q has no review-control interaction contract", graphIdentity)
	}
}

// capturedReviewControlContractBytes selects the review-control interaction
// contract bytes a capture records, by the same captured graph identity the
// capture writes into its run_created facts.
func capturedReviewControlContractBytes(contracts catalog.ContractBytes, graphIdentity string) (facts, response []byte, err error) {
	switch graphIdentity {
	case RunReviewCompletionGraphIdentityV1, RunChosenAnswersGraphIdentityV1:
		return contracts.CompletionFacts, contracts.CompletionResponse, nil
	case "":
		return contracts.ResolutionFacts, contracts.ResolutionResponse, nil
	default:
		return nil, nil, fmt.Errorf("captured graph identity %q has no review-control interaction contract", graphIdentity)
	}
}

// reviewControlResponseSchemaType reads the response type a captured
// review-control response contract declares for itself, so admission binds
// the expected answer type to the run's byte-identical captured contract
// rather than to a single global constant.
func reviewControlResponseSchemaType(shape []byte) (string, error) {
	var wire struct {
		Properties struct {
			ResponseSchema struct {
				Const string `json:"const"`
			} `json:"response_schema"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(shape, &wire); err != nil || wire.Properties.ResponseSchema.Const == "" {
		return "", errors.New("captured review-control response contract lacks its response type")
	}
	return wire.Properties.ResponseSchema.Const, nil
}

// isReviewControlResponseType reports whether a value is one of the closed
// review-control response generation types an admitted cue may carry.
func isReviewControlResponseType(value string) bool {
	return value == ReviewControlResponseV1 || value == ReviewControlResponseV2
}

func registeredInteraction(label string) bool {
	for _, item := range InteractionRegistry {
		if item.Label == label {
			return true
		}
	}
	return false
}
