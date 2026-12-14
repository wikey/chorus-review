package managedfixture

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
)

// This example covers only the captured fixture seed and its original ballots.
func fixtureSemanticQuestions(value request.ExecutorRequestV7) ([]byte, error) {
	task, err := fixtureTask(value, "question-generation-task:")
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(task)
	if err != nil {
		return nil, err
	}
	var packet request.SemanticQuestionsTaskInput
	if err = json.Unmarshal(data, &packet); err != nil {
		return nil, err
	}
	finding, planAlias, err := fixtureOriginalBallotContext(value, packet)
	if err != nil {
		return nil, err
	}
	// Declared fixture configuration variant for the one-invocation boundary
	// journeys: a run whose captured profile identity selects the valid-empty
	// Questions variant still receives and checks its real ballot inputs, then
	// a healthy original result presents no questions. The engine completes
	// the Questions step without an operator interaction and the same
	// invocation settles Counsel. The branch keys only on captured request
	// content; the responder holds no ambient or mutable authority.
	if value.ProfileID == "aria-questions-empty" {
		return json.Marshal(map[string]any{"questions": []any{}})
	}
	positions := []any{}
	for _, ballot := range packet.Ballots {
		positions = append(positions, map[string]any{"role_ref": ballot.RoleRef, "ballot_refs": []string{ballot.Alias}, "position": "The captured plan needs a bounded deterministic verification check; this ballot does not claim a code defect or completed implementation.", "qualifications": []string{"The ballot identifies the missing check, not an operator choice of verification scope."}})
	}

	return json.Marshal(map[string]any{"questions": []any{map[string]any{
		"question_ref": "fixture-verification-scope", "text": "Is repeatability the intended verification scope, or should the check also compare the finding and source quote with an independently fixed expectation?",
		"premise":           "The fixture's deterministic-evidence goal may require repeatability alone or repeatability plus reference correctness.",
		"asking_now_reason": "The plan names a correction but no verification method; the intended evidence standard changes the work needed to close that gap.",
		"finding_refs":      []string{finding}, "support_refs": []string{"finding:" + finding, planAlias},
		"offered_outcomes": []any{
			map[string]any{"outcome_ref": "fixture-repeatability", "stance": "Check repeatability of identical captured inputs.", "consequences": []string{"Compare repeated normalized findings and their evidence."}, "conditions": []string{"Reference correctness is checked separately."}, "uncertainty": "Repeated runs may reproduce the same error."},
			map[string]any{"outcome_ref": "fixture-reference-correctness", "stance": "Also compare the finding and source quote with an independently fixed expectation.", "consequences": []string{"Author and maintain a separate expected result alongside repeat-run checks."}, "conditions": []string{"Fix the expectation independently of the candidate's output."}, "uncertainty": "The captured plan does not establish the cost of maintaining that expectation."},
		}, "role_positions": positions, "dependencies": []any{},
	}}})
}
func fixtureOriginalBallotContext(value request.ExecutorRequestV7, packet request.SemanticQuestionsTaskInput) (string, string, error) {
	if len(packet.Findings) != 1 || len(packet.Ballots) == 0 {
		return "", "", fmt.Errorf("unsupported fixture Questions packet")
	}
	finding, err := fixtureSelectedFinding(value, map[string]any{"finding_refs": []any{packet.Findings[0].Finding.StableFindingRef}})
	if err != nil {
		return "", "", err
	}
	var expected deliberate.RawFindingBallotResponse
	ballotRequest := value
	ballotRequest.RequestSuffixParts = append([]request.PartV2{}, value.RequestSuffixParts...)
	ballotTask, _ := json.Marshal(map[string]any{"finding_refs": []string{finding}})
	ballotRequest.RequestSuffixParts[0] = request.PartV2{Kind: request.PartKindSourceContent, PartRef: "ballot-task:fixture", Content: ballotTask}
	expectedWire, err := fixtureBallot(ballotRequest)
	if err != nil {
		return "", "", err
	}
	if err = json.Unmarshal(expectedWire, &expected); err != nil {
		return "", "", err
	}
	for _, ballot := range packet.Ballots {
		if !reflect.DeepEqual(ballot.Response, expected) {
			return "", "", fmt.Errorf("unsupported fixture Questions ballot reasoning")
		}
	}
	planAlias := ""
	for _, alias := range value.SourceAliases {
		if alias.SourceRef == "plan" {
			planAlias = "source:" + alias.Alias
			break
		}
	}
	if _, found := packet.SupportAliases[planAlias]; !found {
		return "", "", fmt.Errorf("fixture Questions lacks its recorded plan alias")
	}
	return finding, planAlias, nil
}
