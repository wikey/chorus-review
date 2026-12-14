package run

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/responsecontract"
	productschema "github.com/wikey/chorus-review/schemas"
)

// This is an independent field/type/action-shape differential, not a second
// admission path. Typed Go alone intentionally accepts some absent/null/enum
// values that the captured schema refuses. Domain/current-owner semantics
// remain in the native binding tests, and all production checks are retained.
func TestForwardOperatorActualSchemaTypedWireDifferential(t *testing.T) {
	ref := map[string]any{"blob_ref": "sha256:" + strings.Repeat("a", 64), "byte_length": 1}
	problem := map[string]any{"problem_ref": "p", "purpose": "purpose", "outcome": "outcome", "boundaries": "boundaries", "finding_refs": []any{"f"}, "disposition": "build", "disposition_rationale": "rationale"}
	portfolio := map[string]any{"strategy": "strategy", "problem_count_rationale": "one problem", "problems": []any{problem}}
	solution := map[string]any{"title": "title", "approach": "approach", "implementation_commitments": []any{"commitment"}, "verification_expectations": []any{"verify"}, "tradeoffs": []any{}, "residual_risks": []any{}, "source_refs": []any{}}
	families := []struct {
		schema, reference string
		wire              func() any
		actions           []map[string]any
	}{
		{"framing-input-response-v2.schema.json", "presented_input_ref", func() any { return new(framingInputResponseWireV2) }, []map[string]any{
			{"action": "use_presented", "presented_input_ref": ref},
			{"action": "submit_alternate", "presented_input_ref": ref, "alternate_input": map[string]any{"media_type": "application/json", "encoding": "base64", "byte_length": 0, "sha256": "sha256:" + strings.Repeat("b", 64), "data": "", "attachments": []any{}, "drafting_provenance": map[string]any{"preparation": "manual"}}},
			{"action": "stop"},
		}},
		{"framing-text-answers-v1.schema.json", "questionnaire_ref", func() any { return new(deliberate.SemanticAnswersResponseV1) }, []map[string]any{
			{"action": "continue", "questionnaire_ref": ref, "answers": []any{map[string]any{"question_ref": "q", "text": "  Qualified, corrective answer.\n"}}},
			{"action": "stop", "questionnaire_ref": ref},
		}},
		{"problem-portfolio-response-v1.schema.json", "facts_ref", func() any { return new(deliberate.ProblemPortfolioResponseV1) }, []map[string]any{
			{"action": "authorize_base_refinement", "facts_ref": ref, "base_ref": ref},
			{"action": "authorize_complete_portfolio", "facts_ref": ref, "portfolio": portfolio},
			{"action": "stop", "facts_ref": ref},
		}},
		{"problem-options-input-response-v1.schema.json", "framing_output_ref", func() any { return new(deliberate.ProblemOptionsInputResponseV1) }, []map[string]any{
			{"action": "authorize_selected_refinement", "framing_output_ref": ref, "base_ref": ref, "inputs": []any{map[string]any{"problem": problem, "guidance": []any{}}}},
			{"action": "authorize_complete_options_input", "framing_output_ref": ref, "portfolio": portfolio, "inputs": []any{}},
			{"action": "stop", "framing_output_ref": ref},
		}},
		{"option-choice-response-v3.schema.json", "options_frame_ref", func() any { return new(deliberate.OptionChoiceResponseV3Wire) }, []map[string]any{
			{"action": "select", "options_frame_ref": ref, "selections": []any{map[string]any{"unit_ref": "p", "solution": solution, "preparation": "manual"}}},
			{"action": "stop", "options_frame_ref": ref},
		}},
		{"implementation-report-response-v2.schema.json", "implementation_brief_ref", func() any { return new(deliberate.ImplementationReportResponseV2Wire) }, []map[string]any{
			{"action": "report", "implementation_brief_ref": ref, "terminal_disposition": "completed", "rationale": "factual account", "accepted_risk_refs": []any{}, "report": map[string]any{"summary": "summary", "preparation": "manual", "obligations": []any{}, "original_risks": []any{}, "new_risks": []any{}}},
			{"action": "stop", "implementation_brief_ref": ref},
		}},
	}
	clone := func(value map[string]any) map[string]any {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var result map[string]any
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err = decoder.Decode(&result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	for _, family := range families {
		t.Run(family.schema, func(t *testing.T) {
			shape, err := productschema.Read(family.schema)
			if err != nil {
				t.Fatal(err)
			}
			var contract struct {
				Required   []string
				Properties map[string]struct {
					Const string
					Enum  []string
				}
			}
			if err = json.Unmarshal(shape, &contract); err != nil {
				t.Fatal(err)
			}
			actions := map[string]bool{}
			check := func(name string, doc map[string]any, wantSchema, wantGo bool) {
				t.Helper()
				t.Run(name, func(t *testing.T) {
					raw, err := json.Marshal(doc)
					if err != nil {
						t.Fatal(err)
					}
					_, schemaErr := responsecontract.Validate(shape, raw)
					decoder := json.NewDecoder(bytes.NewReader(raw))
					decoder.DisallowUnknownFields()
					goErr := decoder.Decode(family.wire())
					if goErr == nil {
						var extra any
						if err := decoder.Decode(&extra); err != io.EOF {
							goErr = fmt.Errorf("extra typed JSON: %v", err)
						}
					}
					t.Logf("schema=%v typedGo=%v (shape only, not domain admission)", schemaErr == nil, goErr == nil)
					if (schemaErr == nil) != wantSchema || (goErr == nil) != wantGo {
						t.Fatalf("schema=%v typedGo=%v want=%v/%v; schemaErr=%v GoErr=%v", schemaErr == nil, goErr == nil, wantSchema, wantGo, schemaErr, goErr)
					}
				})
			}
			for _, seed := range family.actions {
				seed := clone(seed)
				seed["response_schema"] = contract.Properties["response_schema"].Const
				action := seed["action"].(string)
				actions[action] = true
				check(action+"/shape-positive", seed, true, true)
				for _, required := range contract.Required {
					missing := clone(seed)
					delete(missing, required)
					check(action+"/absent-"+required, missing, false, true)
					null := clone(seed)
					null[required] = nil
					check(action+"/null-"+required, null, false, true)
					mixed := clone(seed)
					mixed[required] = []any{}
					check(action+"/mixed-"+required, mixed, false, false)
				}
				for field := range contract.Properties {
					doc := clone(seed)
					doc[field] = nil
					check(action+"/null-property-"+field, doc, false, true)
				}
				unknown := clone(seed)
				unknown["foreign_field"] = "x"
				check(action+"/unknown-field", unknown, false, false)
				badAction := clone(seed)
				badAction["action"] = "unadvertised"
				check(action+"/unknown-action", badAction, false, true)
				emptyAction := clone(seed)
				emptyAction["action"] = ""
				check(action+"/empty-action", emptyAction, false, true)
				foreignSchema := clone(seed)
				foreignSchema["response_schema"] = "foreign"
				check(action+"/foreign-schema", foreignSchema, false, true)
				if _, present := seed[family.reference]; present {
					for _, mutation := range []string{"null-blob", "null-length", "empty-blob", "empty-ref", "unknown-ref-field"} {
						doc := clone(seed)
						content := doc[family.reference].(map[string]any)
						typed := true
						switch mutation {
						case "null-blob":
							content["blob_ref"] = nil
						case "null-length":
							content["byte_length"] = nil
						case "empty-blob":
							content["blob_ref"] = ""
						case "empty-ref":
							doc[family.reference] = map[string]any{}
						case "unknown-ref-field":
							content["foreign"] = "x"
							typed = false
						}
						check(action+"/ref-"+mutation, doc, false, typed)
					}
					for _, boundary := range []struct {
						label         string
						length        any
						schema, typed bool
					}{
						{"zero", 0, family.schema != "framing-text-answers-v1.schema.json", true},
						{"negative", -1, false, true},
						{"fraction", 0.5, false, false},
						{"int64-max", json.Number("9223372036854775807"), true, true},
						{"int64-overflow", json.Number("9223372036854775808"), true, false},
					} {
						doc := clone(seed)
						doc[family.reference].(map[string]any)["byte_length"] = boundary.length
						check(action+"/ref-"+boundary.label, doc, boundary.schema, boundary.typed)
					}
				}
			}
			for _, action := range contract.Properties["action"].Enum {
				if !actions[action] {
					t.Fatalf("advertised action lacks a differential seed: %s", action)
				}
			}
			stop := clone(family.actions[len(family.actions)-1])
			stop["response_schema"] = contract.Properties["response_schema"].Const
			for _, field := range []string{"answers", "portfolio", "inputs", "selections", "report", "alternate_input"} {
				// Every schema refuses unknown or crossed fields on Stop.
				if _, known := contract.Properties[field]; !known {
					continue
				}
				if field == "answers" {
					doc := clone(stop)
					doc[field] = []any{}
					check("stop/explicit-empty-answers", doc, true, true)
					continue
				}
				doc := clone(stop)
				doc[field] = nil
				check("stop/crossed-null-"+field, doc, false, true)
			}
		})
	}
}

// Review's historical supply wire shape remains in the captured schema, but
// fresh Review-control facts advertise dispatch/omit only. This is a shape
// differential, never permission to supply through normal Review control.
func TestReviewAndRecoveryActualSchemaTypedWireDifferential(t *testing.T) {
	ref := map[string]any{"blob_ref": "sha256:" + strings.Repeat("a", 64), "byte_length": 1}
	families := []struct {
		schema, member, id string
		wire               func() any
		seeds              []map[string]any
	}{
		{"review-control-response-v1.schema.json", "role_actions", "role_id", func() any { return new(reviewControlResponseWire) }, []map[string]any{
			{"response_schema": ReviewControlResponseV1, "action": "approve_review", "candidate_ref": ref},
			{"response_schema": ReviewControlResponseV1, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": "role", "action": "dispatch_target", "target_ref": "target"}}},
			{"response_schema": ReviewControlResponseV1, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": "role", "action": "omit_role"}}},
			{"response_schema": ReviewControlResponseV1, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": "role", "action": "operator_supply_response", "response_path": "/response.json", "response_sha256": strings.Repeat("b", 64), "preparation": "manual", "downstream_target_ref": "target"}}},
			{"response_schema": ReviewControlResponseV1, "action": "stop"},
		}},
		{"assignment-recovery-response-v1.schema.json", "assignment_actions", "assignment_ref", func() any { return new(assignmentRecoveryResponseV1) }, []map[string]any{
			{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": ref, "action": "retry_same_target"}}},
			{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": ref, "action": "dispatch_target", "target_ref": "target"}}},
			{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": ref, "action": "operator_supply_response", "response_path": "/response.json", "response_sha256": strings.Repeat("b", 64), "preparation": "manual"}}},
			{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "stop"},
		}},
	}
	clone := func(doc map[string]any) map[string]any {
		wire, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var copy map[string]any
		decoder := json.NewDecoder(bytes.NewReader(wire))
		decoder.UseNumber()
		if err := decoder.Decode(&copy); err != nil {
			t.Fatal(err)
		}
		return copy
	}
	for _, family := range families {
		t.Run(family.schema, func(t *testing.T) {
			shape, err := productschema.Read(family.schema)
			if err != nil {
				t.Fatal(err)
			}
			var definition struct {
				Properties map[string]struct {
					Enum  []string
					Items struct {
						Properties map[string]struct{ Enum []string }
					}
				}
			}
			if err := json.Unmarshal(shape, &definition); err != nil {
				t.Fatal(err)
			}
			rootActions, memberActions := map[string]bool{}, map[string]bool{}
			check := func(label string, doc map[string]any, wantSchema, wantGo bool) {
				t.Helper()
				t.Run(label, func(t *testing.T) {
					wire, err := json.Marshal(doc)
					if err != nil {
						t.Fatal(err)
					}
					_, schemaErr := responsecontract.Validate(shape, wire)
					decoder := json.NewDecoder(bytes.NewReader(wire))
					decoder.DisallowUnknownFields()
					goErr := decoder.Decode(family.wire())
					t.Logf("schema=%t typedGo=%t (shape only, not domain/current-owner admission)", schemaErr == nil, goErr == nil)
					if (schemaErr == nil) != wantSchema || (goErr == nil) != wantGo {
						t.Fatalf("shape differential schema=%v Go=%v want=%t/%t", schemaErr, goErr, wantSchema, wantGo)
					}
				})
			}
			for index, seed := range family.seeds {
				label := fmt.Sprintf("%02d-%s", index, seed["action"])
				rootActions[seed["action"].(string)] = true
				check(label+"/actual-shape", seed, true, true)
				for _, field := range []string{"response_schema", "action"} {
					for _, mode := range []string{"absent", "null", "mixed"} {
						doc := clone(seed)
						switch mode {
						case "absent":
							delete(doc, field)
						case "null":
							doc[field] = nil
						case "mixed":
							doc[field] = []any{}
						}
						check(label+"/"+mode+"-"+field, doc, false, mode != "mixed")
					}
				}
				for _, field := range []string{"response_schema", "action"} {
					doc := clone(seed)
					doc[field] = "foreign"
					check(label+"/foreign-"+field, doc, false, true)
				}
				unknown := clone(seed)
				unknown["foreign"] = true
				check(label+"/unknown-root", unknown, false, false)
				members, hasMembers := seed[family.member].([]any)
				if hasMembers {
					memberActions[members[0].(map[string]any)["action"].(string)] = true
					for _, mode := range []string{"absent", "null", "empty"} {
						doc := clone(seed)
						switch mode {
						case "absent":
							delete(doc, family.member)
						case "null":
							doc[family.member] = nil
						case "empty":
							doc[family.member] = []any{}
						}
						check(label+"/"+mode+"-members", doc, false, true)
					}
					for _, field := range []string{family.id, "action"} {
						for _, mode := range []string{"absent", "null", "mixed"} {
							doc := clone(seed)
							member := doc[family.member].([]any)[0].(map[string]any)
							switch mode {
							case "absent":
								delete(member, field)
							case "null":
								member[field] = nil
							case "mixed":
								member[field] = []any{}
							}
							check(label+"/member-"+mode+"-"+field, doc, false, mode != "mixed")
						}
					}
					doc := clone(seed)
					doc[family.member].([]any)[0].(map[string]any)["foreign"] = true
					check(label+"/member-unknown", doc, false, false)
					member := members[0].(map[string]any)
					for _, field := range []string{"target_ref", "response_path", "response_sha256", "preparation", "downstream_target_ref"} {
						if _, present := member[field]; !present {
							continue
						}
						for _, mode := range []string{"absent", "null", "wrong-string", "mixed"} {
							doc := clone(seed)
							item := doc[family.member].([]any)[0].(map[string]any)
							switch mode {
							case "absent":
								delete(item, field)
							case "null":
								item[field] = nil
							case "wrong-string":
								if field == "target_ref" || field == "downstream_target_ref" {
									item[field] = ""
								} else {
									item[field] = "foreign"
								}
							case "mixed":
								item[field] = []any{}
							}
							check(label+"/member-"+mode+"-"+field, doc, false, mode != "mixed")
						}
					}
				}
				refPath := "candidate_ref"
				if family.id == "assignment_ref" && hasMembers {
					refPath = family.id
				}
				_, hasRootRef := seed[refPath]
				if hasRootRef || refPath == "assignment_ref" {
					mutate := func(doc map[string]any) map[string]any {
						if refPath == "assignment_ref" {
							return doc[family.member].([]any)[0].(map[string]any)[refPath].(map[string]any)
						}
						return doc[refPath].(map[string]any)
					}
					for _, bound := range []struct {
						label           string
						value           any
						schema, goValue bool
					}{{"zero", 0, true, true}, {"negative", -1, false, true}, {"fraction", 0.5, false, false}, {"int64-max", json.Number("9223372036854775807"), true, true}, {"int64-overflow", json.Number("9223372036854775808"), true, false}} {
						doc := clone(seed)
						mutate(doc)["byte_length"] = bound.value
						check(label+"/ref-"+bound.label, doc, bound.schema, bound.goValue)
					}
					for _, field := range []string{"blob_ref", "byte_length"} {
						for _, mode := range []string{"absent", "null"} {
							doc := clone(seed)
							value := mutate(doc)
							if mode == "absent" {
								delete(value, field)
							} else {
								value[field] = nil
							}
							check(label+"/ref-"+mode+"-"+field, doc, false, true)
						}
					}
					doc := clone(seed)
					mutate(doc)["foreign"] = 1
					check(label+"/ref-unknown", doc, false, false)
				}
				if seed["action"] == "stop" {
					for _, field := range []string{family.member, "candidate_ref"} {
						if family.id == "assignment_ref" && field == "candidate_ref" {
							continue
						}
						for _, value := range []any{nil, []any{}} {
							doc := clone(seed)
							doc[field] = value
							check(label+fmt.Sprintf("/crossed-%s-%T", field, value), doc, false, field != "candidate_ref" || value == nil)
						}
					}
				}
			}
			for _, action := range definition.Properties["action"].Enum {
				if !rootActions[action] {
					t.Fatal("advertised root wire action lacks shape seed", action)
				}
			}
			for _, action := range definition.Properties[family.member].Items.Properties["action"].Enum {
				if !memberActions[action] {
					t.Fatal("advertised member wire action lacks shape seed", action)
				}
			}
		})
	}
}

func TestReviewRecoveryCueMappingRejectsNestedDuplicateFields(t *testing.T) {
	for _, cell := range []struct{ name, member, body string }{{"review-action", "role_actions", "    - role_id: role\n      action: omit_role\n      action: dispatch_target\n"}, {"recovery-assignment", "assignment_actions", "    - assignment_ref: {blob_ref: 'sha256:" + strings.Repeat("a", 64) + "', byte_length: 1}\n      assignment_ref: {blob_ref: 'sha256:" + strings.Repeat("b", 64) + "', byte_length: 1}\n      action: retry_same_target\n"}, {"recovery-ref-length", "assignment_actions", "    - assignment_ref:\n        blob_ref: 'sha256:" + strings.Repeat("a", 64) + "'\n        byte_length: 1\n        byte_length: 2\n      action: retry_same_target\n"}} {
		t.Run(cell.name, func(t *testing.T) {
			raw := []byte("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: interaction-000001\nresponse:\n  " + cell.member + ":\n" + cell.body)
			header, err := decodeStrict[cueHeader](raw)
			if err != nil {
				t.Fatal(err)
			}
			var object map[string]any
			if err := header.Response.Decode(&object); err == nil || !strings.Contains(err.Error(), "already defined") {
				t.Fatal("actual response mapping accepted nested duplicate", err)
			}
		})
	}
}

func TestForwardOperatorCueMappingRefusesDuplicateFields(t *testing.T) {
	for _, field := range []string{"action", "response_schema", "questionnaire_ref"} {
		t.Run(field, func(t *testing.T) {
			single := "cue_schema: chorus-review.cue-response.v2\ninteraction_ref: interaction-000001\nresponse:\n  " + field + ": first\n"
			header, err := decodeStrict[cueHeader]([]byte(single))
			if err != nil || header.CueSchema != "chorus-review.cue-response.v2" {
				t.Fatal("matched single-field Cue header refused", err)
			}
			var response map[string]any
			if err = header.Response.Decode(&response); err != nil || response[field] != "first" {
				t.Fatal("matched single-field response refused", err)
			}
			raw := []byte(single + "  " + field + ": second\n")
			header, err = decodeStrict[cueHeader](raw)
			if err != nil {
				t.Fatal("duplicate response was not retained as a Node for actual mapping admission", err)
			}
			if err = header.Response.Decode(&response); err == nil || !strings.Contains(err.Error(), "already defined") {
				t.Fatal("actual Cue response mapping did not reject the duplicate identity", err)
			}
		})
	}
}
