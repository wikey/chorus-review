package catalog

import (
	"fmt"
	"strings"
	"testing"
)

// TestInitialContractsRefuseACompatibilityGenerationTheInstalledBundleLacks
// is the D3 compatibility witness: a capture selects its interaction contract
// generation by the captured run identity, and the compatibility owner
// refuses an installed bundle that lacks the selected generation rather than
// reviving a retired one.
func TestInitialContractsRefuseACompatibilityGenerationTheInstalledBundleLacks(t *testing.T) {
	files := map[string][]byte{
		"share/chorus-review/schemas/review-response-v1.schema.json":         readPreparationProductFile(t, "schemas/review-response-v1.schema.json"),
		"share/chorus-review/schemas/review-control-facts-v2.schema.json":    readPreparationProductFile(t, "schemas/review-control-facts-v2.schema.json"),
		"share/chorus-review/schemas/review-control-response-v1.schema.json": readPreparationProductFile(t, "schemas/review-control-response-v1.schema.json"),
	}
	session := &InstalledSession{ReadMember: func(name string) ([]byte, error) {
		data, ok := files[name]
		if !ok {
			return nil, fmt.Errorf("bundle member %q is not selected", name)
		}
		return append([]byte{}, data...), nil
	}}
	if _, err := loadInitialContracts(session, []byte("display")); err == nil {
		t.Fatal("capture accepted an installed bundle that lacks the completion contract generation")
	}
}

// TestInitialContractsCarryTheCompletionGeneration verifies the selected
// generation's bytes: the retained family contract stays installed unchanged
// for supported pending runs, while the completion generation's response
// contract retires the final approval requirement.
func TestInitialContractsCarryTheCompletionGeneration(t *testing.T) {
	session := preparationSession(t, nil)
	contracts, err := loadInitialContracts(session, []byte("display"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(contracts.ResolutionResponse), "approve_review") || !strings.Contains(string(contracts.ResolutionResponse), "chorus-review.review-control-response.v1") {
		t.Fatal("retained response contract changed: supported pending captures must keep their byte-identical contract")
	}
	if strings.Contains(string(contracts.CompletionResponse), "approve_review") || !strings.Contains(string(contracts.CompletionResponse), "chorus-review.review-control-response.v2") {
		t.Fatal("completion generation response contract still admits the retired approval")
	}
	if strings.Contains(string(contracts.CompletionFacts), "approval_available") || !strings.Contains(string(contracts.CompletionFacts), "chorus-review.review-control-facts.v3") {
		t.Fatal("completion generation facts contract still advertises the retired approval")
	}
	if !strings.Contains(string(contracts.ResolutionFacts), "approval_available") || !strings.Contains(string(contracts.ResolutionFacts), "chorus-review.review-control-facts.v2") {
		t.Fatal("retained facts contract changed: supported pending captures must keep their byte-identical contract")
	}
}
