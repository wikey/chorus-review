package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

func TestProgressFramingBallotHeldPeer(t *testing.T) {
	sink := newReviewProgressCapture()
	journey := beginHeldFramingObserved(t, 6, 2, "", func(ctx context.Context) context.Context {
		return attachReviewProgressCapture(ctx, sink)
	})
	waitHeldStarts(t, journey, 2)
	awaitReviewProgress(t, sink, "Framing · Raw ballots · 6 calls planned\n")
	releaseHeld(t, journey, journey.tasks[1])
	awaitReviewProgress(t, sink, "1/6 settled · "+expectedReviewTestLabel(journey.roles[1])+" — ballot accepted\n")
	if got := len(heldStarts(t, journey.dir)); got != 2 {
		t.Fatalf("progress refilled a released slot: %d starts", got)
	}
	releaseHeld(t, journey, journey.tasks[0])
	for i := 2; i < len(journey.tasks); i += 2 {
		waitHeldStarts(t, journey, i+2)
		releaseHeld(t, journey, journey.tasks[i])
		releaseHeld(t, journey, journey.tasks[i+1])
	}
	outcome := finishHeld(t, journey)
	if outcome.err != nil {
		t.Fatal(outcome.err)
	}
	state := readRunState(t, journey.run)
	if state.PendingInteraction == nil {
		t.Fatal("missing downstream interaction")
	}
	log, err := ReadReducedRunLogV2(mustReader(t, journey.run), journey.run)
	if err != nil || log.State.Interactions[state.PendingInteraction.InteractionRef].Presentation != "framing_questions" {
		t.Fatalf("ballot stream changed returned interaction: %v", err)
	}
	frames := strings.Join(sink.snapshot(), "")
	if !strings.Contains(frames, "6/6 settled · ") || !strings.Contains(frames, "Framing · Questions · ") || strings.Contains(frames, "Problem Counsel") {
		t.Fatalf("expected ballots and actual Questions, not presumed Counsel:\n%s", frames)
	}
}

func TestProgressCounselAdmittedAndAbsent(t *testing.T) {
	for _, mode := range []string{"observed", "no session", "association refused"} {
		t.Run(mode, func(t *testing.T) {
			_, path, before := questionNativeToGeneration051(t, "aria", false)
			reader := mustReader(t, path)
			calls := questionAnswerCalls051(t, path)
			if before.PendingInteraction == nil || stepByRef(&before, "framing_counsel") != nil {
				t.Fatal("fixture does not stop before Counsel")
			}
			failure := errors.New("Counsel association refused for this fixture")
			if mode == "association refused" {
				prior := reviewProgressAppendTestFault
				reviewProgressAppendTestFault = func(entry store.RunLogEntryV2) error {
					if entry.Kind == "attempt_artifacts_recorded" && entry.StepRef != nil && *entry.StepRef == "framing_counsel" {
						return failure
					}
					return nil
				}
				t.Cleanup(func() { reviewProgressAppendTestFault = prior })
			}
			sink := newReviewProgressCapture()
			ctx := t.Context()
			if mode != "no session" {
				ctx = attachReviewProgressCapture(ctx, sink)
			}
			response := questionAnswerResponse051(questionAnswerBrief051(t, path), "Require repeatability and a separately fixed correctness oracle for this correction.")
			_, err := questionNativeCueContext051(t, ctx, path, before.PendingInteraction.InteractionRef, response)
			frames := strings.Join(sink.snapshot(), "")
			if mode == "association refused" {
				if err == nil || !strings.Contains(err.Error(), failure.Error()) || !strings.Contains(frames, "Framing · Problem Counsel · 1 call planned\n") || strings.Contains(frames, " settled · ") {
					t.Fatalf("association failure did not withhold the settlement: %v\n%s", err, frames)
				}
				return
			}
			if err != nil || questionAnswerCalls051(t, path) != calls+1 {
				t.Fatalf("ordinary Counsel did not execute exactly one call: %v", err)
			}
			state := readRunState(t, path)
			log, err := ReadReducedRunLogV2(reader, path)
			if err != nil || state.PendingInteraction == nil || log.State.Interactions[state.PendingInteraction.InteractionRef].Presentation != "framing_portfolio" {
				t.Fatalf("Counsel did not return the admitted Problem portfolio: %v", err)
			}
			if mode == "observed" {
				if !strings.Contains(frames, "Framing · Problem Counsel · 1 call planned\n") || !strings.Contains(frames, "1/1 settled · ") || !strings.Contains(frames, " — counsel accepted\n") {
					t.Fatalf("missing admitted Counsel frames:\n%s", frames)
				}
			} else if frames != "" {
				t.Fatalf("no-session fixture produced progress: %q", frames)
			}
			if _, err := (Service{}).Continue(ctx, path); err != nil || strings.Join(sink.snapshot(), "") != frames {
				t.Fatalf("pending-only re-entry replayed Counsel: %v", err)
			}
		})
	}
}

func TestPackagedLinuxMixedOptionsStreams062(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("packaged progress for a piped stderr is a Linux cell")
	}
	t.Setenv("CHORUS_FIXTURE_PRODUCTION_SHAPE", "chosen-answers")
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", "2")
	testCompositionChorusOptionsInputWithInputs(t, true, chorusOptionsFixtureInputs051{mixedChosen: true, selectedCue: func(t *testing.T, binary, path, file string) {
		cmd := exec.CommandContext(t.Context(), binary, "cue", path, "--answer", file)
		var out, diag bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &diag
		if err := cmd.Run(); err != nil {
			t.Fatalf("packaged mixed answer failed: %s %v", diag.String(), err)
		}
		state := readRunState(t, path)
		if state.PendingInteraction == nil || state.NextStepRef == nil || *state.NextStepRef != "option_choice" {
			t.Fatalf("mixed answer must park at the actual Option choice: %+v", state.PendingInteraction)
		}
		brief, err := mustReader(t, path).BlobPath(state.PendingInteraction.Brief)
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf(`{"schema_version":"chorus-review.command-result.v2","command":"cue","outcome":"succeeded","run":%q,"status":"awaiting_input","log":%q,"report":%q,"pending_interaction":%q,"failure_code":null}`+"\n", path, filepath.Join(path, store.RunLogV2Name), filepath.Join(path, "report.md"), brief)
		if out.String() != want {
			t.Fatalf("mixed answer lost exact captured checkpoint: got %q want %q", out.String(), want)
		}
		const initial = "Options input recorded · 2 open Problems · 3 bound by your answers\n\n"
		const wait = "Waiting for your decision · Option choice\n"
		text := diag.String()
		if !strings.HasPrefix(text, initial) || !strings.HasSuffix(text, wait) {
			t.Fatalf("mixed physical transcript lost exact partition or wait: %q", text)
		}
		gen, ev, ok := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(text, initial), wait), "\n\n")
		if !ok {
			t.Fatalf("missing unique separation of gen/eval blocks: %q", text)
		}
		assertMixedOptionsBlock062(t, gen+"\n", "Generation", "response accepted")
		assertMixedOptionsBlock062(t, ev, "Evaluation", "evaluation accepted")
	}}, func(t *testing.T, root, installed, path string, _ store.ContentRef) {
		assertMixedChosenJourney(t, root, installed, path, 2)
	})
}

func assertMixedOptionsBlock062(t *testing.T, text, family, outcome string) {
	t.Helper()
	head := "Options · " + family + " · 2 open Problems × 2 members · 4 calls planned\n" +
		"  Systems Architect — systems-architect-primary\n  Product Manager — product-manager-primary\n"
	if !strings.HasPrefix(text, head) || !strings.HasSuffix(text, "\n") {
		t.Fatalf("wrong %s heading or frame boundary: %q", family, text)
	}
	settlements := strings.Split(strings.TrimSuffix(strings.TrimPrefix(text, head), "\n"), "\n")
	if len(settlements) != 4 {
		t.Fatalf("wrong %s cohort size: %q", family, settlements)
	}
	want := map[string]bool{}
	for _, ordinal := range []int{2, 4} {
		for _, role := range []string{"Systems Architect", "Product Manager"} {
			want[fmt.Sprintf("Problem %d · %s — %s", ordinal, role, outcome)] = true
		}
	}
	for i, line := range settlements {
		fact, ok := strings.CutPrefix(line, fmt.Sprintf("%d/4 settled · ", i+1))
		if !ok || !want[fact] {
			t.Fatalf("wrong, duplicate or misattributed %s settlement %q", family, line)
		}
		delete(want, fact)
	}
}

func TestProgressOptionsOpenAndBound(t *testing.T) {
	t.Run("mixed", func(t *testing.T) {
		t.Setenv("CHORUS_FIXTURE_PRODUCTION_SHAPE", "chosen-answers")
		t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
		t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", "2")
		sink := newReviewProgressCapture()
		ctx := attachReviewProgressCapture(t.Context(), sink)
		inputs := chorusOptionsFixtureInputs051{mixedChosen: true, selectedCue: func(t *testing.T, _ string, path, file string) {
			if _, err := (Service{}).Cue(ctx, CueInput{RunPath: path, AnswerPath: file}); err != nil {
				t.Fatal(err)
			}
		}}
		testCompositionChorusOptionsInputWithInputs(t, true, inputs, func(t *testing.T, root, installed, path string, _ store.ContentRef) {
			assertMixedChosenJourney(t, root, installed, path, 2)
			var current string
			counts := map[string]map[int]int{"Generation": {}, "Evaluation": {}}
			frames := sink.snapshot()
			for _, frame := range frames {
				switch {
				case frame == "Options · Generation · 2 open Problems × 2 members · 4 calls planned\n":
					current = "Generation"
				case frame == "Options · Evaluation · 2 open Problems × 2 members · 4 calls planned\n":
					current = "Evaluation"
				case strings.Contains(frame, " settled · "):
					var slot, total, problem int
					if n, err := fmt.Sscanf(frame, "%d/%d settled · Problem %d ·", &slot, &total, &problem); err != nil || n != 3 || current == "" || total != 4 || slot != counts[current][2]+counts[current][4]+1 || (problem != 2 && problem != 4) {
						t.Fatalf("misattributed Options settlement %q in %q: %v", frame, current, err)
					}
					counts[current][problem]++
				}
			}
			for family, problems := range counts {
				if problems[2] != 2 || problems[4] != 2 {
					t.Fatalf("%s missing open-only settlements: %v\n%s", family, problems, strings.Join(frames, ""))
				}
			}
		})
	})
	t.Run("all bound", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
		sink := newReviewProgressCapture()
		ctx := attachReviewProgressCapture(t.Context(), sink)
		testCompositionChorusOptionsInputWithInputs(t, false, chorusOptionsFixtureInputs051{atPending: func(t *testing.T, root, installed, path string, before State, brief problemOptionsInputBriefWireV1, work deliberate.ProblemPortfolioV1) {
			assertDirectChosenJourney(t, root, installed, path, before, brief, work, ctx)
			count := len(work.Problems)
			problem, answer := "Problems", "answers"
			if count == 1 {
				problem, answer = "Problem", "answer"
			}
			want := fmt.Sprintf("Options input recorded · %d %s bound by your %s\nPlanning brief ready\n", count, problem, answer)
			if frames := strings.Join(sink.snapshot(), ""); frames != want {
				t.Fatalf("all bound manufactured activity or omitted its actual handoff: %q want %q", frames, want)
			}
		}})
	})
}
