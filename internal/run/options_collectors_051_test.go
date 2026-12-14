package run

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func collectorCompleteCandidate051() optionsCandidateV8 {
	return optionsCandidateV8{Title: "Plan", Approach: "Implement the selected work", ImplementationCommitments: []string{"Implement"}, VerificationExpectations: []string{"Verify"}, Tradeoffs: []string{}, ResidualRisks: []string{}, SourceRefs: []string{"source-1"}}
}

// These direct callback controls cover fresh semantic admission, not canonical
// schema decoding or a managed provider/supply journey.
func Test051OptionsFreshSemanticAdmission(t *testing.T) {
	_, reader, _ := choiceRunFixture(t)
	work, _ := choiceWork(t, reader, "problem-1", "guidance-1")
	input := request.OptionsGenerationInputV8{UnitRef: "problem-1", Content: work, MaximumCandidates: 2, SourceLocations: []request.OptionsSourceLocationV8{{Alias: "source-1"}}}
	_, semantic := optionsGenerationParsersV8(nil, catalog.ContextOptionCandidatesFramedGeneralV2, input)
	t.Run("complete free solution", func(t *testing.T) {
		if err := semantic(optionsCandidatesResponseV8{Candidates: []optionsCandidateV8{collectorCompleteCandidate051()}}); err != nil {
			t.Fatal(err)
		}
	})
	for _, test := range []struct {
		name   string
		mutate func(*optionsCandidateV8)
	}{
		{"blank title", func(v *optionsCandidateV8) { v.Title = " " }},
		{"blank approach", func(v *optionsCandidateV8) { v.Approach = " " }},
		{"missing commitments", func(v *optionsCandidateV8) { v.ImplementationCommitments = nil }},
		{"blank commitment", func(v *optionsCandidateV8) { v.ImplementationCommitments = []string{" "} }},
		{"missing verification", func(v *optionsCandidateV8) { v.VerificationExpectations = nil }},
		{"absent tradeoffs", func(v *optionsCandidateV8) { v.Tradeoffs = nil }},
		{"absent risks", func(v *optionsCandidateV8) { v.ResidualRisks = nil }},
		{"absent sources", func(v *optionsCandidateV8) { v.SourceRefs = nil }},
		{"foreign source", func(v *optionsCandidateV8) { v.SourceRefs = []string{"foreign"} }},
		{"repeated source", func(v *optionsCandidateV8) { v.SourceRefs = []string{"source-1", "source-1"} }},
		{"half emphasis", func(v *optionsCandidateV8) { v.Emphasis.ProblemRef = stringPtr("problem-1") }},
		{"directed general", func(v *optionsCandidateV8) {
			v.Emphasis = optionsCandidateEmphasisV8{stringPtr("problem-1"), stringPtr("guidance-1")}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			v := collectorCompleteCandidate051()
			test.mutate(&v)
			if semantic(optionsCandidatesResponseV8{Candidates: []optionsCandidateV8{v}}) == nil {
				t.Fatal("fresh malformed solution was accepted")
			}
		})
	}
	for _, count := range []int{0, 3} {
		t.Run(fmt.Sprintf("candidate count %d", count), func(t *testing.T) {
			response := optionsCandidatesResponseV8{Candidates: make([]optionsCandidateV8, count)}
			for i := range response.Candidates {
				response.Candidates[i] = collectorCompleteCandidate051()
			}
			if semantic(response) == nil {
				t.Fatal("fresh count was accepted")
			}
		})
	}
	t.Run("assigned pair and fresh emphasis refusals", func(t *testing.T) {
		assigned := input
		assigned.AssignedTilt = &deliberate.ProblemDirectionRef{ProblemRef: "problem-1", GuidanceRef: "guidance-1"}
		_, check := optionsGenerationParsersV8(nil, catalog.ContextOptionCandidatesFramedAssignedV2, assigned)
		directed := collectorCompleteCandidate051()
		directed.Emphasis = optionsCandidateEmphasisV8{stringPtr("problem-1"), stringPtr("guidance-1")}
		free := collectorCompleteCandidate051()
		if err := check(optionsCandidatesResponseV8{Candidates: []optionsCandidateV8{directed, free}}); err != nil {
			t.Fatal(err)
		}
		for _, emphasis := range []optionsCandidateEmphasisV8{{}, {stringPtr("foreign"), stringPtr("guidance-1")}, {stringPtr("problem-1"), stringPtr("foreign")}} {
			bad := directed
			bad.Emphasis = emphasis
			if check(optionsCandidatesResponseV8{Candidates: []optionsCandidateV8{bad, free}}) == nil {
				t.Fatal("fresh assigned emphasis accepted")
			}
		}
	})
	t.Run("fresh evaluator peer and rubric bindings", func(t *testing.T) {
		input := request.OptionsEvaluationInputV8{PeerCandidates: []request.OptionsEvaluationPeerV8{{CandidateRef: "peer-1"}, {CandidateRef: "peer-2"}}, Criteria: []string{"criterion"}}
		_, check := optionsEvaluationParsersV8(nil, input)
		fresh := func() optionsEvaluationsResponseV8 {
			var v optionsEvaluationsResponseV8
			if err := json.Unmarshal([]byte(`{"evaluations":[{"candidate_ref":"peer-1","classifications":{"criterion":"yes"},"rationale":"why"},{"candidate_ref":"peer-2","classifications":{"criterion":"unclear"},"rationale":"why"}]}`), &v); err != nil {
				t.Fatal(err)
			}
			return v
		}
		if err := check(fresh()); err != nil {
			t.Fatal(err)
		}
		for _, mutate := range []func(*optionsEvaluationsResponseV8){
			func(v *optionsEvaluationsResponseV8) { v.Evaluations = v.Evaluations[:1] },
			func(v *optionsEvaluationsResponseV8) { v.Evaluations[0].CandidateRef = "foreign" },
			func(v *optionsEvaluationsResponseV8) { v.Evaluations[1].CandidateRef = "peer-1" },
			func(v *optionsEvaluationsResponseV8) { v.Evaluations[0].Classifications = map[string]string{} },
			func(v *optionsEvaluationsResponseV8) {
				v.Evaluations[0].Classifications = map[string]string{"foreign": "yes"}
			},
			func(v *optionsEvaluationsResponseV8) { v.Evaluations[0].Classifications["criterion"] = "invalid" },
			func(v *optionsEvaluationsResponseV8) { v.Evaluations[0].Rationale = "" },
		} {
			v := fresh()
			mutate(&v)
			if check(v) == nil {
				t.Fatal("fresh peer/rubric mismatch accepted")
			}
		}
	})
}

// Synthetic admitted records deliberately omit old assignments, schema/config
// bodies and request bindings. They are not naturally reached managed journeys.
func Test051OptionsCollectorProjection(t *testing.T) {
	type fixture struct {
		reader                         *store.Store
		state                          State
		log                            ReducedRunLog
		selected                       selectedOptionsFrameV8
		roles                          []ballotRoleAuthorityV8
		values, results, requests      []store.ContentRef
		generation, evaluation, supply store.ContentRef
		candidate                      optionsCandidateV8
	}
	build := func(t *testing.T) fixture {
		_, reader, _ := choiceRunFixture(t)
		f := fixture{reader: reader, roles: make([]ballotRoleAuthorityV8, 2), log: ReducedRunLog{Steps: map[string]ReducedLogStep{}}}
		put := func(v any) store.ContentRef {
			ref, err := putJSON(reader, v)
			if err != nil {
				t.Fatal(err)
			}
			return ref
		}
		f.selected.FrameRef = mustBlob(t, reader, "frame")
		f.selected.OutcomeRef = mustBlob(t, reader, "outcome")
		f.supply = mustBlob(t, reader, "recorded operator reference")
		f.candidate = collectorCompleteCandidate051()
		f.candidate.Title = " " // first-boundary refusal above, projected here
		units := []string{}
		for u := 0; u < 2; u++ {
			work, ref := choiceWork(t, reader, fmt.Sprintf("problem-%d", u+1), "guidance")
			f.selected.Contents = append(f.selected.Contents, work)
			f.selected.ContentRefs = append(f.selected.ContentRefs, ref)
			for m := 0; m < 2; m++ {
				f.roles[m].Role.RoleID = fmt.Sprintf("member-%d", m+1)
				task, err := json.Marshal(request.OptionsGenerationInputV8{UnitRef: "synthetic-different-request-unit", SourceLocations: []request.OptionsSourceLocationV8{{Alias: "source-1"}}, MaximumCandidates: 0})
				if err != nil {
					t.Fatal(err)
				}
				req := put(request.ExecutorRequestV8{SchemaVersion: 8, RequestSchema: request.ExecutorRequestSchemaV8, RequestSuffixParts: []request.PartV2{{Kind: request.PartKindRoleInstruction, Content: []byte("role")}, {Kind: request.PartKindSourceContent, Content: task}}})
				value := put(optionsCandidatesResponseV8{Candidates: []optionsCandidateV8{f.candidate}})
				result := optionsGenerationResultWireV2{Schema: "synthetic-admitted-schema", UnitRef: work.Problem.ProblemRef, MemberRef: f.roles[m].Role.RoleID, FrameContentRef: mustBlob(t, reader, "synthetic-old-frame"), RequestRef: req, SelectedValueRef: value, AssignmentRef: mustBlob(t, reader, fmt.Sprintf("assignment-%d-%d", u, m)), Authorship: "provider"}
				if m == 1 {
					result.Authorship = "operator"
					result.OperatorResponseRef = &f.supply
				}
				f.results = append(f.results, put(result))
				f.values = append(f.values, value)
				f.requests = append(f.requests, req)
				units = append(units, work.Problem.ProblemRef)
			}
		}
		f.generation = put(optionsGenerationWaveWireV2{Schema: "synthetic-admitted-wave", ResultRefs: f.results, UnitRefs: units})
		f.state.Steps = []StepState{{StepRef: "options_generate", Status: "completed", Outputs: []ArtifactRef{{optionsGenerationWaveV2, f.generation}, {"chorus-review.operator-stage-response.v1", f.supply}}}}
		f.log.Steps["options_generate"] = ReducedLogStep{Status: "closed", Outcome: "completed", Result: &f.generation}
		var evaluated optionsEvaluationsResponseV8
		if err := json.Unmarshal([]byte(`{"evaluations":[{"candidate_ref":"unit-2-member-2-candidate-1","classifications":{"recorded-marker":"preserved"},"rationale":"original judgment"}]}`), &evaluated); err != nil {
			t.Fatal(err)
		}
		evalResult := put(optionsEvaluationResultWireV2{Schema: "synthetic-admitted-evaluation", UnitRef: "problem-2", MemberRef: "recorded-evaluator", SelectedValueRef: put(evaluated), Authorship: "operator"})
		f.evaluation = put(optionsEvaluationWaveWireV2{Schema: "synthetic-admitted-wave", ResultRefs: []store.ContentRef{evalResult}})
		f.state.Steps = append(f.state.Steps, StepState{StepRef: "options_evaluate", Status: "completed", Outputs: []ArtifactRef{{optionsEvaluationWaveV2, f.evaluation}, {"chorus-review.operator-stage-response.v1", f.supply}}})
		f.log.Steps["options_evaluate"] = ReducedLogStep{Status: "closed", Outcome: "completed", Result: &f.evaluation}
		return f
	}
	remove := func(t *testing.T, f fixture, ref store.ContentRef) {
		path, err := f.reader.BlobPath(ref)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("peers use requested recorded slots and exclude self", func(t *testing.T) {
		f := build(t)
		remove(t, f, f.results[2])
		remove(t, f, f.requests[3])
		peers, err := optionsEvaluationPeersV8(f.reader, f.state, ConfigurationResolutionV8{}, f.selected, f.roles, 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(peers) != 1 || peers[0].CandidateRef != "unit-2-member-2-candidate-1" || peers[0].UnitRef != "problem-2" {
			t.Fatalf("wrong peer identity: %+v", peers)
		}
		var got optionsCandidateV8
		if err = json.Unmarshal(peers[0].Content, &got); err != nil || !reflect.DeepEqual(got, f.candidate) {
			t.Fatalf("admitted peer changed: %+v %v", got, err)
		}
	})
	for _, cross := range []bool{false, true} {
		t.Run(fmt.Sprintf("choice offers cross=%t", cross), func(t *testing.T) {
			f := build(t)
			if !cross {
				remove(t, f, f.evaluation)
			}
			brief, err := selectedOptionChoiceOffersV8(f.reader, f.log, f.state, ConfigurationResolutionV8{}, f.selected, cross)
			if err != nil {
				t.Fatal(err)
			}
			if brief.GenerationWaveRef != f.generation || len(brief.Units) != 2 {
				t.Fatalf("wrong generation: %+v", brief)
			}
			wantSolution := deliberate.OptionSolutionV3{Title: f.candidate.Title, Approach: f.candidate.Approach, ImplementationCommitments: f.candidate.ImplementationCommitments, VerificationExpectations: f.candidate.VerificationExpectations, Tradeoffs: f.candidate.Tradeoffs, ResidualRisks: f.candidate.ResidualRisks, SourceRefs: f.candidate.SourceRefs}
			for u, unit := range brief.Units {
				if unit.UnitRef != f.selected.Contents[u].Problem.ProblemRef || unit.FrameContentRef != f.selected.ContentRefs[u] || !slices.Equal(unit.SourceAliases, []string{"source-1"}) || len(unit.Offers) != 2 {
					t.Fatalf("wrong unit: %+v", unit)
				}
				for m, offer := range unit.Offers {
					if offer.CandidateRef != fmt.Sprintf("unit-%d-member-%d-candidate-1", u+1, m+1) || offer.GenerationResultRef != f.results[u*2+m] || offer.SelectedValueRef != f.values[u*2+m] || !reflect.DeepEqual(offer.Solution, wantSolution) {
						t.Fatalf("offer changed: %+v", offer)
					}
					if m == 1 && (offer.Authorship != "operator" || offer.OperatorResponseRef == nil || *offer.OperatorResponseRef != f.supply) {
						t.Fatalf("operator attribution lost: %+v", offer)
					}
					if m == 0 && offer.Authorship != "provider" {
						t.Fatalf("provider attribution lost: %+v", offer)
					}
				}
			}
			if cross {
				if brief.EvaluationWaveRef == nil || *brief.EvaluationWaveRef != f.evaluation || len(brief.Units[1].Offers[1].Evaluations) != 1 {
					t.Fatalf("evaluation lost: %+v", brief)
				}
				v := brief.Units[1].Offers[1].Evaluations[0]
				if v.EvaluatorMemberRef != "recorded-evaluator" || v.Authorship != "operator" || v.Classifications["recorded-marker"] != "preserved" || v.Rationale != "original judgment" {
					t.Fatalf("judgment changed: %+v", v)
				}
			} else if brief.EvaluationWaveRef != nil || len(brief.Units[1].Offers[1].Evaluations) != 0 {
				t.Fatal("generated_only invented evaluation")
			}
		})
	}
	for _, which := range []string{"generation wave", "selected value", "captured request", "evaluation wave"} {
		t.Run("read fault "+which, func(t *testing.T) {
			f := build(t)
			refs := map[string]store.ContentRef{"generation wave": f.generation, "selected value": f.values[0], "captured request": f.requests[0], "evaluation wave": f.evaluation}
			remove(t, f, refs[which])
			if _, err := selectedOptionChoiceOffersV8(f.reader, f.log, f.state, ConfigurationResolutionV8{}, f.selected, true); err == nil {
				t.Fatal("unavailable required data accepted")
			}
		})
	}
	t.Run("closed generation barrier remains", func(t *testing.T) {
		f := build(t)
		f.state.Steps[0].Status = "running"
		if _, err := selectedOptionChoiceOffersV8(f.reader, f.log, f.state, ConfigurationResolutionV8{}, f.selected, false); err == nil {
			t.Fatal("open generation accepted")
		}
		if _, err := optionsEvaluationPeersV8(f.reader, f.state, ConfigurationResolutionV8{}, f.selected, f.roles, 0, 0); err == nil {
			t.Fatal("open generation dispatched peers")
		}
	})
}
