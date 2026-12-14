//go:build darwin && arm64 && cgo

package run

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// This actor uses the actual submission writer but no provider or network.
func TestNativeScopedSubmissionActor057(t *testing.T) {
	if len(os.Args) != 10 || os.Args[2] != "--" || os.Args[3] != "scoped-actor" {
		t.Skip("private controlled actor")
	}
	evidence, nonce, digest, marker, peer := os.Args[4], os.Args[5], os.Args[6], os.Args[7], os.Args[8]
	if err := os.WriteFile(marker, []byte("started"), 0600); err != nil {
		t.Fatal(err)
	}
	if peer != "-" {
		until := time.Now().Add(2 * time.Second)
		for _, marker := range strings.Split(peer, "|") {
			for {
				if b, e := os.ReadFile(marker); e == nil && string(b) == "started" {
					break
				}
				if time.Now().After(until) {
					t.Fatal("linked native actors did not overlap")
				}
				time.Sleep(2 * time.Millisecond)
			}
		}
	}
	schema, err := os.ReadFile(filepath.Join(evidence, "generation-schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := inference.WriteStartedMarker(evidence, nonce, inference.MCPProtocolRevision, true); err != nil {
		t.Fatal(err)
	}
	if outcome, err := inference.WriteSubmission(evidence, nonce, digest, schema, []byte(`{}`), inference.WriterControlledFixture, time.Now().UnixNano()); err != nil || outcome != inference.AdmissionAccepted {
		t.Fatalf("controlled submission failed: %q %v", outcome, err)
	}
	if os.Args[9] == "wait-for-cancellation" {
		if err := os.WriteFile(marker+".submitted", []byte("durable"), 0600); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Second)
		t.Fatal("controlled cancellation did not end the selected operation")
	}
}

// In the prepared native positive cell, take the receipt returned by actual
// dispatch through the same observation and model-call consumer used by the
// production wrappers. The poisoned downstream-only projection would fail a
// repeated generation decision; the writer received the original schema.
func checkPreparedWriterVerdict057(reader *store.Store, id string, requestRef store.ContentRef, target catalog.ResolvedTarget, writerContract request.ResponseContract, got inference.AttemptResultV2) error {
	obs := inference.ObservationV2(seamTargetFor(target, writerContract), got.Admitted, got.Evidence)
	if obs.Availability != "provider_content" || got.Admitted.AdmissionResult != inference.AdmissionAccepted || len(obs.ProviderContent) == 0 {
		return errors.New("prepared native writer did not yield an accepted provider observation")
	}
	ref, err := reader.PutBlob(obs.ProviderContent)
	if err != nil {
		return err
	}
	if ref.BlobRef != got.Admitted.Record.SubmissionSHA256 {
		return errors.New("prepared native observation differs from the writer's body")
	}
	contract := admissionContract()
	contract.GenerationProjection = &request.GenerationProjection{GenerationSchema: []byte(`false`)}
	calls := 0
	result, err := admitModelCall(reader, id, requestRef, contract, obs, &ref, func(body []byte) (any, error) {
		calls++
		if len(body) != len(obs.ProviderContent) || &body[0] != &obs.ProviderContent[0] || string(body) != "{}" {
			return nil, errors.New("prepared native canonical consumer received different bytes")
		}
		return struct{}{}, nil
	}, nil)
	if err != nil || calls != 1 || result.Fact.GenerationStatus != "accepted" || result.Fact.Outcome != "accepted" || result.Fact.DesignatedContentRef == nil || *result.Fact.DesignatedContentRef != ref {
		return fmt.Errorf("prepared native writer verdict was not consumed once: calls=%d fact=%+v err=%v", calls, result.Fact, err)
	}
	return nil
}

func TestNativeScopedSchedulerActors057(t *testing.T) { testNativeScopedSchedulerActors057(t, false) }
func TestNativeScopedRetryScheduler057(t *testing.T)  { testNativeScopedSchedulerActors057(t, true) }

func testNativeScopedSchedulerActors057(t *testing.T, retryMode bool) {
	t.Helper()
	build := os.Getenv("CHORUS_DARWIN_TEST_BUILD")
	if build == "" {
		t.Skip("expected native test build required")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	id, err := inference.ObserveIdentity(self)
	if err != nil {
		t.Fatal(err)
	}
	limits := []int{1, 2}
	if retryMode {
		limits = append(limits, 0)
	}
	for _, limit := range limits {
		for _, ready := range []bool{true, false} {
			for _, reopen := range []bool{false, true} {
				if limit == 0 && (!ready || reopen) {
					continue
				}
				t.Run(fmt.Sprintf("cap-%d/scope-%t/reopen-%t", limit, ready, reopen), func(t *testing.T) {
					writer, reader, runDir, first := nativeAdmissionFixture057(t)
					at := time.Unix(26, 0)
					positions := []preparedNativeAttemptStart{first, first, first}
					byRef := map[store.ContentRef]int{}
					var plan *ParallelCallPlanV1
					var retry *scopedRetryGate
					var fixture scopedRetrySchedulerFixture
					var err error
					if retryMode {
						fixture, plan = prepareScopedRetrySchedulerFixture(t, writer, reader, runDir, at, first, limit)
						positions = fixture.selected
						for i, entry := range positions {
							byRef[entry.assignment] = i
						}
					} else {
						input, calls := parallelInputs(3, limit)
						input.AssignmentWaveRef = first.wave
						for i := range positions {
							item := &positions[i]
							if i != 0 {
								item.attempt = fmt.Sprintf("attempt-scoped-%d", i)
								ref, e := reader.PutBlob([]byte(fmt.Sprintf("assignment-%d", i)))
								if e != nil {
									t.Fatal(e)
								}
								item.assignment = ref
								row := AssignmentState{AssignmentRef: fmt.Sprintf("assignment-%06d", i+1), AssignmentArtifactRef: ref, Status: "authorized", AttemptRefs: []store.ContentRef{}}
								if e = appendAdmittedRunLogV2(writer, reader, runDir, at, "assignment_recorded", nil, nil, []store.ContentRef{ref}, map[string]any{"assignment_index": i, "assignment": row}); e != nil {
									t.Fatal(e)
								}
								if e = appendAdmittedRunLogV2(writer, reader, runDir, at, "call_authorized", &item.stage, &item.step, []store.ContentRef{item.request, item.assignment, item.wave}, map[string]any{"step": item.step, "role": "critic", "target": item.target, "compatible_targets": []string{item.target}}); e != nil {
									t.Fatal(e)
								}
							}
							calls[i].AssignmentRef = item.assignment
							calls[i].PrefixKey = fmt.Sprint(i)
							calls[i].FollowerOffsetMS = 0
							byRef[item.assignment] = i
						}
						plan, err = buildParallelCallPlan(input, calls)
						if err != nil {
							t.Fatal(err)
						}
					}
					bindRetry := func(ctx context.Context) context.Context {
						if !retryMode {
							return ctx
						}
						p, e := runLogProducerFor(writer, reader, runDir)
						if e != nil {
							t.Fatal(e)
						}
						retry, e = newScopedRetryGate(p.state, first.step, plan.AssignmentWaveRef, plan)
						if e != nil || retry == nil {
							t.Fatalf("missing typed retry gate: %v", e)
						}
						ctx, e = withRestoredCleanup(ctx, writer, reader, runDir)
						if e != nil {
							t.Fatal(e)
						}
						return context.WithValue(ctx, scopedRetryGateKey{}, retry)
					}
					marker := func(i int) string { return filepath.Join(runDir, fmt.Sprintf("started-%d", i)) }
					ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
					defer cancel()
					ctx = bindRetry(ctx)
					var writerMu sync.Mutex
					type captured struct {
						process store.ContentRef
						attempt inference.AttemptResultV2
					}
					var accepted, completedBatches int
					refreshing := false
					drive := func(ctx context.Context, batches []ParallelCallBatchV1) error {
						_, err := executeParallelBatches(ctx, *plan, batches, func(ParallelCallBatchV1) error {
							if !refreshing && accepted != completedBatches*limit {
								return errors.New("later batch overtook admitted scoped barrier")
							}
							completedBatches++
							return nil
						}, func(child context.Context, call ParallelPlannedCallV1) indexedParallelResult[captured] {
							i := byRef[call.AssignmentRef]
							item := positions[i]
							item.retry = retry
							peer := "-"
							if limit == 2 && i < 2 {
								peer = marker(1 - i)
							} else if limit == 0 {
								peer = marker((i+1)%3) + "|" + marker((i+2)%3)
							}
							mode := "normal"
							if !ready && !reopen && i == 0 {
								mode = "wait-for-cancellation"
							}
							argv := []string{self, "-test.run=^TestNativeScopedSubmissionActor057$", "--", "scoped-actor", "{evidence_dir}", "{nonce}", "{schema_sha256}", marker(i), peer, mode}
							args := make([]any, len(argv))
							for idx, arg := range argv {
								args[idx] = arg
							}
							controls := map[string]any{}
							profile := inference.LaunchProfile{ClientRef: "controlled-scoped", ClientExecutablePath: self, WiringKind: inference.WiringMCPStdio, ClientDeclaredControls: &controls,
								Limits: inference.Limits{TimeoutMS: 3500, TermGraceMS: 120, MaxStdoutBytes: 1024, MaxStderrBytes: 1024}, SubmissionWiring: map[string]any{"argv": args}}
							profileSHA, _ := inference.ProfileDigest(profile)
							wiring, _ := json.Marshal(profile.SubmissionWiring)
							platform := inference.NativeRecipePlatform{OS: "darwin", Arch: "arm64", Build: build}
							recipe := inference.NativeRecipe{ID: "controlled-scoped-scheduler", Platform: platform, Executable: inference.NativeRecipeFile{Path: id.Realpath, SHA256: id.ExecutableSHA256},
								Selected: inference.NativeRecipeInputs{Runtime: []string{}, Config: []string{}, Helpers: []string{}, Environment: []string{}}, Runtime: []inference.NativeRecipeFile{}, Config: []inference.NativeRecipeFile{}, Helpers: []inference.NativeRecipeFile{}, Arguments: argv, Environment: []string{}, Wiring: fmt.Sprintf("%s:sha256:%x", profile.WiringKind, sha256.Sum256(wiring))}
							target := catalog.ResolvedTarget{TargetRef: item.target, WiringKind: profile.WiringKind, ClientRef: profile.ClientRef, Client: profile, ClientProfileSHA256: profileSHA}
							envelope := request.ExecutorRequestV8{RequestSchema: request.ExecutorRequestSchemaV8, Target: target, ResponseContract: request.ResponseContract{GenerationProjection: &request.GenerationProjection{GenerationSchema: []byte(`{"type":"object"}`)}}}
							live := &nativeDispatchPreparation{attempt: item.attempt, target: item.target, client: profile.ClientRef, request: item.request, recipe: recipe}
							live.enter = func(a inference.Attempt, assessment inference.LaunchAssessment) (b inference.NativeOwnerBinding, e error) {
								e = inference.GuardNativeEntry(child, func() error {
									writerMu.Lock()
									defer writerMu.Unlock()
									b, e = enterPreparedNativeAttempt(writer, reader, runDir, at, item, a, assessment)
									return e
								})
								return
							}
							dispatchCtx := child
							var canceledAfterSubmission chan bool
							var stop context.CancelFunc
							if mode == "wait-for-cancellation" {
								dispatchCtx, stop = context.WithCancel(child)
								canceledAfterSubmission = make(chan bool, 1)
								go func() {
									timer := time.NewTicker(time.Millisecond)
									defer timer.Stop()
									for {
										select {
										case <-dispatchCtx.Done():
											canceledAfterSubmission <- false
											return
										case <-timer.C:
											if b, e := os.ReadFile(marker(i) + ".submitted"); e == nil && string(b) == "durable" {
												stop()
												canceledAfterSubmission <- true
												return
											}
										}
									}
								}()
							}
							got, process, e := dispatchInferenceAttemptV2(context.WithValue(dispatchCtx, nativeDispatchPreparationKey{}, live), reader, target, envelope, []byte("request"), BundleBindingV1{}, item.attempt)
							if canceledAfterSubmission != nil {
								stop()
								if !<-canceledAfterSubmission {
									e = errors.Join(e, errors.New("controlled cancellation did not follow an admitted submission"))
								}
							}
							if e == nil && (got.Outcome != inference.OutcomeAccepted || string(got.Admitted.Content) != "{}" || got.Cleanup.Established()) {
								e = fmt.Errorf("selected submission not independently accepted: %q %q %v", got.Outcome, got.Admitted.Content, got.Cleanup)
							}
							if e == nil && !retryMode && limit == 1 && ready && !reopen {
								e = checkPreparedWriterVerdict057(reader, item.attempt, item.request, target, envelope.ResponseContract, got)
							}
							// The production execution wrappers supply this exact transform.
							proof := got.Cleanup.ForAttempt(item.attempt)
							if e == nil && (proof.AttemptID != live.binding.AttemptNonce || proof.ClientRef != live.client) {
								e = errors.New("wrapper cleanup transform changed the bound native identity")
							}
							return indexedParallelResult[captured]{Call: call, native: live, Value: captured{process, got}, Err: e, Cleanup: proof, Launched: got.Process != nil && got.Process.Started}
						}, func(result indexedParallelResult[captured]) error {
							if result.Err != nil {
								return result.Err
							}
							i := byRef[result.Call.AssignmentRef]
							item := positions[i]
							writerMu.Lock()
							defer writerMu.Unlock()
							if retry != nil {
								defer delete(retry.supervised, item.attempt)
							}
							assignmentIndex := i
							if retryMode {
								assignmentIndex += 5
							}
							response, err := reader.PutBlob(result.Value.attempt.Admitted.Content)
							if err != nil {
								return err
							}
							parent, err := reader.PutBlob([]byte(item.attempt))
							if err != nil {
								return err
							}
							if err := appendAdmittedRunLogV2(writer, reader, runDir, at, "attempt_finished", &item.stage, &item.step, []store.ContentRef{response}, map[string]string{"attempt_id": item.attempt, "step": item.step, "outcome": "accepted", "diagnostic": "", "artifact_capture": "required"}); err != nil {
								return err
							}
							if err := appendAdmittedRunLogV2(writer, reader, runDir, at, "attempt_artifacts_recorded", &item.stage, &item.step, []store.ContentRef{parent, result.Value.process}, map[string]any{"attempt_id": item.attempt, "step": item.step, "assignment_index": assignmentIndex, "artifacts": []ArtifactRef{{ReviewAttemptArtifactV3, parent}, {InferenceProcessArtifactV2, result.Value.process}}}); err != nil {
								return err
							}
							accepted++
							if !ready && i == 0 {
								path := filepath.Join(result.Value.attempt.Attempt.EvidenceDir, "darwin-owner-observation.json")
								if err := os.Rename(path, path+".withheld"); err != nil && (reopen || !errors.Is(err, os.ErrNotExist)) {
									return err
								}
							}
							_, err = admitLiveNativeScope(writer, reader, runDir, at, result.native)
							if !ready && i == 0 {
								if !errors.Is(err, os.ErrNotExist) {
									return fmt.Errorf("expected withheld receipt refusal: %w", err)
								}
								return nil
							}
							if err != nil {
								return err
							}
							p, e := runLogProducerFor(writer, reader, runDir)
							if e != nil {
								return e
							}
							result.native.ordinaryCovered = nativeOrdinaryCoverage(p.state.RunID, p.state.Attempts[item.attempt])
							return nil
						})
						return err
					}
					sealedOnly := retryMode && reopen && !ready && limit == 1
					if sealedOnly {
						entry := positions[0]
						entry.retry = retry
						attempt, e := inference.PrepareAttempt(reader.AttemptRoot(), []byte(`{"type":"object"}`))
						if e != nil {
							t.Fatal(e)
						}
						if _, e := enterPreparedNativeAttempt(writer, reader, runDir, at, entry, attempt, inference.LaunchAssessment{RecipeID: "controlled-scoped-scheduler", Support: inference.LaunchSupportScoped}); e != nil {
							t.Fatal(e)
						}
					}
					if reopen {
						var firstErr error
						if !sealedOnly {
							firstErr = drive(ctx, plan.Batches[:1])
						}
						if !sealedOnly && ((firstErr == nil) != ready || (!ready && !errors.Is(firstErr, errCleanupCapacityUnestablished))) {
							t.Fatalf("first batch did not establish the planned reopen cut: %v", firstErr)
						}
						if err := writer.Close(); err != nil {
							t.Fatal(err)
						}
						writer, err = store.OpenRunWriter(runDir)
						if err != nil {
							t.Fatal(err)
						}
						t.Cleanup(func() { _ = writer.Close() })
						if err := writer.BindReopenedAuthority(reader); err != nil {
							t.Fatal(err)
						}
						if err := observeReopenedNativeScopes(ctx, writer, reader, runDir, at); err != nil {
							t.Fatal(err)
						}
						ctx, err = withRestoredCleanup(ctx, writer, reader, runDir)
						if err != nil {
							t.Fatal(err)
						}
						if err := writer.SyncReopenedAuthority(); err != nil {
							t.Fatal(err)
						}
						ctx = bindRetry(ctx)
						if sealedOnly {
							p, e := runLogProducerFor(writer, reader, runDir)
							if e != nil {
								t.Fatal(e)
							}
							if e := closeReopenedNativeRetryEntries(p, writer, reader, runDir, at); e != nil {
								t.Fatal(e)
							}
							err = drive(ctx, plan.Batches)
						} else {
							err = drive(ctx, plan.Batches[1:])
						}
					} else {
						err = drive(ctx, plan.Batches)
					}
					want := limit
					if ready {
						want = 3
					} else if sealedOnly {
						want = 0
					}
					if accepted != want || (err == nil) != ready || (!ready && !errors.Is(err, errCleanupCapacityUnestablished)) {
						t.Fatalf("wrong native wave result: accepted=%d want=%d err=%v", accepted, want, err)
					}
					for i := range positions {
						b, e := os.ReadFile(marker(i))
						if (i < want && (e != nil || string(b) != "started")) || (i >= want && !errors.Is(e, os.ErrNotExist)) {
							t.Fatalf("wrong actual starts at %d: %q %v", i, b, e)
						}
					}
					if retryMode && !ready {
						waiting := len(positions) - want
						if sealedOnly {
							waiting--
						}
						chosen, _ := confirmScopedRetryRefreshFixture(t, writer, reader, runDir, at, plan, first.step, waiting)
						if byRef[chosen] != 2 {
							t.Fatal("controlled reconfirmation dropped the last waiting position")
						}
						ctx = bindRetry(ctx)
						refreshing = true
						selected := []ParallelCallBatchV1{}
						for _, b := range plan.Batches {
							for _, call := range b.Calls {
								if call.AssignmentRef == chosen {
									b.Calls = []ParallelPlannedCallV1{call}
									selected = append(selected, b)
								}
							}
						}
						if err := drive(ctx, selected); err != nil || accepted != want+1 {
							t.Fatalf("exact refreshed retry did not run: accepted=%d prior=%d err=%v", accepted, want, err)
						}
						for i := range positions {
							body, e := os.ReadFile(marker(i))
							expected := i < want || i == byRef[chosen]
							if (expected && (e != nil || string(body) != "started")) || (!expected && !errors.Is(e, os.ErrNotExist)) {
								t.Fatalf("refresh launched an omitted or previously entered position: %d %q %v", i, body, e)
							}
						}
						if waiting == 2 {
							p, err := runLogProducerFor(writer, reader, runDir)
							if err != nil {
								t.Fatal(err)
							}
							refreshID := fmt.Sprintf("interaction-%06d", p.state.NextInteractionNumber)
							menu, err := newlyScopedRetryRefreshView(p.state, *plan.InteractionRef, first.stage, first.step, refreshID, plan.AssignmentWaveRef, int64(p.state.RunRevision)+1)
							if err != nil || menu == nil || len(menu.Failures) != 1 {
								t.Fatalf("partially reconfirmed retry lost its remaining choice: %+v %v", menu, err)
							}
							latest := p.state.Interactions[retry.interaction]
							if menu.NativeRiskDigest != latest.Recovery.NativeRiskDigest || menu.Failures[0].AssignmentIndex == latest.ScopedRetry.Members[0].AssignmentIndex {
								t.Fatal("fresh choice did not isolate the omitted position under the same risk")
							}
						}
					}
					if err := writer.Close(); err != nil {
						t.Fatal(err)
					}
					projection, _, err := store.OpenReader(runDir)
					if err != nil {
						t.Fatal(err)
					}
					prefix, err := ReadReducedRunLogV2(projection, runDir)
					if err != nil || prefix.FirstUnreadable != nil {
						t.Fatalf("reopen failed: %v %v", err, prefix.FirstUnreadable)
					}
					p := &runLogProducer{state: prefix.State, restoredCleanup: restoredCleanupAtAdmission(prefix.Entries)}
					if retryMode {
						firstOutcome := "accepted"
						if sealedOnly {
							firstOutcome = "interrupted"
						}
						if !errors.Is(p.restoredCleanupError(projection), errCleanupCapacityUnestablished) || prefix.State.Attempts[fixture.acceptedAttempt].Outcome != "accepted" || prefix.State.Attempts[positions[0].attempt].Outcome != firstOutcome {
							t.Fatal("retry result erased prior uncertainty or accepted results")
						}
						for _, row := range prefix.State.AssignmentExecution.Assignments {
							if row.AssignmentArtifactRef == fixture.omit && row.Status != "unresolved" || row.AssignmentArtifactRef == fixture.accepted && row.Status != "selected" {
								t.Fatal("selected subset changed an omitted or accepted peer")
							}
						}
					} else if (p.restoredCleanupError(projection) == nil) != ready || prefix.State.Attempts[first.attempt].Outcome != "accepted" {
						t.Fatal("reopen changed scope or lost the accepted result")
					}
				})
			}
		}
	}
}
