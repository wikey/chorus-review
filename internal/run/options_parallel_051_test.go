package run

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

// Recorded markers below exercise projection, not fresh configuration or model
// admission. The opener/router uses real log facts and writer custody. Kernel
// callbacks are local functions, not native managed clients.
func Test051OptionsParallelProjection(t *testing.T) {
	for _, marker := range []string{"schema", "mode", "capacity", "family"} {
		t.Run("recorded "+marker, func(t *testing.T) {
			input, calls := parallelInputs(6, 2)
			plan, e := buildParallelCallPlan(input, calls)
			if e != nil {
				t.Fatal(e)
			}
			switch marker {
			case "schema":
				plan.ParallelCallPlanSchema = "recorded-schema"
			case "mode":
				plan.Mode = "recorded-mode"
			case "capacity":
				plan.ConfiguredMaxParallelCalls = 1
			case "family":
				plan.CallFamilyRef = ""
			}
			raw, e := json.Marshal(plan)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = DecodeParallelCallPlan(raw); e == nil {
				t.Fatal("fresh plan admission accepted projection marker")
			}
			rows := []AssignmentState{}
			for _, call := range calls {
				decision := parallelFixtureRef(500 + len(rows))
				rows = append(rows, AssignmentState{AssignmentRef: fmt.Sprintf("assignment-%06d", len(rows)+1), AssignmentArtifactRef: call.AssignmentRef, Status: "authorized", DecisionRef: &decision, AttemptRefs: []store.ContentRef{}})
			}
			rows[1].Status = "selected"
			rows[3].Status = "unresolved"
			rows[4].Status = "superseded"
			selected, e := selectParallelBatches(*plan, rows)
			if e != nil {
				t.Fatal("recorded selection readmitted", e)
			}
			entered, published := []int{}, []int{}
			result, e := executeParallelBatches(context.Background(), *plan, selected, func(batch ParallelCallBatchV1) error { entered = append(entered, batch.BatchIndex); return nil }, func(_ context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
				return indexedParallelResult[int]{Call: call, Launched: true, Value: call.CallPosition, Cleanup: finiteTestCallbackCleanup(call)}
			}, func(result indexedParallelResult[int]) error { published = append(published, result.Value); return nil })
			if e != nil || len(result) != 3 || !reflect.DeepEqual(entered, []int{1, 2, 3}) || !reflect.DeepEqual(published, []int{1, 3, 6}) {
				t.Fatalf("original batch holes changed: entered=%v published=%v result=%v err=%v", entered, published, result, e)
			}
		})
	}
	t.Run("selected batch carries recorded labels", func(t *testing.T) {
		input, calls := parallelInputs(1, 1)
		plan, e := buildParallelCallPlan(input, calls)
		if e != nil {
			t.Fatal(e)
		}
		selected := append([]ParallelCallBatchV1{}, plan.Batches...)
		selected[0].BatchRef = "projected label"
		entered := false
		_, e = executeParallelBatches(context.Background(), *plan, selected, func(ParallelCallBatchV1) error { entered = true; return nil }, func(_ context.Context, c ParallelPlannedCallV1) indexedParallelResult[int] {
			return indexedParallelResult[int]{Call: c, Cleanup: finiteTestCallbackCleanup(c)}
		}, func(indexedParallelResult[int]) error { return nil })
		if e != nil || !entered {
			t.Fatal("selected copy was reproved", e)
		}
	})
}

type optionsParallelFixture051 struct {
	writer                       *store.RunWriter
	reader                       *store.Store
	dir, step                    string
	resolution                   ConfigurationResolutionV8
	wave, plan, historical, mark store.ContentRef
}

func newOptionsParallelFixture051(t *testing.T, family, status string, reviewClosed bool) optionsParallelFixture051 {
	t.Helper()
	r, _, e := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if e != nil {
		t.Fatal(e)
	}
	w, dir, e := createRunFixture(r, "55555555-5555-4555-8555-555555555555")
	if e != nil {
		t.Fatal(e)
	}
	r, e = r.BoundRun(dir)
	if e != nil {
		t.Fatal(e)
	}
	f := optionsParallelFixture051{writer: w, reader: r, dir: dir, step: "options_" + family}
	t.Cleanup(func() { _ = w.Close() })
	put := func(v any) store.ContentRef {
		ref, e := putJSON(r, v)
		if e != nil {
			t.Fatal(e)
		}
		return ref
	}
	f.mark = mustBlob(t, r, "recorded root")
	limit := 2
	f.resolution.ConfigurationResolutionSchema = ConfigurationResolutionSchemaV8
	f.resolution.EffectiveProfile.OptionsMaxParallelCalls = &limit
	if family == "evaluate" {
		f.resolution.PromptBindings = []catalog.CompiledPromptV3{{PromptKind: catalog.PromptKindOptionEvaluation, Content: f.mark}}
	}
	config := put(f.resolution)
	at := time.Unix(100, 0)
	f.historical = mustBlob(t, r, "obsolete captured Review plan")
	capture := rootConstructionV2{Schema: rootConstructionSchemaV2, RunID: "r", SourceBaseDir: dir, ConfigurationArtifactType: ConfigurationResolutionArtifactV8, ReviewInputs: []ArtifactRef{{ParallelCallPlanArtifactV1, f.historical}}}
	root := put(capture)
	entries := []store.RunLogEntryV2{}
	if e = forEachRootFact(capture, []store.ContentRef{f.mark, f.mark, f.mark, f.mark, f.mark, f.mark, f.mark, config, root}, func(kind string, facts any, refs []store.ContentRef, step, stage *string) error {
		wire, err := json.Marshal(facts)
		if err != nil {
			return err
		}
		layout := ""
		if len(entries) == 0 {
			layout = RunLocalLayoutGeneration
		}
		entry, err := store.NewRunLogEntryV2(len(entries)+1, at, kind, step, stage, refs, wire, layout)
		if err != nil {
			return err
		}
		_, err = w.AppendRunLogV2(entry, nil, func(v store.RunLogEntryV2) error {
			_, x := ReduceRunLog(append(append([]store.RunLogEntryV2{}, entries...), v))
			return x
		})
		if err == nil {
			entries = append(entries, entry)
		}
		return err
	}); e != nil {
		t.Fatal(e)
	}
	if !reviewClosed {
		return f
	}
	if e = appendAdmittedRunLogV2(w, r, dir, at, "interaction_requested", stringPtr("review"), stringPtr("review"), []store.ContentRef{f.mark, f.mark, f.mark}, map[string]any{"interaction_id": "interaction-000001", "revision": 1, "presentation": "review-control"}); e != nil {
		t.Fatal(e)
	}
	if e = emitAnsweredInteractionRunLogV2(w, r, dir, at, "review", "review", "interaction-000001", "approve", f.mark); e != nil {
		t.Fatal(e)
	}
	if e = appendAdmittedRunLogV2(w, r, dir, at, "stage_finished", stringPtr("review"), stringPtr("review"), []store.ContentRef{f.mark}, map[string]string{"stage": "review", "step": "review", "outcome": "completed"}); e != nil {
		t.Fatal(e)
	}
	if e = ensureStageStartedRunLogV2(w, r, dir, at, "options", "options_input", ArtifactRef{optionsFrameV2, f.mark}); e != nil {
		t.Fatal(e)
	}
	if e = appendAdmittedRunLogV2(w, r, dir, at, "stage_finished", stringPtr("options"), stringPtr("options_input"), []store.ContentRef{f.mark}, map[string]string{"stage": "options", "step": "options_input", "outcome": "completed"}); e != nil {
		t.Fatal(e)
	}
	roots := []ArtifactRef{{optionsFrameV2, f.mark}, {problemOptionsOutcomeV1, f.mark}, {"chorus-review.cue-response.v2", f.mark}}
	if family == "evaluate" {
		if e = ensureStageStartedRunLogV2(w, r, dir, at, "options", "options_generate", roots...); e != nil {
			t.Fatal(e)
		}
		if e = appendAdmittedRunLogV2(w, r, dir, at, "stage_finished", stringPtr("options"), stringPtr("options_generate"), []store.ContentRef{f.mark}, map[string]string{"stage": "options", "step": "options_generate", "outcome": "completed"}); e != nil {
			t.Fatal(e)
		}
		roots = append(roots, ArtifactRef{optionsGenerationWaveV2, f.mark})
	}
	wave := AssignmentWaveV1{WaveSchema: "recorded wave marker", WaveRef: "options-recorded-wave", Mode: "profile_policy", AssignmentRefs: []store.ContentRef{}, PlannedStartOffsets: []plannedStartOffsetV1{}}
	calls := []parallelCallInput{}
	for i := 0; i < 2; i++ {
		owner := mustBlob(t, r, fmt.Sprintf("unneeded owner %d", i))
		decision := mustBlob(t, r, fmt.Sprintf("unneeded decision %d", i))
		row := AssignmentState{AssignmentRef: fmt.Sprintf("assignment-%06d", i+1), AssignmentArtifactRef: owner, Status: status, DecisionRef: &decision, AttemptRefs: []store.ContentRef{}}
		if status == "selected" {
			row.SelectedValueRef = &f.mark
			row.SelectedTargetRef = "recorded-target"
		}
		if status == "superseded" {
			row.SupersededBy = stringPtr("assignment-000009")
		}
		if e = emitAssignmentRowRunLogV2(w, r, dir, at, i, row); e != nil {
			t.Fatal(e)
		}
		wave.AssignmentRefs = append(wave.AssignmentRefs, owner)
		wave.PlannedStartOffsets = append(wave.PlannedStartOffsets, plannedStartOffsetV1{AssignmentRef: owner})
		calls = append(calls, parallelCallInput{TaskRef: fmt.Sprintf("recorded-%d", i), AssignmentRef: owner, PrefixKey: "recorded-prefix"})
	}
	f.wave = put(wave)
	if e = emitWaveRowRunLogV2(w, r, dir, at, 0, AssignmentWaveState{WaveRef: wave.WaveRef, ArtifactRef: f.wave, Status: "authorized"}); e != nil {
		t.Fatal(e)
	}
	plan, e := buildParallelCallPlan(parallelPlanInput{StageRef: "options", CallFamilyRef: wave.WaveRef, Mode: "profile_policy", ConfiguredMaxParallelCalls: limit, AssignmentWaveRef: f.wave}, calls)
	if e != nil {
		t.Fatal(e)
	}
	plan.ParallelCallPlanSchema = "recorded plan marker"
	f.plan = put(plan)
	roots = append(roots, ArtifactRef{AssignmentWaveArtifactV1, f.wave}, ArtifactRef{ParallelCallPlanArtifactV1, f.plan})
	if e = ensureStageStartedRunLogV2(w, r, dir, at, "options", f.step, roots...); e != nil {
		t.Fatal(e)
	}
	return f
}

func Test051OptionsParallelOpenProjection(t *testing.T) {
	for _, family := range []string{"generate", "evaluate"} {
		t.Run(family+" actual opener and router", func(t *testing.T) {
			f := newOptionsParallelFixture051(t, family, "selected", true)
			kind := optionsGenerationWaveV2
			if family == "evaluate" {
				kind = optionsEvaluationWaveV2
			}
			if e := emitAddedStepOutputsRunLogV2(f.writer, f.reader, f.dir, time.Unix(100, 0), "options", f.step, 0, []ArtifactRef{{kind, f.mark}}); e != nil {
				t.Fatal(e)
			}
			for _, ref := range []store.ContentRef{f.historical, f.plan} {
				path, e := f.reader.BlobPath(ref)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.Remove(path); e != nil {
					t.Fatal(e)
				}
			}
			if e := f.writer.Close(); e != nil {
				t.Fatal(e)
			}
			w, r, _, _, dir, e := openLockedRun(f.dir)
			if e != nil {
				t.Fatal("outer reopen readmitted old plans/configuration", e)
			}
			defer w.Close()
			description := optionsGenerationOperationDescription()
			if family == "evaluate" {
				description = optionsEvaluationOperationDescription()
			}
			if _, e := runStageEngine(waveRun{ctx: context.Background(), service: Service{}, writer: w, reader: r, runDir: dir, effects: ordinaryWaveEffects{}}, description); e != nil {
				t.Fatal("actual common Wave readmitted historical construction", e)
			}
			p, e := runLogProducerFor(w, r, dir)
			if e != nil || p.state.Steps[f.step].Status != "closed" || len(p.state.Attempts) != 0 {
				t.Fatal("recorded publication lost or calls repeated", e)
			}
		})
	}
	for _, closed := range []bool{false, true} {
		for _, foreign := range []bool{false, true} {
			t.Run(fmt.Sprintf("recovery reset actual start closed-%v copied-wave-%v", closed, foreign), func(t *testing.T) {
				f := newOptionsParallelFixture051(t, "generate", "unresolved", true)
				at := time.Unix(100, 0)
				p, e := runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				refs := []store.ContentRef{}
				for i := 0; i < 2; i++ {
					id := fmt.Sprintf("assignment-%06d", i+3)
					old := p.state.AssignmentExecution.Assignments[i]
					old.Status = "superseded"
					old.SupersededBy = &id
					if e = emitAssignmentRowRunLogV2(f.writer, f.reader, f.dir, at, i, old); e != nil {
						t.Fatal(e)
					}
					ref := mustBlob(t, f.reader, "recorded recovery owner "+id)
					refs = append(refs, ref)
					row := AssignmentState{AssignmentRef: id, AssignmentArtifactRef: ref, Status: "running", DecisionRef: &f.mark, AttemptRefs: []store.ContentRef{}}
					if e = emitAssignmentRowRunLogV2(f.writer, f.reader, f.dir, at, i+2, row); e != nil {
						t.Fatal(e)
					}
				}
				wave, e := putJSON(f.reader, AssignmentWaveV1{WaveSchema: AssignmentWaveArtifactV1, WaveRef: "recorded-recovery", Mode: "recovery", AssignmentRefs: refs})
				if e != nil {
					t.Fatal(e)
				}
				if e = emitWaveRowRunLogV2(f.writer, f.reader, f.dir, at, 1, AssignmentWaveState{WaveRef: "recorded-recovery", ArtifactRef: wave, Status: "authorized"}); e != nil {
					t.Fatal(e)
				}
				for _, ref := range refs {
					if e = appendAdmittedRunLogV2(f.writer, f.reader, f.dir, at, "call_authorized", stringPtr("options"), &f.step, []store.ContentRef{f.mark, ref, wave}, map[string]any{"step": f.step, "role": "recorded-member", "target": "recorded-target", "compatible_targets": []string{"recorded-target"}}); e != nil {
						t.Fatal(e)
					}
				}
				if e = emitStartedAttemptRunLogV2(f.writer, f.reader, f.dir, at, "options", f.step, "actual-recovery-start", "recorded-target", f.mark, refs[0], wave); e != nil {
					t.Fatal(e)
				}
				if closed {
					if e = emitReviewProcessInterruptedRunLogV2(f.writer, f.reader, f.dir, at, f.step, "actual-recovery-start", false); e != nil {
						t.Fatal(e)
					}
				}
				p, e = runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				// This accepted-owner link is a predicate fixture, not a fresh cue.
				p.state.Interactions["recorded-recovery"] = ReducedLogInteraction{Answer: &f.mark, Capture: &f.mark, Recovery: &ComputedRecoveryInteraction{Failures: []ComputedRecoveryFailure{{AssignmentIndex: 0}, {AssignmentIndex: 1}}}}
				if foreign {
					attempt := p.state.Attempts["actual-recovery-start"]
					attempt.Wave = f.mark
					p.state.Attempts["actual-recovery-start"] = attempt
				}
				if e = resumeUnstartedRecoveryDispatch(f.writer, f.reader, f.dir); e != nil {
					t.Fatal(e)
				}
				p, e = runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil || p.state.AssignmentExecution.Assignments[2].Status != "running" || p.state.AssignmentExecution.Assignments[3].Status != "authorized" || len(p.state.Attempts) != 1 {
					t.Fatal("start was reset or following unstarted peer stranded", e)
				}
				seq := p.state.LastSequence
				if e = resumeUnstartedRecoveryDispatch(f.writer, f.reader, f.dir); e != nil {
					t.Fatal(e)
				}
				p, e = runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil || p.state.LastSequence != seq {
					t.Fatal("repeat reset changed log", e)
				}
			})
		}
	}
	t.Run("active Review keeps its owned preflight", func(t *testing.T) {
		f := newOptionsParallelFixture051(t, "generate", "authorized", false)
		if e := f.writer.Close(); e != nil {
			t.Fatal(e)
		}
		w, _, _, _, _, e := openLockedRun(f.dir)
		if w != nil {
			_ = w.Close()
		}
		if e == nil || !strings.Contains(e.Error(), "invalid captured v8 configuration resolution") {
			t.Fatal("active Review lost its admission owner", e)
		}
	})
}
