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

// Test055OptionsWaveHeldGenerationHoldsEvaluation observes the unchanged
// Options call policy when the generation inputs carry recorded v2 Counsel
// classification. Real fixture clients hold every generation call; while the
// generation wave is unsettled, no dependent evaluation call may exist. After
// release, the replay must reproduce exactly the original run's generation
// and evaluation call counts — derived from the already-completed original
// invocation, so any classification-based allocation or evaluation change
// fails here. Matching cap/batch/barrier scheduler evidence is reused from
// TestCompositionNativeBatchMatrix.
func Test055OptionsWaveHeldGenerationHoldsEvaluation(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	testCompositionChorusOptionsInput(t, true, func(t *testing.T, root, installed, path string, _ store.ContentRef) {
		// One-invocation semantics: the accepted Options-input cue already
		// dispatched generation and cross-scored evaluation; the counts below
		// are the original invocation's recorded policy baseline.
		original := readRunState(t, path)
		generationCalls := attemptsByStep(t, path, &original, "options_generate")
		evaluationCalls := attemptsByStep(t, path, &original, "options_evaluate")
		if generationCalls == 0 || evaluationCalls == 0 {
			t.Fatalf("original Options invocation lacks generation/evaluation calls: %d/%d", generationCalls, evaluationCalls)
		}
		dir := filepath.Join(root, "held")
		wrapper := filepath.Join(root, "offline-fixture")
		raw, e := os.ReadFile(wrapper)
		if e != nil {
			t.Fatal(e)
		}
		prefix := "options-generate-"
		edited := bytes.Replace(raw, []byte("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX=review"), []byte("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX="+prefix), 1)
		if bytes.Equal(raw, edited) {
			t.Fatal("held Options generation fixture did not isolate its selected stage")
		}
		if e = os.WriteFile(wrapper, edited, 0700); e != nil {
			t.Fatal(e)
		}
		if e = os.Remove(filepath.Join(dir, "release-all")); e != nil && !os.IsNotExist(e) {
			t.Fatal(e)
		}
		// Cut the legal log just before the generation step's first recorded
		// entry; the replay sing re-dispatches the wave through the held
		// fixture.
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
			if entry.StepRef != nil && *entry.StepRef == "options_generate" {
				cut = index
				break
			}
		}
		if cut == 0 {
			t.Fatal("held Options generation lacks a cuttable dispatch boundary")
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
			case <-time.After(15 * time.Second):
				t.Error("Options held generation could not drain")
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
		deadline := time.Now().Add(30 * time.Second)
		for {
			events := started()
			if len(events) >= generationCalls {
				break
			}
			select {
			case outcome := <-done:
				consumed = true
				t.Fatalf("held Options generation ended before %d starts: %s %v", generationCalls, outcome.wire, outcome.err)
			default:
			}
			if time.Now().After(deadline) {
				t.Fatalf("held Options generation started %d want %d", len(events), generationCalls)
			}
			time.Sleep(3 * time.Millisecond)
		}
		time.Sleep(45 * time.Millisecond)
		if count := len(started()); count != generationCalls {
			t.Fatalf("held Options generation dispatched %d calls, original policy recorded %d", count, generationCalls)
		}
		// Generation-before-dependent-evaluation waiting: while every
		// generation call is held, no evaluation call exists — neither a
		// started fixture client nor a recorded attempt.
		for _, event := range heldStarts(t, dir) {
			if strings.HasPrefix(event.task, "options-evaluation-") {
				t.Fatalf("evaluation client started before the generation wave settled: %+v", event)
			}
		}
		held, e := ReadReducedRunLogV2(mustReader(t, path), path)
		if e != nil || held.FirstUnreadable != nil {
			t.Fatal(e)
		}
		if attempts := len(held.State.Steps["options_evaluate"].Attempts); attempts != 0 {
			t.Fatalf("evaluation attempt recorded before the generation wave settled: %d", attempts)
		}
		if e = os.WriteFile(filepath.Join(dir, "release-all"), nil, 0600); e != nil {
			t.Fatal(e)
		}
		select {
		case outcome := <-done:
			consumed = true
			if outcome.err != nil {
				t.Fatalf("held Options generation failed to drain: %s %v", outcome.wire, outcome.err)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("held Options generation did not drain")
		}
		final := readRunState(t, path)
		generation := stepByRef(&final, "options_generate")
		evaluation := stepByRef(&final, "options_evaluate")
		if generation == nil || generation.Status != "completed" || evaluation == nil || evaluation.Status != "completed" {
			t.Fatalf("released Options waves did not complete: generation=%+v evaluation=%+v", generation, evaluation)
		}
		if count := attemptsByStep(t, path, &final, "options_generate"); count != generationCalls {
			t.Fatalf("classification changed generation calls: %d, original policy recorded %d", count, generationCalls)
		}
		if count := attemptsByStep(t, path, &final, "options_evaluate"); count != evaluationCalls {
			t.Fatalf("classification changed evaluation calls: %d, original policy recorded %d", count, evaluationCalls)
		}
		if final.PendingInteraction == nil {
			t.Fatal("released Options waves did not reach the operator choice boundary")
		}
	})
}

func attemptsByStep(t *testing.T, path string, state *State, stepRef string) int {
	t.Helper()
	step := stepByRef(state, stepRef)
	if step == nil {
		return 0
	}
	count := 0
	for _, item := range step.Attempts {
		if item.ArtifactType == "chorus-review.inference-attempt.v2" {
			count++
		}
	}
	return count
}
