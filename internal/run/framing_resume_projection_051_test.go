package run

import (
	"bytes"
	"context"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func Test051FramingCapturedResume(t *testing.T) {
	for _, family := range []string{"initial", "single", "multi", "counsel"} {
		t.Run(family, func(t *testing.T) {
			counter := filepath.Join(t.TempDir(), "process-count")
			t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
			probed := false
			probe := func(t *testing.T, _, installed, path string, _ State, _ semanticQuestionBriefV1) {
				probed = true
				stepRef, schema := "framing_ballots", "raw-finding-ballot-response-v2"
				if family == "counsel" {
					stepRef, schema = "framing_counsel", "problem-counsel-v2"
					out, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
					if err != nil {
						t.Fatalf("native Counsel prefix: %s %v", out, err)
					}
				}
				reader := mustReader(t, path)
				full, err := ReadReducedRunLogV2(reader, path)
				if err != nil || full.FirstUnreadable != nil {
					t.Fatal("native prefix unreadable", err)
				}
				ready := family == "initial" || family == "counsel"
				cut := 0
				for i, entry := range full.Entries {
					if entry.StepRef == nil || *entry.StepRef != stepRef {
						continue
					}
					if entry.Kind == "interaction_answered" {
						ready = true
					}
					if !ready {
						continue
					}
					if entry.Kind == "step_inputs_recorded" {
						cut = i + 1
					}
					if entry.Kind == "call_authorized" {
						break
					}
				}
				if cut == 0 {
					t.Fatal("native prefix lacks complete plan before batch dispatch")
				}
				logPath := filepath.Join(path, store.RunLogV2Name)
				original, err := os.ReadFile(logPath)
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if err := os.WriteFile(logPath, original, 0600); err != nil {
						t.Fatal(err)
					}
				}()
				prefix := bytes.Join(bytes.SplitAfter(original, []byte{'\n'})[:cut], nil)
				if err := os.WriteFile(logPath, prefix, 0600); err != nil {
					t.Fatal(err)
				}
				admitted, err := ReadReducedRunLogV2(reader, path)
				if err != nil || admitted.FirstUnreadable != nil {
					t.Fatal("synthetic prefix unreadable", err)
				}
				state := stateFromReducedRunLogV2(admitted.State)
				resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
				if err != nil {
					t.Fatal(err)
				}
				prepared, _, err := restorePreparedV8(reader, state, *reviewStep(&state))
				if err != nil {
					t.Fatal(err)
				}
				canonicalRef, _, err := capturedForwardSchema(reader, resolution, schema)
				if err != nil {
					t.Fatal(err)
				}
				step := stepByRef(&state, stepRef)
				if step == nil || step.Status != "running" || state.PendingInteraction != nil {
					t.Fatal("synthetic cut lacks running unstarted owner")
				}
				var wave AssignmentWaveV1
				var waveRef store.ContentRef
				for _, input := range step.Inputs {
					if input.ArtifactType == AssignmentWaveArtifactV1 {
						waveRef = input.Content
						wave, err = readJSON[AssignmentWaveV1](reader, input.Content)
						if err != nil {
							t.Fatal(err)
						}
					}
				}
				if len(wave.AssignmentRefs) == 0 {
					t.Fatal("cut has no captured wave members")
				}
				member := wave.AssignmentRefs[0]
				requestIndex := -1
				var wire []byte
				for i, input := range step.Inputs {
					if input.ArtifactType != request.ExecutorRequestSchemaV8 {
						continue
					}
					data, err := reader.ReadBlob(input.Content)
					if err != nil {
						t.Fatal(err)
					}
					envelope, err := request.DecodeCapturedExecutorRequestV8(data)
					if err != nil {
						t.Fatal(err)
					}
					if envelope.AssignmentRef == member {
						requestIndex, wire = i, data
						break
					}
				}
				if requestIndex < 0 {
					t.Fatal("cut has no member request")
				}
				count, err := os.ReadFile(counter)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("real offline prefix launches=%d; following cuts/cancelled probes are synthetic", bytes.Count(count, []byte{'\n'}))
				for _, name := range []string{"ordinary", "captured request metadata", "old roster absent", "old prepared targets absent", "old schema body absent", "old capacity copy absent", "captured bundle metadata", "copied plan mode", "missing current wave", "pending operator interaction", "closed step", "missing row", "missing decision", "row already attempted", "missing request bytes", "malformed request", "missing task", "malformed task", "missing response schema", "missing bundle bytes"} {
					t.Run(name, func(t *testing.T) {
						writer, err := store.OpenRunWriter(path)
						if err != nil {
							t.Fatal(err)
						}
						defer writer.Close()
						local, p, config := state, prepared, resolution
						local.Steps = append([]StepState{}, state.Steps...)
						local.AssignmentExecution = captureExecutionBeforeMutation(state.AssignmentExecution)
						owner := stepByRef(&local, stepRef)
						owner.Inputs = append([]ArtifactRef{}, step.Inputs...)
						envelope, err := request.DecodeCapturedExecutorRequestV8(wire)
						if err != nil {
							t.Fatal(err)
						}
						put := func(value any) store.ContentRef {
							ref, err := putJSON(reader, value)
							if err != nil {
								t.Fatal(err)
							}
							return ref
						}
						remove := func(ref store.ContentRef) {
							data, err := reader.ReadBlob(ref)
							if err != nil {
								t.Fatal(err)
							}
							name, err := reader.BlobPath(ref)
							if err != nil {
								t.Fatal(err)
							}
							if err := os.Remove(name); err != nil {
								t.Fatal(err)
							}
							t.Cleanup(func() {
								got, err := reader.PutBlob(data)
								if err != nil || got != ref {
									t.Fatal("restore test-owned data", err)
								}
							})
						}
						wantRefusal, rewrite := false, false
						switch name {
						case "captured request metadata":
							envelope.SchemaVersion, rewrite = -1, true
						case "old roster absent":
							// The completion basis carries the downstream authority in
							// the factual completion record; the captured resume stays
							// inert to its absence.
							if family != "counsel" {
								remove(*local.ReviewControl.CompletedReviewRef)
							}
							local.ReviewControl.CompletedReviewRef = nil
						case "old prepared targets absent":
							p.CapturedTargets = nil
							if family != "counsel" {
								remove(envelope.ResolvedTargetRef)
							}
						case "old schema body absent":
							remove(canonicalRef)
						case "old capacity copy absent":
							config.EffectiveProfile.FramingMaxParallelCalls = nil
							if family != "counsel" {
								remove(resolution.EffectiveProfile.ResolvedProfileRef)
							}
						case "captured bundle metadata":
							binding, err := readJSON[BundleBindingV1](reader, config.BundleBindingRef)
							if err != nil {
								t.Fatal(err)
							}
							binding.BindingSchema = "synthetic-admitted-bundle"
							config.BundleBindingRef = put(binding)
							if family != "counsel" {
								local.Configuration.BundleBinding.Content = config.BundleBindingRef
							}
						case "copied plan mode":
							for i, input := range owner.Inputs {
								if input.ArtifactType != ParallelCallPlanArtifactV1 {
									continue
								}
								plan, err := readJSON[ParallelCallPlanV1](reader, input.Content)
								if err != nil {
									t.Fatal(err)
								}
								if plan.AssignmentWaveRef == waveRef {
									plan.Mode, plan.InteractionRef = "synthetic-admitted-plan-mode", nil
									owner.Inputs[i].Content = put(plan)
								}
							}
						case "missing current wave":
							local.AssignmentExecution.Waves, wantRefusal = nil, true
						case "pending operator interaction":
							local.PendingInteraction, wantRefusal = &PendingInteraction{InteractionRef: "still-pending"}, true
						case "closed step":
							owner.Status, wantRefusal = "completed", true
						case "missing row", "missing decision", "row already attempted":
							wantRefusal = true
							for i := range local.AssignmentExecution.Assignments {
								row := &local.AssignmentExecution.Assignments[i]
								if row.AssignmentArtifactRef != member {
									continue
								}
								if name == "missing row" {
									local.AssignmentExecution.Assignments = append(local.AssignmentExecution.Assignments[:i], local.AssignmentExecution.Assignments[i+1:]...)
								} else if name == "missing decision" {
									row.DecisionRef = nil
								} else {
									row.AttemptRefs = []store.ContentRef{canonicalRef}
								}
								break
							}
						case "missing request bytes":
							remove(owner.Inputs[requestIndex].Content)
							wantRefusal = true
						case "malformed request":
							owner.Inputs[requestIndex].Content, wantRefusal = mustBlob(t, reader, "not JSON"), true
						case "missing task":
							envelope.RequestSuffixParts, rewrite, wantRefusal = nil, true, true
						case "malformed task":
							envelope.RequestSuffixParts[1].Content, rewrite, wantRefusal = []byte("not JSON"), true, true
						case "missing response schema":
							envelope.ResponseContract.CanonicalSchema, rewrite, wantRefusal = nil, true, true
						case "missing bundle bytes":
							remove(config.BundleBindingRef)
							wantRefusal = true
						}
						if rewrite {
							owner.Inputs[requestIndex].Content = put(envelope)
						}
						description := rawBallotOperationDescription()
						if family == "counsel" {
							description = counselOperationDescription()
						}
						handled, err := inspectCommonCapturedWave(t, reader, local, admitted.State, description)
						logAfter, readErr := os.ReadFile(logPath)
						countAfter, countErr := os.ReadFile(counter)
						if readErr != nil || countErr != nil || !bytes.Equal(logAfter, prefix) || !bytes.Equal(countAfter, count) {
							t.Fatal("cancelled projection changed log or launched a process", readErr, countErr)
						}
						if (name == "pending operator interaction" || name == "closed step") && handled {
							t.Fatalf("resume claimed a non-runnable step: err=%v", err)
						}
						if wantRefusal {
							if handled && err == nil {
								t.Fatal("resume concealed missing data or current permission")
							}
						} else if !handled || err != nil {
							t.Fatalf("captured resume readmitted old context: handled=%t err=%v", handled, err)
						}
					})
				}
				if family == "single" || family == "counsel" {
					t.Run("cancel_after_authorization", func(t *testing.T) {
						authorized := 0
						for i, entry := range full.Entries {
							if entry.Kind == "call_authorized" && len(entry.Refs) == 3 && entry.Refs[1] == member && entry.Refs[2] == waveRef {
								authorized = i + 1
								break
							}
						}
						if authorized == 0 {
							t.Fatal("native retry lacks its captured authorization")
						}
						cut := bytes.Join(bytes.SplitAfter(original, []byte{'\n'})[:authorized], nil)
						if err := os.WriteFile(logPath, cut, 0600); err != nil {
							t.Fatal(err)
						}
						defer func() {
							if err := os.WriteFile(logPath, prefix, 0600); err != nil {
								t.Error(err)
							}
						}()
						before, err := ReadReducedRunLogV2(reader, path)
						if err != nil || before.FirstUnreadable != nil {
							t.Fatal(err)
						}
						nonceDirs := func() string {
							entries, err := os.ReadDir(reader.AttemptRoot())
							if err != nil {
								t.Fatal(err)
							}
							names := []string{}
							for _, entry := range entries {
								if strings.HasPrefix(entry.Name(), "attempt-") {
									names = append(names, entry.Name())
								}
							}
							return strings.Join(names, "\n")
						}
						dirs := nonceDirs()
						writer, err := store.OpenRunWriter(path)
						if err != nil {
							t.Fatal(err)
						}
						closed := false
						defer func() {
							if !closed {
								_ = writer.Close()
							}
						}()
						ctx, cancel := context.WithCancel(context.Background())
						defer cancel()
						controlled := &cancelOnErrCall{Context: ctx, cancel: cancel, at: 1}
						description := rawBallotOperationDescription()
						if family == "counsel" {
							description = counselOperationDescription()
						}
						result, err := runStageEngine(waveRun{ctx: controlled, service: Service{}, writer: writer, reader: reader, runDir: path, effects: ordinaryWaveEffects{}}, description)
						after, readErr := ReadReducedRunLogV2(reader, path)
						countAfter, countErr := os.ReadFile(counter)
						if err != nil || result.Kind != StageInterrupted || !result.Interrupted || readErr != nil || after.FirstUnreadable != nil || len(after.Entries) != len(before.Entries) || countErr != nil || !bytes.Equal(countAfter, count) || nonceDirs() != dirs {
							t.Fatal("common early cancellation changed dispatch or failed", err, readErr, countErr)
						}
						if err := writer.Close(); err != nil {
							t.Fatal(err)
						}
						closed = true
						fresh, err := store.OpenRunWriter(path)
						if err != nil {
							t.Fatal(err)
						}
						defer fresh.Close()
						producer, err := runLogProducerFor(fresh, reader, path)
						if err != nil {
							t.Fatal(err)
						}
						producer.observeAttemptResultCheckpoints(context.Background(), reader)
						if err := producer.restoredCleanupError(reader); err != nil {
							t.Fatal("fresh writer lost direct retry no-entry evidence", err)
						}
						t.Log("synthetic current authorization prefix; common early cancellation creates no start/client/preparation; actual post-start no-entry proof is TestCommonWaveCancellationAfterRecordedStartPublishesSourceEvidence")
					})
				}
				t.Run("continuation_entry", func(t *testing.T) {
					assert051FramingContinuation(t, reader, path, counter, prefix, count, state, resolution, canonicalRef, step.Inputs[requestIndex].Content)
				})
				if family == "initial" || family == "counsel" {
					t.Run("initial_plan", func(t *testing.T) {
						assert051InitialPlanProjection(t, reader, path, counter, prefix, count, family)
					})
				}
				if family == "initial" {
					t.Run("outer_bundle", func(t *testing.T) {
						assert051NativeBundleProjection(t, reader, path, counter, prefix, count, state)
					})
				}
			}
			switch family {
			case "single":
				t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-ballot-000004")
				exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "retry", probe)
			case "multi":
				t.Setenv("CHORUS_FIXTURE_MALFORM_PREFIX", "framing-ballot-")
				exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "multi", probe)
			default:
				exerciseCompositionLegacyCutover(t, 0, true, probe)
			}
			if !probed {
				t.Fatal("native fixture skipped resume probes")
			}
		})
	}
}
