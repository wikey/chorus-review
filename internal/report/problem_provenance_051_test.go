package report

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// Indirect-only roots distinguish actual graph traversal from evidence that
// happens to be indexed independently by another step or log entry. These are
// projection fixtures, not fresh operator admission or native lifecycle tests.
func Test051ReportProvenanceNavigation(t *testing.T) {
	for _, origin := range []string{"counsel_wave"} {
		for _, root := range []string{"brief", "report", "chosen_report", "portfolio_presentation", "options_presentation", "framing_origin"} {
			for _, missing := range []bool{false, true} {
				name := origin + "/" + root
				if missing {
					name += "/missing_payload"
				} else {
					name += "/available"
				}
				t.Run(name, func(t *testing.T) {
					f := newFixture()
					f.state.Configuration.Resolution.ArtifactType = run.ConfigurationResolutionArtifactV8
					original := f.blobs.put([]byte("original captured plan bytes\n"))
					payload := f.blobs.put(map[string]any{"strategy": "original role advice remains distinct from the qualification", "units": []any{map[string]any{"unit_ref": "advice-item", "implementation_guidance": "Inspect independently fixed evidence."}}})
					request := f.blobs.put(map[string]any{"request_schema": "chorus-review.executor-request.v8", "construction_input_refs": []run.ArtifactRef{{ArtifactType: "chorus-review.source-content.v1", Content: original}}})
					admission := f.blobs.put(map[string]any{"admission_schema": "chorus-review.model-call-admission.v1", "request_ref": request, "structured_value_ref": payload})
					contribution, kind := admission, "counsel"
					originRoot := f.blobs.put(map[string]any{"wave_schema": "chorus-review.counsel-wave.v1", "roles": []any{map[string]any{"role_id": "role-original", "admission_ref": admission, "response_ref": payload, "request_ref": request}}})
					pair := map[string]any{"contribution_ref": contribution, "item_ref": "advice-item"}
					// Deliberately not a fresh-valid complete Problem. The report
					// projects its recorded identities and prose rather than applying
					// the response schema or materializer again.
					work := map[string]any{"problem": map[string]any{"problem_ref": "problem-one", "purpose": "", "finding_refs": []string{"finding-recorded"}}, "guidance": []any{map[string]any{"guidance_ref": "guidance-qualified", "problem_ref": "problem-one", "text": "Inspect the fixed expectation before repeating.", "qualifications": []string{"Retain the original captured plan."}, "counsel_refs": []any{pair}}}, "exclusions": []any{map[string]any{"exclusion_ref": "exclude-rewrite", "problem_ref": "problem-one", "excluded_meaning": "Leave the original sources intact.", "counsel_refs": []any{pair}}}}
					input := f.blobs.put(work)
					presentationKind := "chorus-review.problem-options-input-brief.v1"
					step, section := "options_input", 8
					if root == "portfolio_presentation" {
						presentationKind, step, section = "chorus-review.problem-portfolio-brief.v1", "framing_portfolio", 6
					}
					presentation := f.blobs.put(map[string]any{"schema": presentationKind, "origin": origin, "origin_root": originRoot, "contributions": []any{map[string]any{"kind": kind, "contribution_ref": contribution, "payload_ref": payload, "role": "role-original", "strategy_origin": map[string]any{"payload_ref": payload, "pointer": "/strategy"}}}})
					answer := f.blobs.put(map[string]any{"cue_schema": "chorus-review.cue-response.v2", "response": map[string]any{"response_schema": "chorus-review.problem-options-input-response.v1"}, "origin": origin, "origin_root": originRoot, "presentation_ref": presentation, "inputs": []any{work}})
					frame := f.blobs.put(map[string]any{"options_frame_schema": "chorus-review.options-frame.v2", "accepted_answer_ref": answer, "units": []any{map[string]any{"unit_ref": "problem-one", "content_ref": input}}})
					brief := f.blobs.put(map[string]any{"implementation_brief_schema": "chorus-review.implementation-brief.v3", "options_frame_ref": frame, "units": []any{map[string]any{"unit_ref": "problem-one", "frame_content_ref": input, "work_frame": work}}})
					if root == "chosen_report" {
						accepted := f.blobs.put(map[string]any{"cue_schema": "chorus-review.cue-response.v2", "response": map[string]any{"response_schema": "chorus-review.problem-options-input-response.v2"}, "origin": origin, "origin_root": originRoot, "presentation_ref": presentation, "chosen_answers": []any{work}})
						brief = f.blobs.put(map[string]any{"implementation_brief_schema": "chorus-review.implementation-brief.v4", "units": []any{map[string]any{"unit_ref": "problem-one", "origin": map[string]any{"kind": "chosen", "options_input_answer_ref": accepted}, "work_frame": work}}})
					}
					rootRef, rootKind := brief, "chorus-review.implementation-brief.v3"
					if root == "report" || root == "chosen_report" {
						rootRef, rootKind = f.blobs.put(map[string]any{"implementation_brief_ref": brief}), "chorus-review.implementation-report.v2"
					}
					if root == "framing_origin" {
						rootRef = originRoot
						rootKind = "chorus-review.counsel-wave.v1"
					}
					f.state.Steps = []run.StepState{{StepRef: "option_choice", StageRef: "options", Status: "completed", Outputs: []run.ArtifactRef{{ArtifactType: rootKind, Content: rootRef}}}}
					if root == "portfolio_presentation" || root == "options_presentation" {
						f.state.Steps = nil
						f.state.NextStepRef = &step
						f.state.PendingInteraction = &run.PendingInteraction{InteractionRef: "interaction-recorded", Brief: presentation}
					} else if root == "framing_origin" {
						section = 6
						f.state.Steps[0].StageRef = "framing"
						f.state.Steps[0].StepRef = "framing_counsel"
					} else {
						section = 9
					}
					if missing {
						delete(f.blobs, payload.BlobRef)
					}
					snapshot := f.snapshot(f.state, false)
					index := collectEvidence(snapshot)
					for label, ref := range map[string]store.ContentRef{"contribution": contribution, "payload": payload, "original": original, "request": request} {
						item := index.items[blobKey(ref.BlobRef)]
						if item == nil {
							t.Fatalf("native graph lost indirect %s", label)
						}
						if label == "payload" && missing {
							if item.available || !index.unavailable[section] {
								t.Fatalf("missing payload lost section %d attribution", section)
							}
						} else if !item.available {
							t.Fatalf("available %s discarded", label)
						}
					}
					if !missing && (root == "brief" || root == "report") {
						item := index.items[blobKey(input.BlobRef)]
						if item == nil || !item.available {
							t.Fatal("admitted input was discarded or lost")
						}
						for _, ref := range []string{"problem-one", "finding-recorded", "guidance-qualified", "exclude-rewrite", "advice-item"} {
							if !slices.Contains(item.semanticRefs, ref) {
								t.Errorf("input semantic ref %s missing", ref)
							}
						}
					}
					text, err := renderProjection(snapshot)
					if err != nil {
						t.Fatal(err)
					}
					if !bytes.Contains(text, []byte(payload.BlobRef)) || !bytes.Contains(text, []byte(contribution.BlobRef)) {
						t.Fatal("rendered evidence omits original contribution/payload")
					}
				})
			}
		}
	}
}

func Test051RetiredReportFamiliesStayOpaque(t *testing.T) {
	for _, kind := range []string{
		"chorus-review.remediation-portfolio.v2",
		"chorus-review.unit-factor-wave.v2",
		"chorus-review.unit-factor-result.v2",
		"chorus-review.options-input-outcome.v2",
		"chorus-review.single-framing-recommendation.v2",
	} {
		t.Run(kind, func(t *testing.T) {
			f := newFixture()
			leaf := f.blobs.put([]byte("only reachable through the retired payload"))
			payload := f.blobs.put(map[string]any{"request_ref": leaf, "work_ref": leaf, "portfolio_ref": leaf, "package_ref": leaf, "answer_ref": leaf})
			f.state.Steps = []run.StepState{{StepRef: "recorded", StageRef: "framing", Status: "completed", Outputs: []run.ArtifactRef{{ArtifactType: kind, Content: payload}}}}
			if registeredArtifactType(kind) {
				t.Fatal("retired payload still has a traversal contract")
			}
			index := collectEvidence(f.snapshot(f.state, false))
			if !index.isAvailable(payload) || index.items[blobKey(leaf.BlobRef)] != nil {
				t.Fatal("opaque payload was discarded or its undeclared child was traversed")
			}
		})
	}
	for _, origin := range []string{"single_proposal", "unrecognized"} {
		if _, known := problemOriginRootType(origin); known {
			t.Fatalf("unsupported origin %q gained a traversal type", origin)
		}
	}
	for _, kind := range []string{"proposal", "unrecognized"} {
		if _, known := problemContributionType(kind); known {
			t.Fatalf("unsupported contribution %q gained a traversal type", kind)
		}
	}
}

func Test051CounselSupportNavigation(t *testing.T) {
	for _, root := range []string{"payload", "wave", "presentation"} {
		for _, missing := range []bool{false, true} {
			name := root + "/available"
			if missing {
				name = root + "/missing_support"
			}
			t.Run(name, func(t *testing.T) {
				f := newFixture()
				f.state.Configuration.Resolution.ArtifactType = run.ConfigurationResolutionArtifactV8
				supports := []store.ContentRef{f.blobs.put(map[string]string{"text": "perspective source"}), f.blobs.put(map[string]string{"text": "Problem source"}), f.blobs.put(map[string]string{"text": "advice source"})}
				location := func(i int) []any { return []any{map[string]any{"content_ref": supports[i], "pointer": "/text"}} }
				payload := f.blobs.put(map[string]any{"perspective": map[string]any{"item_ref": "view", "text": "recorded perspective", "support_refs": location(0)}, "items": []any{map[string]any{"item_ref": "problem", "support_refs": location(1), "advice": []any{map[string]any{"item_ref": "advice", "support_refs": location(2)}}}}, "bundles": []any{}})
				// Intentionally partial copied values: navigating recorded locations must not
				// invoke the fresh response schema, cap policy, or source-truth checks.
				rootRef, kind := payload, "chorus-review.problem-counsel.v2"
				if root == "wave" {
					rootRef = f.blobs.put(map[string]any{"roles": []any{map[string]any{"response_ref": payload}}})
					kind = "chorus-review.counsel-wave.v1"
				}
				if root == "presentation" {
					rootRef = f.blobs.put(map[string]any{"contributions": []any{map[string]any{"kind": "counsel", "payload_ref": payload, "items": []any{map[string]any{"item_ref": "advice", "location": map[string]any{"payload_ref": payload, "pointer": "/items/0/advice/0"}}}}}})
					kind = "chorus-review.problem-portfolio-brief.v1"
				}
				f.state.Steps = []run.StepState{{StepRef: "framing_counsel", StageRef: "framing", Status: "completed", Outputs: []run.ArtifactRef{{ArtifactType: kind, Content: rootRef}}}}
				if missing {
					delete(f.blobs, supports[2].BlobRef)
				}
				index := collectEvidence(f.snapshot(f.state, false))
				for i, ref := range supports {
					item := index.items[blobKey(ref.BlobRef)]
					if item == nil {
						t.Errorf("indirect support %d lost", i)
						continue
					}
					if item.available == (missing && i == 2) {
						t.Errorf("support %d availability=%v", i, item.available)
					}
				}
				if missing && !index.unavailable[6] {
					t.Error("missing support lost Framing attribution")
				}
			})
		}
	}
}

func Test051ReportProvenanceProjectionBoundaries(t *testing.T) {
	wireObject := func(t *testing.T, value any) map[string]any {
		t.Helper()
		wire, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		object, err := decodeObject(wire)
		if err != nil {
			t.Fatal(err)
		}
		return object
	}
	for _, kind := range []string{"unregistered.problem-shape", "chorus-review.cue-response.v2"} {
		t.Run("unrelated/"+kind, func(t *testing.T) {
			f := newFixture()
			leaf := f.blobs.put([]byte("unrelated data"))
			value := map[string]any{"response": map[string]any{"response_schema": "unregistered-response"}, "origin": "single_proposal", "origin_root": leaf, "presentation_ref": leaf, "inputs": []any{map[string]any{"problem": map[string]any{"problem_ref": "unrelated-problem"}}}}
			if refs := declaredRefsForType(kind, wireObject(t, value), f.blobs); len(refs) != 0 {
				t.Fatalf("unrelated value gained a native graph: %+v", refs)
			}
			if refs := semanticRefsForType(kind, wireObject(t, value)); len(refs) != 0 {
				t.Fatalf("unrelated value gained Problem semantics: %v", refs)
			}
		})
	}
	t.Run("unknown recorded origin stays opaque", func(t *testing.T) {
		f := newFixture()
		ref := f.blobs.put(map[string]any{"recommendation_schema": "chorus-review.single-framing-recommendation.v2", "proposal_ref": f.frame})
		value := map[string]any{"origin": "unrecognized", "origin_root": ref, "contributions": []any{map[string]any{"kind": "unrecognized", "contribution_ref": ref}}}
		refs := declaredRefsForType("chorus-review.problem-options-input-brief.v1", wireObject(t, value), f.blobs)
		if len(refs) != 1 || refs[0].kind != "chorus-review.referenced-evidence.v1" || refs[0].ref != ref {
			t.Fatalf("guessed an original record type: %+v", refs)
		}
	})
	t.Run("unknown contribution payload stays opaque", func(t *testing.T) {
		f := newFixture()
		payload := f.blobs.put(map[string]any{"schema": "chorus-review.problem-counsel.v2", "perspective": map[string]any{"support_refs": []any{map[string]any{"content_ref": f.frame}}}})
		value := map[string]any{"contributions": []any{map[string]any{"kind": "unrecognized", "payload_ref": payload}}}
		refs := declaredRefsForType("chorus-review.problem-portfolio-brief.v1", wireObject(t, value), f.blobs)
		if len(refs) != 1 || refs[0].kind != "chorus-review.referenced-evidence.v1" || refs[0].ref != payload {
			t.Fatalf("unknown payload gained a typed graph: %+v", refs)
		}
	})
	for _, kind := range []string{"chorus-review.problem-portfolio-outcome.v1", "chorus-review.problem-options-input-outcome.v1"} {
		t.Run("distinct outcome/"+kind, func(t *testing.T) {
			f := newFixture()
			answer, result := f.frame, f.normalized
			value := map[string]any{"response_ref": answer, "result_refs": []store.ContentRef{result}}
			if kind == "chorus-review.problem-options-input-outcome.v1" {
				value = map[string]any{"answer_ref": answer, "result_refs": []run.ArtifactRef{{ArtifactType: "chorus-review.problem-options-input.v1", Content: result}}}
			}
			refs := declaredRefsForType(kind, wireObject(t, value), f.blobs)
			if len(refs) != 2 || refs[0].kind != "chorus-review.cue-response.v2" || refs[0].ref != answer || refs[1].ref != result {
				t.Fatalf("outcome lost its declared shape: %+v", refs)
			}
		})
	}
}
