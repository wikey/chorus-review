package configassets_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/bundle"
)

type cueObject = map[string]any

func TestStagedCueResponseV2(t *testing.T) {
	dir := stagedCueSchemaDir(t)
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(jsonschema.SchemeURLLoader{"file": jsonschema.FileLoader{}})
	compile := func(name string) *jsonschema.Schema {
		t.Helper()
		schema, err := compiler.Compile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("compile staged %s: %v", name, err)
		}
		return schema
	}
	const wrapperName = "cue-response-v2.schema.json"
	wrapper := compile(wrapperName)
	asJSON := func(t *testing.T, value any) any {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var decoded any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		return decoded
	}
	wrap := func(response any) cueObject {
		return cueObject{"cue_schema": "chorus-review.cue-response.v2", "interaction_ref": "interaction-000001", "response": response}
	}
	shape := func(tag string, fields cueObject) cueObject {
		r := cueObject{"response_schema": "chorus-review." + tag}
		maps.Copy(r, fields)
		return r
	}
	with := func(base cueObject, key string, value any) cueObject {
		result := maps.Clone(base)
		result[key] = value
		return result
	}
	ref := cueObject{"blob_ref": "sha256:" + strings.Repeat("1", 64), "byte_length": 1}
	empty := []any{}
	stop := cueObject{"action": "stop"}
	stopsAt := func(key string) cueObject { return with(stop, key, ref) }
	problem := cueObject{"problem_ref": "p1", "purpose": "Align Cue shapes", "outcome": "Validate a supported response",
		"boundaries": "Keep runtime admission unchanged", "finding_refs": []string{"finding-000001"},
		"disposition": "build", "disposition_rationale": "Restore stage compatibility"}
	solution := cueObject{"title": "Add response references", "approach": "Retain strict branches",
		"implementation_commitments": []string{"Preserve existing references"}, "verification_expectations": []string{"Stage and check the schema"},
		"tradeoffs": empty, "residual_risks": empty, "source_refs": empty}
	chosen := []cueObject{{"problem": problem, "solution": solution}}

	// These are wire shapes, not grants of authority for a live interaction.
	// Retained branches are listed first, in their original order.
	cases := []struct {
		name      string
		positives []cueObject
	}{
		{"review-control-response-v1", []cueObject{shape("review-control-response.v1", cueObject{"action": "approve_review", "candidate_ref": ref})}},
		{"assignment-recovery-response-v1", []cueObject{shape("assignment-recovery-response.v1", stop)}},
		{"assignment-recovery-response-v2", []cueObject{shape("assignment-recovery-response.v2", stop)}},
		{"onward-overlap-response-v1", []cueObject{shape("onward-overlap-response.v1", cueObject{"action": "stop", "revision": 1, "scope_digest": ref["blob_ref"]})}},
		{"v4-decision-frame-response-v1", []cueObject{shape("decision-frame-response.v1", cueObject{"objective": "Inspect the decision", "frame_groups": empty, "constraints": empty, "boundary_decisions": empty})}},
		{"v4-option-choice-response-v1", []cueObject{shape("option-choice-response.v1", cueObject{"choices": empty})}},
		{"disposition-matrix-response-v1", []cueObject{{"disposition_response_schema": "chorus-review.disposition-response.v1", "implementation_brief_ref": "implementation-brief-000001", "elements": empty, "revised_artifact_refs": empty, "diff_refs": empty}}},
		{"terminal-response-v1", []cueObject{{"terminal_response_schema": "chorus-review.terminal-response.v1", "disposition": "cancelled", "rationale": "Stopped at this boundary", "accepted_risk_refs": empty, "evidence_refs": empty}}},
		{"review-control-response-v2", []cueObject{
			shape("review-control-response.v2", stop),
			shape("review-control-response.v2", cueObject{"action": "adjust_roles", "role_actions": []cueObject{{"role_id": "architect", "action": "omit_role"}}}),
		}},
		{"framing-input-response-v2", []cueObject{
			shape("framing-input-response.v2", stop),
			shape("framing-input-response.v2", cueObject{"action": "use_presented", "presented_input_ref": ref}),
			shape("framing-input-response.v2", cueObject{"action": "submit_alternate", "presented_input_ref": ref,
				"alternate_input": cueObject{"media_type": "application/json", "encoding": "base64", "byte_length": 2, "sha256": ref["blob_ref"], "data": "e30="}}),
		}},
		{"framing-text-answers-v1", []cueObject{
			shape("framing-text-answers.v1", stopsAt("questionnaire_ref")),
			shape("framing-text-answers.v1", cueObject{"action": "continue", "questionnaire_ref": ref,
				"answers": []cueObject{{"question_ref": "question-000001", "text": "Keep the existing boundary."}}}),
		}},
		{"problem-portfolio-response-v1", []cueObject{
			shape("problem-portfolio-response.v1", stopsAt("facts_ref")),
			shape("problem-portfolio-response.v1", cueObject{"action": "authorize_base_refinement", "facts_ref": ref, "base_ref": ref}),
		}},
		{"problem-options-input-response-v1", []cueObject{
			shape("problem-options-input-response.v1", stopsAt("framing_output_ref")),
			shape("problem-options-input-response.v1", cueObject{"action": "authorize_selected_refinement", "framing_output_ref": ref, "base_ref": ref, "inputs": empty}),
		}},
		{"problem-options-input-response-v2", []cueObject{
			shape("problem-options-input-response.v2", stopsAt("framing_output_ref")),
			shape("problem-options-input-response.v2", cueObject{"action": "authorize_selected_refinement", "framing_output_ref": ref, "base_ref": ref, "inputs": empty, "chosen_answers": chosen}),
		}},
		{"option-choice-response-v3", []cueObject{
			shape("option-choice-response.v3", stopsAt("options_frame_ref")),
			shape("option-choice-response.v3", cueObject{"action": "select", "options_frame_ref": ref,
				"selections": []cueObject{{"unit_ref": "unit-000001", "candidate_ref": "candidate-000001"}}}),
		}},
		{"implementation-report-response-v2", []cueObject{
			shape("implementation-report-response.v2", stopsAt("implementation_brief_ref")),
			shape("implementation-report-response.v2", cueObject{"action": "report", "implementation_brief_ref": ref, "terminal_disposition": "deferred", "rationale": "No implementation was undertaken", "accepted_risk_refs": empty,
				"report": cueObject{"summary": "Leave the work for a separate decision", "preparation": "manual", "obligations": empty, "original_risks": empty, "new_risks": empty}}),
		}},
	}
	var names []string
	var familySchemas []*jsonschema.Schema
	for _, tc := range cases {
		name := tc.name + ".schema.json"
		names = append(names, name)
		familySchemas = append(familySchemas, compile(name))
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for j, r := range tc.positives {
				value := asJSON(t, r)
				if err := familySchemas[i].Validate(value); err != nil {
					t.Fatalf("fixture %d is invalid for its response family: %v", j, err)
				}
				if err := wrapper.Validate(wrap(value)); err != nil {
					t.Errorf("staged wrapper rejects family fixture %d: %v", j, err)
				}
				var matches []string
				for k, schema := range familySchemas {
					if schema.Validate(value) == nil {
						matches = append(matches, names[k])
					}
				}
				if !slices.Equal(matches, names[i:i+1]) {
					t.Errorf("fixture %d matches %v, want only %s", j, matches, names[i])
				}
				if wrapper.Validate(wrap(asJSON(t, with(r, "unexpected", true)))) == nil {
					t.Errorf("fixture %d accepted with an unknown nested key", j)
				}
				if _, ok := r["action"]; ok && wrapper.Validate(wrap(asJSON(t, with(r, "action", "not_an_action")))) == nil {
					t.Errorf("fixture %d accepted with an unknown action", j)
				}
			}
		})
	}
	var wire struct {
		Properties struct {
			Response struct {
				OneOf []struct {
					Ref string `json:"$ref"`
				} `json:"oneOf"`
			} `json:"response"`
		} `json:"properties"`
	}
	raw, err := os.ReadFile(filepath.Join(dir, wrapperName))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	var refs []string
	for _, branch := range wire.Properties.Response.OneOf {
		refs = append(refs, branch.Ref)
	}
	if !slices.Equal(refs, names) {
		t.Errorf("staged wrapper branches = %v, want %v", refs, names)
	}

	known := shape("review-control-response.v1", stop)
	negatives := map[string]cueObject{
		"extra envelope key":             with(wrap(known), "unexpected", true),
		"malformed interaction ref":      with(wrap(known), "interaction_ref", "interaction-1"),
		"wrong envelope version":         with(wrap(known), "cue_schema", "chorus-review.cue-response.v1"),
		"non-object response":            wrap("stop"),
		"unknown response discriminator": wrap(shape("unknown-response.v1", stop)),
		"missing required ref":           wrap(shape("framing-input-response.v2", cueObject{"action": "use_presented"})),
		"wrong ref type":                 wrap(shape("option-choice-response.v3", cueObject{"action": "stop", "options_frame_ref": "not-a-reference"})),
		"conflicting Stop payload":       wrap(shape("framing-input-response.v2", cueObject{"action": "stop", "presented_input_ref": ref})),
		"retired approval in v2":         wrap(shape("review-control-response.v2", cueObject{"action": "approve_review", "candidate_ref": ref})),
		"unknown nested role action": wrap(shape("review-control-response.v2", cueObject{"action": "adjust_roles",
			"role_actions": []cueObject{{"role_id": "architect", "action": "not_an_action"}}})),
		"v2 chosen answers under v1": wrap(shape("problem-options-input-response.v1", cueObject{"action": "authorize_selected_refinement", "framing_output_ref": ref, "base_ref": ref, "inputs": empty, "chosen_answers": chosen})),
	}
	for _, key := range []string{"cue_schema", "interaction_ref", "response"} {
		item := wrap(known)
		delete(item, key)
		negatives["missing "+key] = item
	}
	for name, cue := range negatives {
		t.Run(name, func(t *testing.T) {
			if wrapper.Validate(asJSON(t, cue)) == nil {
				t.Error("staged wrapper accepted malformed Cue")
			}
		})
	}
}

func stagedCueSchemaDir(t *testing.T) string {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = repo
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, raw)
		}
		return strings.TrimSpace(string(raw))
	}
	release := buildinfo.Identity{
		Version: "v0.0.0-cue-schema-test", Commit: run("git", "rev-parse", "HEAD"),
		OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH,
	}
	const pkg = "github.com/wikey/chorus-review/internal/buildinfo"
	dir := t.TempDir()
	binary := filepath.Join(dir, "chorus-review")
	run("go", "build", "-buildvcs=false", "-trimpath", "-ldflags",
		fmt.Sprintf("-X %s.version=%s -X %s.commit=%s", pkg, release.Version, pkg, release.Commit),
		"-o", binary, "./cmd/chorus-review")
	initial := filepath.Join(dir, "staged")
	if _, err := bundle.Stage(bundle.StageRequest{SourceRoot: repo, LayoutPath: filepath.Join(repo, "config", "bundle-layout-v1.json"), BinaryPath: binary, OutputRoot: initial, Release: release}); err != nil {
		t.Fatal(err)
	}
	relocated := filepath.Join(t.TempDir(), "relocated")
	if err := os.Rename(initial, relocated); err != nil {
		t.Fatal(err)
	}
	if _, err := bundle.VerifyRoot(relocated); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(relocated, "share", "chorus-review", "schemas")
}
