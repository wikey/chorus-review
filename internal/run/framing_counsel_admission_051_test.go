package run

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

// These synthetic recorded requests exercise inert hydration and supply
// preparation. They do not authorize dispatch or represent committed Cue input.
func Test051CounselCapturedAdmission(t *testing.T) {
	const response = `{"perspective":{"item_ref":"perspective-1","text":"Keep the evidence useful — Ω.","support_refs":["support-1"]},"items":[{"item_ref":"problem-1","finding_refs":["finding-1"],"resolution_basis":"options_candidate","disposition":{"value":"build","rationale":"The missing observation is actionable."},"priority":{"value":"high","rationale":"The whole Problem blocks a useful observation."},"effort":{"estimate":"unknown","basis":"Implementation detail is absent.","uncertainty":"The test harness may already exist."},"advice":[{"item_ref":"advice-1","text":"Record the observation.","rationale":"It makes the outcome inspectable.","qualifications":["Use the captured inputs."],"support_refs":["support-1"]}],"support_refs":[]}],"bundles":[]}`
	for _, boundary := range []string{"hydrated", "supplied"} {
		faults := []string{"build", "defer", "reject", "unknown_alias", "foreign_finding", "missing_finding", "duplicate_identity", "over_cap", "missing_basis", "captured_schema", "current_authority"}
		if boundary == "supplied" {
			faults = append(faults, "current_attempt", "current_digest")
		} else {
			faults = append(faults, "current_step")
		}
		for _, fault := range faults {
			t.Run(boundary+"/"+fault, func(t *testing.T) {
				reader, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "run"))
				if err != nil {
					t.Fatal(err)
				}
				put := func(value any) store.ContentRef {
					t.Helper()
					ref, err := putJSON(reader, value)
					if err != nil {
						t.Fatal(err)
					}
					return ref
				}
				marshal := func(value any) []byte {
					t.Helper()
					data, err := json.Marshal(value)
					if err != nil {
						t.Fatal(err)
					}
					return data
				}
				location := deliberate.CounselSourceLocation{ContentRef: put(map[string]any{"facts": []string{"captured evidence"}}), Pointer: "/facts/0"}
				limits := map[string]int{"high": 1, "medium": 4, "low": 100}
				findings := []any{map[string]any{"finding": map[string]any{"stable_finding_ref": "finding-1"}}}
				data := []byte(response)
				schema, err := productschema.Read("problem-counsel-v2.schema.json")
				if err != nil {
					t.Fatal(err)
				}
				valid := fault == "build" || fault == "defer" || fault == "reject"
				switch fault {
				case "defer", "reject":
					data = []byte(strings.Replace(response, `"value":"build"`, `"value":"`+fault+`"`, 1))
				case "unknown_alias":
					data = []byte(strings.Replace(response, `"support-1"`, `"unknown"`, 1))
				case "foreign_finding":
					data = []byte(strings.Replace(response, `"finding-1"`, `"foreign"`, 1))
				case "missing_finding":
					findings = append(findings, map[string]any{"finding": map[string]any{"stable_finding_ref": "finding-2"}})
				case "duplicate_identity":
					data = []byte(strings.Replace(response, `"advice-1"`, `"perspective-1"`, 1))
				case "over_cap":
					limits["high"] = 0
				case "missing_basis":
					var object map[string]any
					if err := json.Unmarshal(data, &object); err != nil {
						t.Fatal(err)
					}
					delete(object["items"].([]any)[0].(map[string]any), "resolution_basis")
					data = marshal(object)
				case "captured_schema":
					var shape map[string]any
					if err := json.Unmarshal(schema, &shape); err != nil {
						t.Fatal(err)
					}
					shape["$defs"].(map[string]any)["text"].(map[string]any)["minLength"] = 1000
					schema = marshal(shape)
				}
				task := marshal(map[string]any{"findings": findings, "own_ballot": map[string]any{"alias": "ballot:reviewer", "role_ref": "reviewer"}, "priority_limits": limits, "support_aliases": map[string]deliberate.CounselSourceLocation{"support-1": location}})
				owner := AssignmentV1{AssignmentRef: "assignment-1", StepRef: "framing_counsel", TaskRef: "task-1", RoleID: "reviewer"}
				if fault == "current_step" {
					owner.StepRef = "options_generate"
				}
				ownerRef := put(owner)
				decision := put(AssignmentDecisionV1{AssignmentRef: ownerRef})
				row := AssignmentState{AssignmentArtifactRef: ownerRef, DecisionRef: &decision}
				envelope := request.ExecutorRequestV8{RequestSuffixParts: []request.PartV2{{Kind: request.PartKindRoleInstruction, Content: []byte("role")}, {Kind: request.PartKindSourceContent, PartRef: "counsel-task:task-1", Content: task}}, ResponseContract: request.ResponseContract{ArtifactType: catalog.ProblemCounselArtifactType, CanonicalSchema: schema, ModelCallBinding: &request.ModelCallContextBinding{ContextRef: catalog.ContextProblemCounsel}}}
				var admitted any
				if boundary == "hydrated" {
					if fault == "current_authority" {
						row.DecisionRef = nil
					}
					call, err := hydrateCapturedCounselCallV8(reader, row, envelope, put(BundleBindingV1{}), store.ContentRef{}, nil)
					if strings.HasPrefix(fault, "current_") {
						if err == nil {
							t.Fatal("missing decision or wrong owning step authorized hydration")
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					admitted, err = call.Parse(data)
					if fault == "captured_schema" && (err == nil || !strings.Contains(err.Error(), "response schema rejection")) {
						t.Fatal("captured canonical rejection lost precedence over typed/semantic admission", err)
					}
					canonicalFault := fault == "unknown_alias" || fault == "missing_basis" || fault == "captured_schema"
					if canonicalFault && err == nil {
						t.Fatal("canonical failure was deferred")
					}
					if !canonicalFault && err != nil {
						t.Fatalf("typed canonical formation failed before semantic policy: %v", err)
					}
					if err == nil {
						err = call.Semantic(admitted)
					}
					if valid && err != nil {
						t.Fatalf("captured simplified Counsel rejected: %v", err)
					}
					if !valid {
						if err == nil {
							t.Fatal("invalid fresh Counsel admitted")
						}
						return
					}
					if err := call.Semantic(map[string]any{}); err == nil {
						t.Fatal("untyped result accepted")
					}
					// Another admission gets the same allowance, not a consumed counter.
					if err := call.Semantic(admitted); err != nil {
						t.Fatalf("captured caps were pooled: %v", err)
					}
				} else {
					requestRef := put(envelope)
					attemptRef := put(inferenceAttemptWire{AssignmentRef: ownerRef, TargetRef: "target-1", RequestRef: requestRef})
					failure := assignmentRecoveryFailure{AssignmentContent: ownerRef, CurrentTarget: "target-1", AttemptRefs: []store.ContentRef{attemptRef}}
					state := State{Steps: []StepState{{StepRef: "framing_counsel", Status: "awaiting_input"}}}
					if fault == "current_authority" {
						state.Steps[0].Status = "running"
					}
					file := filepath.Join(t.TempDir(), "response.json")
					if err := os.WriteFile(file, data, 0600); err != nil {
						t.Fatal(err)
					}
					digest := sha256.Sum256(data)
					responseDigest := hex.EncodeToString(digest[:])
					if fault == "current_attempt" {
						failure.CurrentTarget = "different-target"
					}
					if fault == "current_digest" {
						responseDigest = strings.Repeat("0", 64)
					}
					result, err := prepareCounselSupplyV8(reader, state, catalog.PreparedConfigurationV3{}, failure, assignmentRecoveryActionV1{ResponsePath: file, ResponseSHA256: responseDigest, Preparation: "manual"})
					if strings.HasPrefix(fault, "current_") {
						if err == nil {
							t.Fatal("wrong current step, attempt or file digest accepted supplied response")
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					if result.Rejected == valid {
						t.Fatalf("rejected=%v for valid=%v", result.Rejected, valid)
					}
					if !valid {
						return
					}
					admitted = result.Parsed
					var reopened deliberate.ProblemCounselV2
					if err := json.Unmarshal(result.Structured, &reopened); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(reopened, admitted) {
						t.Fatal("supply serialized a different typed value")
					}
				}
				value, ok := admitted.(deliberate.ProblemCounselV2)
				if !ok || len(value.Perspective.SupportRefs) != 1 || value.Perspective.SupportRefs[0] != location || value.Items[0].Advice[0].SupportRefs[0] != location {
					t.Fatalf("support aliases did not bind to captured locations: %#v", admitted)
				}
				if limits["high"] != 1 || limits["medium"] != 4 || limits["low"] != 100 {
					t.Fatal("admission mutated shared limits")
				}
			})
		}
	}
}
