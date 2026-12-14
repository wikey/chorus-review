package run

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/wikey/chorus-review/internal/inference"
)

func TestCleanupCapacityStartUncertainIsAtomic(t *testing.T) {
	gate := newCleanupCapacityGate(context.Background(), 1)
	call := cleanupCapacityCall{key: "first", taskRef: "task-first", waveRef: "wave"}
	entered, release := make(chan struct{}), make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	var firstErr error
	go func() {
		defer wg.Done()
		firstErr = gate.boundary(call).GuardStart(func() error {
			close(entered)
			<-release
			return &inference.NativeStartUncertainError{Observation: inference.CleanupObservation{State: inference.CleanupUnknown, AttemptID: "attempt-nonce", ClientRef: "client", Reason: "external_client_start_uncertain"}}
		})
	}()
	<-entered
	secondCalled := false
	secondDone := make(chan error, 1)
	go func() {
		secondDone <- gate.boundary(cleanupCapacityCall{key: "second", taskRef: "task-second", waveRef: "wave"}).GuardStart(func() error {
			secondCalled = true
			return nil
		})
	}()
	close(release)
	wg.Wait()
	secondErr := <-secondDone
	if secondCalled || secondErr == nil {
		t.Fatalf("competing launch crossed uncertain start: called=%v err=%v", secondCalled, secondErr)
	}
	var uncertain *inference.NativeStartUncertainError
	if !errors.As(firstErr, &uncertain) {
		t.Fatalf("first start error = %v", firstErr)
	}
	gate.mu.Lock()
	defer gate.mu.Unlock()
	slot := gate.slots[call.key]
	if slot == nil || !slot.observed || !slot.occupied || !slot.everStarted || slot.observation.State != inference.CleanupUnknown || slot.observation.AttemptID != "attempt-nonce" || gate.occupied != 1 || gate.failure == nil {
		t.Fatalf("uncertain start was not sticky and capacity-consuming: slot=%+v occupied=%d failure=%v", slot, gate.occupied, gate.failure)
	}
}
