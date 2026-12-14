package deliberate

import (
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/normalize"
)

type behaviorFixtureManifest struct {
	Contexts []struct {
		ContextRef string `json:"context_ref"`
		Fixtures   []struct {
			ID      string `json:"id"`
			Outcome string `json:"outcome"`
		} `json:"fixtures"`
	} `json:"contexts"`
}

func selectedFixturePolicy(t *testing.T, context string) catalog.SemanticPolicy {
	t.Helper()
	_, data, _, err := catalog.SemanticPolicyForContext(context)
	if err != nil {
		t.Fatal(err)
	}
	var policy catalog.SemanticPolicy
	if err = json.Unmarshal(data, &policy); err != nil {
		t.Fatal(err)
	}
	return policy
}

func fixtureCandidate(emphasis string, refs ...string) CandidateValue {
	return CandidateValue{Title: "candidate", ImplementationPathSummary: "path", StressDimensionRefs: append([]string{}, refs...), Emphasis: emphasis, Tradeoffs: []string{"tradeoff"}, ExpectedChanges: []string{"change"}, VerificationExpectations: []string{"verify"}, ResidualRisks: []string{}, SourceRefs: []string{"source"}}
}

func executeBehaviorFixture(t *testing.T, id string) error {
	t.Helper()
	switch id {
	case "grouping-accept-partition", "grouping-reject-unknown-alias", "grouping-reject-partial":
		findings := normalize.Result{Findings: []normalize.Finding{{StableFindingRef: "finding-1", CanonicalizedFields: map[string]any{"finding_type": "defect"}}}}
		response := GroupingResponse{Units: []GroupingUnitResponse{{FindingAliases: []string{"F-000001"}, CanonicalConcern: "concern", GroupingBasis: "basis"}}}
		if id == "grouping-reject-unknown-alias" {
			response.Units[0].FindingAliases[0] = "F-999999"
		}
		if id == "grouping-reject-partial" {
			findings.Findings = append(findings.Findings, normalize.Finding{StableFindingRef: "finding-2", CanonicalizedFields: map[string]any{"finding_type": "defect"}})
		}
		_, err := Group(findings, response)
		return err
	case "ballot-accept-complete", "ballot-reject-unknown-unit", "ballot-reject-major-effort-limit":
		units := []Unit{{UnitRef: "unit-000001"}}
		response := BallotResponse{Positions: []BallotPosition{{UnitRef: "unit-000001", Disposition: "build", Rationale: "reason"}}, BoundaryAmendments: []BoundaryAmendment{}}
		majorLimit := 1
		if id == "ballot-reject-unknown-unit" {
			response.Positions[0].UnitRef = "unit-999999"
		}
		if id == "ballot-reject-major-effort-limit" {
			response.Positions[0].MajorEffort = true
			majorLimit = 0
		}
		_, err := ValidateBallot(response, "role", units, majorLimit, 1)
		return err
	case "implicit-accept-open", "implicit-reject-arbitrary-emphasis", "implicit-reject-duplicate-dimension-ref":
		response := CandidateResponse{StressDimensions: []Dimension{{DimensionRef: "d", GroupRef: ImplicitGroupRef, Kind: "shared_frame", Statement: "dimension", EvidenceRefs: []string{"finding"}}}, Candidates: []CandidateValue{fixtureCandidate(SlotOpen, "d")}}
		if id == "implicit-reject-arbitrary-emphasis" {
			response.Candidates[0].Emphasis = "arbitrary"
		}
		if id == "implicit-reject-duplicate-dimension-ref" {
			second := response.StressDimensions[0]
			second.Statement = "different"
			response.StressDimensions = append(response.StressDimensions, second)
		}
		_, err := ValidateImplicitCandidates(response, ImplicitGroupRef, "role", 0, map[string]bool{"finding": true}, map[string]bool{"source": true}, selectedFixturePolicy(t, catalog.ContextOptionCandidatesImplicit))
		return err
	case "general-accept-arbitrary-emphasis", "general-reject-three-candidates", "general-reject-unknown-dimension":
		response := CandidateResponse{Candidates: []CandidateValue{fixtureCandidate("arbitrary", "d")}}
		if id == "general-reject-three-candidates" {
			response.Candidates = append(response.Candidates, fixtureCandidate("second", "d"), fixtureCandidate("third", "d"))
		}
		if id == "general-reject-unknown-dimension" {
			response.Candidates[0].StressDimensionRefs = []string{"unknown"}
		}
		_, err := ValidateCandidates(response, "group", "role", 0, []Dimension{{DimensionRef: "d"}}, map[string]bool{"source": true}, selectedFixturePolicy(t, catalog.ContextOptionCandidatesGeneral))
		return err
	case "assigned-accept-focused-integrated", "assigned-reject-two-focused", "assigned-reject-partial-integrated-coverage":
		dimensions := []Dimension{{DimensionRef: "d1"}, {DimensionRef: "d2"}, {DimensionRef: "d3"}}
		response := CandidateResponse{Candidates: []CandidateValue{fixtureCandidate(SlotFocused, "d2"), fixtureCandidate("integrated", "d1", "d2", "d3")}}
		if id == "assigned-reject-two-focused" {
			response.Candidates[1] = fixtureCandidate(SlotFocused, "d2")
		}
		if id == "assigned-reject-partial-integrated-coverage" {
			response.Candidates[1].StressDimensionRefs = []string{"d1", "d2"}
		}
		_, err := ValidateAssignedCandidates(response, "group", "role", 0, dimensions, "d2", map[string]bool{"source": true}, selectedFixturePolicy(t, catalog.ContextOptionCandidatesAssigned))
		return err
	case "evaluation-accept-complete", "evaluation-reject-partial", "evaluation-reject-unknown-candidate":
		candidate := Candidate{CandidateRef: "candidate-000001"}
		classifications := map[string]string{}
		for _, criterion := range RubricCriteria() {
			classifications[criterion] = "yes"
		}
		response := EvaluationResponse{Evaluations: []Evaluation{{CandidateRef: candidate.CandidateRef, Classifications: classifications, Rationale: "reason"}}}
		if id == "evaluation-reject-partial" {
			delete(response.Evaluations[0].Classifications, RubricCriteria()[0])
		}
		if id == "evaluation-reject-unknown-candidate" {
			response.Evaluations[0].CandidateRef = "candidate-999999"
		}
		_, err := ValidateEvaluations(response, []Candidate{candidate})
		return err
	}
	return errors.New("unknown fixture id")
}

func TestVersionedBehaviorManifestInvokesProductionSemanticValidators(t *testing.T) {
	data, err := os.ReadFile("../../testdata/response-contract-parity/behavior-manifest-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest behaviorFixtureManifest
	if err = json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, context := range manifest.Contexts {
		if context.ContextRef == catalog.ContextReview {
			continue
		}
		for _, fixture := range context.Fixtures {
			err = executeBehaviorFixture(t, fixture.ID)
			if (err == nil) != (fixture.Outcome == "accepted") {
				t.Fatalf("%s outcome=%s err=%v", fixture.ID, fixture.Outcome, err)
			}
			count++
		}
	}
	if count != 18 {
		t.Fatalf("executed fixtures=%d, want 18", count)
	}
}
