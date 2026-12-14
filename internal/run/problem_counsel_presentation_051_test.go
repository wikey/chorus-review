package run

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

// Synthetic recorded values exercise projection, not fresh admission or a live journey.
func Test051CounselViewsAndAdapterRemoval(t *testing.T) {
	reader, _, err := store.OpenWriter(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	put := func(value any) store.ContentRef {
		t.Helper()
		b, e := json.Marshal(value)
		if e != nil {
			t.Fatal(e)
		}
		ref, e := reader.PutBlob(b)
		if e != nil {
			t.Fatal(e)
		}
		return ref
	}
	source := put(map[string]any{"captured": "原文\n"})
	support := []deliberate.CounselSourceLocation{{ContentRef: source, Pointer: "/captured"}}
	value := deliberate.ProblemCounselV2{
		Perspective: deliberate.ProblemCounselPerspective{ItemRef: "perspective", Text: "Role-wide perspective, not an operator strategy.", SupportRefs: support},
		Items:       []deliberate.ProblemCounselItem{},
		Bundles:     []deliberate.ProblemCounselBundle{{BundleRef: "bundle", ItemRefs: []string{"problem-0", "problem-1"}, Rationale: "Shared correction surface for joint operator consideration.", Boundaries: "Each member retains its own assessments."}},
	}
	for i, disposition := range []string{"build", "defer", "reject"} {
		basis := "options_candidate"
		if i == 1 {
			basis = "investigation_led"
		}
		if i == 2 {
			basis = "answer_directed"
		}
		value.Items = append(value.Items, deliberate.ProblemCounselItem{
			ItemRef: fmt.Sprintf("problem-%d", i), FindingRefs: []string{fmt.Sprintf("finding-%d", i)}, ResolutionBasis: basis,
			Disposition: deliberate.CounselAssessment{Value: disposition, Rationale: "Disposition reason"},
			Note:        "  Note 原文\n",
			Priority:    deliberate.CounselAssessment{Value: "low", Rationale: "Priority independent of disposition"},
			Effort:      deliberate.CounselEffort{Estimate: "unknown", Basis: "Missing sizing evidence", Uncertainty: "Dependency is unresolved"}, SupportRefs: support,
			Advice: []deliberate.ProblemCounselAdvice{{ItemRef: fmt.Sprintf("advice-%d", i), Text: "Substantive advice, not Instructions", Rationale: "Advice reason", Qualifications: []string{"  retain qualification\n"}, SupportRefs: support}},
		})
	}
	wire, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var copied map[string]any
	if err = json.Unmarshal(wire, &copied); err != nil {
		t.Fatal(err)
	}
	copied["original_marker"] = "Retain fields outside the current typed projection."
	original, err := json.MarshalIndent(copied, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	payloadRef, err := reader.PutBlob(original)
	if err != nil {
		t.Fatal(err)
	}
	roles := []counselRoleResultV8{}
	for _, role := range []string{"role-b", "role-a"} {
		roles = append(roles, counselRoleResultV8{RoleID: role, AdmissionRef: put(map[string]string{"role": role}), ResponseRef: payloadRef})
	}
	waveRef := put(counselWaveResultV8{Schema: "chorus-review.counsel-wave.v1", Roles: roles})
	inputRef := put(map[string]any{"findings": []any{map[string]any{"finding": map[string]any{"stable_finding_ref": "finding-0"}}, map[string]any{"finding": map[string]any{"stable_finding_ref": "finding-1"}}, map[string]any{"finding": map[string]any{"stable_finding_ref": "finding-2"}}}})
	selectionRef := put(map[string]any{"recorded": "selection"})
	state := State{Steps: []StepState{{StepRef: "framing_input", StageRef: "framing", Status: "completed", Outputs: []ArtifactRef{{deliberate.FramingInputSchemaV2, inputRef}, {framingInputFamilyV8.ResultType, selectionRef}}}}}
	views, err := presentProblemOriginViewsV8(reader, state, ConfigurationResolutionV8{}, problemOriginCounselV1, waveRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(views.Contributions) != 2 {
		t.Fatalf("contributions=%d", len(views.Contributions))
	}
	if views.FramingInputRef != inputRef || views.SelectionRef != selectionRef || !reflect.DeepEqual(views.Findings, []string{"finding-0", "finding-1", "finding-2"}) {
		t.Fatal("recorded selection lost")
	}
	for i, c := range views.Contributions {
		t.Run(roles[i].RoleID, func(t *testing.T) {
			if c.ContributionRef != roles[i].AdmissionRef || c.Role != roles[i].RoleID || c.PayloadRef != payloadRef || !bytes.Equal(c.Payload, original) {
				t.Fatal("original identity, order or full bytes lost")
			}
			if c.Candidate.Strategy != nil || c.Candidate.ProblemCountRationale != nil {
				t.Error("invented portfolio strategy or count rationale")
			}
			if len(c.Candidate.Problems) != 3 {
				t.Errorf("simplified outlines lost: %+v", c.Candidate)
			} else {
				for j, p := range c.Candidate.Problems {
					want := value.Items[j]
					if p.ProblemRef != want.ItemRef || p.Purpose != nil || p.Outcome != nil || p.Boundaries != nil || p.Disposition != want.Disposition.Value || p.DispositionRationale == nil || *p.DispositionRationale != want.Disposition.Rationale || !reflect.DeepEqual(p.FindingRefs, want.FindingRefs) {
						t.Errorf("outline %d changed or invented prose: %+v", j, p)
					}
				}
			}
			b, _ := json.Marshal(c)
			var obj map[string]any
			_ = json.Unmarshal(b, &obj)
			if _, ok := obj["strategy_origin"]; ok {
				t.Error("Counsel has an invented strategy location")
			}
			if _, ok := obj["count_rationale_origin"]; ok {
				t.Error("Counsel has an invented count-rationale location")
			}
			items, _ := obj["items"].([]any)
			wantRefs := []string{"perspective", "problem-0", "advice-0", "problem-1", "advice-1", "problem-2", "advice-2", "bundle"}
			wantPointers := []string{"/perspective", "/items/0", "/items/0/advice/0", "/items/1", "/items/1/advice/0", "/items/2", "/items/2/advice/0", "/bundles/0"}
			wantKinds := []string{"perspective", "problem", "advice", "problem", "advice", "problem", "advice", "bundle"}
			wantProblems := []string{"", "problem-0", "problem-0", "problem-1", "problem-1", "problem-2", "problem-2", ""}
			if len(items) != len(wantRefs) {
				t.Errorf("original item inventory=%v", items)
			} else {
				for j, item := range items {
					m := item.(map[string]any)
					loc := m["location"].(map[string]any)
					var ref store.ContentRef
					b, _ := json.Marshal(loc["payload_ref"])
					_ = json.Unmarshal(b, &ref)
					if m["item_ref"] != wantRefs[j] || loc["pointer"] != wantPointers[j] || ref != payloadRef {
						t.Errorf("item %d location: %+v", j, m)
					}
					if m["kind"] != wantKinds[j] {
						t.Errorf("item %d kind: %+v", j, m)
					}
					if wantProblems[j] != "" && m["problem_ref"] != wantProblems[j] {
						t.Errorf("item %d relationship: %+v", j, m)
					}
					if wantProblems[j] == "" {
						if _, ok := m["problem_ref"]; ok {
							t.Errorf("item %d invented a parent problem: %+v", j, m)
						}
					}
				}
			}
			if len(c.Bundles) != 1 {
				t.Errorf("bundle view=%+v", c.Bundles)
			} else {
				bundle := c.Bundles[0]
				if bundle.BundleRef != "bundle" || !reflect.DeepEqual(bundle.ItemRefs, []string{"problem-0", "problem-1"}) {
					t.Errorf("bundle identity or members differ: %+v", bundle)
				}
				for _, located := range []struct {
					name string
					loc  problemFieldLocationV1
					want string
				}{{"location", bundle.Location, "/bundles/0"}, {"rationale", bundle.Rationale, "/bundles/0/rationale"}, {"boundaries", bundle.Boundaries, "/bundles/0/boundaries"}} {
					if located.loc.PayloadRef != payloadRef || located.loc.Pointer != located.want {
						t.Errorf("bundle %s location differs: %+v", located.name, located.loc)
					}
				}
			}
			if len(c.ProblemOrigins) != 24 {
				t.Errorf("field locations=%d", len(c.ProblemOrigins))
			}
			for j, origin := range c.ProblemOrigins {
				fields := []string{"problem_ref", "finding_refs", "disposition", "disposition_rationale", "resolution_basis", "priority", "priority_rationale", "effort"}
				suffixes := []string{"", "/finding_refs", "/disposition/value", "/disposition/rationale", "/resolution_basis", "/priority/value", "/priority/rationale", "/effort/estimate"}
				if origin.Location.PayloadRef != payloadRef || origin.ProblemRef != fmt.Sprintf("problem-%d", j/8) || origin.Field != fields[j%8] || origin.Location.Pointer != fmt.Sprintf("/items/%d%s", j/8, suffixes[j%8]) {
					t.Errorf("field location %d differs: %+v", j, origin)
				}
			}
			candidate, _ := json.Marshal(c.Candidate)
			var cm map[string]any
			_ = json.Unmarshal(candidate, &cm)
			problems, _ := cm["problems"].([]any)
			for _, p := range problems {
				for _, key := range []string{"instructions", "priority", "effort", "advice", "guidance", "exclusions"} {
					if _, ok := p.(map[string]any)[key]; ok {
						t.Errorf("candidate invented selected %s", key)
					}
				}
			}
		})
	}
	t.Run("role_specific_provenance", func(t *testing.T) {
		pairs := presentedProblemCounselItems(views.Contributions)
		want := []deliberate.CounselItemRef{}
		for _, role := range roles {
			for _, id := range []string{"perspective", "problem-0", "advice-0", "problem-1", "advice-1", "problem-2", "advice-2", "bundle"} {
				want = append(want, deliberate.CounselItemRef{ContributionRef: role.AdmissionRef, ItemRef: id})
			}
		}
		if !reflect.DeepEqual(pairs, want) {
			t.Errorf("pairs=%+v; want %+v", pairs, want)
		}
		sources := problemCandidateSources(views.Contributions)
		if len(sources) != 2 || sources[0].Ref == sources[1].Ref {
			t.Fatal("equal payloads collapsed role identities")
		}
	})
	t.Run("fresh_provenance_binding", func(t *testing.T) {
		instructions := "Operator-authored Instructions"
		portfolio := deliberate.ProblemPortfolioV1{Strategy: "Operator strategy", ProblemCountRationale: "Operator partition rationale"}
		for _, p := range value.Items {
			problem := deliberate.ProblemV1{ProblemRef: p.ItemRef, Purpose: "Operator-authored purpose for " + p.ItemRef + ".", Outcome: "Operator-authored outcome for " + p.ItemRef + ".", Boundaries: "Operator-authored boundary for " + p.ItemRef + ".", FindingRefs: p.FindingRefs, Disposition: p.Disposition.Value, DispositionRationale: p.Disposition.Rationale}
			if problem.Disposition == "build" {
				problem.Instructions = &instructions
			}
			portfolio.Problems = append(portfolio.Problems, problem)
		}
		for _, tc := range []struct {
			name, item   string
			contribution store.ContentRef
			valid        bool
		}{
			{"perspective", "perspective", roles[0].AdmissionRef, true},
			{"other_problem", "problem-2", roles[0].AdmissionRef, true},
			{"disjoint_advice", "advice-2", roles[0].AdmissionRef, true},
			{"bundle_reference", "bundle", roles[0].AdmissionRef, true},
			{"equal_other_role", "advice-2", roles[1].AdmissionRef, true},
			{"bare_payload", "advice-2", payloadRef, false},
			{"unknown_item", "unknown", roles[0].AdmissionRef, false},
			{"invented_portfolio", "portfolio", roles[0].AdmissionRef, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				pair := deliberate.CounselItemRef{ContributionRef: tc.contribution, ItemRef: tc.item}
				input := deliberate.ProblemOptionsInputV1{Problem: portfolio.Problems[0], Guidance: []deliberate.ProblemGuidanceSelection{{GuidanceRef: "selected", ProblemRef: "problem-0", Text: "Operator-qualified meaning", Qualifications: []string{}, Use: "explore", CounselRefs: []deliberate.CounselItemRef{pair}}}}
				response := deliberate.ProblemOptionsInputResponseV1{Action: "authorize_complete_options_input", ProblemPortfolioMaterializationInput: deliberate.ProblemPortfolioMaterializationInput{Portfolio: &portfolio}, Inputs: []deliberate.ProblemOptionsInputV1{input}}
				_, inputs, e := deliberate.MaterializeProblemOptionsInputs(response, problemCandidateSources(views.Contributions), nil, views.Findings, presentedProblemCounselItems(views.Contributions))
				if (e == nil) != tc.valid {
					t.Fatalf("binding error=%v, want valid=%v", e, tc.valid)
				}
				if e == nil && !reflect.DeepEqual(inputs, response.Inputs) {
					t.Fatal("selected operator meaning changed")
				}
			})
		}
	})
	for _, name := range []string{"problem_counsel_legacy.go", "problem_counsel_legacy_test.go"} {
		t.Run("removed/"+name, func(t *testing.T) {
			if _, e := os.Stat("../deliberate/" + name); !os.IsNotExist(e) {
				t.Errorf("temporary adapter remains: %v", e)
			}
		})
	}
	t.Run("published_collection", func(t *testing.T) {
		assignments := []store.ContentRef{}
		rows := []AssignmentState{}
		for _, role := range roles {
			assignment := put(AssignmentV1{AssignmentRef: role.RoleID, RoleID: role.RoleID})
			attempt := put(inferenceAttemptWire{RequestRef: source, AdmissionFactRef: &role.AdmissionRef})
			assignments = append(assignments, assignment)
			rows = append(rows, AssignmentState{AssignmentRef: role.RoleID, AssignmentArtifactRef: assignment, Status: "selected", SelectedValueRef: &payloadRef, AttemptRefs: []store.ContentRef{attempt}})
		}
		assignmentWave := put(AssignmentWaveV1{AssignmentRefs: assignments})
		published := put(map[string]string{"already_published": "Do not replace this recorded slot with the selected row value."})
		collectState := State{
			ReviewControl:       ReviewControlState{ApprovedReviewRecordRef: &source},
			AssignmentExecution: AssignmentExecutionState{Assignments: rows, Waves: []AssignmentWaveState{{ArtifactRef: assignmentWave, Status: "settled"}}},
			Steps:               []StepState{{StepRef: "framing_counsel", StageRef: "framing", Status: "running", Inputs: []ArtifactRef{{semanticQuestionPresentationV1, source}, {AssignmentWaveArtifactV1, assignmentWave}}, Outputs: []ArtifactRef{{"chorus-review.problem-counsel.v2", published}}}},
		}
		wave, outputs, e := collectAdmittedCounselWaveV8(reader, collectState, nil)
		if e != nil {
			t.Fatal(e)
		}
		want := []ArtifactRef{{"chorus-review.problem-counsel.v2", published}, {"chorus-review.problem-counsel.v2", payloadRef}}
		if !reflect.DeepEqual(outputs, want) || len(wave.Roles) != 2 {
			t.Fatalf("result family/publication changed: %+v %+v", outputs, wave)
		}
		for i, role := range wave.Roles {
			if role.RoleID != roles[i].RoleID || role.AdmissionRef != roles[i].AdmissionRef || role.ResponseRef != want[i].Content {
				t.Errorf("original order/identity lost: %+v", role)
			}
		}
	})
	t.Run("missing_payload", func(t *testing.T) {
		missing := roles[0]
		missing.ResponseRef = put(map[string]string{"temporary": "payload"})
		path, e := reader.BlobPath(missing.ResponseRef)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.Remove(path); e != nil {
			t.Fatal(e)
		}
		ref := put(counselWaveResultV8{Roles: []counselRoleResultV8{missing}})
		if _, e = presentProblemOriginViewsV8(reader, state, ConfigurationResolutionV8{}, problemOriginCounselV1, ref); e == nil {
			t.Fatal("missing bytes hidden")
		}
	})
	t.Run("invalid_json", func(t *testing.T) {
		bad := roles[0]
		bad.ResponseRef, err = reader.PutBlob([]byte("{"))
		if err != nil {
			t.Fatal(err)
		}
		ref := put(counselWaveResultV8{Roles: []counselRoleResultV8{bad}})
		if _, e := presentProblemOriginViewsV8(reader, state, ConfigurationResolutionV8{}, problemOriginCounselV1, ref); e == nil {
			t.Fatal("invalid JSON hidden")
		}
	})
}
