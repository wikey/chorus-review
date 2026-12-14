package run

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

// Synthetic publications isolate driver routing and root repair. These fixtures
// use real log grammar but do not represent model ingress or provider dispatch.
func Test051OptionsDriverProjection(t *testing.T) {
	fixed := time.Unix(100, 0)
	svc := Service{Now: func() time.Time { return fixed }}
	type fixture struct {
		writer              *store.RunWriter
		reader              *store.Store
		dir, step, waveType string
		roots               []ArtifactRef
	}
	makeFixture := func(t *testing.T, family string) fixture {
		w, r, dir := choiceRunFixture(t)
		f := fixture{writer: w, reader: r, dir: dir, step: "options_" + family, waveType: optionsGenerationWaveV2}
		f.roots = []ArtifactRef{{optionsFrameV2, mustBlob(t, r, "unavailable old frame content")}, {problemOptionsOutcomeV1, mustBlob(t, r, "unavailable old outcome")}, {"chorus-review.cue-response.v2", mustBlob(t, r, "unavailable old answer")}}
		if family == "evaluate" {
			f.waveType = optionsEvaluationWaveV2
			f.roots = append(f.roots, ArtifactRef{optionsGenerationWaveV2, mustBlob(t, r, "published generation wave")})
		}
		return f
	}
	finish := func(t *testing.T, f fixture, step, outcome string) {
		t.Helper()
		if e := appendAdmittedRunLogV2(f.writer, f.reader, f.dir, fixed, "stage_finished", stringPtr("options"), &step, []store.ContentRef{mustBlob(t, f.reader, "recorded terminal reference")}, map[string]string{"stage": "options", "step": step, "outcome": outcome}); e != nil {
			t.Fatal(e)
		}
	}
	publishedParents := func(t *testing.T, f fixture, omitted string, generationClosed bool) {
		t.Helper()
		inputs := []ArtifactRef{f.roots[2]}
		if omitted == "answer" {
			inputs = nil
		}
		if e := ensureStageStartedRunLogV2(f.writer, f.reader, f.dir, fixed, "options", "options_input", inputs...); e != nil {
			t.Fatal(e)
		}
		outputs := slices.Clone(f.roots[:2])
		if omitted == "frame" {
			outputs = outputs[1:]
		}
		if omitted == "outcome" {
			outputs = outputs[:1]
		}
		if e := emitAddedStepOutputsRunLogV2(f.writer, f.reader, f.dir, fixed, "options", "options_input", 0, outputs); e != nil {
			t.Fatal(e)
		}
		finish(t, f, "options_input", "completed")
		if f.step == "options_evaluate" {
			if e := ensureStageStartedRunLogV2(f.writer, f.reader, f.dir, fixed, "options", "options_generate"); e != nil {
				t.Fatal(e)
			}
			outputs = []ArtifactRef{f.roots[3], {"captured-trailing-output", mustBlob(t, f.reader, "not the generation wave")}}
			if omitted == "generation" {
				outputs = outputs[1:]
			}
			if e := emitAddedStepOutputsRunLogV2(f.writer, f.reader, f.dir, fixed, "options", "options_generate", 0, outputs); e != nil {
				t.Fatal(e)
			}
			if generationClosed {
				finish(t, f, "options_generate", "completed")
			}
		}
	}
	drive := func(t *testing.T, f fixture) error {
		t.Helper()
		p, e := runLogProducerFor(f.writer, f.reader, f.dir)
		if e != nil {
			t.Fatal(e)
		}
		state := stateFromReducedRunLogV2(p.state)
		step := stepByRef(&state, f.step)
		if state.PendingInteraction == nil && (step == nil || step.Status == "running") {
			if err := svc.ensureOptionsCallRootsV8(f.writer, f.reader, f.dir, state, f.step); err != nil {
				return err
			}
		}
		// No model can launch: the required fresh frame is deliberately invalid.
		// Live context reaches that required read; cancellation would stop earlier.
		ctx := context.Background()
		if f.step == "options_generate" {
			_, e = runStageComponent051(t, svc, ctx, f.writer, f.reader, f.dir, nil, stateFromReducedRunLogV2(p.state), ConfigurationResolutionV8{}, optionsGenerationOperationDescription())
		} else {
			_, e = runStageComponent051(t, svc, ctx, f.writer, f.reader, f.dir, nil, stateFromReducedRunLogV2(p.state), ConfigurationResolutionV8{}, optionsEvaluationOperationDescription())
		}
		return e
	}
	for _, family := range []string{"generate", "evaluate"} {
		for _, boundary := range []string{"completed", "pending", "failed", "published wave"} {
			t.Run(family+" projects "+boundary, func(t *testing.T) {
				f := makeFixture(t, family)
				if e := ensureStageStartedRunLogV2(f.writer, f.reader, f.dir, fixed, "options", f.step, f.roots...); e != nil {
					t.Fatal(e)
				}
				wave := mustBlob(t, f.reader, "actual published wave bytes")
				if boundary == "completed" || boundary == "published wave" {
					if e := emitAddedStepOutputsRunLogV2(f.writer, f.reader, f.dir, fixed, "options", f.step, 0, []ArtifactRef{{f.waveType, wave}}); e != nil {
						t.Fatal(e)
					}
				}
				if boundary == "completed" || boundary == "failed" {
					finish(t, f, f.step, boundary)
				}
				if boundary == "pending" {
					if e := appendAdmittedRunLogV2(f.writer, f.reader, f.dir, fixed, "interaction_requested", stringPtr("options"), &f.step, []store.ContentRef{mustBlob(t, f.reader, "synthetic pending presentation")}, map[string]any{"interaction_id": "interaction-000001", "revision": 1, "presentation": "synthetic-driver-boundary"}); e != nil {
						t.Fatal(e)
					}
				}
				p, e := runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				seq := p.state.LastSequence
				if e = drive(t, f); e != nil {
					t.Fatal("driver reopened old construction context", e)
				}
				p, e = runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				if len(p.state.Attempts) != 0 || len(p.state.Calls) != 0 {
					t.Fatal("driver dispatched")
				}
				if boundary == "published wave" {
					if p.state.Steps[f.step].Status != "closed" || len(p.state.Steps[f.step].Outputs) != 1 || p.state.Steps[f.step].Outputs[0].Content != wave {
						t.Fatal("actual wave was not closed unchanged")
					}
				} else if p.state.LastSequence != seq {
					t.Fatal("blocked/closed driver published effects")
				}
				seq = p.state.LastSequence
				if e = drive(t, f); e != nil {
					t.Fatal(e)
				}
				p, e = runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil || p.state.LastSequence != seq {
					t.Fatal("repeat driver appended effects", e)
				}
			})
		}
		rootCount := 3
		if family == "evaluate" {
			rootCount = 4
		}
		for prefix := -1; prefix < rootCount; prefix++ {
			t.Run(fmt.Sprintf("%s missing roots after %d", family, prefix), func(t *testing.T) {
				f := makeFixture(t, family)
				publishedParents(t, f, "", true)
				prior := slices.Clone(f.roots)
				if prefix > 0 {
					prior[0].Content = mustBlob(t, f.reader, "synthetic already-published frame prefix")
				}
				if prefix >= 0 {
					if e := appendAdmittedRunLogV2(f.writer, f.reader, f.dir, fixed, "stage_started", stringPtr("options"), &f.step, []store.ContentRef{}, map[string]any{"stage": "options", "step": f.step, "initial_input_count": len(f.roots)}); e != nil {
						t.Fatal(e)
					}
					if prefix > 0 {
						refs := make([]store.ContentRef, prefix)
						for i := range refs {
							refs[i] = prior[i].Content
						}
						if e := appendAdmittedRunLogV2(f.writer, f.reader, f.dir, fixed, "step_inputs_recorded", stringPtr("options"), &f.step, refs, map[string]any{"step": f.step, "first_index": 0, "inputs": prior[:prefix]}); e != nil {
							t.Fatal(e)
						}
					}
				}
				if prefix == 0 {
					if e := f.writer.Close(); e != nil {
						t.Fatal(e)
					}
					var e error
					f.writer, e = store.OpenRunWriter(f.dir)
					if e != nil {
						t.Fatal(e)
					}
					t.Cleanup(func() { _ = f.writer.Close() })
				}
				// Missing roots can be published without decoding their old bodies. New
				// call construction still fails when it actually needs that frame body.
				if e := drive(t, f); e == nil {
					t.Fatal("new call construction ignored required frame content")
				}
				p, e := runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				want := slices.Clone(f.roots)
				if prefix > 0 {
					copy(want, prior[:prefix])
				}
				if !slices.Equal(p.state.Steps[f.step].Inputs, want) {
					t.Fatal("driver failed to retain prefix and publish missing recorded roots")
				}
				if len(p.state.AssignmentExecution.Assignments) != 0 || len(p.state.Attempts) != 0 {
					t.Fatal("missing frame constructed a call")
				}
				seq := p.state.LastSequence
				if e = drive(t, f); e == nil {
					t.Fatal("repeat ignored required data")
				}
				p, e = runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil || p.state.LastSequence != seq {
					t.Fatal("repeat duplicated roots", e)
				}
			})
		}
		for _, fault := range []string{"none", "selection absent", "selection open", "selection failed", "generation absent", "generation open", "stage", "step", "count", "complete roots", "attempt", "logged start", "output", "closed"} {
			if family == "generate" && (fault == "generation absent" || fault == "generation open") {
				continue
			}
			t.Run(family+" torn-root opener "+fault, func(t *testing.T) {
				log := ReducedRunLog{Steps: map[string]ReducedLogStep{"options_input": {Status: "closed", Outcome: "completed"}, "options_generate": {Status: "closed", Outcome: "completed"}}}
				step := ReducedLogStep{Stage: "options", Status: "open", ExpectedInputs: rootCount}
				ref := "options_" + family
				switch fault {
				case "selection absent":
					delete(log.Steps, "options_input")
				case "selection open":
					log.Steps["options_input"] = ReducedLogStep{Status: "open"}
				case "selection failed":
					log.Steps["options_input"] = ReducedLogStep{Status: "closed", Outcome: "failed"}
				case "generation absent":
					delete(log.Steps, "options_generate")
				case "generation open":
					log.Steps["options_generate"] = ReducedLogStep{Status: "open"}
				case "stage":
					step.Stage = "review"
				case "step":
					ref = "other"
				case "count":
					step.ExpectedInputs++
				case "complete roots":
					step.Inputs = make([]ArtifactRef, rootCount)
				case "attempt":
					step.Attempts = []ArtifactRef{{ArtifactType: "captured-attempt"}}
				case "logged start":
					log.Attempts = map[string]ReducedLogAttempt{"uncertain": {Step: ref, Status: "running"}}
				case "output":
					step.Outputs = []ArtifactRef{{ArtifactType: "captured-output"}}
				case "closed":
					step.Status = "closed"
				}
				if got := isTornOptionsCallStartV8(log, ref, step); got != (fault == "none") {
					t.Fatalf("torn-root eligibility=%v", got)
				}
			})
		}
		for _, missing := range []string{"selection", "selection open", "frame", "outcome", "answer", "generation", "generation open"} {
			if family == "generate" && (missing == "generation" || missing == "generation open") {
				continue
			}
			t.Run(family+" refuses missing "+missing, func(t *testing.T) {
				f := makeFixture(t, family)
				if missing == "selection open" {
					if e := ensureStageStartedRunLogV2(f.writer, f.reader, f.dir, fixed, "options", "options_input"); e != nil {
						t.Fatal(e)
					}
				} else if missing != "selection" {
					publishedParents(t, f, missing, missing != "generation open")
				}
				p, e := runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				seq := p.state.LastSequence
				if e = drive(t, f); e == nil {
					t.Fatal("missing initial publication/barrier admitted")
				}
				p, e = runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil || p.state.LastSequence != seq {
					t.Fatal("refused initial driver changed log", e)
				}
			})
		}
	}
}
