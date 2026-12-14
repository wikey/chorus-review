package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

// Client custody is fixture-only: each actual external call blocks until the
// test explicitly releases it. This checks the real bounded dispatch plan.
func runHeldOptionsGeneration(t *testing.T, root, installed, path, dir string, capacity int) {
	runHeldOptionsWave(t, root, installed, path, dir, "options_generate", 3, capacity)
}
func runHeldOptionsWave(t *testing.T, root, installed, path, dir, stepRef string, total, capacity int) {
	t.Helper()
	wrapper := filepath.Join(root, "offline-fixture")
	raw, e := os.ReadFile(wrapper)
	if e != nil {
		t.Fatal(e)
	}
	prefix := strings.ReplaceAll(stepRef, "_", "-") + "-"
	edited := bytes.Replace(raw, []byte("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX=review"), []byte("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX="+prefix), 1)
	if bytes.Equal(raw, edited) {
		t.Fatal("Options held fixture did not isolate its selected stage")
	}
	if e = os.WriteFile(wrapper, edited, 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(filepath.Join(dir, "release-all")); e != nil {
		t.Fatal(e)
	}
	// One-invocation semantics: the target wave already ran inside its cue, so
	// the bounded-dispatch witness holds the wave's replay. Cut the legal log
	// just before the target step's first recorded entry; the replay sing
	// re-dispatches the wave through the held fixture.
	rawLog, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if e != nil {
		t.Fatal(e)
	}
	captured, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || captured.FirstUnreadable != nil {
		t.Fatal(e)
	}
	cut := 0
	for index, entry := range captured.Entries {
		if entry.StepRef != nil && *entry.StepRef == stepRef {
			cut = index
			break
		}
	}
	if cut == 0 {
		t.Fatalf("held Options %s lacks a cuttable dispatch boundary", stepRef)
	}
	if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(bytes.SplitAfter(rawLog, []byte{'\n'})[:cut], nil), 0600); e != nil {
		t.Fatal(e)
	}
	type result struct {
		wire []byte
		err  error
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan result, 1)
	consumed := false
	go func() {
		wire, err := parallelFixtureCLI(ctx, installed, "sing", "--run", path)
		done <- result{wire, err}
	}()
	t.Cleanup(func() {
		cancel()
		if consumed {
			return
		}
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("Options held process could not drain")
		}
	})
	started := func() []heldFixtureEvent {
		events := []heldFixtureEvent{}
		for _, event := range heldStarts(t, dir) {
			if strings.HasPrefix(event.task, prefix) {
				events = append(events, event)
			}
		}
		return events
	}
	wait := func(n int) []heldFixtureEvent {
		deadline := time.Now().Add(20 * time.Second)
		for {
			events := started()
			if len(events) >= n {
				return events
			}
			if time.Now().After(deadline) {
				t.Fatalf("Options held capacity %d started %d/%d", capacity, len(events), n)
			}
			time.Sleep(3 * time.Millisecond)
		}
	}
	first := capacity
	if first == 0 {
		first = total
	}
	events := wait(first)
	time.Sleep(45 * time.Millisecond)
	if len(started()) != first {
		t.Fatalf("Options capacity %d allowed %d concurrent clients before release", capacity, len(started()))
	}
	for i := 0; i < total; i++ {
		if i >= first {
			events = wait(i + 1)
		}
		task := events[i].task
		if e = os.WriteFile(filepath.Join(dir, "release-"+task), nil, 0600); e != nil {
			t.Fatal(e)
		}
		if i == 0 && first == 2 && total > 2 {
			time.Sleep(45 * time.Millisecond)
			if got := len(started()); got != 2 {
				t.Fatalf("Options cap 2 released next batch before the second held peer: starts=%d", got)
			}
		}
	}
	if e = os.WriteFile(filepath.Join(dir, "release-all"), nil, 0600); e != nil {
		t.Fatal(e)
	}
	select {
	case out := <-done:
		consumed = true
		if out.err != nil {
			t.Fatalf("held Options cap %d failed to close: %s %v", capacity, out.wire, out.err)
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("held Options capacity %d did not drain", capacity)
	}
	closed := readRunState(t, path)
	step := stepByRef(&closed, stepRef)
	if step == nil || step.Status != "completed" || len(step.Outputs) != total+1 {
		t.Fatalf("held Options cap %d lost actual generation wave: %+v", capacity, step)
	}
}
