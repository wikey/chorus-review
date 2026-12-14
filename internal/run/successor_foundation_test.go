package run

import (
	"encoding/json"
	"testing"

	productschema "github.com/wikey/chorus-review/schemas"
)

func TestProfileFreeSuccessorFoundationIsRegisteredAndClosed(t *testing.T) {
	want := map[string]string{
		"chorus-review.client-launch-profile.v2": "client-launch-profile-v2.schema.json",
		"chorus-review.target-catalog.v4":        "target-catalog-v4.schema.json",
		"chorus-review.executor-request.v7":      "executor-request-v7.schema.json",
		"chorus-review.review-attempt.v3":        "review-attempt-v3.schema.json",
	}
	for _, item := range SuccessorArtifacts {
		if schema, ok := want[item.ArtifactType]; ok {
			if item.Schema != schema {
				t.Fatalf("registration %#v does not own %s", item, schema)
			}
			delete(want, item.ArtifactType)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing successor registrations: %#v", want)
	}
	data, err := productschema.Read("review-attempt-v3.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err = json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	properties := schema["properties"].(map[string]any)
	trigger, ok := properties["pre_inference_failure"].(map[string]any)
	if !ok {
		t.Fatal("Review-attempt v3 does not own pre_inference_failure")
	}
	enum, _ := trigger["enum"].([]any)
	if len(enum) != 2 || enum[0] != "launch_refused" || enum[1] != "wiring_failure" {
		t.Fatalf("pre_inference_failure enum = %#v", enum)
	}
}
