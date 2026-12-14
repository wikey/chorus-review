package run

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

// A key identifies one captured call, not a roster position reused by fallback.
// This gate owns only live physical observations; it grants no work authority.
type cleanupCapacityCall struct {
	key, taskRef, waveRef string
}

type cleanupCapacitySlot struct {
	call               cleanupCapacityCall
	observation        inference.CleanupObservation
	observed, occupied bool
	everStarted        bool
}

type cleanupCapacityGate struct {
	ctx          context.Context
	launchCtx    context.Context
	stopLaunches context.CancelFunc
	mu           sync.Mutex
	limit        int
	occupied     int
	slots        map[string]*cleanupCapacitySlot
	failure      error
}

func newCleanupCapacityGate(ctx context.Context, limit int) *cleanupCapacityGate {
	launchCtx, stop := context.WithCancel(ctx)
	gate := &cleanupCapacityGate{ctx: ctx, launchCtx: launchCtx, stopLaunches: stop, limit: limit, slots: map[string]*cleanupCapacitySlot{}, failure: restoredCleanupContextError(ctx)}
	if gate.failure != nil {
		stop()
	}
	return gate
}

func (g *cleanupCapacityGate) slot(call cleanupCapacityCall) *cleanupCapacitySlot {
	slot := g.slots[call.key]
	if slot == nil {
		slot = &cleanupCapacitySlot{call: call}
		g.slots[call.key] = slot
	}
	return slot
}

// Caller holds mu. Cancellation stops launch waits, not peer publication.
func (g *cleanupCapacityGate) fail(call cleanupCapacityCall, o inference.CleanupObservation, reason string) {
	if g.failure == nil {
		g.failure = fmt.Errorf("%w: task=%q wave=%q attempt=%q client=%q reason=%q", errCleanupCapacityUnestablished, call.taskRef, call.waveRef, o.AttemptID, o.ClientRef, reason)
		g.stopLaunches()
	}
}

func (g *cleanupCapacityGate) err() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.failure
}

func (g *cleanupCapacityGate) observe(call cleanupCapacityCall, o inference.CleanupObservation) inference.CleanupObservation {
	g.mu.Lock()
	defer g.mu.Unlock()
	slot := g.slot(call)
	o = o.ForAttempt(call.taskRef)
	prior, seen := slot.observation, slot.observed
	if seen && (prior.AttemptID != o.AttemptID || prior.ClientRef != o.ClientRef) {
		reason := "cleanup_attempt_identity_changed"
		if prior.AttemptID == o.AttemptID {
			reason = "cleanup_client_identity_changed"
		}
		g.fail(call, o, reason)
		prior.State, prior.Reason = inference.CleanupUnknown, reason
		slot.observation = prior
		return prior
	}
	if seen && prior.State == inference.CleanupUnknown {
		return prior
	}
	if seen && prior.State == inference.CleanupActive && o.Established() && (g.ctx.Err() != nil || !prior.Deadline.After(time.Now())) {
		o = prior
		o.State, o.Reason = inference.CleanupUnknown, "cleanup_wait_deadline"
		if errors.Is(g.ctx.Err(), context.Canceled) {
			o.Reason = "cleanup_wait_cancelled"
		}
		g.fail(call, o, o.Reason)
		slot.observation = o
		return o
	}
	if o.Established() {
		if slot.occupied {
			g.occupied--
			slot.occupied = false
		}
	} else if o.State == inference.CleanupActive && !o.Deadline.IsZero() && !o.Deadline.After(time.Now()) {
		o.State, o.Reason = inference.CleanupUnknown, "cleanup_wait_deadline"
		g.fail(call, o, o.Reason)
	} else if o.State != inference.CleanupActive || o.Reason == "" || len(o.Reason) > 160 || o.Deadline.IsZero() || o.ClientRef == "" {
		reason := o.Reason
		if o.State != inference.CleanupUnknown || reason == "" || len(reason) > 160 {
			reason = "cleanup_observation_missing_or_invalid"
		}
		o.State, o.Reason = inference.CleanupUnknown, reason
		g.fail(call, o, reason)
	}
	slot.observation, slot.observed = o, true
	return o
}

// settleScoped separates bounded supervision occupancy from admissible
// advancement. It does not turn any native observation into full cleanup.
func (g *cleanupCapacityGate) settleScoped(call cleanupCapacityCall, assignment store.ContentRef, live *nativeDispatchPreparation, proof inference.CleanupObservation, publish func() error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	// Do not admit another release between the controller observing a
	// missing/mismatched scope and stopping the affected unstarted work.
	if publish != nil {
		if err := publish(); err != nil {
			g.fail(call, proof, "native_scoped_publication_failed")
			return err
		}
	}
	slot := g.slot(call)
	settled := live != nil && live.binding.Valid() && live.supervisionJoined && live.binding.AssignmentRef == assignment.BlobRef && live.binding.AssignmentLength == assignment.ByteLength && slot.everStarted && slot.occupied && !slot.observed && live.binding.AttemptNonce == proof.AttemptID && live.client == proof.ClientRef
	if settled {
		slot.occupied = false
		g.occupied--
	}
	if !settled || !live.ordinaryCovered {
		g.fail(call, proof, "native_scoped_advancement_unestablished")
	}
	return nil
}

func (g *cleanupCapacityGate) boundary(call cleanupCapacityCall) inference.CleanupBoundary {
	return inference.CleanupBoundary{
		GuardPrepare: func(entry func() error) error {
			g.mu.Lock()
			defer g.mu.Unlock()
			if g.failure != nil {
				return g.failure
			}
			if err := g.ctx.Err(); err != nil {
				return err
			}
			return entry()
		},
		GuardStart: func(start func() error) error {
			g.mu.Lock()
			defer g.mu.Unlock()
			if g.failure != nil {
				return g.failure
			}
			if g.ctx.Err() != nil {
				return g.ctx.Err()
			}
			for _, slot := range g.slots {
				o := slot.observation
				if slot.observed && o.State == inference.CleanupActive && !o.Deadline.After(time.Now()) {
					g.fail(slot.call, o, "cleanup_wait_deadline")
					return g.failure
				}
			}
			slot := g.slot(call)
			if slot.observed || slot.everStarted {
				g.fail(call, inference.CleanupObservation{}, "duplicate_or_completed_start")
				return g.failure
			}
			if g.limit > 0 && g.occupied >= g.limit {
				g.fail(call, inference.CleanupObservation{}, "physical_capacity_ceiling")
				return g.failure
			}
			// Only the actual start operation is linearized against observation.
			// Inference, builders, semantic processing and waits stay outside mu.
			if err := start(); err != nil {
				var uncertain *inference.NativeStartUncertainError
				if errors.As(err, &uncertain) {
					o := uncertain.Observation
					if o.AttemptID == "" || o.ClientRef == "" {
						o = inference.CleanupObservation{AttemptID: call.taskRef, ClientRef: o.ClientRef, Reason: "uncertain_start_identity_invalid"}
					}
					o.State = inference.CleanupUnknown
					if o.Reason == "" || len(o.Reason) > 160 {
						o.Reason = "external_client_start_uncertain"
					}
					slot.everStarted, slot.occupied, slot.observed = true, true, true
					slot.observation = o
					g.occupied++
					g.fail(call, o, o.Reason)
				}
				return err
			}
			slot.everStarted, slot.occupied = true, true
			g.occupied++
			return nil
		},
		Observe: func(o inference.CleanupObservation) { g.observe(call, o) },
	}
}

// The caller observes the returned proof under its gate before releasing a slot.
// Exactly one matching value and channel closure must arrive within the bound.
func waitCleanupTerminal(ctx context.Context, initial inference.CleanupObservation, done <-chan inference.CleanupObservation) inference.CleanupObservation {
	proof := initial
	proof.State, proof.Reason = inference.CleanupUnknown, "cleanup_live_wait_missing"
	if done == nil || initial.Deadline.IsZero() {
		return proof
	}
	waitCtx, stop := context.WithDeadline(ctx, initial.Deadline)
	defer stop()
	proof.Reason = "cleanup_wait_deadline"
	select {
	case terminal, ok := <-done:
		if ok && terminal.AttemptID == initial.AttemptID && terminal.ClientRef == initial.ClientRef && terminal.Established() {
			select {
			case _, open := <-done:
				if !open {
					proof = terminal
				} else {
					proof.Reason = "cleanup_terminal_proof_repeated"
				}
			case <-waitCtx.Done():
			}
		} else {
			proof.Reason = "cleanup_terminal_proof_missing_or_invalid"
		}
	case <-waitCtx.Done():
	}
	if proof.Reason == "cleanup_wait_deadline" && errors.Is(waitCtx.Err(), context.Canceled) {
		proof.Reason = "cleanup_wait_cancelled"
	}
	return proof
}
