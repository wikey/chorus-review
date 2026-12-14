package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func TestScopedCapacityBoundary057(t *testing.T) {
	t.Run("uncertain-releases-only-occupancy", func(t *testing.T) {
		g := newCleanupCapacityGate(t.Context(), 1)
		defer g.stopLaunches()
		first, next := cleanupCapacityCall{key: "first", taskRef: "first"}, cleanupCapacityCall{key: "next", taskRef: "next"}
		if err := g.boundary(first).GuardStart(func() error { return nil }); err != nil {
			t.Fatal(err)
		}
		assignment := parallelFixtureRef(161)
		binding := inference.NativeOwnerBinding{RunID: "run", AttemptID: "first", AttemptNonce: strings.Repeat("a", 32), EntrySHA256: strings.Repeat("b", 64), EntrySequence: 1, AssignmentRef: assignment.BlobRef, AssignmentLength: assignment.ByteLength, RecipeID: "fixture"}
		proof := inference.CleanupObservation{AttemptID: binding.AttemptNonce, ClientRef: "fixture", Reason: "scope unavailable"}
		if err := g.settleScoped(first, assignment, &nativeDispatchPreparation{binding: binding, client: "fixture", supervisionJoined: true}, proof, nil); err != nil {
			t.Fatal(err)
		}
		if g.occupied != 0 || proof.Established() {
			t.Fatal("scoped physical settlement did not release only occupancy")
		}
		if err := g.boundary(next).GuardStart(func() error { t.Fatal("free slot allowed new work"); return nil }); !errors.Is(err, errCleanupCapacityUnestablished) {
			t.Fatalf("wrong advancement refusal: %v", err)
		}
	})
	for _, cap := range []int{1, 2} {
		for _, qualifies := range []bool{false, true} {
			t.Run(fmt.Sprintf("cap-%d/qualifies-%t", cap, qualifies), func(t *testing.T) {
				input, calls := parallelInputs(3, cap)
				for i := range calls {
					calls[i].PrefixKey = fmt.Sprint(i)
					calls[i].FollowerOffsetMS = 0
				}
				plan, err := buildParallelCallPlan(input, calls)
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
				defer cancel()
				secondStarted, firstCommitted := make(chan struct{}), make(chan struct{})
				var starts atomic.Int32
				var committed, batches int
				out, err := executeParallelBatches(ctx, *plan, plan.Batches, func(batch ParallelCallBatchV1) error {
					if committed != batches*cap {
						return fmt.Errorf("crossed original batch before commit: %d/%d", committed, batches*cap)
					}
					batches++
					return nil
				}, func(child context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
					n := call.CallPosition
					binding := inference.NativeOwnerBinding{RunID: "run", AttemptID: fmt.Sprintf("a-%d", n), AttemptNonce: fmt.Sprintf("%032x", n), EntrySHA256: fmt.Sprintf("%064x", n), EntrySequence: n, AssignmentRef: call.AssignmentRef.BlobRef, AssignmentLength: call.AssignmentRef.ByteLength, RecipeID: "controlled"}
					proof := inference.CleanupObservation{AttemptID: binding.AttemptNonce, ClientRef: "fixture", Reason: "scoped-only"}
					live := &nativeDispatchPreparation{binding: binding, client: proof.ClientRef, supervisionJoined: true}
					result := indexedParallelResult[int]{Call: call, Value: n, Cleanup: proof, native: live}
					if err := inference.GuardNativeEntry(child, func() error { return nil }); err != nil {
						result.Err = err
						return result
					}
					if err := inference.GuardCleanupStart(child, func() error {
						starts.Add(1)
						if n == 2 && cap == 2 {
							close(secondStarted)
						}
						return nil
					}); err != nil {
						result.Err = err
						return result
					}
					if cap == 2 && n == 1 {
						select {
						case <-secondStarted:
						case <-child.Done():
							result.Err = child.Err()
						}
					}
					if cap == 2 && n == 2 {
						select {
						case <-firstCommitted:
							result.Err = child.Err()
						case <-child.Done():
							result.Err = child.Err()
						}
					}
					return result
				}, func(result indexedParallelResult[int]) error {
					committed++
					result.native.ordinaryCovered = qualifies || result.Value != 1
					if result.Value == 1 {
						close(firstCommitted)
					}
					return nil
				}, parallelContinuationEffects[int]{Closed: func(parallelClosedMember[int]) (*parallelCapturedContinuation, error) {
					return nil, errors.New("scoped proof reached fallback")
				}})
				want := cap
				if qualifies {
					want = 3
				}
				if int(starts.Load()) != want || committed != want || (err == nil) != qualifies || (!qualifies && !errors.Is(err, errCleanupCapacityUnestablished)) {
					t.Fatalf("wrong scoped barrier: starts=%d committed=%d want=%d err=%v", starts.Load(), committed, want, err)
				}
				for _, result := range out {
					if result.Err != nil || result.Cleanup.Established() {
						t.Fatalf("scoped barrier canceled a peer or established fallback: %+v", result)
					}
				}
			})
		}
	}
}

// These controls exercise the sole scheduler and actual runner seams. The local
// /bin/true process and synchronous fixture do not qualify external providers.
func TestCleanupCapacityUnknown(t *testing.T) {
	for _, capacity := range []int{0, 1, 2, 4} {
		for _, zero := range []bool{false, true} {
			t.Run(fmt.Sprintf("capacity=%d/zero=%v", capacity, zero), func(t *testing.T) {
				input, calls := parallelInputs(3, capacity)
				for i := range calls {
					calls[i].PrefixKey = "one-group"
					calls[i].FollowerOffsetMS = 1000
				}
				calls[0].FollowerOffsetMS = 0
				plan, err := buildParallelCallPlan(input, calls)
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				var starts atomic.Int32
				published := []int{}
				results, err := executeParallelBatches(ctx, *plan, plan.Batches, nil, func(child context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
					if err := inference.GuardCleanupStart(child, func() error { starts.Add(1); return nil }); err != nil {
						return indexedParallelResult[int]{Call: call, Skipped: true, Cleanup: inference.NoLaunchCleanup(call.TaskRef)}
					}
					observation := inference.NoLaunchCleanup(call.TaskRef)
					if call.CallPosition == 1 {
						observation = inference.CleanupObservation{AttemptID: "owned-attempt", ClientRef: "controlled", Reason: "missing_client_completion"}
						if zero {
							observation = inference.CleanupObservation{}
						}
					}
					return indexedParallelResult[int]{Call: call, Launched: true, Value: call.CallPosition, Cleanup: observation}
				}, func(result indexedParallelResult[int]) error {
					if !result.Skipped {
						published = append(published, result.Value)
					}
					return nil
				})
				if err == nil || !strings.Contains(err.Error(), "cleanup-capacity-unestablished") {
					t.Errorf("unknown cleanup did not refuse transition: %v", err)
				}
				if starts.Load() != 1 || len(published) != 1 || published[0] != 1 {
					t.Errorf("unknown released capacity or suppressed closed publication: starts=%d published=%v", starts.Load(), published)
				}
				for _, result := range results {
					if result.Call.CallPosition > 1 && !result.Skipped {
						t.Errorf("unknown launched a later captured member: %#v", result)
					}
				}
			})
		}
	}
}

func TestCleanupCapacityMissingSkippedObservation(t *testing.T) {
	for _, capacity := range []int{0, 2} {
		t.Run(fmt.Sprint(capacity), func(t *testing.T) {
			input, calls := parallelInputs(3, capacity)
			for i := range calls {
				calls[i].PrefixKey = "one-group"
				calls[i].FollowerOffsetMS = 1000
			}
			calls[0].FollowerOffsetMS = 0
			plan, err := buildParallelCallPlan(input, calls)
			if err != nil {
				t.Fatal(err)
			}
			var entered atomic.Int32
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, err = executeParallelBatches(ctx, *plan, plan.Batches, nil, func(_ context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
				entered.Add(1)
				return indexedParallelResult[int]{Call: call, Skipped: true}
			}, func(indexedParallelResult[int]) error { return nil })
			if err == nil || !strings.Contains(err.Error(), "cleanup-capacity-unestablished") || entered.Load() != 1 {
				t.Fatalf("Skipped/Launched flags manufactured cleanup proof: entered=%d err=%v", entered.Load(), err)
			}
		})
	}
}

func TestCleanupCapacityActivePublication(t *testing.T) {
	input, calls := parallelInputs(3, 2)
	for i := range calls {
		calls[i].FollowerOffsetMS = 0
	}
	plan, err := buildParallelCallPlan(input, calls)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var mu sync.Mutex
	inputs := map[int]io.WriteCloser{}
	joined := map[int]chan struct{}{}
	commands := map[int]*exec.Cmd{}
	var live, maximum atomic.Int32
	var initialJoined [2]atomic.Bool
	started, published := make(chan int, 3), make(chan int, 3)
	type outcome struct {
		results []indexedParallelResult[int]
		err     error
	}
	done := make(chan outcome, 1)
	consumed := false
	closeInputs := func() {
		mu.Lock()
		defer mu.Unlock()
		for _, pipe := range inputs {
			_ = pipe.Close()
		}
	}
	t.Cleanup(func() {
		cancel()
		closeInputs()
		if !consumed {
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Error("held scheduler did not return")
			}
		}
		closeInputs()
		mu.Lock()
		defer mu.Unlock()
		for position, wait := range joined {
			select {
			case <-wait:
			case <-time.After(time.Second):
				_ = commands[position].Process.Kill()
				select {
				case <-wait:
				case <-time.After(time.Second):
					t.Errorf("owned cat %d did not join", position)
				}
			}
		}
	})
	go func() {
		results, err := executeParallelBatches(ctx, *plan, plan.Batches, nil, func(child context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
			position := call.CallPosition
			id := fmt.Sprintf("owned-cat-%d", position)
			command := exec.Command("/bin/cat")
			pipe, err := command.StdinPipe()
			if err != nil {
				return indexedParallelResult[int]{Call: call, Err: err, Cleanup: inference.NoLaunchCleanup(id)}
			}
			waited := make(chan struct{})
			mu.Lock()
			inputs[position], joined[position], commands[position] = pipe, waited, command
			mu.Unlock()
			err = inference.GuardCleanupStart(child, func() error {
				if err := command.Start(); err != nil {
					return err
				}
				n := live.Add(1)
				for old := maximum.Load(); n > old && !maximum.CompareAndSwap(old, n); old = maximum.Load() {
				}
				if position == 3 && (!initialJoined[0].Load() || !initialJoined[1].Load()) {
					t.Error("next original batch crossed held physical work")
				}
				started <- position
				return nil
			})
			if err != nil {
				_ = pipe.Close()
				close(waited)
				return indexedParallelResult[int]{Call: call, Err: err, Cleanup: inference.NoLaunchCleanup(id)}
			}
			terminal := make(chan inference.CleanupObservation, 1)
			go func() {
				defer close(waited)
				waitErr := command.Wait()
				live.Add(-1)
				if position <= 2 {
					initialJoined[position-1].Store(true)
				}
				proof := inference.CleanupObservation{State: inference.CleanupComplete, AttemptID: id, ClientRef: "owned-native-cat", Reason: "owned_process_and_stream_wait_joined"}
				if waitErr != nil {
					proof.State, proof.Reason = inference.CleanupUnknown, "owned_process_wait_failed"
				}
				terminal <- proof
				close(terminal)
			}()
			deadline, _ := child.Deadline()
			return indexedParallelResult[int]{Call: call, Launched: true, Value: position, Cleanup: inference.CleanupObservation{State: inference.CleanupActive, AttemptID: id, ClientRef: "owned-native-cat", Reason: "owned_process_wait_outstanding", Deadline: deadline}, CleanupDone: terminal}
		}, func(result indexedParallelResult[int]) error { published <- result.Value; return nil })
		done <- outcome{results, err}
	}()
	receive := func(channel <-chan int) int {
		t.Helper()
		select {
		case value := <-channel:
			return value
		case <-ctx.Done():
			t.Fatal("held native control progress deadline")
		}
		return 0
	}
	a, b := receive(started), receive(started)
	if a+b != 3 || maximum.Load() != 2 {
		t.Fatalf("original peers did not physically overlap: %d/%d maximum=%d", a, b, maximum.Load())
	}
	x, y := receive(published), receive(published)
	if x+y != 3 || live.Load() != 2 {
		t.Fatalf("semantic peers were not published while active: %d/%d live=%d", x, y, live.Load())
	}
	select {
	case position := <-started:
		t.Errorf("held physical slots launched %d", position)
	case <-time.After(20 * time.Millisecond):
	}
	mu.Lock()
	_ = inputs[1].Close()
	waitFirst := joined[1]
	mu.Unlock()
	select {
	case <-waitFirst:
	case <-ctx.Done():
		t.Fatal("first owned wait did not join")
	}
	select {
	case position := <-started:
		t.Errorf("one free slot repacked next original batch: %d", position)
	case <-time.After(20 * time.Millisecond):
	}
	mu.Lock()
	_ = inputs[2].Close()
	mu.Unlock()
	if receive(started) != 3 {
		t.Fatal("original next member not resumed")
	}
	if receive(published) != 3 {
		t.Fatal("last semantic result not published")
	}
	mu.Lock()
	_ = inputs[3].Close()
	mu.Unlock()
	select {
	case result := <-done:
		consumed = true
		if result.err != nil || len(result.results) != 3 || maximum.Load() != 2 {
			t.Fatalf("held result: %#v maximum=%d", result, maximum.Load())
		}
		for _, closed := range result.results {
			if !closed.Cleanup.Established() {
				t.Errorf("matching joined proof not retained: %#v", closed)
			}
		}
	case <-ctx.Done():
		t.Fatal("held controller failed to join")
	}
}

func TestCleanupCapacityInvalidCompletion(t *testing.T) {
	for _, fault := range []string{"nil", "closed", "zero", "wrong attempt", "wrong client", "missing client", "zero deadline", "unclosed", "repeated", "expired", "cancelled"} {
		t.Run(fault, func(t *testing.T) {
			input, calls := parallelInputs(2, 1)
			plan, err := buildParallelCallPlan(input, calls)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			starts := 0
			results, err := executeParallelBatches(ctx, *plan, plan.Batches, nil, func(child context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
				if err := inference.GuardCleanupStart(child, func() error { starts++; return nil }); err != nil {
					return indexedParallelResult[int]{Call: call, Skipped: true, Cleanup: inference.NoLaunchCleanup(call.TaskRef)}
				}
				id := call.TaskRef
				if call.CallPosition != 1 {
					return indexedParallelResult[int]{Call: call, Cleanup: inference.NoLaunchCleanup(id)}
				}
				terminal := make(chan inference.CleanupObservation, 2)
				client := "controlled-client"
				if fault == "missing client" {
					client = ""
				}
				proof := inference.NoLaunchCleanup(id)
				proof.ClientRef = client
				switch fault {
				case "nil":
					terminal = nil
				case "closed":
					close(terminal)
				case "zero":
					terminal <- inference.CleanupObservation{}
					close(terminal)
				case "wrong attempt":
					proof.AttemptID = "foreign"
					terminal <- proof
					close(terminal)
				case "wrong client":
					proof.ClientRef = "foreign-client"
					terminal <- proof
					close(terminal)
				case "missing client", "zero deadline":
					terminal <- proof
					close(terminal)
				case "unclosed":
					terminal <- proof
				case "cancelled":
					cancel()
				case "repeated":
					terminal <- proof
					terminal <- proof
					close(terminal)
				}
				deadline := time.Now().Add(30 * time.Millisecond)
				if fault == "expired" {
					deadline = time.Now().Add(-time.Millisecond)
				} else if fault == "zero deadline" {
					deadline = time.Time{}
				}
				return indexedParallelResult[int]{Call: call, Cleanup: inference.CleanupObservation{State: inference.CleanupActive, AttemptID: id, ClientRef: client, Reason: "controlled_outstanding_work", Deadline: deadline}, CleanupDone: terminal}
			}, func(indexedParallelResult[int]) error { return nil })
			if err == nil || !strings.Contains(err.Error(), "cleanup-capacity-unestablished") || starts != 1 {
				t.Fatalf("invalid terminal proof released capacity: starts=%d err=%v", starts, err)
			}
			if len(results) != 1 || results[0].Cleanup.State != inference.CleanupUnknown || results[0].Cleanup.AttemptID != calls[0].TaskRef || results[0].Cleanup.Reason == "" {
				t.Fatalf("refusal returned stale active/foreign proof: %#v", results)
			}
			if fault == "cancelled" && results[0].Cleanup.Reason != "cleanup_wait_cancelled" {
				t.Fatalf("cancellation mislabeled deadline: %#v", results[0].Cleanup)
			}
		})
	}
}

func TestCleanupCapacityLateReadyTerminal(t *testing.T) {
	for _, cause := range []string{"cancelled", "deadline"} {
		// Exercise both-ready select arbitration; these are finite protocol
		// controls, not providers or evidence of client-wide quiescence.
		for iteration := range 32 {
			t.Run(fmt.Sprintf("%s/%d", cause, iteration), func(t *testing.T) {
				input, calls := parallelInputs(2, 1)
				plan, err := buildParallelCallPlan(input, calls)
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				starts := 0
				results, err := executeParallelBatches(ctx, *plan, plan.Batches, nil, func(child context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
					if err := inference.GuardCleanupStart(child, func() error { starts++; return nil }); err != nil {
						return indexedParallelResult[int]{Call: call, Skipped: true, Cleanup: inference.NoLaunchCleanup(call.TaskRef)}
					}
					if call.CallPosition != 1 {
						return indexedParallelResult[int]{Call: call, Cleanup: finiteTestCallbackCleanup(call)}
					}
					terminal := make(chan inference.CleanupObservation, 1)
					terminal <- inference.CleanupObservation{State: inference.CleanupComplete, AttemptID: call.TaskRef, ClientRef: "finite-control", Reason: "finite_callback_joined"}
					close(terminal)
					return indexedParallelResult[int]{Call: call, Cleanup: inference.CleanupObservation{State: inference.CleanupActive, AttemptID: call.TaskRef, ClientRef: "finite-control", Reason: "terminal_wait_outstanding", Deadline: time.Now().Add(100 * time.Millisecond)}, CleanupDone: terminal}
				}, func(result indexedParallelResult[int]) error {
					if result.Call.CallPosition == 1 && result.Cleanup.State == inference.CleanupActive {
						if cause == "cancelled" {
							cancel()
						} else {
							timer := time.NewTimer(time.Until(result.Cleanup.Deadline))
							<-timer.C
						}
					}
					return nil
				})
				if err == nil || !errors.Is(err, errCleanupCapacityUnestablished) || starts != 1 || len(results) != 1 || results[0].Cleanup.State != inference.CleanupUnknown || results[0].Cleanup.AttemptID != calls[0].TaskRef {
					t.Fatalf("late ready proof defeated live bound: starts=%d results=%#v err=%v", starts, results, err)
				}
			})
		}
	}
}

func TestCleanupObservationPropagation(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("legacy bare runner and full-process cleanup observation are Linux-only; native admitted-owner publication fault is covered separately")
	}
	if os.Geteuid() == 0 {
		t.Skip("root bypasses the owned blob-tree permission fault")
	}
	for _, owner := range []string{"stage", "review"} {
		t.Run(owner, func(t *testing.T) {
			root := t.TempDir()
			storage, _, err := store.OpenWriter(filepath.Join(root, "storage"))
			if err != nil {
				t.Fatal(err)
			}
			blob, err := storage.BlobPath(parallelFixtureRef(1))
			if err != nil {
				t.Fatal(err)
			}
			blobTree := filepath.Dir(filepath.Dir(blob))
			t.Cleanup(func() {
				if err := filepath.WalkDir(blobTree, func(path string, entry fs.DirEntry, err error) error {
					if err != nil {
						return err
					}
					info, err := entry.Info()
					if err != nil {
						return err
					}
					return os.Chmod(path, info.Mode().Perm()|0200)
				}); err != nil {
					t.Errorf("restore only owned temporary blob modes: %v", err)
				}
			})
			marker := filepath.Join(root, "chmod-finished")
			target := fixtureTargetV3(t, "post-runner-fault", "fixture-model-v1", "/bin/sh", nil, 5000)
			target.Client.SubmissionWiring["argv"] = []any{"{client_executable}", "-c", `/bin/chmod -R a-w -- "$1" && printf 'chmod_complete\n' > "$2"`, "owned-test-sh", blobTree, marker}
			target.ClientProfileSHA256, err = inference.ProfileDigest(target.Client)
			if err != nil {
				t.Fatal(err)
			}
			artifact, schemaName := catalog.GroupingArtifactType, "v4-grouping-response-v1.schema.json"
			if owner == "review" {
				artifact, schemaName = catalog.ReviewArtifactType, "review-response-v1.schema.json"
			}
			canonical, err := productschema.Read(schemaName)
			if err != nil {
				t.Fatal(err)
			}
			contract := historicalFaultContract(t, artifact, canonical, target)
			envelope := request.ExecutorRequestV5{SchemaVersion: 5, RequestSchema: request.ExecutorRequestSchemaV5, RoleID: "role", Target: target, ResponseContract: contract, RenderedRequest: []byte("local propagation control")}
			wire, err := json.Marshal(envelope)
			if err != nil {
				t.Fatal(err)
			}
			ref, err := storage.PutBlob(wire)
			if err != nil {
				t.Fatal(err)
			}
			var observed, returned inference.CleanupObservation
			ctx := inference.WithCleanupBoundary(context.Background(), inference.CleanupBoundary{Observe: func(o inference.CleanupObservation) { observed = o }})
			if owner == "stage" {
				result := executeStage(ctx, storage, stageCall{TaskRef: "cleanup-propagation", StageRef: owner, Role: "role", Target: target, ContractType: artifact, Contract: canonical}, envelope, wire, ref)
				err, returned = result.Err, result.Cleanup
				if !result.ClientStarted || result.RunOutcome == "" || result.Attempt.GenerationContractRef == nil || result.Attempt.ResponseContractRef == (store.ContentRef{}) || result.Attempt.ProcessObservationRef != nil || result.CleanupDone != nil {
					t.Fatalf("stage fault was not after runner/before process publication: %#v", result)
				}
			} else {
				result := executeAttempt(ctx, storage, canonical, preparedCall{Role: catalog.Role{RoleID: "role"}, Target: target, Envelope: envelope, Canonical: wire, RequestRef: ref, AttemptNumber: 1}, time.Now().UTC(), &sync.Map{})
				err, returned = result.Err, result.Cleanup
				if result.Attempt.GenerationContractRef == nil || result.Attempt.ResponseContractRef == (store.ContentRef{}) || result.Attempt.ProcessObservationRef != nil || result.CleanupDone != nil {
					t.Fatalf("Review fault was not after runner/before process publication: %#v", result)
				}
			}
			if !errors.Is(err, os.ErrPermission) || observed.AttemptID == "" || observed.ClientRef != target.Client.ClientRef || observed.State != inference.CleanupComplete || observed.Reason != "finite_client_owned_work_joined" || observed != returned {
				t.Fatalf("post-runner persistence error changed complete physical cleanup or its identity: observed=%#v returned=%#v err=%v", observed, returned, err)
			}
			if bytes, err := os.ReadFile(marker); err != nil || string(bytes) != "chmod_complete\n" {
				t.Fatalf("controlled external fault script did not finish its mutation: %q %v", bytes, err)
			}
		})
	}
}

func cleanupControlledExternalSpec(root string) inference.AttemptSpec {
	return inference.AttemptSpec{
		Profile:     inference.LaunchProfile{ClientRef: "controlled-local-exit", WiringKind: inference.WiringMCPStdio, ClientExecutablePath: "/bin/true", SubmissionWiring: map[string]any{"argv": []any{"/bin/true"}}, Limits: inference.Limits{TimeoutMS: 1000, TermGraceMS: 20, MaxStdoutBytes: 1024, MaxStderrBytes: 1024}},
		SchemaBytes: []byte(`{"type":"object"}`), ServerBinary: "/bin/true", AttemptRoot: root,
	}
}

func TestCleanupCapacityUnknownPreservesClosedPeer(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("legacy bare runner cannot create an uncertain start on Darwin; native scoped peers are covered by the admitted-owner scheduler")
	}
	for _, fault := range []string{"direct", "wrapped", "joined sole refusal", "joined independent error"} {
		t.Run(fault, func(t *testing.T) {
			input, calls := parallelInputs(3, 3)
			for i := range calls {
				calls[i].FollowerOffsetMS = 0
				calls[i].PrefixKey = fmt.Sprint(i)
			}
			plan, err := buildParallelCallPlan(input, calls)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			thirdJoined, secondEntered, unknownNotified, denialPublished := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
			roots := []string{t.TempDir(), t.TempDir(), t.TempDir()}
			var fixtures atomic.Int32
			independent := errors.New("controlled independent worker failure")
			peerPublished := false
			_, err = executeParallelBatches(ctx, *plan, plan.Batches, nil, func(child context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
				if call.CallPosition == 1 {
					<-thirdJoined
					<-secondEntered
					run, err := inference.RunAttemptV2(child, cleanupControlledExternalSpec(roots[0]))
					close(unknownNotified)
					return indexedParallelResult[int]{Call: call, Cleanup: run.Cleanup, Err: err}
				}
				if call.CallPosition == 2 {
					close(secondEntered)
					<-unknownNotified
				}
				run, err := inference.RunAttemptV2(child, inference.AttemptSpec{Profile: inference.LaunchProfile{ClientRef: "finite-fixture", WiringKind: inference.WiringInProcessFixture}, SchemaBytes: []byte(`{"type":"object"}`), AttemptRoot: roots[call.CallPosition-1], FixtureBuild: func() ([]byte, error) { fixtures.Add(1); return []byte(`{}`), nil }})
				if call.CallPosition == 2 {
					if fault == "wrapped" {
						err = fmt.Errorf("controlled refusal context: %w", err)
					} else if fault == "joined sole refusal" {
						err = errors.Join(err)
					} else if fault == "joined independent error" {
						err = errors.Join(err, independent)
					}
					return indexedParallelResult[int]{Call: call, Cleanup: run.Cleanup, Err: err}
				}
				if err != nil || !run.Cleanup.Established() {
					t.Errorf("first finite peer did not physically complete: %#v %v", run, err)
				}
				close(thirdJoined)
				<-denialPublished
				if cancelled := child.Err() != nil; cancelled != (fault == "joined independent error") {
					t.Errorf("capacity refusal cancelled completed peer or independent error did not cancel: mode=%s ctx=%v", fault, child.Err())
				}
				return indexedParallelResult[int]{Call: call, Value: 3, Cleanup: run.Cleanup, Err: err}
			}, func(result indexedParallelResult[int]) error {
				if result.Call.CallPosition == 2 {
					close(denialPublished)
				}
				if result.Call.CallPosition == 3 {
					peerPublished = result.Value == 3 && result.Err == nil
				}
				return nil
			})
			if err == nil || !errors.Is(err, errCleanupCapacityUnestablished) || fixtures.Load() != 1 || !peerPublished || errors.Is(err, independent) != (fault == "joined independent error") {
				t.Fatalf("unknown publication/error distinction lost: mode=%s fixtures=%d peer=%v err=%v", fault, fixtures.Load(), peerPublished, err)
			}
		})
	}
}

func TestCleanupCapacityLaunchRace(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("legacy direct runner needs a Linux possible-start stimulus that Darwin refuses before entry; native barriers are covered separately")
	}
	input, calls := parallelInputs(2, 2)
	for i := range calls {
		calls[i].FollowerOffsetMS = 0
		calls[i].PrefixKey = fmt.Sprintf("independent-%d", i)
	}
	plan, err := buildParallelCallPlan(input, calls)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	secondEntered, firstReturned, secondTried := make(chan struct{}), make(chan struct{}), make(chan struct{})
	rootA, rootB := t.TempDir(), t.TempDir()
	var fixtureStarts atomic.Int32
	closed, err := executeParallelBatches(ctx, *plan, plan.Batches, nil, func(child context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
		if call.CallPosition == 1 {
			select {
			case <-secondEntered:
			case <-ctx.Done():
				return indexedParallelResult[int]{Call: call, Err: ctx.Err()}
			}
			run, runErr := inference.RunAttemptV2(child, cleanupControlledExternalSpec(rootA))
			close(firstReturned) // Its runner observation has already been notified.
			select {
			case <-secondTried:
			case <-ctx.Done():
				// Still join the second worker; the scheduler owns the join.
			}
			return indexedParallelResult[int]{Call: call, Value: 1, Err: runErr, Cleanup: run.Cleanup, CleanupDone: run.CleanupDone}
		}
		close(secondEntered)
		select {
		case <-firstReturned:
		case <-ctx.Done():
			// Wait for the runner's notification, not merely cancellation.
			<-firstReturned
		}
		run, runErr := inference.RunAttemptV2(child, inference.AttemptSpec{
			Profile:     inference.LaunchProfile{ClientRef: "controlled-fixture", WiringKind: inference.WiringInProcessFixture},
			SchemaBytes: []byte(`{"type":"object"}`), AttemptRoot: rootB,
			FixtureBuild: func() ([]byte, error) { fixtureStarts.Add(1); return []byte(`{}`), nil },
		})
		close(secondTried)
		return indexedParallelResult[int]{Call: call, Value: 2, Err: runErr, Cleanup: run.Cleanup, CleanupDone: run.CleanupDone}
	}, func(indexedParallelResult[int]) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "cleanup-capacity-unestablished") || fixtureStarts.Load() != 0 {
		t.Fatalf("actual fixture start escaped observation before worker result delivery: starts=%d err=%v results=%#v", fixtureStarts.Load(), err, closed)
	}
}

// Actual native controller cuts, not saved-prefix simulations. The external
// test oracle keeps private pidfds; neither the dead nor reopened controller can
// use those descriptors or the test-only PID files as completion evidence.
