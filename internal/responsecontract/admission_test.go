package responsecontract

import (
	"strings"
	"testing"
)

type fixture struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

var fixtureSchema = []byte(`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"required":["kind","name"],"properties":{"kind":{"const":"ok"},"name":{"type":"string","minLength":1}}}`)

type observedTypedDecode struct{ called bool }

func (v *observedTypedDecode) UnmarshalJSON([]byte) error {
	v.called = true
	return nil
}

func TestDecodeAppliesExactSchemaBeforeTypedUse(t *testing.T) {
	var observed observedTypedDecode
	if err := Decode(fixtureSchema, []byte(`{"kind":"wrong","name":"value"}`), &observed); err == nil || observed.called || !strings.Contains(err.Error(), "response schema rejection") {
		t.Fatalf("canonical rejection reached typed decoder: called=%v err=%v", observed.called, err)
	}
	if err := Decode(fixtureSchema, []byte(`{"kind":"ok","name":"value"}`), &observed); err != nil || !observed.called {
		t.Fatalf("canonical success skipped typed decoder: called=%v err=%v", observed.called, err)
	}
	var value fixture
	if err := Decode(fixtureSchema, []byte(`{"kind":"ok","name":"value"}`), &value); err != nil || value.Name != "value" {
		t.Fatalf("value=%#v err=%v", value, err)
	}
	for _, content := range []string{
		`{"kind":"wrong","name":"value"}`,
		`{"kind":"ok","name":""}`,
		`{"kind":"ok","name":"value","extra":true}`,
		`{"kind":"ok","name":"value"} {}`,
		`not-json`,
	} {
		value = fixture{}
		if err := Decode(fixtureSchema, []byte(content), &value); err == nil {
			t.Fatalf("invalid response admitted: %s", content)
		}
	}
}

func TestValidateReportsSchemaAndJSONLayers(t *testing.T) {
	if _, err := Validate([]byte(`not-json`), []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "schema") {
		t.Fatalf("schema error=%v", err)
	}
	if _, err := Validate(fixtureSchema, []byte(`not-json`)); err == nil || !strings.Contains(err.Error(), "response JSON") {
		t.Fatalf("JSON error=%v", err)
	}
}
