package request

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/responsecontract"
	productschema "github.com/wikey/chorus-review/schemas"
)

func Test051ExecutorRegistrySchemaRetirement(t *testing.T) {
	value, wire, err := BuildSemanticQuestionsV8(questionInput051(t))
	if err != nil {
		t.Fatal(err)
	}
	executorSchema, err := productschema.Read("executor-request-v8.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	bindingSchema, err := productschema.Read("model-call-context-binding-v3.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	bindingBytes, err := json.Marshal(value.ResponseContract.ModelCallBinding)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeExecutorRequestV8(wire); err != nil {
		t.Fatalf("native request seed: %v", err)
	}
	for _, pair := range []struct{ schema, value []byte }{{executorSchema, wire}, {bindingSchema, bindingBytes}} {
		if _, err := responsecontract.Validate(pair.schema, pair.value); err != nil {
			t.Fatalf("native schema seed: %v", err)
		}
	}
	decode := func(data []byte) map[string]any {
		t.Helper()
		var out map[string]any
		if err := json.Unmarshal(data, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	encode := func(value any) []byte {
		t.Helper()
		out, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	standalone := decode(bindingSchema)
	delete(standalone, "$id")
	delete(standalone, "$schema")
	embedded := decode(executorSchema)["$defs"].(map[string]any)["modelCallBinding"]
	embedded = decode(bytes.ReplaceAll(encode(embedded), []byte("#/$defs/modelCallBinding/$defs/"), []byte("#/$defs/")))
	if !reflect.DeepEqual(standalone, embedded) {
		t.Fatal("embedded and standalone binding contracts differ")
	}
	t.Run("retired role field", func(t *testing.T) {
		fields := decode(wire)
		if _, ok := fields["proposal_role_instruction_ref"]; ok {
			t.Fatal("native request produced retired role metadata")
		}
		fields["proposal_role_instruction_ref"] = contentRefForTest([]byte("donor"))
		if _, err := DecodeExecutorRequestV8(encode(fields)); err == nil || !strings.Contains(err.Error(), `unknown field "proposal_role_instruction_ref"`) {
			t.Fatalf("retired metadata did not reach JSON field refusal: %v", err)
		}
		if _, err := responsecontract.Validate(executorSchema, encode(fields)); err == nil {
			t.Fatal("external schema accepted retired role metadata")
		}
		if _, ok := decode(executorSchema)["properties"].(map[string]any)["proposal_role_instruction_ref"]; ok {
			t.Fatal("executor schema still declares retired role metadata")
		}
	})
	for _, context := range []string{"framing_single_proposal.v1", "framing_counsel.v1", "framing_unit_factor.v1"} {
		t.Run(context, func(t *testing.T) {
			binding := decode(bindingBytes)
			binding["context_ref"] = context
			parts := binding["semantic_prompt_parts"].([]any)
			if context != "framing_unit_factor.v1" {
				persona := decode(encode(parts[0]))
				persona["kind"] = "persona"
				role := map[string]any{"kind": "role-instruction", "identity": "role-instruction:donor@sha256:" + strings.Repeat("0", 64), "sha256": "sha256:" + strings.Repeat("0", 64)}
				binding["semantic_prompt_parts"] = []any{persona, parts[0], role, parts[1], parts[2]}
			}
			if _, err := responsecontract.Validate(bindingSchema, encode(binding)); err == nil {
				t.Fatal("binding schema accepted retired context")
			}
		})
	}
}
