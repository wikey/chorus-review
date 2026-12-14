package run

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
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

// Bindings here are synthetic association fixtures. Executing the pre-entry
// returns proves no runner was entered, not native-client qualification.
type cancelOnErrCall struct {
	context.Context
	cancel context.CancelFunc
	at     int
	calls  int
}

func (c *cancelOnErrCall) Err() error {
	c.calls++
	if c.calls >= c.at {
		c.cancel()
	}
	return c.Context.Err()
}

func assertInvocationNotEntered(t *testing.T, f attemptResultCheckpointTest) {
	t.Helper()
	_, notEntered, ok := readAttemptCompletionResult(f.reader, f.binding)
	if !ok || !notEntered {
		t.Fatal("exact pre-entry return lost its ordinary result")
	}
	if _, ok := readAttemptResultCheckpoint(f.reader, f.binding); ok {
		t.Fatal("no-entry result masqueraded as nonce/process evidence")
	}
	p := &runLogProducer{restoredCleanup: f.pending}
	p.observeAttemptResultCheckpoints(context.Background(), f.reader)
	if p.restoredCleanupError(nil) != nil || len(p.restoredPhysicalCoverage) != 1 || !p.restoredPhysicalCoverage[f.binding.Sequence] {
		t.Fatal("fresh writer lost exact no-entry association")
	}
	if _, err := os.Stat(filepath.Join(f.work, "retained")); err != nil {
		t.Fatal("no-entry result touched an unrelated nonce directory", err)
	}
	entries, err := os.ReadDir(f.reader.AttemptRoot())
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "attempt-") && entry.Name() != "attempt-"+strings.Repeat("a", 32) {
			t.Fatal("pre-entry return prepared a substitute runner nonce", entry.Name())
		}
	}
}

func TestInvocationNotEnteredSourceReturns(t *testing.T) {
	for _, family := range []string{"review", "stage"} {
		for _, at := range []int{1, 2} {
			t.Run(family+string(rune('0'+at)), func(t *testing.T) {
				id := "attempt-one"
				if family == "review" {
					id = "attempt-one-0001"
				}
				f := newAttemptResultCheckpointTest(t, id)
				ctx, cancel := context.WithCancel(f.ctx)
				defer cancel()
				controlled := &cancelOnErrCall{Context: ctx, cancel: cancel, at: at}
				var envelope request.ExecutorRequestV8
				if err := json.Unmarshal(f.canonical, &envelope); err != nil {
					t.Fatal(err)
				}
				if family == "review" {
					call := preparedCall{Role: catalog.Role{RoleID: "one"}, AttemptNumber: 1, Target: f.target, Envelope: envelope, Canonical: f.canonical, RequestRef: f.binding.Request, AssignmentRef: f.binding.Assignment, WaveRef: f.binding.Wave}
					result := executeAttempt(controlled, f.reader, []byte("{}"), call, time.Now(), &sync.Map{})
					if !errors.Is(result.Err, errReviewCallNotLaunched) || !onlyErrorCause(result.Err, errReviewCallNotLaunched) || len(result.Components) != 0 {
						t.Fatal("Review pre-entry semantics changed", result.Err)
					}
				} else {
					call := stageCall{TaskRef: "one", StageRef: "review", Target: f.target, Contract: []byte("{}"), AssignmentRef: f.binding.Assignment, WaveRef: f.binding.Wave}
					result := executeStage(controlled, f.reader, call, envelope, f.canonical, f.binding.Request)
					if !result.Skipped || result.Err != nil || result.ClientStarted || len(result.Parts) != 0 {
						t.Fatal("stage pre-entry semantics changed", result.Err)
					}
				}
				if controlled.calls != at || !errors.Is(ctx.Err(), context.Canceled) {
					t.Fatal("controlled cancellation missed the named source return", controlled.calls)
				}
				assertInvocationNotEntered(t, f)
			})
		}
	}
}

func invocationNotEnteredPlan(t *testing.T, f attemptResultCheckpointTest) *ParallelCallPlanV1 {
	t.Helper()
	plan, err := buildParallelCallPlan(parallelPlanInput{StageRef: "review", CallFamilyRef: "no-entry", Mode: "profile_policy", ConfiguredMaxParallelCalls: 1, AssignmentWaveRef: f.binding.Wave}, []parallelCallInput{{TaskRef: "one", AssignmentRef: f.binding.Assignment, PrefixKey: "one"}})
	if err != nil || plan == nil {
		t.Fatal("no-entry plan", err)
	}
	return plan
}

func TestInvocationNotEnteredSchedulerBoundary(t *testing.T) {
	t.Run("before callback", func(t *testing.T) {
		f := newAttemptResultCheckpointTest(t)
		plan := invocationNotEnteredPlan(t, f)
		ctx, cancel := context.WithCancel(f.ctx)
		defer cancel()
		called := false
		rows, err := executeParallelBatches(ctx, *plan, plan.Batches, func(ParallelCallBatchV1) error { cancel(); return nil }, func(context.Context, ParallelPlannedCallV1) indexedParallelResult[int] {
			called = true
			return indexedParallelResult[int]{}
		}, func(indexedParallelResult[int]) error { return nil })
		if err != nil || called || len(rows) != 1 || !rows[0].Skipped {
			t.Fatal("scheduler invoked a canceled callback", called, err)
		}
		assertInvocationNotEntered(t, f)
	})
	t.Run("entered callback returns skipped with live work", func(t *testing.T) {
		f := newAttemptResultCheckpointTest(t)
		plan := invocationNotEnteredPlan(t, f)
		called := false
		_, err := executeParallelBatches(f.ctx, *plan, plan.Batches, nil, func(_ context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
			called = true
			child := exec.Command("/bin/cat")
			child.Stdout, child.Stderr = io.Discard, io.Discard
			input, err := child.StdinPipe()
			if err != nil {
				return indexedParallelResult[int]{Call: call, Err: err, Cleanup: inference.NoLaunchCleanup(call.TaskRef)}
			}
			if err := child.Start(); err != nil {
				_ = input.Close()
				return indexedParallelResult[int]{Call: call, Err: err, Cleanup: inference.NoLaunchCleanup(call.TaskRef)}
			}
			t.Cleanup(func() {
				_ = input.Close()
				if err := child.Wait(); err != nil {
					t.Error("join exactly owned live callback child", err)
				}
			})
			return indexedParallelResult[int]{Call: call, Skipped: true, Cleanup: inference.CleanupObservation{AttemptID: call.TaskRef, Reason: "actual_callback_child_still_live"}}
		}, func(indexedParallelResult[int]) error { return nil })
		if !called || !errors.Is(err, errCleanupCapacityUnestablished) {
			t.Fatal("callback's Skipped flag replaced physical proof", err)
		}
		if _, _, ok := readAttemptCompletionResult(f.reader, f.binding); ok {
			t.Fatal("entered callback acquired no-entry evidence")
		}
	})
}

func TestInvocationNotEnteredBindingAndStorage(t *testing.T) {
	for _, fault := range []string{"historical", "request", "target", "base", "projection", "closed", "ambiguous"} {
		t.Run(fault, func(t *testing.T) {
			f := newAttemptResultCheckpointTest(t)
			base, ref, target := f.binding.Attempt, f.binding.Request, f.binding.Target
			switch fault {
			case "historical":
				f.producer.resultBindings = nil
			case "request":
				ref = f.binding.Assignment
			case "target":
				target = "foreign"
			case "base":
				base = "foreign"
			case "projection":
				a := f.producer.state.Attempts[base]
				a.Wave = ref
				f.producer.state.Attempts[base] = a
			case "closed":
				a := f.producer.state.Attempts[base]
				a.Status = "closed"
				f.producer.state.Attempts[base] = a
			case "ambiguous":
				b := f.binding
				b.Attempt += ":dispatch-000002"
				b.Sequence++
				f.producer.resultBindings[b.Attempt] = b
				f.producer.state.Attempts[b.Attempt] = f.producer.state.Attempts[base]
			}
			if err := publishInvocationNotEntered(f.ctx, base, ref, target); err == nil {
				t.Fatal("missing/foreign/ambiguous current dispatch silently published")
			}
			if _, _, ok := readAttemptCompletionResult(f.reader, f.binding); ok {
				t.Fatal("invalid association produced terminal evidence")
			}
		})
	}
	for _, field := range []string{"assignment", "wave", "ambiguous"} {
		t.Run("planned "+field, func(t *testing.T) {
			f := newAttemptResultCheckpointTest(t)
			call, wave := ParallelPlannedCallV1{AssignmentRef: f.binding.Assignment}, f.binding.Wave
			if field == "assignment" {
				call.AssignmentRef = f.binding.Request
			} else if field == "wave" {
				wave = f.binding.Request
			} else {
				b := f.binding
				b.Attempt += ":dispatch-000002"
				b.Sequence++
				f.producer.resultBindings[b.Attempt] = b
				f.producer.state.Attempts[b.Attempt] = f.producer.state.Attempts[f.binding.Attempt]
			}
			if err := publishPlannedInvocationNotEntered(f.ctx, call, wave); err == nil {
				t.Fatal("foreign/ambiguous planned dispatch acquired evidence")
			}
		})
	}
	t.Run("exclusive ordinary forms", func(t *testing.T) {
		f := newAttemptResultCheckpointTest(t)
		if err := publishInvocationNotEntered(f.ctx, f.binding.Attempt, f.binding.Request, f.binding.Target); err != nil {
			t.Fatal(err)
		}
		if err := writeAttemptResultCheckpoint(f.reader, f.checkpoint); !errors.Is(err, os.ErrExist) {
			t.Fatal("nonce/process result replaced an earlier no-entry result", err)
		}
		assertInvocationNotEntered(t, f)
	})
	t.Run("independent publication failure", func(t *testing.T) {
		f := newAttemptResultCheckpointTest(t, "attempt-one-0001")
		if err := os.WriteFile(filepath.Join(f.reader.AttemptRoot(), "completed-results"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(f.ctx)
		cancel()
		result := executeAttempt(ctx, f.reader, nil, preparedCall{Role: catalog.Role{RoleID: "one"}, AttemptNumber: 1, Target: f.target, RequestRef: f.binding.Request}, time.Now(), &sync.Map{})
		if !errors.Is(result.Err, errReviewCallNotLaunched) || onlyErrorCause(result.Err, errReviewCallNotLaunched) {
			t.Fatal("publication failure disappeared behind cancellation", result.Err)
		}
		plan := invocationNotEnteredPlan(t, f)
		parent, stop := context.WithCancel(f.ctx)
		defer stop()
		_, err := executeParallelBatches(parent, *plan, plan.Batches, func(ParallelCallBatchV1) error { stop(); return nil }, func(context.Context, ParallelPlannedCallV1) indexedParallelResult[int] {
			t.Error("failed no-entry publication invoked callback")
			return indexedParallelResult[int]{}
		}, func(indexedParallelResult[int]) error { return nil })
		if err == nil {
			t.Fatal("generic canceled result swallowed publication failure")
		}
	})
}

func TestInvocationNotEnteredRejectsInvalid(t *testing.T) {
	for _, field := range []string{"digest", "sequence", "attempt", "step", "target", "request", "assignment", "wave", "schema", "mixed", "torn", "duplicate", "unknown", "trailing", "oversize", "symlink"} {
		t.Run(field, func(t *testing.T) {
			f := newAttemptResultCheckpointTest(t)
			value := invocationNotEnteredResult{invocationNotEnteredResultSchema, f.binding}
			switch field {
			case "digest":
				value.Dispatch.StartSHA256 = strings.Repeat("b", 64)
			case "sequence":
				value.Dispatch.Sequence++
			case "attempt":
				value.Dispatch.Attempt = "foreign"
			case "step":
				value.Dispatch.Step = "foreign"
			case "target":
				value.Dispatch.Target = "foreign"
			case "request":
				value.Dispatch.Request = value.Dispatch.Assignment
			case "assignment":
				value.Dispatch.Assignment = value.Dispatch.Request
			case "wave":
				value.Dispatch.Wave = value.Dispatch.Request
			case "schema":
				value.Schema = "foreign"
			}
			raw, _ := json.Marshal(value)
			raw = append(raw, '\n')
			switch field {
			case "mixed":
				raw = append([]byte(`{"attempt_nonce":"",`), raw[1:]...)
			case "torn":
				raw = raw[:len(raw)/2]
			case "duplicate":
				raw = append([]byte(`{"result_schema":"foreign",`), raw[1:]...)
			case "unknown":
				raw = append([]byte(`{"foreign":true,`), raw[1:]...)
			case "trailing":
				raw = append(raw, []byte("{}")...)
			case "oversize":
				raw = []byte(strings.Repeat(" ", store.MaxRunLogEntryBytes+1))
			}
			path, _ := attemptResultCheckpointPath(f.reader, f.binding)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if field == "symlink" {
				other := filepath.Join(t.TempDir(), "result")
				if err := os.WriteFile(other, raw, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(other, path); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			p := &runLogProducer{restoredCleanup: f.pending}
			p.observeAttemptResultCheckpoints(context.Background(), f.reader)
			if p.restoredCleanupError(nil) == nil || len(p.restoredPhysicalCoverage) != 0 {
				t.Fatal("invalid no-entry result released occupancy")
			}
		})
	}
}

func TestInvocationNotEnteredReceiverBound(t *testing.T) {
	for _, expired := range []bool{false, true} {
		f := newAttemptResultCheckpointTest(t)
		if err := publishInvocationNotEntered(f.ctx, f.binding.Attempt, f.binding.Request, f.binding.Target); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		if expired {
			cancel()
			ctx, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		} else {
			cancel()
		}
		p := &runLogProducer{restoredCleanup: f.pending}
		p.observeAttemptResultCheckpoints(ctx, f.reader)
		cancel()
		if p.restoredCleanupError(nil) == nil || len(p.restoredPhysicalCoverage) != 0 {
			t.Fatal("cancelled/expired receiver acquired new no-entry coverage")
		}
	}
}
