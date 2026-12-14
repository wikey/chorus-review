package review

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
)

func TestFramedGeneralHasOnlyAuthorizedStructuralException(t *testing.T) {
	data, err := os.ReadFile("../../schemas/generation/v4-option-candidates-framed-general-v1.shared.schema.json")
	var value map[string]any
	if err == nil {
		err = json.Unmarshal(data, &value)
	}
	if err != nil {
		t.Fatal(err)
	}
	stripSchemaAnnotations(value)
	properties := value["properties"].(map[string]any)
	candidates := properties["candidates"].(map[string]any)
	items := candidates["items"].(map[string]any)
	stress := items["properties"].(map[string]any)["stress_dimension_refs"].(map[string]any)
	if stress["minItems"] != float64(1) {
		t.Fatalf("authorized minItems=%v", stress["minItems"])
	}
	delete(stress, "minItems")
	predecessorShape, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(predecessorShape)
	if hex.EncodeToString(sum[:]) != "14729ffb9453f9d766ca67c965b2d825208fd5d25f80d7144e86467a980356c1" {
		t.Fatalf("framed-general has another structural change: %x", sum)
	}
}

func TestReviewBehaviorManifestInvokesProductionCanonicalDecoder(t *testing.T) {
	data, err := os.ReadFile("../../testdata/response-contract-parity/behavior-manifest-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Contexts []struct {
			ContextRef string `json:"context_ref"`
			Fixtures   []struct {
				ID      string `json:"id"`
				Outcome string `json:"outcome"`
			} `json:"fixtures"`
		} `json:"contexts"`
	}
	if err = json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	executed := 0
	for _, context := range manifest.Contexts {
		if context.ContextRef != "review.v1" {
			continue
		}
		for _, fixture := range context.Fixtures {
			content, accepted := []byte(`{"findings":[]}`), fixture.Outcome == "accepted"
			switch fixture.ID {
			case "review-canonical-accept-empty":
				content = []byte(`{"findings":[]}`)
			case "review-canonical-reject-unknown":
				content = []byte(`{"findings":[],"unknown":true}`)
			default:
				t.Fatalf("unknown Review fixture %s", fixture.ID)
			}
			fact, value := Decode(content)
			if fact.Parsed != accepted || (value != nil) != accepted {
				t.Fatalf("%s fact=%#v value=%#v", fixture.ID, fact, value)
			}
			executed++
		}
	}
	if executed != 2 {
		t.Fatalf("Review fixtures=%d, want 2", executed)
	}
}
