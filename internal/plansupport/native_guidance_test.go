package plansupport

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
)

func TestNativeGuidancePreservesValuesAndUsesOneExactJSONEncoding(t *testing.T) {
	data := []byte(`project_guidance_version: 1
scope: '  Core API  '
sources_consulted: [Design, Design]
architecture:
  - statement: 'Keep  spacing.'
    rationale: 'Because  bytes matter.'
    source_refs: [Design, Design]
implementation_patterns: []
test_runtime_constraints: []
limitations_and_unknowns: []
unclassified_sections:
  - heading: Navigation
    exact_text: "Line one\nLine two"
`)
	got := nativeResult("optional", data, "cr-native")
	want := `{"project_guidance_version":1,"scope":"  Core API  ","sources_consulted":["Design","Design"],"architecture":[{"statement":"Keep  spacing.","rationale":"Because  bytes matter.","source_refs":["Design","Design"]}],"implementation_patterns":[],"test_runtime_constraints":[],"limitations_and_unknowns":[],"unclassified_sections":[{"heading":"Navigation","exact_text":"Line one\nLine two"}]}`
	if got.State != "present" || got.Document == nil || string(got.DocumentBytes) != want || got.Document.Scope != "  Core API  " {
		t.Fatalf("native result=%#v bytes=%s", got, got.DocumentBytes)
	}
	omittedData := bytes.Replace(nativeFixture("scope", 1, 0, true), []byte("unclassified_sections: []"), []byte("unclassified_sections:\n  - {exact_text: text}"), 1)
	omitted := nativeResult("optional", omittedData, "cr-native")
	if omitted.State != "present" || bytes.Contains(omitted.DocumentBytes, []byte(`"rationale"`)) || bytes.Contains(omitted.DocumentBytes, []byte(`"heading"`)) {
		t.Fatalf("omitted optionals encoding=%s", omitted.DocumentBytes)
	}
}

func TestNativeGuidanceStateResourceAndPolicyMatrix(t *testing.T) {
	empty := nativeFixture("scope", 1, 0, false)
	exact := append(append([]byte{}, empty...), '#')
	exact = append(exact, bytes.Repeat([]byte{'x'}, nativeGuidanceByteLimit-len(exact))...)
	derivedScope := strings.Repeat("<", 40000)
	seed := nativeResult("optional", nativeFixture(derivedScope, 1, 0, true), "cr-native")
	if seed.State != "present" || len(seed.DocumentBytes) >= nativeGuidanceByteLimit {
		t.Fatalf("derived limit seed=%#v", seed)
	}
	derivedScope += strings.Repeat("a", nativeGuidanceByteLimit-len(seed.DocumentBytes))
	for _, tc := range []struct {
		name, requirement, adapter, state, code string
		data                                    []byte
		blocked                                 bool
	}{
		{"optional empty", "optional", "cr-native", "empty", "", empty, false},
		{"required empty", "required", "cr-native", "empty", "guidance_required", empty, true},
		{"defensive adapter", "optional", "other", "malformed", "adapter_rejected", empty, true},
		{"raw at limit", "optional", "cr-native", "empty", "", exact, false},
		{"raw over limit", "optional", "cr-native", "malformed", "contract_parse_failed", append(append([]byte{}, exact...), 'x'), true},
		{"sources at limit", "optional", "cr-native", "empty", "", nativeFixture("scope", 512, 0, false), false},
		{"sources over limit even empty", "optional", "cr-native", "malformed", "contract_parse_failed", nativeFixture("scope", 513, 0, false), true},
		{"content at limit", "optional", "cr-native", "present", "", nativeFixture("scope", 1, 512, false), false},
		{"content over limit", "optional", "cr-native", "malformed", "contract_parse_failed", nativeFixture("scope", 1, 513, false), true},
		{"derived bytes at limit", "optional", "cr-native", "present", "", nativeFixture(derivedScope, 1, 0, true), false},
		{"derived bytes over limit", "optional", "cr-native", "malformed", "contract_parse_failed", nativeFixture(derivedScope+"a", 1, 0, true), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := nativeResult(tc.requirement, tc.data, tc.adapter)
			if got.State != tc.state || blocks(got) != tc.blocked || tc.code != "" && (len(got.Diagnostics) != 1 || got.Diagnostics[0].Code != tc.code) || tc.name == "derived bytes at limit" && len(got.DocumentBytes) != nativeGuidanceByteLimit {
				t.Fatalf("result=%#v bytes=%d blocked=%v", got, len(got.DocumentBytes), blocks(got))
			}
		})
	}
}

func TestNativeGuidanceFailurePrecedenceAndStrictShape(t *testing.T) {
	valid := nativeFixture("scope", 1, 0, true)
	withSection := bytes.Replace(valid, []byte("unclassified_sections: []"), []byte("unclassified_sections:\n  - {heading: Nav, exact_text: text}"), 1)
	for _, tc := range []struct {
		name, phase, code string
		data              []byte
	}{
		{"invalid UTF-8", "decode", "decode_failed", []byte{0xff}},
		{"no document", "source_parse", "source_parse_failed", nil},
		{"comments only", "source_parse", "source_parse_failed", []byte("# only\n")},
		{"explicit empty", "contract", "contract_parse_failed", []byte("---\n")},
		{"explicit null", "contract", "contract_parse_failed", []byte("null\n")},
		{"syntax", "source_parse", "source_parse_failed", []byte("[unterminated\n")},
		{"anchor", "source_parse", "source_parse_failed", bytes.Replace(valid, []byte("scope: scope"), []byte("scope: &s scope"), 1)},
		{"merge", "source_parse", "source_parse_failed", append(append([]byte{}, valid...), []byte("<<: {}\n")...)},
		{"duplicate", "source_parse", "source_parse_failed", append(append([]byte{}, valid...), []byte("scope: again\n")...)},
		{"additional document", "source_parse", "source_parse_failed", append(append([]byte{}, valid...), []byte("---\n{}\n")...)},
		{"unknown field", "contract", "contract_parse_failed", append(append([]byte{}, valid...), []byte("unknown: true\n")...)},
		{"missing field", "contract", "contract_parse_failed", bytes.Replace(valid, []byte("implementation_patterns: []\n"), nil, 1)},
		{"wrong scalar type", "contract", "contract_parse_failed", bytes.Replace(valid, []byte("scope: scope"), []byte("scope: 1"), 1)},
		{"blank text", "contract", "contract_parse_failed", bytes.Replace(valid, []byte("scope: scope"), []byte("scope: '  '"), 1)},
		{"null rationale", "contract", "contract_parse_failed", bytes.Replace(valid, []byte("  - {statement: guidance, source_refs: [source-0]}"), []byte("  - statement: guidance\n    rationale: null\n    source_refs: [source-0]"), 1)},
		{"null heading", "contract", "contract_parse_failed", bytes.Replace(withSection, []byte("heading: Nav"), []byte("heading: null"), 1)},
		{"unknown source ref", "contract", "contract_parse_failed", bytes.Replace(valid, []byte("source_refs: [source-0]"), []byte("source_refs: [other]"), 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := nativeResult("optional", tc.data, "cr-native")
			if got.State != "malformed" || len(got.Diagnostics) != 1 || got.Diagnostics[0].Phase != tc.phase || got.Diagnostics[0].Code != tc.code || len(got.Diagnostics[0].Message) > 160 {
				t.Fatalf("result=%#v", got)
			}
		})
	}
}

func nativeResult(requirement string, data []byte, adapter string) Result {
	profile := catalog.Profile{PlanSupport: catalog.PlanSupportPolicy{GoalContract: "optional", ProjectGuidance: requirement}}
	binding := &catalog.SupportBinding{Type: adapter, SourceRef: "native"}
	return Evaluate(profile, nil, binding, []catalog.MaterializedSource{{SourceRef: "native", Content: data}}, nil).ProjectGuidance
}

func nativeFixture(scope string, sourceCount, limitationCount int, architecture bool) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "project_guidance_version: 1\nscope: %s\nsources_consulted:\n", scope)
	for i := 0; i < sourceCount; i++ {
		fmt.Fprintf(&b, "  - source-%d\n", i)
	}
	if architecture {
		b.WriteString("architecture:\n  - {statement: guidance, source_refs: [source-0]}\n")
	} else {
		b.WriteString("architecture: []\n")
	}
	b.WriteString("implementation_patterns: []\ntest_runtime_constraints: []\n")
	if limitationCount == 0 {
		b.WriteString("limitations_and_unknowns: []\n")
	} else {
		b.WriteString("limitations_and_unknowns:\n")
		for i := 0; i < limitationCount; i++ {
			b.WriteString("  - limitation\n")
		}
	}
	b.WriteString("unclassified_sections: []\n")
	return []byte(b.String())
}
