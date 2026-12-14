package deliberate

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/wikey/chorus-review/internal/responsecontract"
	productschema "github.com/wikey/chorus-review/schemas"
)

const RawFindingBallotResponseV2 = "chorus-review.raw-finding-ballot-response.v2"

type RawFindingBallotResponse struct {
	Judgments []RawFindingJudgment `json:"judgments"`
}
type RawFindingJudgment struct {
	FindingRef  string                     `json:"finding_ref"`
	Disposition string                     `json:"disposition"`
	MajorEffort bool                       `json:"major_effort"`
	Rationale   string                     `json:"rationale"`
	Amendments  []FindingBoundaryAmendment `json:"amendments"`
}
type FindingBoundaryAmendment struct {
	Statement   string   `json:"statement"`
	Rationale   string   `json:"rationale"`
	FindingRefs []string `json:"finding_refs"`
}

// RawBallotLimitError retains the observed and allowed whole-ballot counts.
// It is diagnostic evidence, not permission to clip or admit an over-limit ballot.
type RawBallotLimitError struct {
	MajorEffortSelections    int `json:"major_effort_selections"`
	MaxMajorEffortSelections int `json:"max_major_effort_selections"`
	BoundaryAmendments       int `json:"boundary_amendments"`
	MaxBoundaryAmendments    int `json:"max_boundary_amendments"`
}

func (e *RawBallotLimitError) Error() string {
	violations := []string{}
	if e.MajorEffortSelections > e.MaxMajorEffortSelections {
		violations = append(violations, fmt.Sprintf("major-effort selections: %d > %d", e.MajorEffortSelections, e.MaxMajorEffortSelections))
	}
	if e.BoundaryAmendments > e.MaxBoundaryAmendments {
		violations = append(violations, fmt.Sprintf("boundary amendments: %d > %d", e.BoundaryAmendments, e.MaxBoundaryAmendments))
	}
	return "raw ballot exceeds captured whole-ballot limits (" + strings.Join(violations, "; ") + ")"
}

// DecodeRawFindingBallot is model-boundary admission; downstream structural
// construction consumes the admitted typed value and never invokes it again.
func DecodeRawFindingBallot(data []byte, inventory []string, maxEffort, maxAmendments int) (RawFindingBallotResponse, error) {
	if err := ValidateFramingJSON(data); err != nil {
		return RawFindingBallotResponse{}, err
	}
	return DecodeAdmittedRawFindingBallot(data, inventory, maxEffort, maxAmendments)
}

// DecodeAdmittedRawFindingBallot uses the same body already checked for member
// uniqueness and UTF-8 at its ingress and keeps the captured ballot policy.
func DecodeAdmittedRawFindingBallot(data []byte, inventory []string, maxEffort, maxAmendments int) (RawFindingBallotResponse, error) {
	var value RawFindingBallotResponse
	shape, err := productschema.Read("raw-finding-ballot-response-v2.schema.json")
	if err != nil {
		return RawFindingBallotResponse{}, err
	}
	if err := responsecontract.Decode(shape, data, &value); err != nil {
		return RawFindingBallotResponse{}, err
	}
	return value, validateRawFindingJudgments(value, inventory, maxEffort, maxAmendments)
}
func ValidateRawFindingBallot(value RawFindingBallotResponse, inventory []string, maxEffort, maxAmendments int) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = DecodeRawFindingBallot(data, inventory, maxEffort, maxAmendments)
	return err
}
func validateRawFindingJudgments(value RawFindingBallotResponse, inventory []string, maxEffort, maxAmendments int) error {
	if len(inventory) == 0 || len(value.Judgments) != len(inventory) || maxEffort < 0 || maxAmendments < 0 {
		return errors.New("raw ballot requires complete nonempty coverage and captured limits")
	}
	known := make(map[string]bool, len(inventory))
	for _, ref := range inventory {
		if strings.TrimSpace(ref) == "" || known[ref] {
			return errors.New("invalid raw ballot finding inventory")
		}
		known[ref] = true
	}
	effort, amendments := 0, 0
	for i, judgment := range value.Judgments {
		if judgment.FindingRef != inventory[i] {
			return fmt.Errorf("raw ballot finding order or coverage differs at %d", i)
		}
		if strings.TrimSpace(judgment.Rationale) == "" {
			return errors.New("raw ballot rationale is empty")
		}
		if judgment.MajorEffort {
			effort++
		}
		amendments += len(judgment.Amendments)
		for _, amendment := range judgment.Amendments {
			if strings.TrimSpace(amendment.Statement) == "" || strings.TrimSpace(amendment.Rationale) == "" {
				return errors.New("raw ballot amendment lacks statement or rationale")
			}
			for _, ref := range amendment.FindingRefs {
				if !known[ref] {
					return errors.New("raw ballot amendment cites an unknown finding")
				}
			}
		}
	}
	if effort > maxEffort || amendments > maxAmendments {
		return &RawBallotLimitError{MajorEffortSelections: effort, MaxMajorEffortSelections: maxEffort, BoundaryAmendments: amendments, MaxBoundaryAmendments: maxAmendments}
	}
	return nil
}
