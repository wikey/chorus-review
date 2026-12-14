package run

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

func testCompositionCounselCapturedCapacityHoldsRealClients(t *testing.T) {
	for _, capacity := range []int{0, 1, 2} {
		t.Run(fmt.Sprintf("capacity_%d", capacity), func(t *testing.T) {
			noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
			after := func(t *testing.T, root, installed, path string, _ State, _ semanticQuestionBriefV1) {
				dir := t.TempDir()
				script := filepath.Join(root, "offline-fixture")
				wrapper, e := os.ReadFile(script)
				if e != nil {
					t.Fatal(e)
				}
				changed := bytes.Replace(wrapper, []byte("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX=review"), []byte("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX=framing-counsel-\nexport CHORUS_FIXTURE_PARALLEL_DIR="+fmt.Sprintf("%q", dir)), 1)
				if bytes.Equal(wrapper, changed) {
					t.Fatal("held counsel fixture did not switch off completed Review")
				}
				if e = os.WriteFile(script, changed, 0700); e != nil {
					t.Fatal(e)
				}
				defer os.WriteFile(filepath.Join(dir, "release-all"), nil, 0600)
				// One-invocation semantics: the answers cue already dispatched
				// Counsel, so the bounded-dispatch witness holds the wave's
				// replay. Cut the legal log before the Counsel stage's first
				// recorded entry; the replay sing re-dispatches the wave through
				// the held fixture.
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
					if entry.StepRef != nil && *entry.StepRef == "framing_counsel" {
						cut = index
						break
					}
				}
				if cut == 0 {
					t.Fatal("held counsel lacks a cuttable dispatch boundary")
				}
				if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(bytes.SplitAfter(rawLog, []byte{'\n'})[:cut], nil), 0600); e != nil {
					t.Fatal(e)
				}
				type outcome struct {
					output []byte
					err    error
				}
				done := make(chan outcome, 1)
				go func() {
					out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
					done <- outcome{out, e}
				}()
				await := func(want int) []heldFixtureEvent {
					deadline := time.Now().Add(12 * time.Second)
					for {
						starts := heldStarts(t, dir)
						if len(starts) >= want {
							return starts
						}
						select {
						case result := <-done:
							t.Fatalf("held counsel ended before %d starts: %s %v", want, result.output, result.err)
						default:
						}
						if time.Now().After(deadline) {
							t.Fatalf("held counsel started %d want %d", len(starts), want)
						}
						time.Sleep(3 * time.Millisecond)
					}
				}
				first := await(1)
				if capacity == 1 {
					time.Sleep(35 * time.Millisecond)
					if count := len(heldStarts(t, dir)); count != 1 {
						t.Fatalf("captured one-slot policy permitted %d held peers", count)
					}
				}
				if capacity == 2 {
					await(2)
					time.Sleep(35 * time.Millisecond)
					if count := len(heldStarts(t, dir)); count != 2 {
						t.Fatalf("captured two-slot policy permitted %d held peers", count)
					}
				}
				if capacity == 0 {
					await(3)
				}
				released := map[string]bool{}
				release := func(task string) {
					if released[task] {
						return
					}
					if e := os.WriteFile(filepath.Join(dir, "release-"+task), nil, 0600); e != nil {
						t.Fatal(e)
					}
					released[task] = true
				}
				if capacity == 1 {
					release(first[0].task)
					next := await(2)
					release(next[1].task)
					last := await(3)
					release(last[2].task)
				}
				if capacity == 2 {
					firstBatch := heldStarts(t, dir)
					release(firstBatch[0].task)
					time.Sleep(35 * time.Millisecond)
					if count := len(heldStarts(t, dir)); count != 2 {
						t.Fatalf("next counsel batch launched before first batch settled: %d", count)
					}
					release(firstBatch[1].task)
					last := await(3)
					release(last[2].task)
				}
				if capacity == 0 {
					for _, start := range heldStarts(t, dir) {
						release(start.task)
					}
				}
				select {
				case result := <-done:
					if result.err != nil {
						t.Fatalf("held counsel failed to drain: %s %v", result.output, result.err)
					}
				case <-time.After(12 * time.Second):
					t.Fatal("held counsel did not drain")
				}
				final := readRunState(t, path)
				step := stepByRef(&final, "framing_counsel")
				if step == nil || len(step.Attempts) < 12 {
					t.Fatalf("held counsel lost admitted peers: %+v", step)
				}
			}
			exerciseCompositionLegacyCutoverWithCapacity(t, 4, false, false, "", capacity, noop, after)
		})
	}
}
