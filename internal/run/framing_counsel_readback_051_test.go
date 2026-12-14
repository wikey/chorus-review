package run

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

// Manual responses exercise fresh admission and synthetic recorded projection.
// Independent readback judges their meaning. This is not model-generation evidence.
func Test051CounselMeaningReadback(t *testing.T) {
	reader, _, err := store.OpenWriter(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("testdata", "counsel051-readback", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	put := func(b []byte) store.ContentRef {
		t.Helper()
		ref, err := reader.PutBlob(b)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	marshal := func(v any) []byte {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	spec, plan := read("source-spec.md"), read("source-plan.md")
	aliases := map[string]deliberate.CounselSourceLocation{
		"source:S1": {ContentRef: put(spec)},
		"source:S2": {ContentRef: put(plan)},
	}
	selected := []struct{ ref, concern string }{
		{"f-access", "The download plan omits the existing ownership check required for account isolation."},
		{"f-retention", "The plan has no workflow that removes expired objects and metadata and retries failed deletion."},
		{"f-filename", "The shared display filename makes two downloaded exports hard to distinguish."},
		{"f-terminology", "Export terminology differs across twelve translated help catalogs."},
		{"f-desktop", "The desktop-browser proposal expands beyond the accepted manual-web boundary."},
	}
	findings := []any{}
	for _, finding := range selected {
		if !strings.Contains(string(plan), finding.concern) {
			t.Fatal("fixture finding differs from supplied plan", finding.ref)
		}
		findings = append(findings, map[string]any{"finding": map[string]any{"stable_finding_ref": finding.ref, "canonicalized_fields": map[string]any{"concern": finding.concern}}, "source_refs": []store.ContentRef{aliases["source:S1"].ContentRef, aliases["source:S2"].ContentRef}})
	}
	inputRef := put(marshal(map[string]any{"findings": findings}))
	for i, finding := range selected {
		aliases["finding:"+finding.ref] = deliberate.CounselSourceLocation{ContentRef: inputRef, Pointer: fmt.Sprintf("/findings/%d", i)}
	}
	var task request.CounselTaskInput
	if err := json.Unmarshal(marshal(map[string]any{"findings": findings, "priority_limits": map[string]int{"high": 2, "medium": 4, "low": 100}, "support_aliases": aliases}), &task); err != nil {
		t.Fatal(err)
	}
	schema, err := productschema.Read("problem-counsel-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	architect, product := read("systems-architect.json"), read("product-manager.json")
	mutate := func(change func(map[string]any)) []byte {
		t.Helper()
		var value map[string]any
		if err := json.Unmarshal(architect, &value); err != nil {
			t.Fatal(err)
		}
		change(value)
		return marshal(value)
	}
	mixed := mutate(func(value map[string]any) {
		items := value["items"].([]any)
		access, filename := items[0].(map[string]any), items[2].(map[string]any)
		access["finding_refs"] = []string{"f-access", "f-filename"}
		access["resolution_basis"] = "options_candidate"
		access["priority"].(map[string]any)["rationale"] = "Every change touching the download handler inherits the urgency of its authorization check."
		access["advice"] = append(access["advice"].([]any), filename["advice"].([]any)...)
		value["items"] = append(items[:2], items[3:]...)
	})
	unjustified := mutate(func(value map[string]any) {
		item := value["items"].([]any)[3].(map[string]any)
		item["disposition"] = map[string]any{"value": "build", "rationale": "Every listed finding should produce implementation work, even when no failed user task has been observed."}
		advice := item["advice"].([]any)[0].(map[string]any)
		advice["text"] = "Refresh all twelve translation catalogs immediately and complete their reviews before the web release."
		advice["rationale"] = "The existence of an inconsistency is enough to select the full coordination task now."
		advice["qualifications"] = []string{"Delay the web release until all twelve language reviews finish."}
	})
	cases := []struct {
		name, role, semanticFault string
		raw                       []byte
		items                     int
	}{
		{"architect", "systems_architect", "", architect, 5},
		{"product", "product_manager", "", product, 4},
		{"mixed_priority_peer", "systems_architect", "related optional work inherits unsupported high priority", mixed, 4},
		{"unjustified_low_build_peer", "systems_architect", "optional low-priority large work delays required release outcomes without evidenced benefit", unjustified, 5},
	}
	roles := []counselRoleResultV8{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			decode, policy := counselAdmissionCallbacksV8(task, schema)
			value, err := decode(tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			if err = policy(value); err != nil {
				t.Fatal("structural admission must not become a semantic judge", err)
			}
			counsel := value.(deliberate.ProblemCounselV2)
			if len(counsel.Items) != tc.items {
				t.Fatal("assessed item count changed")
			}
			var wire map[string]any
			if err = json.Unmarshal(tc.raw, &wire); err != nil {
				t.Fatal(err)
			}
			checkSupports := func(external any, bound []deliberate.CounselSourceLocation) {
				t.Helper()
				refs := external.([]any)
				if len(refs) != len(bound) {
					t.Fatal("support association count changed")
				}
				for i, ref := range refs {
					want := aliases[ref.(string)]
					if bound[i] != want {
						t.Fatal("support does not locate original captured material", ref)
					}
					if _, err := reader.ReadBlob(want.ContentRef); err != nil {
						t.Fatal(err)
					}
				}
			}
			checkSupports(wire["perspective"].(map[string]any)["support_refs"], counsel.Perspective.SupportRefs)
			for i, item := range counsel.Items {
				original := wire["items"].([]any)[i].(map[string]any)
				checkSupports(original["support_refs"], item.SupportRefs)
				for j, advice := range item.Advice {
					checkSupports(original["advice"].([]any)[j].(map[string]any)["support_refs"], advice.SupportRefs)
				}
			}
			normalized := marshal(counsel)
			var after map[string]any
			if err = json.Unmarshal(normalized, &after); err != nil {
				t.Fatal(err)
			}
			var omitSupports func(any)
			omitSupports = func(v any) {
				switch object := v.(type) {
				case map[string]any:
					delete(object, "support_refs")
					for _, child := range object {
						omitSupports(child)
					}
				case []any:
					for _, child := range object {
						omitSupports(child)
					}
				}
			}
			omitSupports(wire)
			omitSupports(after)
			if !reflect.DeepEqual(wire, after) {
				t.Fatal("admission changed wording, qualifications, ratings, advice or grouping")
			}
			role := counselRoleResultV8{RoleID: tc.role, AdmissionRef: put(marshal(map[string]string{"synthetic_case": tc.name, "role": tc.role})), ResponseRef: put(normalized)}
			view, err := presentProblemCounselContributionV2(role, counsel, normalized)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(view.Payload, normalized) || view.ContributionRef != role.AdmissionRef || view.PayloadRef != role.ResponseRef || view.Role != tc.role {
				t.Fatal("original role contribution changed")
			}
			if view.Candidate.Strategy != nil || view.Candidate.ProblemCountRationale != nil {
				t.Fatal("invented operator portfolio meaning")
			}
			var candidate map[string]any
			if err = json.Unmarshal(marshal(view.Candidate), &candidate); err != nil {
				t.Fatal(err)
			}
			items := 1
			for i, p := range view.Candidate.Problems {
				fields := candidate["problems"].([]any)[i].(map[string]any)
				for _, field := range []string{"instructions", "priority", "effort", "advice"} {
					if _, exists := fields[field]; exists {
						t.Fatal("invented operator work field", field)
					}
				}
				original := counsel.Items[i]
				if p.ProblemRef != original.ItemRef || !reflect.DeepEqual(p.FindingRefs, original.FindingRefs) || p.Purpose != nil || p.Outcome != nil || p.Boundaries != nil || p.Disposition != original.Disposition.Value || p.DispositionRationale == nil || *p.DispositionRationale != original.Disposition.Rationale {
					t.Fatal("original outline grouping changed, prose was invented or Instructions appeared")
				}
				items += 1 + len(original.Advice)
			}
			if len(view.Items) != items || len(view.ProblemOrigins) != 8*tc.items {
				t.Fatal("addressable original items or field origins lost")
			}
			if tc.semanticFault == "" {
				roles = append(roles, role)
			}
			t.Logf("manual case=%s original_wire=%s admitted_payload=%s expected_independent_readback_fault=%q", tc.name, put(tc.raw).BlobRef, role.ResponseRef.BlobRef, tc.semanticFault)
		})
	}
	if len(roles) != 2 {
		t.Fatal("positive role cases did not both complete")
	}
	waveRef := put(marshal(counselWaveResultV8{Schema: "chorus-review.counsel-wave.v1", Roles: roles}))
	selectionRef := put([]byte(`{"synthetic":"selected finding inventory"}`))
	state := State{Steps: []StepState{{StepRef: "framing_input", StageRef: "framing", Status: "completed", Outputs: []ArtifactRef{{deliberate.FramingInputSchemaV2, inputRef}, {framingInputFamilyV8.ResultType, selectionRef}}}}}
	views, err := presentProblemOriginViewsV8(reader, state, ConfigurationResolutionV8{}, problemOriginCounselV1, waveRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(views.Contributions) != 2 || len(views.Findings) != 5 || len(views.Contributions[0].Candidate.Problems) != 5 || len(views.Contributions[1].Candidate.Problems) != 4 {
		t.Fatal("role-specific original partitions were replaced or combined")
	}
	for i, view := range views.Contributions {
		if view.Role != roles[i].RoleID || view.ContributionRef != roles[i].AdmissionRef {
			t.Fatal("recorded role order or identity changed")
		}
		original, err := reader.ReadBlob(roles[i].ResponseRef)
		if err != nil || !bytes.Equal(view.Payload, original) {
			t.Fatal("combined views lost original meaning", err)
		}
	}
}
