package request

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	productschema "github.com/wikey/chorus-review/schemas"
)

func TestSuccessorProjectionAndResponseInventoryStayOutsideAllRenderedParts(t *testing.T) {
	input := successorConstructionInput(t)
	envelope, _, err := BuildForRoleV3(input)
	if err != nil {
		t.Fatal(err)
	}
	forbidden := [][]byte{
		input.CanonicalSchema,
		input.GenerationProjection.GenerationSchema,
		[]byte(input.GenerationProjection.ProjectionRef),
		[]byte(input.GenerationProjection.CanonicalSHA256),
		[]byte(input.GenerationProjection.GenerationSchemaSHA256),
		[]byte("generation_projection"),
		[]byte("finding_type"),
		[]byte("context_ref"),
		[]byte("context_reference"),
	}
	parts := append(append([]PartV2{}, envelope.ReusablePrefixParts...), envelope.RequestSuffixParts...)
	for _, token := range forbidden {
		if bytes.Contains(envelope.RenderedRequest, token) {
			t.Fatalf("rendered request contains %q", token)
		}
		for _, part := range parts {
			if part.Kind != PartKindSourceContent && bytes.Contains(part.Content, token) {
				t.Fatalf("part %s contains %q", part.PartRef, token)
			}
		}
	}
}

func TestResponseContractValidationFailsClosedOnEveryIdentityAndEnforcementMismatch(t *testing.T) {
	target := catalog.ResolvedTarget{TargetRef: "fixture", WiringKind: "in_process_fixture", Model: "fixture"}
	envelope, _, err := BuildForRoleV3(successorConstructionInput(t))
	if err != nil {
		t.Fatal(err)
	}
	target = envelope.Target
	base, _ := json.Marshal(envelope.ResponseContract)
	mutate := func(name string, change func(*ResponseContract)) {
		t.Run(name, func(t *testing.T) {
			var contract ResponseContract
			if err := json.Unmarshal(base, &contract); err != nil {
				t.Fatal(err)
			}
			change(&contract)
			if err := ValidateResponseContract(contract, target); err == nil {
				t.Fatal("changed contract passed validation")
			}
		})
	}
	mutate("missing", func(c *ResponseContract) { c.GenerationProjection = nil })
	mutate("parent canonical digest", func(c *ResponseContract) { c.SHA256 = "sha256:" + zeros64 })
	mutate("nested canonical digest", func(c *ResponseContract) { c.GenerationProjection.CanonicalSHA256 = "sha256:" + zeros64 })
	mutate("projection ref", func(c *ResponseContract) { c.GenerationProjection.ProjectionRef = "grouping-response-v1-shared" })
	mutate("generation digest", func(c *ResponseContract) { c.GenerationProjection.GenerationSchemaSHA256 = "sha256:" + zeros64 })
	mutate("generation bytes", func(c *ResponseContract) { c.GenerationProjection.GenerationSchema = []byte(`{}`) })
	mutate("foreign enforcement", func(c *ResponseContract) { c.GenerationProjection.Enforcement = "strict_prefer" })
	mutate("unknown artifact", func(c *ResponseContract) { c.ArtifactType = "chorus-review.unknown.v1" })
}

func mustSchema(t *testing.T, name string) []byte {
	t.Helper()
	data, err := productschema.Read(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

const zeros64 = "0000000000000000000000000000000000000000000000000000000000000000"
