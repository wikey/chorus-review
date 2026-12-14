package run

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

func reviewSchedulerPlan(t *testing.T, count, limit int, family string) ParallelCallPlanV1 {
	t.Helper()
	input, calls := parallelInputs(count, limit)
	input.StageRef, input.CallFamilyRef, input.Mode = "review", family, "profile_policy"
	for i := range calls {
		calls[i].TaskRef = fmt.Sprintf("%s-%d", family, i+1)
		calls[i].PrefixKey = calls[i].TaskRef
		calls[i].FollowerOffsetMS = 0
		calls[i].AssignmentRef = framingRecoveryRecordRef([]byte(calls[i].TaskRef))
	}
	input.AssignmentWaveRef = framingRecoveryRecordRef([]byte(family + "-wave"))
	plan, err := buildParallelCallPlan(input, calls)
	if err != nil {
		t.Fatal(err)
	}
	return *plan
}

func reviewSchedulerContinuation(t *testing.T, parent, root store.ContentRef, family string, limit int) parallelCapturedContinuation {
	t.Helper()
	plan := reviewSchedulerPlan(t, 1, limit, family)
	plan.Mode = "automatic_fallback"
	wire, err := prepareWaveJSON(plan)
	if err != nil {
		t.Fatal(err)
	}
	return parallelCapturedContinuation{ParentAssignment: parent, RootAssignment: root, PlanRef: wire.Ref, Plan: plan}
}

// These are finite callback controls of the scheduler, not client qualification.
func TestReviewSchedulerClosedMemberContinuationKeepsOriginalBatch(t *testing.T) {
	plan := reviewSchedulerPlan(t, 3, 2, "original")
	first, peer, later := plan.Batches[0].Calls[0], plan.Batches[0].Calls[1], plan.Batches[1].Calls[0]
	next := reviewSchedulerContinuation(t, first.AssignmentRef, first.AssignmentRef, "fallback-one", 2)
	last := reviewSchedulerContinuation(t, next.Plan.Batches[0].Calls[0].AssignmentRef, first.AssignmentRef, "fallback-two", 2)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan string, 8)
	permits := map[string]chan struct{}{}
	for _, call := range []ParallelPlannedCallV1{first, peer, later, next.Plan.Batches[0].Calls[0], last.Plan.Batches[0].Calls[0]} {
		permits[call.TaskRef] = make(chan struct{})
	}
	var mu sync.Mutex
	published := map[store.ContentRef]bool{}
	type outcome struct {
		results []indexedParallelResult[string]
		err     error
	}
	done := make(chan outcome, 1)
	go func() {
		results, err := executeParallelBatches(ctx, plan, plan.Batches, nil, func(ctx context.Context, call ParallelPlannedCallV1) indexedParallelResult[string] {
			started <- call.TaskRef
			select {
			case <-permits[call.TaskRef]:
			case <-ctx.Done():
			}
			return indexedParallelResult[string]{Call: call, Launched: true, Value: call.TaskRef, Cleanup: finiteTestCallbackCleanup(call)}
		}, func(r indexedParallelResult[string]) error {
			mu.Lock()
			defer mu.Unlock()
			published[r.Call.AssignmentRef] = true
			return nil
		}, parallelContinuationEffects[string]{Closed: func(member parallelClosedMember[string]) (*parallelCapturedContinuation, error) {
			mu.Lock()
			defer mu.Unlock()
			if !published[member.Result.Call.AssignmentRef] || !member.Result.Cleanup.Established() {
				return nil, errors.New("continuation preceded publication or physical closure")
			}
			switch member.Result.Call.AssignmentRef {
			case first.AssignmentRef:
				return &next, nil
			case next.Plan.Batches[0].Calls[0].AssignmentRef:
				if member.Plan.CallFamilyRef != next.Plan.CallFamilyRef || member.RootAssignment != first.AssignmentRef {
					return nil, errors.New("descendant lost captured plan or original slot")
				}
				return &last, nil
			}
			return nil, nil
		}})
		done <- outcome{results, err}
	}()
	consumed := false
	t.Cleanup(func() {
		cancel()
		if !consumed {
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Error("scheduler did not drain")
			}
		}
	})
	receive := func() string {
		t.Helper()
		select {
		case value := <-started:
			return value
		case <-time.After(time.Second):
			t.Fatal("scheduler failed to start expected member")
		}
		return ""
	}
	a, b := receive(), receive()
	if !(a == first.TaskRef && b == peer.TaskRef || b == first.TaskRef && a == peer.TaskRef) {
		t.Fatalf("wrong original batch %s/%s", a, b)
	}
	close(permits[first.TaskRef])
	if got := receive(); got != next.Plan.Batches[0].Calls[0].TaskRef {
		t.Fatalf("fallback did not use released slot before held peer: %s", got)
	}
	close(permits[peer.TaskRef])
	select {
	case got := <-started:
		t.Fatalf("next batch escaped held fallback: %s", got)
	case <-time.After(20 * time.Millisecond):
	}
	close(permits[next.Plan.Batches[0].Calls[0].TaskRef])
	if got := receive(); got != last.Plan.Batches[0].Calls[0].TaskRef {
		t.Fatalf("second position-one plan lost: %s", got)
	}
	select {
	case got := <-started:
		t.Fatalf("next batch escaped second fallback: %s", got)
	case <-time.After(20 * time.Millisecond):
	}
	close(permits[last.Plan.Batches[0].Calls[0].TaskRef])
	if got := receive(); got != later.TaskRef {
		t.Fatalf("later original slot lost: %s", got)
	}
	close(permits[later.TaskRef])
	select {
	case out := <-done:
		consumed = true
		if out.err != nil || len(out.results) != 5 {
			t.Fatalf("continuation outcome=%+v %v", out.results, out.err)
		}
		seen := map[store.ContentRef]bool{}
		for _, result := range out.results {
			if seen[result.Call.AssignmentRef] {
				t.Fatal("duplicate assignment result")
			}
			seen[result.Call.AssignmentRef] = true
		}
		if len(seen) != 5 || out.results[3].Call.CallPosition != 1 || out.results[4].Call.CallPosition != 1 {
			t.Fatal("plan-qualified slots collapsed position-one descendants")
		}
	case <-time.After(time.Second):
		t.Fatal("scheduler did not finish")
	}
}

func TestReviewSchedulerContinuationWaitsForMatchingCleanup(t *testing.T) {
	plan := reviewSchedulerPlan(t, 2, 2, "active")
	first, peer := plan.Batches[0].Calls[0], plan.Batches[0].Calls[1]
	next := reviewSchedulerContinuation(t, first.AssignmentRef, first.AssignmentRef, "after-cleanup", 2)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan string, 3)
	published := make(chan string, 3)
	release := make(chan struct{})
	proofs := make(chan inference.CleanupObservation, 1)
	terminal := finiteTestCallbackCleanup(first)
	terminal.ClientRef = "finite-callback-client"
	done := make(chan error, 1)
	go func() {
		_, err := executeParallelBatches(ctx, plan, plan.Batches, nil, func(ctx context.Context, call ParallelPlannedCallV1) indexedParallelResult[string] {
			started <- call.TaskRef
			if call == first {
				proof := terminal
				proof.State, proof.Reason, proof.Deadline = inference.CleanupActive, "finite_callback_cleanup", time.Now().Add(2*time.Second)
				return indexedParallelResult[string]{Call: call, Launched: true, Cleanup: proof, CleanupDone: proofs}
			}
			select {
			case <-release:
			case <-ctx.Done():
			}
			return indexedParallelResult[string]{Call: call, Launched: true, Cleanup: finiteTestCallbackCleanup(call)}
		}, func(result indexedParallelResult[string]) error { published <- result.Call.TaskRef; return nil }, parallelContinuationEffects[string]{Closed: func(member parallelClosedMember[string]) (*parallelCapturedContinuation, error) {
			if member.Result.Call == first {
				return &next, nil
			}
			return nil, nil
		}})
		done <- err
	}()
	consumed := false
	t.Cleanup(func() {
		cancel()
		if !consumed {
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Error("active scheduler did not drain")
			}
		}
	})
	receive := func(ch <-chan string) string {
		t.Helper()
		select {
		case v := <-ch:
			return v
		case <-time.After(time.Second):
			t.Fatal("active scheduler progress deadline")
		}
		return ""
	}
	a, b := receive(started), receive(started)
	if !(a == first.TaskRef && b == peer.TaskRef || b == first.TaskRef && a == peer.TaskRef) {
		t.Fatal("wrong active cohort")
	}
	if got := receive(published); got != first.TaskRef {
		t.Fatalf("active attempt did not publish before physical release: %s", got)
	}
	select {
	case got := <-started:
		t.Fatalf("Active released a fallback: %s", got)
	case <-time.After(20 * time.Millisecond):
	}
	proofs <- terminal
	close(proofs)
	if got := receive(started); got != next.Plan.Batches[0].Calls[0].TaskRef {
		t.Fatalf("matching terminal cleanup failed to release only fallback: %s", got)
	}
	close(release)
	select {
	case err := <-done:
		consumed = true
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("active cleanup session did not finish")
	}
}

func TestReviewSchedulerUnknownDeniesContinuationAndLaterBatch(t *testing.T) {
	for _, limit := range []int{0, 2, 4} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			count := limit + 1
			if limit == 0 {
				count = 2
			}
			plan := reviewSchedulerPlan(t, count, limit, fmt.Sprintf("unknown-%d", limit))
			first := plan.Batches[0].Calls[0]
			unknownPublished := make(chan struct{})
			started := make(chan struct{}, count)
			var callbacks int
			published := 0
			_, err := executeParallelBatches(context.Background(), plan, plan.Batches, nil, func(ctx context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
				started <- struct{}{}
				proof := finiteTestCallbackCleanup(call)
				if call == first {
					for len(started) < len(plan.Batches[0].Calls) {
						select {
						case <-ctx.Done():
							return indexedParallelResult[int]{Call: call, Err: ctx.Err(), Cleanup: proof}
						default:
							time.Sleep(time.Millisecond)
						}
					}
					proof.State, proof.Reason = inference.CleanupUnknown, "finite_callback_unknown"
				} else {
					select {
					case <-unknownPublished:
					case <-ctx.Done():
					}
				}
				return indexedParallelResult[int]{Call: call, Launched: true, Cleanup: proof}
			}, func(result indexedParallelResult[int]) error {
				published++
				if result.Call == first {
					close(unknownPublished)
				}
				return nil
			}, parallelContinuationEffects[int]{Closed: func(member parallelClosedMember[int]) (*parallelCapturedContinuation, error) {
				callbacks++
				return nil, nil
			}})
			if !errors.Is(err, errCleanupCapacityUnestablished) || callbacks != 0 || published != len(plan.Batches[0].Calls) || len(started) != len(plan.Batches[0].Calls) {
				t.Fatalf("Unknown cap%d err=%v callbacks=%d published=%d starts=%d", limit, err, callbacks, published, len(started))
			}
		})
	}
}

func TestReviewSchedulerContinuationFaultDrainsWritablePeers(t *testing.T) {
	for _, publication := range []bool{false, true} {
		t.Run(fmt.Sprintf("publication=%t", publication), func(t *testing.T) {
			plan := reviewSchedulerPlan(t, 3, 2, "fault")
			first := plan.Batches[0].Calls[0]
			started := make(chan struct{}, 3)
			peerClosed := make(chan struct{})
			published := 0
			_, err := executeParallelBatches(context.Background(), plan, plan.Batches, nil, func(ctx context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
				started <- struct{}{}
				if call == first {
					for len(started) < 2 {
						time.Sleep(time.Millisecond)
					}
				} else {
					<-ctx.Done()
					close(peerClosed)
				}
				return indexedParallelResult[int]{Call: call, Launched: true, Cleanup: finiteTestCallbackCleanup(call)}
			}, func(result indexedParallelResult[int]) error { published++; return nil }, parallelContinuationEffects[int]{Closed: func(member parallelClosedMember[int]) (*parallelCapturedContinuation, error) {
				if member.Result.Call != first {
					return nil, nil
				}
				err := errors.New("injected continuation failure")
				if publication {
					return nil, parallelContinuationPublicationError{err}
				}
				return nil, err
			}})
			want := 2
			if publication {
				want = 1
			}
			select {
			case <-peerClosed:
			default:
				t.Fatal("continuation failure returned before peer joined")
			}
			if err == nil || published != want || len(started) != 2 {
				t.Fatalf("fault err=%v published=%d want=%d starts=%d", err, published, want, len(started))
			}
		})
	}
}

func TestReviewSchedulerCapturedSuccessorRetainsOriginalSlot(t *testing.T) {
	plan := reviewSchedulerPlan(t, 3, 2, "captured")
	first, peer := plan.Batches[0].Calls[0], plan.Batches[0].Calls[1]
	next := reviewSchedulerContinuation(t, first.AssignmentRef, first.AssignmentRef, "already-captured", 2)
	started := []store.ContentRef{}
	var mu sync.Mutex
	closedRoots := []store.ContentRef{}
	results, err := executeParallelBatches(context.Background(), plan, plan.Batches, nil, func(ctx context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
		mu.Lock()
		started = append(started, call.AssignmentRef)
		mu.Unlock()
		return indexedParallelResult[int]{Call: call, Launched: true, Cleanup: finiteTestCallbackCleanup(call)}
	}, func(result indexedParallelResult[int]) error { return nil }, parallelContinuationEffects[int]{Captured: []parallelCapturedContinuation{next}, Closed: func(member parallelClosedMember[int]) (*parallelCapturedContinuation, error) {
		if member.PlanRef == next.PlanRef {
			if member.Result.Call != next.Plan.Batches[0].Calls[0] {
				return nil, errors.New("captured call was rebuilt in original plan")
			}
			closedRoots = append(closedRoots, member.RootAssignment)
		}
		return nil, nil
	}})
	if err != nil || len(results) != 3 || len(closedRoots) != 1 || closedRoots[0] != first.AssignmentRef {
		t.Fatalf("captured outcome=%+v roots=%v err=%v", results, closedRoots, err)
	}
	foundPeer, foundNext := false, false
	for _, ref := range started {
		if ref == first.AssignmentRef {
			t.Fatal("captured descendant relaunched original")
		}
		foundPeer = foundPeer || ref == peer.AssignmentRef
		foundNext = foundNext || ref == next.Plan.Batches[0].Calls[0].AssignmentRef
	}
	if !foundPeer || !foundNext {
		t.Fatal("captured original cohort or successor lost")
	}
}

func TestReviewSchedulerContinuationBeforeFaultDrainsByPublication(t *testing.T) {
	for _, captured := range []bool{false, true} {
		for _, publication := range []bool{false, true} {
			t.Run(fmt.Sprintf("captured=%t/publication=%t", captured, publication), func(t *testing.T) {
				plan := reviewSchedulerPlan(t, 3, 2, "before-fault")
				first := plan.Batches[0].Calls[0]
				next := reviewSchedulerContinuation(t, first.AssignmentRef, first.AssignmentRef, "before-descendant", 2)
				started := make(chan struct{}, 3)
				peerClosed := make(chan struct{})
				published := 0
				wantStarted := 2
				if captured {
					wantStarted = 1
				}
				effects := parallelContinuationEffects[int]{Before: func(_ ParallelCallPlanV1, _ ParallelCallBatchV1) error {
					for len(started) < wantStarted {
						time.Sleep(time.Millisecond)
					}
					err := errors.New("injected continuation Before failure")
					if publication {
						return parallelContinuationPublicationError{err}
					}
					return err
				}, Closed: func(member parallelClosedMember[int]) (*parallelCapturedContinuation, error) {
					if !captured && member.Result.Call == first {
						return &next, nil
					}
					return nil, nil
				}}
				if captured {
					effects.Captured = []parallelCapturedContinuation{next}
				}
				_, err := executeParallelBatches(context.Background(), plan, plan.Batches, nil, func(ctx context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
					started <- struct{}{}
					if call == first {
						for len(started) < wantStarted {
							time.Sleep(time.Millisecond)
						}
					} else {
						<-ctx.Done()
						close(peerClosed)
					}
					return indexedParallelResult[int]{Call: call, Launched: true, Cleanup: finiteTestCallbackCleanup(call)}
				}, func(indexedParallelResult[int]) error { published++; return nil }, effects)
				wantPublished := wantStarted
				if publication {
					wantPublished--
				}
				select {
				case <-peerClosed:
				default:
					t.Fatal("Before failure returned before physically closed peer joined")
				}
				if err == nil || published != wantPublished || len(started) != wantStarted {
					t.Fatalf("Before error=%v published=%d want=%d starts=%d want=%d", err, published, wantPublished, len(started), wantStarted)
				}
			})
		}
	}
}

func TestReviewSchedulerRejectsForeignContinuationCoordinates(t *testing.T) {
	for _, kind := range []string{"parent", "root", "capacity", "position", "duplicate_assignment"} {
		t.Run(kind, func(t *testing.T) {
			plan := reviewSchedulerPlan(t, 1, 1, "parent")
			first := plan.Batches[0].Calls[0]
			next := reviewSchedulerContinuation(t, first.AssignmentRef, first.AssignmentRef, "foreign", 1)
			switch kind {
			case "parent":
				next.ParentAssignment = framingRecoveryRecordRef([]byte("foreign-parent"))
			case "root":
				next.RootAssignment = framingRecoveryRecordRef([]byte("foreign-root"))
			case "capacity":
				next.Plan.ConfiguredMaxParallelCalls = 0
			case "position":
				next.Plan.Batches[0].Calls[0].CallPosition = 2
			case "duplicate_assignment":
				next.Plan.Batches[0].Calls[0].AssignmentRef = first.AssignmentRef
				next.ParentAssignment = framingRecoveryRecordRef([]byte("prior-parent"))
			}
			starts := 0
			_, err := executeParallelBatches(context.Background(), plan, plan.Batches, nil, func(ctx context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
				starts++
				return indexedParallelResult[int]{Call: call, Launched: true, Cleanup: finiteTestCallbackCleanup(call)}
			}, func(result indexedParallelResult[int]) error { return nil }, parallelContinuationEffects[int]{Closed: func(member parallelClosedMember[int]) (*parallelCapturedContinuation, error) { return &next, nil }})
			if err == nil || starts != 1 {
				t.Fatalf("foreign %s allowed continuation: err=%v starts=%d", kind, err, starts)
			}
		})
	}
}
