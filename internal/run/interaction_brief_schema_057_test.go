package run

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/wikey/chorus-review/internal/store"
)

func fixtureInteractionBriefSchema057(t *testing.T, installed string) string {
	t.Helper()
	if installed == "" {
		return productTestPath(t, "schemas/interaction-brief-v2.schema.json")
	}
	return filepath.Join(filepath.Dir(filepath.Dir(installed)), "share/chorus-review/schemas/interaction-brief-v2.schema.json")
}

func checkInteractionBriefSchema057(t *testing.T, schemaPath string, raw []byte, want string) {
	t.Helper()
	schema, err := jsonschema.NewCompiler().Compile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	facts, _ := value["facts"].(map[string]any)
	if facts["facts_schema"] != want {
		t.Fatalf("fixture facts schema = %v, want %s", facts["facts_schema"], want)
	}
	if err := schema.Validate(value); err != nil {
		t.Fatalf("%s refuses emitted %s: %v", schemaPath, want, err)
	}
	for _, wrong := range []string{"chorus-review.unregistered-facts.v99", "chorus-review.review-control-facts.v2"} {
		facts["facts_schema"] = wrong
		if err := schema.Validate(value); err == nil {
			t.Fatalf("accepted facts with the wrong discriminator %q", wrong)
		}
	}
	facts["facts_schema"] = want
	facts["unregistered_field"] = true
	if err := schema.Validate(value); err == nil {
		t.Fatal("accepted facts with an extra field")
	}
}

// A closed wire example of the historical recovery shape. It proves schema
// compatibility, not execution of a historical platform or producer.
func TestPackagedHistoricalRecoveryBriefSchema057(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	const legacyFacts = "chorus-review.assignment-recovery-facts.v1"
	facts := assignmentRecoveryFactsV1{FactsSchema: legacyFacts, InteractionRef: "interaction-000001", WaveRef: "review-wave-0001", StopAvailable: true, AvailableActions: []string{"retry_same_target", "operator_supply_response", "dispatch_target"}, Unresolved: []assignmentRecoveryAssignmentFactsV1{{
		AssignmentID: "assignment-000001", AssignmentRef: ref, Reason: "malformed", SourceAttemptRefs: []store.ContentRef{ref}, CurrentTargetRef: "primary", CompatibleTargetRefs: []string{"primary", "alternate"}, AvailableActions: []string{"retry_same_target", "operator_supply_response", "dispatch_target"},
	}}}
	brief := genericBrief{InteractionSchema: InteractionBriefArtifactV2, StageRef: "review", Facts: facts, FactsSchema: ref, ResponseSchema: ref, Choices: []interactionChoice{}, EvidenceRefs: []ArtifactRef{}, DisplayPrompt: ref}
	brief.Label.Type, brief.Label.Number = "assignment_recovery", 1
	brief.Target.InteractionRef = facts.InteractionRef
	raw, err := json.Marshal(brief)
	if err != nil {
		t.Fatal(err)
	}
	checkInteractionBriefSchema057(t, fixtureInteractionBriefSchema057(t, os.Getenv("CHORUS057_CATALOG_CLI")), raw, legacyFacts)
}
