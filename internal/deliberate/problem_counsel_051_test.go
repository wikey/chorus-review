package deliberate

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func counsel051Response(disposition, effort string) map[string]any {
	return map[string]any{
		"perspective": map[string]any{"item_ref": "perspective", "text": "Keep independent evidence and the operator's decision distinct.", "support_refs": []any{"source"}},
		"items": []any{map[string]any{
			"item_ref": "item", "finding_refs": []any{"finding"}, "resolution_basis": "options_candidate",
			"disposition":  map[string]any{"value": disposition, "rationale": "Proceed, defer or close according to the operator's evidence needs."},
			"priority":     map[string]any{"value": "high", "rationale": "The decision depends on this boundary."},
			"effort":       map[string]any{"estimate": effort, "basis": "The affected boundary is identified.", "uncertainty": "The implementation extent remains unmeasured."},
			"advice":       []any{map[string]any{"item_ref": "advice", "text": "Preserve the comparison before deciding whether to implement.", "rationale": "The evidence supports an informed disposition.", "qualifications": []any{"Do not infer implementation approval."}, "support_refs": []any{"finding-source"}}},
			"support_refs": []any{"source"},
		}},
	}
}

func counsel051Wire(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func counsel051Schema(t *testing.T) []byte {
	t.Helper()
	shape, err := productschema.Read("problem-counsel-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return shape
}

func counsel051Sources() map[string]CounselSourceLocation {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 123}
	return map[string]CounselSourceLocation{
		"source":         {ContentRef: ref},
		"finding-source": {ContentRef: ref, Pointer: "/findings/0"},
	}
}

func decode051CounselFixture(t *testing.T, value map[string]any) error {
	t.Helper()
	decoded, err := DecodeProblemCounselV2(counsel051Wire(t, value), counsel051Schema(t), counsel051Sources())
	if err != nil {
		return err
	}
	return ValidateAdmittedProblemCounselV2(decoded, []string{"finding"}, map[string]int{"high": 2, "medium": 4, "low": 100})
}

func counsel051Part(value map[string]any, part string) map[string]any {
	if part == "root" {
		return value
	}
	if part == "perspective" {
		return value["perspective"].(map[string]any)
	}
	item := value["items"].([]any)[0].(map[string]any)
	if part == "item" {
		return item
	}
	if part == "advice" {
		return item["advice"].([]any)[0].(map[string]any)
	}
	return item[part].(map[string]any)
}

func Test051CounselRequiredFieldsAdmission(t *testing.T) {
	for _, required := range []struct{ part, fields string }{
		{"root", "perspective items"},
		{"perspective", "item_ref text support_refs"},
		{"item", "item_ref finding_refs resolution_basis disposition priority effort support_refs"},
		{"disposition", "value rationale"}, {"priority", "value rationale"},
		{"effort", "estimate basis uncertainty"},
		{"advice", "item_ref text rationale qualifications support_refs"},
	} {
		for _, field := range strings.Fields(required.fields) {
			for _, fault := range []string{"missing", "null"} {
				t.Run(required.part+"/"+field+"/"+fault, func(t *testing.T) {
					value := counsel051Response("build", "unknown")
					node := counsel051Part(value, required.part)
					if fault == "missing" {
						delete(node, field)
					} else {
						node[field] = nil
					}
					if err := decode051CounselFixture(t, value); err == nil {
						t.Fatal("missing/null mandatory content admitted")
					}
				})
			}
		}
	}
	for _, required := range []struct{ part, fields string }{
		{"perspective", "item_ref text"}, {"item", "item_ref"},
		{"disposition", "rationale"}, {"priority", "rationale"}, {"effort", "basis uncertainty"},
		{"advice", "item_ref text rationale"},
	} {
		for _, field := range strings.Fields(required.fields) {
			for i, blank := range []string{"", " \n\t ", "\u2003\u00a0"} {
				t.Run(fmt.Sprintf("blank/%s/%s/%d", required.part, field, i), func(t *testing.T) {
					value := counsel051Response("build", "unknown")
					counsel051Part(value, required.part)[field] = blank
					if err := decode051CounselFixture(t, value); err == nil {
						t.Fatal("blank required text admitted")
					}
				})
			}
		}
	}
	for _, blank := range []string{"", " \n\t "} {
		t.Run("blank/item/note/"+strings.TrimSpace(blank), func(t *testing.T) {
			value := counsel051Response("build", "unknown")
			counsel051Part(value, "item")["note"] = blank
			if err := decode051CounselFixture(t, value); err == nil {
				t.Fatal("blank optional note admitted")
			}
		})
	}
	for _, bad := range []struct {
		part, field string
		value       any
	}{
		{"root", "items", []any{}}, {"item", "finding_refs", []any{}},
		{"item", "advice", "advice"}, {"item", "purpose", "Invented prose is not part of the v2 contract."},
		{"item", "resolution_basis", "insufficient_evidence"}, {"item", "resolution_basis", []any{"options_candidate"}},
		{"effort", "estimate", "enormous"}, {"disposition", "value", "close"},
		{"priority", "value", "urgent"}, {"priority", "value", []any{"high", "low"}},
		{"item", "priority", []any{"high", "low"}},
		{"advice", "qualifications", "only if measured"},
		{"perspective", "support_refs", []any{map[string]any{"content_ref": "source"}}},
		{"root", "bundles", map[string]any{"bundle_ref": "not-an-array"}},
	} {
		t.Run(fmt.Sprintf("invalid/%s/%s/%v", bad.part, bad.field, bad.value), func(t *testing.T) {
			value := counsel051Response("build", "small")
			counsel051Part(value, bad.part)[bad.field] = bad.value
			if err := decode051CounselFixture(t, value); err == nil {
				t.Fatal("invalid shape or enum admitted")
			}
		})
	}
	t.Run("invalid/bundle/member_minimum", func(t *testing.T) {
		value := counsel051Response("build", "small")
		value["bundles"] = []any{map[string]any{"bundle_ref": "bundle", "item_refs": []any{"item"}, "rationale": "Joint consideration.", "boundaries": "Keep judgments visible."}}
		if err := decode051CounselFixture(t, value); err == nil {
			t.Fatal("singleton bundle admitted")
		}
	})
	for _, disposition := range []string{"build", "defer", "reject"} {
		for _, effort := range []string{"small", "medium", "large", "unknown"} {
			for _, basis := range []string{"answer_directed", "investigation_led", "options_candidate"} {
				t.Run(disposition+"/"+effort+"/"+basis, func(t *testing.T) {
					value := counsel051Response(disposition, effort)
					counsel051Part(value, "item")["resolution_basis"] = basis
					if err := decode051CounselFixture(t, value); err != nil {
						t.Fatalf("complete new Counsel with basis %s and %s effort must be admitted: %v", basis, effort, err)
					}
				})
			}
		}
	}
}

func counsel051Many(count int, priority string) (map[string]any, []string) {
	value := counsel051Response("build", "unknown")
	items, findings := []any{}, []string{}
	for i := 0; i < count; i++ {
		item := counsel051Part(counsel051Response("build", "unknown"), "item")
		item["item_ref"] = fmt.Sprintf("p%d", i)
		finding := fmt.Sprintf("f%d", i)
		item["finding_refs"] = []any{finding}
		item["priority"].(map[string]any)["value"] = priority
		item["advice"].([]any)[0].(map[string]any)["item_ref"] = fmt.Sprintf("a%d", i)
		items = append(items, item)
		findings = append(findings, finding)
	}
	value["items"] = items
	return value, findings
}

func Test051CounselPriorityAdmission(t *testing.T) {
	shape := counsel051Schema(t)
	for _, priority := range []string{"high", "medium", "low"} {
		for _, limit := range []int{0, 1, 2, 4, 100} {
			for _, count := range []int{1, limit, limit + 1} {
				if count == 0 {
					continue
				}
				t.Run(fmt.Sprintf("%s/limit%d/count%d", priority, limit, count), func(t *testing.T) {
					wire, findings := counsel051Many(count, priority)
					value, err := DecodeProblemCounselV2(counsel051Wire(t, wire), shape, counsel051Sources())
					if err != nil {
						t.Fatal(err)
					}
					limits := map[string]int{"high": 0, "medium": 0, "low": 0}
					limits[priority] = limit
					before := counsel051Wire(t, limits)
					// Independent invocations stand for independent role policies, not a shared allowance.
					for role := 0; role < 2; role++ {
						err = ValidateAdmittedProblemCounselV2(value, findings, limits)
						if count <= limit && err != nil {
							t.Fatal(err)
						}
						if count > limit && (err == nil || !strings.Contains(err.Error(), fmt.Sprintf("priority %q", priority)) || !strings.Contains(err.Error(), fmt.Sprintf("limit %d", limit))) {
							t.Fatalf("expected named priority/limit refusal, got %v", err)
						}
					}
					if string(before) != string(counsel051Wire(t, limits)) {
						t.Fatal("role consumed a shared captured allowance")
					}
				})
			}
		}
		t.Run(priority+"/zero_assignments", func(t *testing.T) {
			other := "high"
			if priority == "high" {
				other = "low"
			}
			wire, findings := counsel051Many(1, other)
			value, err := DecodeProblemCounselV2(counsel051Wire(t, wire), shape, counsel051Sources())
			if err != nil {
				t.Fatal(err)
			}
			limits := map[string]int{"high": 1, "medium": 1, "low": 1}
			limits[priority] = 0
			if err := ValidateAdmittedProblemCounselV2(value, findings, limits); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("each_value_independent", func(t *testing.T) {
		wire, findings := counsel051Many(3, "high")
		for i, priority := range []string{"high", "medium", "low"} {
			wire["items"].([]any)[i].(map[string]any)["priority"].(map[string]any)["value"] = priority
		}
		value, err := DecodeProblemCounselV2(counsel051Wire(t, wire), shape, counsel051Sources())
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateAdmittedProblemCounselV2(value, findings, map[string]int{"high": 1, "medium": 1, "low": 1}); err != nil {
			t.Fatal(err)
		}
		if err := ValidateAdmittedProblemCounselV2(value, findings, map[string]int{"high": 3, "medium": 0, "low": 3}); err == nil {
			t.Fatal("unused high/low allowance pooled into medium")
		}
	})
	t.Run("nonbuild_counts_once", func(t *testing.T) {
		wire, findings := counsel051Many(2, "high")
		items := wire["items"].([]any)
		items[0].(map[string]any)["disposition"].(map[string]any)["value"] = "defer"
		items[1].(map[string]any)["disposition"].(map[string]any)["value"] = "reject"
		value, err := DecodeProblemCounselV2(counsel051Wire(t, wire), shape, counsel051Sources())
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateAdmittedProblemCounselV2(value, findings, map[string]int{"high": 2, "medium": 0, "low": 0}); err != nil {
			t.Fatalf("defer and won't-do assessments must still count once against their priority: %v", err)
		}
		if err := ValidateAdmittedProblemCounselV2(value, findings, map[string]int{"high": 1, "medium": 0, "low": 0}); err == nil {
			t.Fatal("non-build assessments escaped the per-priority ceiling")
		}
	})
	for _, fault := range []string{"foreign_finding", "missing_finding", "repeated_finding", "perspective_item", "perspective_advice", "item_advice", "repeated_item", "repeated_advice", "perspective_bundle_member", "foreign_bundle_member", "bundle_never_counts"} {
		t.Run(fault, func(t *testing.T) {
			wire, findings := counsel051Many(2, "high")
			items := wire["items"].([]any)
			first, second := items[0].(map[string]any), items[1].(map[string]any)
			limits := map[string]int{"high": 2, "medium": 4, "low": 100}
			switch fault {
			case "foreign_finding":
				first["finding_refs"] = []any{"foreign"}
			case "missing_finding":
				wire["items"] = items[:1]
			case "repeated_finding":
				second["finding_refs"] = first["finding_refs"]
			case "perspective_item":
				first["item_ref"] = "perspective"
			case "perspective_advice":
				first["advice"].([]any)[0].(map[string]any)["item_ref"] = "perspective"
			case "item_advice":
				first["advice"].([]any)[0].(map[string]any)["item_ref"] = first["item_ref"]
			case "repeated_item":
				second["item_ref"] = first["item_ref"]
			case "repeated_advice":
				second["advice"].([]any)[0].(map[string]any)["item_ref"] = "a0"
			case "perspective_bundle_member":
				wire["bundles"] = []any{map[string]any{"bundle_ref": "bundle", "item_refs": []any{"p0", "perspective"}, "rationale": "Joint consideration.", "boundaries": "Keep judgments visible."}}
			case "foreign_bundle_member":
				wire["bundles"] = []any{map[string]any{"bundle_ref": "bundle", "item_refs": []any{"p0", "foreign-item"}, "rationale": "Joint consideration.", "boundaries": "Keep judgments visible."}}
			case "bundle_never_counts":
				limits = map[string]int{"high": 2, "medium": 1, "low": 100}
				wire["bundles"] = []any{map[string]any{"bundle_ref": "bundle", "item_refs": []any{"p0", "p1"}, "rationale": "Joint consideration.", "boundaries": "Keep judgments visible."}}
			}
			value, err := DecodeProblemCounselV2(counsel051Wire(t, wire), shape, counsel051Sources())
			if err != nil {
				t.Fatalf("policy probe failed before policy: %v", err)
			}
			err = ValidateAdmittedProblemCounselV2(value, findings, limits)
			if fault == "bundle_never_counts" {
				if err != nil {
					t.Fatalf("bundles and advice must never count against priority ceilings: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("partition, shared namespace or bundle-member fault admitted")
			}
		})
	}
}

func Test051CounselSourceBinding(t *testing.T) {
	shape := counsel051Schema(t)
	for _, part := range []string{"perspective", "item", "advice"} {
		t.Run(part+"/foreign_alias", func(t *testing.T) {
			wire := counsel051Response("build", "unknown")
			counsel051Part(wire, part)["support_refs"] = []any{"not-supplied"}
			if _, err := DecodeProblemCounselV2(counsel051Wire(t, wire), shape, counsel051Sources()); err == nil || !strings.Contains(err.Error(), "not-supplied") {
				t.Fatalf("unknown alias was not diagnosed: %v", err)
			}
		})
		t.Run(part+"/empty_support", func(t *testing.T) {
			wire := counsel051Response("reject", "unknown")
			counsel051Part(wire, part)["support_refs"] = []any{}
			if err := decode051CounselFixture(t, wire); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("optional_note_and_advice_absence", func(t *testing.T) {
		wire := counsel051Response("defer", "unknown")
		item := counsel051Part(wire, "item")
		delete(item, "advice")
		if err := decode051CounselFixture(t, wire); err != nil {
			t.Fatalf("advice absence must remain valid: %v", err)
		}
	})
	t.Run("exact_text_and_resolved_locations", func(t *testing.T) {
		wire := counsel051Response("defer", "unknown")
		text := "  Qualified advice — retain café and 日本語.\nEvidence may be insufficient.\t "
		counsel051Part(wire, "advice")["text"] = text
		counsel051Part(wire, "advice")["qualifications"] = []any{text, "", "  "}
		item := counsel051Part(wire, "item")
		item["note"] = text
		aliases := counsel051Sources()
		value, err := DecodeProblemCounselV2(counsel051Wire(t, wire), shape, aliases)
		if err != nil {
			t.Fatal(err)
		}
		if value.Items[0].Advice[0].Text != text || !reflect.DeepEqual(value.Items[0].Advice[0].Qualifications, []string{text, "", "  "}) {
			t.Fatal("admission rewrote accepted text")
		}
		if value.Items[0].Note != text {
			t.Fatal("admission rewrote the optional note")
		}
		if !reflect.DeepEqual(value.Perspective.SupportRefs, []CounselSourceLocation{aliases["source"]}) || !reflect.DeepEqual(value.Items[0].SupportRefs, []CounselSourceLocation{aliases["source"]}) || !reflect.DeepEqual(value.Items[0].Advice[0].SupportRefs, []CounselSourceLocation{aliases["finding-source"]}) {
			t.Fatal("support alias did not become its exact captured location")
		}
		if value.Items[0].ResolutionBasis != "options_candidate" || value.Items[0].Disposition.Value != "defer" || value.Items[0].Priority.Value != "high" || value.Items[0].Effort.Estimate != "unknown" {
			t.Fatal("admission changed retained assessments")
		}
		stored := counsel051Wire(t, value)
		if strings.Contains(string(stored), "finding-source") || !strings.Contains(string(stored), "content_ref") {
			t.Fatal("recorded value retained aliases instead of locations")
		}
		clear(aliases)
		var reopened ProblemCounselV2
		if err := json.Unmarshal(stored, &reopened); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(reopened, value) {
			t.Fatal("typed projection changed admitted value")
		}
	})
	t.Run("empty_collections_survive_reopen", func(t *testing.T) {
		wire := counsel051Response("build", "unknown")
		item := counsel051Part(wire, "item")
		delete(item, "advice")
		value, err := DecodeProblemCounselV2(counsel051Wire(t, wire), shape, counsel051Sources())
		if err != nil {
			t.Fatal(err)
		}
		stored := counsel051Wire(t, value)
		if !strings.Contains(string(stored), `"bundles":[]`) || !strings.Contains(string(stored), `"advice":[]`) {
			t.Fatal("empty collections were dropped from the recorded value")
		}
		var reopened ProblemCounselV2
		if err := json.Unmarshal(stored, &reopened); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(reopened, value) {
			t.Fatal("typed projection changed admitted value")
		}
	})
	t.Run("evidence_meaning_is_not_adjudicated", func(t *testing.T) {
		wire := counsel051Response("build", "large")
		counsel051Part(wire, "priority")["value"] = "low"
		counsel051Part(wire, "advice")["text"] = "This citation might be irrelevant. The operator decides what to select."
		if err := decode051CounselFixture(t, wire); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("generation_representation_matches", func(t *testing.T) {
		projection, err := productschema.Read("generation/problem-counsel-v2.shared.schema.json")
		if err != nil {
			t.Fatal(err)
		}
		var canonical, generated map[string]any
		if err := json.Unmarshal(shape, &canonical); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(projection, &generated); err != nil {
			t.Fatal(err)
		}
		delete(canonical, "$id")
		delete(canonical, "$schema")
		delete(generated, "$id")
		delete(generated, "$schema")
		if !reflect.DeepEqual(canonical, generated) {
			t.Fatal("generation shape diverged from canonical authority")
		}
		if _, err := DecodeProblemCounselV2(counsel051Wire(t, counsel051Response("build", "small")), projection, counsel051Sources()); err != nil {
			t.Fatal(err)
		}
	})
}
