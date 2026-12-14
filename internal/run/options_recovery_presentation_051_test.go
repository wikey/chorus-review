package run

import (
	"context"
	"fmt"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Synthetic captures use real attempt, settlement and interaction log grammar.
// Actual no-launch preparation supplies their physical premise; reopened drivers
// reobserve cleanup. These test presentation, not model ingress or native dispatch.
func Test051OptionsRecoveryPresentation(t *testing.T) {
	type fixture struct {
		writer       *store.RunWriter
		reader       *store.Store
		dir, step    string
		resolution   ConfigurationResolutionV8
		rows         []AssignmentState
		captures     []store.ContentRef
		wave, config store.ContentRef
	}
	fixed := time.Unix(100, 0)
	svc := Service{Now: func() time.Time { return fixed }}
	put := func(t *testing.T, r *store.Store, v any) store.ContentRef {
		t.Helper()
		ref, e := putJSON(r, v)
		if e != nil {
			t.Fatal(e)
		}
		return ref
	}
	for _, fault := range []string{"projection", "read", "decode", "kind", "empty ref"} {
		t.Run("captured display "+fault, func(t *testing.T) {
			_, reader, _ := choiceRunFixture(t)
			ref := mustBlob(t, reader, "captured display prompt")
			resolution := ConfigurationResolutionV8{PromptBindings: []catalog.CompiledPromptV3{{PromptKind: catalog.PromptKindReviewControlDisplay, Content: ref}}}
			if fault == "kind" {
				resolution.PromptBindings = nil
			}
			if fault == "empty ref" {
				resolution.PromptBindings[0].Content = store.ContentRef{}
			}
			config := put(t, reader, resolution)
			if fault == "decode" {
				config = mustBlob(t, reader, "{")
			}
			if fault == "read" {
				path, e := reader.BlobPath(config)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.Remove(path); e != nil {
					t.Fatal(e)
				}
			}
			var state State
			state.Configuration.Resolution = ArtifactRef{ConfigurationResolutionArtifactV8, config}
			got, e := capturedPromptContentRef(reader, state, catalog.PromptKindReviewControlDisplay)
			if fault == "projection" {
				if e != nil || got != ref {
					t.Fatal("captured display was readmitted", e)
				}
			} else if e == nil {
				t.Fatal("required display data missing", fault)
			}
		})
	}
	makeFixture := func(t *testing.T, family, mode string, kinds []string, copied bool) fixture {
		t.Helper()
		r, _, e := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
		if e != nil {
			t.Fatal(e)
		}
		w, dir, e := createRunFixture(r, "55555555-5555-4555-8555-555555555555")
		if e != nil {
			t.Fatal(e)
		}
		r, e = r.BoundRun(dir)
		if e != nil {
			t.Fatal(e)
		}
		f := fixture{writer: w, reader: r, dir: dir, step: "options_" + family}
		client := filepath.Join(t.TempDir(), "unexecutable-options-client")
		if e = os.WriteFile(client, []byte("not executable\n"), 0400); e != nil {
			t.Fatal(e)
		}
		controls := map[string]any{}
		profile := inference.LaunchProfile{ClientRef: "unlaunched-options-fixture", WiringKind: inference.WiringMCPStdio, ClientExecutablePath: client, ClientDeclaredControls: &controls, Limits: inference.Limits{TimeoutMS: 1000, TermGraceMS: 20, MaxStdoutBytes: 4096, MaxStderrBytes: 4096}}
		profileSHA, e := inference.ProfileDigest(profile)
		if e != nil {
			t.Fatal(e)
		}
		target := catalog.ResolvedTarget{TargetRef: "original-target", ClientRef: profile.ClientRef, WiringKind: profile.WiringKind, ClientProfileSHA256: profileSHA, Client: profile}
		generation := put(t, r, map[string]any{})
		envelope := request.ExecutorRequestV8{RequestSchema: request.ExecutorRequestSchemaV8, Target: target, ResponseContract: request.ResponseContract{SHA256: generation.BlobRef, GenerationProjection: &request.GenerationProjection{GenerationSchema: []byte("{}"), GenerationSchemaSHA256: generation.BlobRef}}}
		mark := mustBlob(t, r, "recorded reference")
		limit := 2
		f.resolution.EffectiveProfile.OptionsMaxParallelCalls = &limit
		f.resolution.PromptBindings = []catalog.CompiledPromptV3{{PromptKind: catalog.PromptKindReviewControlDisplay, Content: mustBlob(t, r, "captured recovery display")}}
		f.resolution.ConfigurationResolutionSchema = ConfigurationResolutionSchemaV8
		f.config = put(t, r, f.resolution)
		entry := reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.run-local.v3","configuration_artifact_type":"chorus-review.configuration-resolution.v8"}`, mark, mark, mark, mark, mark, mark, mark, f.config, mark)
		if _, e = w.AppendRunLogV2(entry, nil, func(v store.RunLogEntryV2) error { _, x := ReduceRunLog([]store.RunLogEntryV2{v}); return x }); e != nil {
			t.Fatal(e)
		}
		// The stored Review contributes presentation assets, not a restored roster.
		if e = ensureStageStartedRunLogV2(w, r, dir, fixed, "review", "review", ArtifactRef{"chorus-review.schema.assignment-recovery-facts-v1.schema.json", mark}, ArtifactRef{"chorus-review.schema.assignment-recovery-response-v1.schema.json", mark}); e != nil {
			t.Fatal(e)
		}
		if e = appendAdmittedRunLogV2(w, r, dir, fixed, "interaction_requested", stringPtr("review"), stringPtr("review"), []store.ContentRef{mark, mark, mark}, map[string]any{"interaction_id": "interaction-000001", "revision": 1, "presentation": "review-control"}); e != nil {
			t.Fatal(e)
		}
		if e = emitAnsweredInteractionRunLogV2(w, r, dir, fixed, "review", "review", "interaction-000001", "approve", mark); e != nil {
			t.Fatal(e)
		}
		if e = appendAdmittedRunLogV2(w, r, dir, fixed, "stage_finished", stringPtr("review"), stringPtr("review"), []store.ContentRef{mark}, map[string]string{"stage": "review", "step": "review", "outcome": "completed"}); e != nil {
			t.Fatal(e)
		}
		wave := AssignmentWaveV1{WaveSchema: AssignmentWaveArtifactV1, WaveRef: "recorded-" + mode, Mode: mode, AssignmentRefs: []store.ContentRef{}, PlannedStartOffsets: []plannedStartOffsetV1{}}
		var interaction *string
		if mode == "recovery" {
			interaction = stringPtr("interaction-000007")
			wave.InteractionRef = interaction
		}
		answer := mustBlob(t, r, "cue_schema: chorus-review.cue-response.v2\ninteraction_ref: interaction-000007\nresponse: {}\n")
		calls := []parallelCallInput{}
		for i, kind := range kinds {
			id := fmt.Sprintf("assignment-%06d", i+1)
			task := strings.ReplaceAll(f.step, "_", "-") + fmt.Sprintf("-%06d", i+1)
			owner := AssignmentV1{AssignmentSchema: AssignmentArtifactV1, AssignmentRef: id, ConfigurationResolutionRef: f.config, StageRef: "options", StepRef: f.step, TaskRef: task, RoleID: fmt.Sprintf("member-%d", i+1), MemberID: fmt.Sprintf("member-%d", i+1), RoleInstructionRef: mark, CanonicalResponseContractRef: mark, GenerationProjectionRef: mark, ProjectionRef: "captured-projection", ConstructionInputRefs: []ArtifactRef{{ConfigurationResolutionArtifactV8, f.config}}, TargetPolicySource: "approved_downstream_pin", ApprovedDownstreamPinRef: &mark, AutomaticTargetRefs: []string{}, AutomaticTargetAliases: []string{}, CompatibleRegistryTargetRefs: []string{"original-target", "other-target"}, RequiredDownstreamProjectionRefs: []string{}, ReviewMemberCompatibleTargetRefs: []string{}, AttemptNumber: 1}
			ref := put(t, r, owner)
			decision := AssignmentDecisionV1{DecisionSchema: AssignmentDecisionArtifactV1, DecisionRef: fmt.Sprintf("decision-%06d", i+1), AssignmentRef: ref, Source: "profile_policy", Action: "dispatch_profile_target", SelectedTargetRef: "original-target", CommittedAt: fixed.UTC().Format(time.RFC3339Nano)}
			if interaction != nil {
				decision.Source = "operator_cue"
				decision.Action = "retry_same_target"
				decision.AnswerRef = &answer
				decision.OperatorInputRef = &answer
				decision.PredecessorAssignmentRef = &mark
			}
			dref := put(t, r, decision)
			status := "running"
			if kind == "authorized" {
				status = "authorized"
			}
			row := AssignmentState{AssignmentRef: id, AssignmentArtifactRef: ref, Status: status, DecisionRef: &dref, AttemptRefs: []store.ContentRef{}}
			f.rows = append(f.rows, row)
			wave.AssignmentRefs = append(wave.AssignmentRefs, ref)
			wave.PlannedStartOffsets = append(wave.PlannedStartOffsets, plannedStartOffsetV1{AssignmentRef: ref})
			calls = append(calls, parallelCallInput{TaskRef: task, AssignmentRef: ref, PrefixKey: "problem-1"})
			if e = emitAssignmentRowRunLogV2(w, r, dir, fixed, i, row); e != nil {
				t.Fatal(e)
			}
		}
		f.wave = put(t, r, wave)
		if e = emitWaveRowRunLogV2(w, r, dir, fixed, 0, AssignmentWaveState{WaveRef: wave.WaveRef, ArtifactRef: f.wave, Status: "authorized"}); e != nil {
			t.Fatal(e)
		}
		plan, e := buildParallelCallPlan(parallelPlanInput{StageRef: "options", CallFamilyRef: wave.WaveRef, Mode: mode, ConfiguredMaxParallelCalls: limit, AssignmentWaveRef: f.wave, InteractionRef: interaction}, calls)
		if e != nil {
			t.Fatal(e)
		}
		roots := []ArtifactRef{{optionsFrameV2, mark}, {problemOptionsOutcomeV1, mark}, {"chorus-review.cue-response.v2", mark}}
		if family == "evaluate" {
			roots = append(roots, ArtifactRef{optionsGenerationWaveV2, mark})
		}
		roots = append(roots, ArtifactRef{AssignmentWaveArtifactV1, f.wave}, ArtifactRef{ParallelCallPlanArtifactV1, put(t, r, plan)})
		if e = ensureStageStartedRunLogV2(w, r, dir, fixed, "options", f.step, roots...); e != nil {
			t.Fatal(e)
		}
		for i, kind := range kinds {
			if kind == "authorized" || kind == "running-unstarted" {
				continue
			}
			row := f.rows[i]
			id := fmt.Sprintf("attempt-%d", i+1)
			role := fmt.Sprintf("member-%d", i+1)
			envelope.RoleID = role
			req := put(t, r, envelope)
			canonical, e := r.ReadBlob(req)
			if e != nil {
				t.Fatal(e)
			}
			if e = appendAdmittedRunLogV2(w, r, dir, fixed, "call_authorized", stringPtr("options"), &f.step, []store.ContentRef{req, row.AssignmentArtifactRef, f.wave}, map[string]any{"step": f.step, "role": role, "target": "original-target", "compatible_targets": []string{"original-target", "other-target"}}); e != nil {
				t.Fatal(e)
			}
			if e = emitStartedAttemptRunLogV2(w, r, dir, fixed, "options", f.step, id, "original-target", req, row.AssignmentArtifactRef, f.wave); e != nil {
				t.Fatal(e)
			}
			dispatchCtx, e := withRestoredCleanup(context.Background(), w, r, dir)
			if e != nil {
				t.Fatal(e)
			}
			physical, _, e := dispatchInferenceAttemptV2(dispatchCtx, r, target, envelope, canonical, BundleBindingV1{}, id)
			if e != nil || physical.Process != nil || physical.Evidence.Marker || physical.Outcome != inference.OutcomeLaunchRefused || !physical.Cleanup.Established() || !physical.Evidence.Cleanup.Clean {
				t.Fatalf("synthetic presentation lacks actual zero-launch closure: %+v %v", physical, e)
			}
			if kind == "started" {
				continue
			}
			captured := kind != "interrupted"
			if strings.HasPrefix(kind, "interrupted") {
				e = emitReviewProcessInterruptedRunLogV2(w, r, dir, fixed, f.step, id, captured)
			} else {
				outcome, diagnostic := "transport_failed", ""
				if kind == "selected" {
					outcome = "accepted"
				}
				if kind == "malformed" {
					outcome = "schema_invalid"
					diagnostic = "malformed"
				}
				e = appendAdmittedRunLogV2(w, r, dir, fixed, "attempt_finished", stringPtr("options"), &f.step, []store.ContentRef{}, map[string]string{"step": f.step, "attempt_id": id, "outcome": outcome, "diagnostic": diagnostic, "artifact_capture": "required"})
			}
			if e != nil {
				t.Fatal(e)
			}
			if kind == "capture-pending" {
				continue
			}
			if captured {
				wire := inferenceAttemptWire{AttemptRef: id, AssignmentRef: row.AssignmentArtifactRef, AssignmentWaveRef: f.wave, TargetRef: "original-target", RequestRef: req, ParseStatus: "absent"}
				if kind == "malformed" {
					wire.ParseStatus = "malformed"
				}
				if copied {
					wire.AssignmentRef = mark
					wire.AssignmentWaveRef = mark
					wire.TargetRef = "copied-target"
				}
				ref := put(t, r, wire)
				f.captures = append(f.captures, ref)
				if e = emitAttemptArtifactsRunLogV2(w, r, dir, fixed, "options", f.step, id, i, []ArtifactRef{{"chorus-review.inference-attempt.v2", ref}}); e != nil {
					t.Fatal(e)
				}
				if kind == "interrupted-capture" {
					continue
				}
				row.AttemptRefs = []store.ContentRef{ref}
			}
			if kind == "selected" {
				row.Status = "selected"
				value := mustBlob(t, r, "recorded selected result")
				row.SelectedValueRef = &value
				row.SelectedTargetRef = "original-target"
			} else if kind != "interrupted" {
				row.Status = "unresolved"
			}
			if row.Status != f.rows[i].Status || len(row.AttemptRefs) != 0 {
				if e = emitAssignmentRowRunLogV2(w, r, dir, fixed, i, row); e != nil {
					t.Fatal(e)
				}
			}
			f.rows[i] = row
		}
		return f
	}
	present := func(t *testing.T, f fixture, cancelled, repair bool) (bool, error) {
		t.Helper()
		p, e := runLogProducerFor(f.writer, f.reader, f.dir)
		if e != nil {
			t.Fatal(e)
		}
		ctx := context.Background()
		if cancelled {
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			cancel()
		}
		p.observeAttemptResultCheckpoints(ctx, f.reader)
		ctx, e = withRestoredCleanup(ctx, f.writer, f.reader, f.dir)
		if e != nil {
			return false, e
		}
		description, _ := sharedOptionsWaveDescriptionV8(f.step)
		_, e = runStageEngine(waveRun{ctx: ctx, service: svc, writer: f.writer, reader: f.reader, runDir: f.dir, effects: ordinaryWaveEffects{}}, description)
		if e != nil {
			return false, e
		}
		p, e = runLogProducerFor(f.writer, f.reader, f.dir)
		if e != nil {
			return false, e
		}
		return p.state.PendingInteraction != nil, nil
	}
	for _, family := range []string{"generate", "evaluate"} {
		for _, mode := range []string{"profile_policy", "recovery"} {
			for _, kinds := range [][]string{{"failed"}, {"interrupted"}, {"interrupted-capture"}, {"failed", "interrupted", "interrupted-capture", "selected"}, {"malformed", "failed"}} {
				for _, copied := range []bool{false, true} {
					t.Run(family+" "+mode+" "+strings.Join(kinds, "+")+fmt.Sprint(" copied=", copied), func(t *testing.T) {
						f := makeFixture(t, family, mode, kinds, copied)
						if handled, e := present(t, f, false, true); e != nil || !handled {
							t.Fatalf("recorded failure presentation handled=%v: %v", handled, e)
						}
						p, e := runLogProducerFor(f.writer, f.reader, f.dir)
						if e != nil {
							t.Fatal(e)
						}
						if p.state.PendingInteraction == nil {
							t.Fatal("failure did not become pending")
						}
						recovery := p.state.Interactions[p.state.PendingInteraction.InteractionRef].Recovery
						expected := len(kinds)
						if slices.Contains(kinds, "selected") {
							expected--
						}
						if recovery == nil || len(recovery.Failures) != expected || len(p.state.Attempts) != len(kinds) {
							t.Fatal("recovery omitted/mixed members or dispatched")
						}
						for _, failure := range recovery.Failures {
							kind := kinds[failure.AssignmentIndex]
							want := "missing"
							if strings.HasPrefix(kind, "interrupted") {
								want = "interrupted"
							}
							if kind == "malformed" {
								want = "malformed"
							}
							if failure.Reason != want || failure.Target != "original-target" || slices.Contains(failure.Actions, "supply") != (kind != "interrupted") {
								t.Fatal("reason, logged target or supply advertisement changed", failure)
							}
						}
						seq := p.state.LastSequence
						if _, e = present(t, f, false, false); e != nil {
							t.Fatal("pending repeat", e)
						}
						p, e = runLogProducerFor(f.writer, f.reader, f.dir)
						if e != nil || p.state.LastSequence != seq {
							t.Fatal("repeat presentation appended effects", e)
						}
					})
				}
			}
			t.Run(family+" "+mode+" driver continues after capture repair", func(t *testing.T) {
				f := makeFixture(t, family, mode, []string{"failed", "interrupted", "interrupted-capture", "selected"}, true)
				p, e := runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				state := stateFromReducedRunLogV2(p.state)
				if family == "generate" {
					_, e = runStageComponent051(t, svc, context.Background(), f.writer, f.reader, f.dir, nil, state, f.resolution, optionsGenerationOperationDescription())
				} else {
					_, e = runStageComponent051(t, svc, context.Background(), f.writer, f.reader, f.dir, nil, state, f.resolution, optionsEvaluationOperationDescription())
				}
				if e != nil {
					t.Fatal("driver stranded repaired failure", e)
				}
				p, e = runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil || p.state.PendingInteraction == nil || len(p.state.Attempts) != 4 {
					t.Fatal("driver failed to present or redispatched", e)
				}
			})
			for _, cut := range []string{"unresolved rows", "settled wave"} {
				t.Run(family+" "+mode+" reopens after "+cut, func(t *testing.T) {
					f := makeFixture(t, family, mode, []string{"failed", "interrupted-capture", "interrupted"}, false)
					p, e := runLogProducerFor(f.writer, f.reader, f.dir)
					if e != nil {
						t.Fatal(e)
					}
					if _, _, e = svc.repairCapturedStageAttemptV8(f.writer, f.reader, f.dir, nil, stateFromReducedRunLogV2(p.state), f.step, "Wave"); e != nil {
						t.Fatal(e)
					}
					row := f.rows[2]
					row.Status = "unresolved"
					if e = emitAssignmentRowRunLogV2(f.writer, f.reader, f.dir, fixed, 2, row); e != nil {
						t.Fatal(e)
					}
					if cut == "settled wave" {
						if e = emitSettledWaveRunLogV2(f.writer, f.reader, f.dir, fixed, "options", f.step, "recorded-"+mode); e != nil {
							t.Fatal(e)
						}
						if e = emitWaveRowRunLogV2(f.writer, f.reader, f.dir, fixed, 0, AssignmentWaveState{WaveRef: "recorded-" + mode, ArtifactRef: f.wave, Status: "complete"}); e != nil {
							t.Fatal(e)
						}
					}
					// Already recorded interruption needs no old parse body to present.
					path, e := f.reader.BlobPath(f.captures[1])
					if e != nil {
						t.Fatal(e)
					}
					if e = os.Remove(path); e != nil {
						t.Fatal(e)
					}
					if e = f.writer.Close(); e != nil {
						t.Fatal(e)
					}
					f.writer, e = store.OpenRunWriter(f.dir)
					if e != nil {
						t.Fatal(e)
					}
					t.Cleanup(func() { _ = f.writer.Close() })
					if handled, e := present(t, f, false, true); e != nil || !handled {
						t.Fatal("cut failed to present", e)
					}
					p, e = runLogProducerFor(f.writer, f.reader, f.dir)
					if e != nil || p.state.PendingInteraction == nil || len(p.state.Attempts) != 3 {
						t.Fatal("cut replayed or lost failure", e)
					}
				})
			}
			for _, status := range []string{"authorized", "running"} {
				t.Run(family+" "+mode+" local start exclusion "+status, func(t *testing.T) {
					f := makeFixture(t, family, mode, []string{"started"}, false)
					p, e := runLogProducerFor(f.writer, f.reader, f.dir)
					if e != nil {
						t.Fatal(e)
					}
					attempt := p.state.Attempts["attempt-1"]
					attempt.Wave = mustBlob(t, f.reader, "synthetic copied wave marker")
					p.state.Attempts["attempt-1"] = attempt
					state := stateFromReducedRunLogV2(p.state)
					state.AssignmentExecution = captureExecutionBeforeMutation(state.AssignmentExecution)
					state.AssignmentExecution.Assignments[0].Status = status
					seq := p.state.LastSequence
					description, _ := sharedOptionsWaveDescriptionV8(f.step)
					log := p.state
					log.AssignmentExecution = state.AssignmentExecution
					position, e := description.Wave.locateWave(f.reader, state, log)
					if e == nil {
						_, e = selectWaveAction(description, position, nil)
					}
					if e == nil || state.AssignmentExecution.Assignments[0].Status != status || p.state.LastSequence != seq {
						t.Fatal("wrong-wave start was accepted or current view mutated", e)
					}
				})
			}
			for _, blocked := range []string{"authorized", "running-unstarted", "started", "capture-pending", "cancelled"} {
				t.Run(family+" "+mode+" defers "+blocked, func(t *testing.T) {
					kinds := []string{"interrupted", blocked}
					if blocked == "cancelled" {
						kinds = []string{"failed"}
					}
					f := makeFixture(t, family, mode, kinds, false)
					p, e := runLogProducerFor(f.writer, f.reader, f.dir)
					if e != nil {
						t.Fatal(e)
					}
					seq := p.state.LastSequence
					cancelled := blocked == "cancelled" || mode == "profile_policy" && (blocked == "authorized" || blocked == "running-unstarted")
					_, e = present(t, f, cancelled, false)
					wantRefusal := blocked == "running-unstarted" || !cancelled && (blocked == "started" || blocked == "authorized")
					if (e != nil) != wantRefusal {
						t.Fatal("unclosed/unconstructed work changed its common refusal", e)
					}
					p, e = runLogProducerFor(f.writer, f.reader, f.dir)
					if e != nil || p.state.LastSequence != seq || p.state.PendingInteraction != nil {
						t.Fatal("cancelled/unclosed work was presented", e)
					}
				})
			}
			t.Run(family+" "+mode+" settlement uses recorded membership", func(t *testing.T) {
				f := makeFixture(t, family, mode, []string{"failed"}, false)
				f.resolution.EffectiveProfile.OptionsMaxParallelCalls = nil
				if handled, e := present(t, f, false, true); e != nil || !handled {
					t.Fatal("settlement depended on construction capacity", e)
				}
			})
			for _, fault := range []string{"owner read", "owner decode", "capture read", "capture decode", "closure missing", "display"} {
				t.Run(family+" "+mode+" required "+fault, func(t *testing.T) {
					f := makeFixture(t, family, mode, []string{"failed"}, false)
					p, e := runLogProducerFor(f.writer, f.reader, f.dir)
					if e != nil {
						t.Fatal(e)
					}
					ref := f.rows[0].AssignmentArtifactRef
					switch fault {
					case "capture read", "capture decode":
						ref = f.captures[0]
					case "closure missing":
						delete(p.state.Attempts, "attempt-1")
					case "display":
						data := f.resolution
						data.PromptBindings = nil
						config := put(t, f.reader, data)
						p.state.Configuration.Resolution.Content = config
					}
					if strings.HasSuffix(fault, "read") {
						path, e := f.reader.BlobPath(ref)
						if e != nil {
							t.Fatal(e)
						}
						if e = os.Remove(path); e != nil {
							t.Fatal(e)
						}
					}
					if strings.HasSuffix(fault, "decode") {
						bad := mustBlob(t, f.reader, "{")
						if strings.HasPrefix(fault, "owner") {
							p.state.AssignmentExecution.Assignments[0].AssignmentArtifactRef = bad
							attempt := p.state.Attempts["attempt-1"]
							attempt.Assignment = bad
							p.state.Attempts["attempt-1"] = attempt
						} else {
							p.state.AssignmentExecution.Assignments[0].AttemptRefs = []store.ContentRef{bad}
						}
					}
					if _, e = present(t, f, false, false); e == nil {
						t.Fatal("missing required data was ignored")
					}
					p, e = runLogProducerFor(f.writer, f.reader, f.dir)
					if e != nil || p.state.PendingInteraction != nil || len(p.state.Calls) != 1 {
						t.Fatal("fault created interaction or dispatch", e)
					}
				})
			}
		}
	}
}
