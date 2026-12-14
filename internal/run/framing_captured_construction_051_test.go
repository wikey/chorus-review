package run

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// The setup traverses the physical CLI through Review and ballots. The probes
// then call the real constructors directly with deliberately changed copies of
// admitted values. They test inert construction, not natural interruption or
// permission to dispatch those synthetic requests.
func Test051NativeFramingConstructionProjection(t *testing.T) {
	counter := filepath.Join(t.TempDir(), "processes")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
	exerciseCompositionLegacyCutover(t, 0, true, func(t *testing.T, _, _, runDir string, state State, _ semanticQuestionBriefV1) {
		reader := mustReader(t, runDir)
		resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
		if err != nil {
			t.Fatal(err)
		}
		prepared, sources, err := restorePreparedV8(reader, state, *reviewStep(&state))
		if err != nil {
			t.Fatal(err)
		}
		selected, err := readSelectedBallotInputV8(reader, state)
		if err != nil {
			t.Fatal(err)
		}
		roles, err := readBallotRoleAuthoritiesV8(reader, state, prepared, resolution)
		if err != nil || len(roles) == 0 {
			t.Fatalf("captured role setup: %v", err)
		}
		counselTask, err := readCounselTaskInputV8(reader, state, resolution, roles[0].Role.RoleID)
		if err != nil {
			t.Fatal(err)
		}
		readFile := func(t *testing.T, path string) []byte {
			t.Helper()
			value, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			return value
		}
		logPath := filepath.Join(runDir, store.RunLogV2Name)
		originalLog, originalCalls := readFile(t, logPath), readFile(t, counter)
		t.Cleanup(func() {
			if !bytes.Equal(originalLog, readFile(t, logPath)) || !bytes.Equal(originalCalls, readFile(t, counter)) {
				t.Error("inert constructor probes published run events or launched a process")
			}
		})
		removeBlob := func(t *testing.T, ref store.ContentRef) {
			t.Helper()
			data, err := reader.ReadBlob(ref)
			if err != nil {
				t.Fatal(err)
			}
			path, err := reader.BlobPath(ref)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				got, err := reader.PutBlob(data)
				if err != nil || got != ref {
					t.Fatalf("restore test-owned blob: %v", err)
				}
			})
		}
		put := func(t *testing.T, value any) store.ContentRef {
			t.Helper()
			ref, err := putJSON(reader, value)
			if err != nil {
				t.Fatal(err)
			}
			return ref
		}
		t.Run("construction_inputs", func(t *testing.T) {
			test051ConstructionInputsProjection(t, reader, state, resolution, prepared, sources, removeBlob, put)
		})
		t.Run("recorded role joins", func(t *testing.T) {
			// "unused selected result refs" retired with the approval basis: the
			// completion roster derivation cross-checks each branch's selected value
			// against the assignment rows, so those refs are consumed, not ignored.
			for _, name := range []string{"copied Review metadata", "prepared target value", "unused target blob", "copied projection list", "no completed record", "unreadable completed record", "missing frozen member", "missing resolved member", "missing prepared member", "missing registry target", "missing captured target"} {
				t.Run(name, func(t *testing.T) {
					s, p, r := state, prepared, resolution
					wantError := false
					switch name {
					case "copied Review metadata", "missing frozen member":
						// The completion basis pins the factual completion record
						// and its final candidate; the historical approved record
						// retired with the approval surface.
						record, err := readJSON[ReviewCompletionRecordV1](reader, *state.ReviewControl.CompletedReviewRef)
						if err != nil {
							t.Fatal(err)
						}
						candidate, err := readJSON[reviewCandidateWire](reader, record.FinalCandidateRef)
						if err != nil {
							t.Fatal(err)
						}
						if name == "copied Review metadata" {
							candidate.NormalizedPreviewRef = &state.Configuration.Resolution.Content
							candidate.OperatorSelectedCount, candidate.ProviderSelectedCount = -1, -1
						} else {
							candidate.RoleBranches = nil
							wantError = true
						}
						record.FinalCandidateRef = put(t, candidate)
						ref := put(t, record)
						s.ReviewControl.CompletedReviewRef = &ref
					case "prepared target value":
						p.CapturedTargets = append([]catalog.ResolvedTarget{}, p.CapturedTargets...)
						for i := range p.CapturedTargets {
							p.CapturedTargets[i].Model = "synthetic-admitted-target-model"
						}
					case "unused target blob":
						removeBlob(t, roles[0].TargetRef)
					case "copied projection list":
						r.CapturedTargetRegistry = append([]ResolvedTargetV4{}, r.CapturedTargetRegistry...)
						for i := range r.CapturedTargetRegistry {
							r.CapturedTargetRegistry[i].SupportedProjectionRefs = nil
						}
					case "no completed record":
						s.ReviewControl.CompletedReviewRef = nil
						wantError = true
					case "unreadable completed record":
						removeBlob(t, *s.ReviewControl.CompletedReviewRef)
						wantError = true
					case "missing resolved member":
						r.ResolvedRoles = nil
						wantError = true
					case "missing prepared member":
						p.Roles = nil
						wantError = true
					case "missing registry target":
						r.CapturedTargetRegistry = nil
						wantError = true
					case "missing captured target":
						p.CapturedTargets = nil
						wantError = true
					}
					got, err := readBallotRoleAuthoritiesV8(reader, s, p, r)
					if wantError {
						if err == nil {
							t.Fatal("role selection concealed missing recorded authority/data")
						}
						return
					}
					if err != nil {
						t.Fatalf("role selection re-proved a captured copy: %v", err)
					}
					if len(got) != len(roles) {
						t.Fatal("captured role order/size changed")
					}
					for i, role := range got {
						expected := roles[i]
						expected.Pin = *reviewAuthorityPinV8(s)
						if name == "prepared target value" {
							expected.Target.Model = "synthetic-admitted-target-model"
						}
						if !reflect.DeepEqual(role, expected) {
							t.Fatal("role join failed to project the recorded member/target/pin")
						}
					}
				})
			}
		})
		type capture struct {
			state      State
			resolution ConfigurationResolutionV8
			role       ballotRoleAuthorityV8
			sources    []catalog.MaterializedSource
		}
		base := capture{state, resolution, roles[0], sources}
		for _, family := range []string{"ballot", "counsel"} {
			t.Run(family, func(t *testing.T) {
				prepare := func(input capture, decision *store.ContentRef) (stageCall, request.ExecutorRequestV8, error) {
					number := state.AssignmentExecution.NextAssignmentNumber
					if family == "ballot" {
						call, envelope, _, _, err := prepareBallotCallWithDecisionV8(reader, input.state, prepared, input.sources, input.resolution, selected, input.role, number, decision)
						return call, envelope, err
					}
					value, err := prepareCounselCallWithDecisionV8(reader, input.state, input.resolution, prepared, input.sources, selected, counselTask, input.role, number, decision)
					return value.call, value.envelope, err
				}
				ordinaryCall, ordinary, err := prepare(base, nil)
				if err != nil {
					t.Fatalf("ordinary captured %s construction: %v", family, err)
				}
				t.Run("ordinary captured output and fresh result decoder", func(t *testing.T) {
					if ordinaryCall.Target.TargetRef != roles[0].Target.TargetRef || ordinaryCall.ResolvedTargetRef != roles[0].TargetRef || ordinary.RoleID != roles[0].Role.RoleID || !bytes.Contains(ordinary.RenderedRequest, []byte(roles[0].Role.Instruction)) || len(ordinary.Sources) == 0 {
						t.Fatal("ordinary constructor lost its captured target, role or source data")
					}
					if _, err := ordinaryCall.Parse([]byte("not JSON")); err == nil {
						t.Fatal("new malformed result passed its external decoder")
					}
					if family == "counsel" {
						expected := counselTask
						expected.SupportAliases = maps.Clone(counselTask.SupportAliases)
						for index, ref := range selected.Sources {
							alias := fmt.Sprintf("source:framing-attachment-%03d", index+1)
							for _, source := range sources {
								for _, record := range state.SourcePackage.SourceRecords {
									if record.SourceRef == source.SourceRef && record.Materialization.Content != nil && *record.Materialization.Content == ref {
										alias = "source:" + source.RequestAlias
									}
								}
							}
							expected.SupportAliases[alias] = deliberate.CounselSourceLocation{ContentRef: ref}
						}
						expected.SupportAliases["selected-framing-input"] = deliberate.CounselSourceLocation{ContentRef: selected.InputRef}
						body, err := json.Marshal(expected)
						if err != nil || !bytes.Equal(ordinary.RequestSuffixParts[1].Content, append(body, '\n')) || ordinary.ReusablePrefixParts[0].Kind != request.PartKindPersona {
							t.Fatal("Counsel lost its actual task or active persona")
						}
					} else {
						var task struct {
							Limits catalog.BallotLimits `json:"member_ballot_limits"`
							Scope  string               `json:"ballot_limit_scope"`
						}
						if err := json.Unmarshal(ordinary.RequestSuffixParts[1].Content, &task); err != nil || task.Limits != prepared.Profile.FramingChorus.MemberBallotLimits || task.Scope != "whole_ballot" {
							t.Fatal("ballot lost captured whole-ballot limits")
						}
					}
				})
				t.Run("typed role is rendered without copied instruction proof", func(t *testing.T) {
					input := base
					input.role.Role.Instruction = "Synthetic admitted downstream role text."
					_, value, err := prepare(input, nil)
					if err != nil || !bytes.Contains(value.RenderedRequest, []byte(input.role.Role.Instruction)) {
						t.Fatalf("constructor re-proved the role copy: %v", err)
					}
				})
				for _, kind := range []string{"role", "Review-only"} {
					t.Run("unused instruction blob/"+kind, func(t *testing.T) {
						ref := base.role.Resolved.RoleInstructionRef
						if kind == "Review-only" {
							ref = base.role.Resolved.ReviewInstructionRef
						}
						removeBlob(t, ref)
						_, value, err := prepare(base, nil)
						if err != nil || !bytes.Equal(value.RenderedRequest, ordinary.RenderedRequest) {
							t.Fatalf("constructor reread verification-only instruction bytes: %v", err)
						}
					})
				}
				t.Run("source materialization wins over a copied body", func(t *testing.T) {
					input := base
					input.sources = append([]catalog.MaterializedSource{}, sources...)
					for i := range input.sources {
						input.sources[i].Content = []byte("Synthetic copy differs from recorded source bytes.")
					}
					_, value, err := prepare(input, nil)
					if err != nil || !reflect.DeepEqual(value.Sources, ordinary.Sources) || !reflect.DeepEqual(value.SourceAliases, ordinary.SourceAliases) {
						t.Fatalf("constructor compared copied source bytes or changed the captured namespace: %v", err)
					}
				})
				t.Run("bundle fields are projected without schema readmission", func(t *testing.T) {
					input := base
					bundle, err := readJSON[BundleBindingV1](reader, resolution.BundleBindingRef)
					if err != nil {
						t.Fatal(err)
					}
					bundle.BindingSchema = "synthetic-admitted-bundle-marker"
					input.resolution.BundleBindingRef = put(t, bundle)
					call, _, err := prepare(input, nil)
					if err != nil || call.BundleBinding.BindingSchema != bundle.BindingSchema {
						t.Fatalf("constructor readmitted captured bundle metadata: %v", err)
					}
				})
				t.Run("captured decision identity is projected", func(t *testing.T) {
					decision, err := readJSON[AssignmentDecisionV1](reader, ordinaryCall.DecisionRef)
					if err != nil {
						t.Fatal(err)
					}
					decision.DecisionRef = "synthetic-recorded-decision-name"
					ref := put(t, decision)
					call, value, err := prepare(base, &ref)
					if err != nil || call.DecisionRef != ref || value.AssignmentDecisionRef != ref {
						t.Fatalf("constructor reconciled an already captured decision: %v", err)
					}
				})
				t.Run("inert preparation does not consult live approval", func(t *testing.T) {
					input := base
					input.state.ReviewControl.ApprovedReviewRecordRef = nil
					_, value, err := prepare(input, nil)
					if err != nil || !bytes.Equal(value.RenderedRequest, ordinary.RenderedRequest) {
						t.Fatalf("inert construction was coupled to live dispatch approval: %v", err)
					}
				})
				t.Run("unused source presentation body", func(t *testing.T) {
					removeBlob(t, resolution.ReviewConstructionBinding.SourcePresentationContractRef)
					_, value, err := prepare(base, nil)
					if err != nil || !bytes.Equal(value.RenderedRequest, ordinary.RenderedRequest) {
						t.Fatalf("constructor fetched an unused source presentation body: %v", err)
					}
				})
				t.Run("exact stored decision and assignment identity", func(t *testing.T) {
					assignment, err := readJSON[AssignmentV1](reader, ordinaryCall.AssignmentRef)
					if err != nil {
						t.Fatal(err)
					}
					assignment.AssignmentRef, assignment.TaskRef = "synthetic-recorded-slot", "synthetic-recorded-task"
					assignmentRef := put(t, assignment)
					decision, err := readJSON[AssignmentDecisionV1](reader, ordinaryCall.DecisionRef)
					if err != nil {
						t.Fatal(err)
					}
					decision.AssignmentRef = assignmentRef
					wire, err := json.MarshalIndent(decision, "", "  ")
					if err != nil {
						t.Fatal(err)
					}
					decisionRef, err := reader.PutBlob(append(wire, '\n'))
					if err != nil {
						t.Fatal(err)
					}
					call, value, err := prepare(base, &decisionRef)
					if err != nil || call.DecisionRef != decisionRef || value.AssignmentDecisionRef != decisionRef || call.AssignmentRef != assignmentRef || value.AssignmentRef != assignmentRef || call.AssignmentID != assignment.AssignmentRef || call.TaskRef != assignment.TaskRef {
						t.Fatalf("constructor reconstructed stored identities or canonicalized decision bytes: %v", err)
					}
				})
				for _, kind := range []string{"focus", "stage prompt", "canonical schema", "generation schema", "selected input", "selected source", "bundle"} {
					t.Run("needed read fault/"+kind, func(t *testing.T) {
						var ref store.ContentRef
						switch kind {
						case "focus":
							ref = resolution.ReviewConstructionBinding.FocusPromptRef
						case "stage prompt":
							want := catalog.PromptKindFramingBallot
							if family == "counsel" {
								want = catalog.PromptKindFramingCounsel
							}
							for _, prompt := range resolution.PromptBindings {
								if prompt.PromptKind == want {
									ref = prompt.Content
								}
							}
						case "canonical schema", "generation schema":
							callRef := ordinary.CanonicalResponseContractRef
							if kind == "generation schema" {
								callRef = ordinary.GenerationProjectionRef
							}
							ref = callRef
						case "selected input":
							ref = selected.InputRef
						case "selected source":
							ref = selected.Sources[0]
						case "bundle":
							ref = resolution.BundleBindingRef
						}
						removeBlob(t, ref)
						if _, _, err := prepare(base, nil); err == nil {
							t.Fatal("constructor concealed a needed read fault")
						}
					})
				}
			})
		}
	})
}
