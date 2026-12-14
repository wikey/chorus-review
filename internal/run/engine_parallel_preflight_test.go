package run

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// Pure validator-view tests are not evidence that a start is safe, closed or
// replayable. The unchanged public offset/held/native controls exercise effects.
func TestCapturedParallelValidationViewExcludesActualStarts(t *testing.T) {
	for _, family := range []string{"review", "framing_ballots", "framing_questions", "framing_counsel", "options_generate", "options_evaluate"} {
		t.Run(family, func(t *testing.T) {
			stage := "framing"
			if family == "review" {
				stage = "review"
			}
			if family == "options_generate" || family == "options_evaluate" {
				stage = "options"
			}
			step := StepState{StageRef: stage, StepRef: family}
			wave := parallelFixtureRef(900)
			refs := []store.ContentRef{parallelFixtureRef(1), parallelFixtureRef(2), parallelFixtureRef(3)}
			decision := parallelFixtureRef(100)
			rows := []AssignmentState{}
			calls := []ParallelPlannedCallV1{}
			for i, ref := range refs {
				rows = append(rows, AssignmentState{AssignmentRef: fmt.Sprintf("assignment-%06d", i+1), AssignmentArtifactRef: ref, Status: "running", DecisionRef: &decision, AttemptRefs: []store.ContentRef{}})
				calls = append(calls, ParallelPlannedCallV1{AssignmentRef: ref, TaskRef: fmt.Sprintf("task-%d", i)})
			}
			plan := ParallelCallPlanV1{StageRef: stage, AssignmentWaveRef: wave, Batches: []ParallelCallBatchV1{{BatchRef: "batch", Calls: calls}}}
			for _, outcome := range []string{"running", "interrupted", "complete-unpublished"} {
				t.Run(outcome, func(t *testing.T) {
					attempt := ReducedLogAttempt{Step: family, Assignment: refs[0], Wave: wave, Status: "running"}
					if outcome != "running" {
						attempt.Status = "complete"
						attempt.ClosedSequence = 22
						attempt.Outcome = outcome
					}
					log := ReducedRunLog{Calls: []ReducedLogCall{{Step: family, Assignment: refs[1], Wave: wave}}, Attempts: map[string]ReducedLogAttempt{"actual-start": attempt}}
					originalRows := append([]AssignmentState(nil), rows...)
					view, err := capturedParallelValidationRows(rows, step, plan, &log)
					if err != nil || view[0].Status != "unresolved" || view[1].Status != "authorized" || view[2].Status != "authorized" || !reflect.DeepEqual(rows, originalRows) || log.Attempts["actual-start"] != attempt {
						t.Fatal("validation view changed current state or included a recorded start", err)
					}
					selected, err := selectParallelBatches(plan, view)
					if err != nil || len(selected) != 1 || len(selected[0].Calls) != 2 || selected[0].Calls[0].AssignmentRef != refs[1] || selected[0].Calls[1].AssignmentRef != refs[2] {
						t.Fatal("validation-only selection lost original holes or included a started member", err)
					}
					if _, err := selectParallelBatches(plan, rows); err == nil {
						t.Fatal("the original uncertain-start dispatch guard was weakened")
					}
				})
			}
			for _, source := range []string{"attempt", "call"} {
				for _, foreign := range []string{"step", "wave"} {
					t.Run(source+"-foreign-"+foreign, func(t *testing.T) {
						log := ReducedRunLog{Calls: []ReducedLogCall{{Step: family, Assignment: refs[0], Wave: wave}}, Attempts: map[string]ReducedLogAttempt{}}
						if source == "attempt" {
							attempt := ReducedLogAttempt{Step: family, Assignment: refs[0], Wave: wave, Status: "running"}
							if foreign == "step" {
								attempt.Step = "foreign"
							} else {
								attempt.Wave = parallelFixtureRef(901)
							}
							log.Attempts["foreign"] = attempt
						} else if foreign == "step" {
							log.Calls[0].Step = "foreign"
						} else {
							log.Calls[0].Wave = parallelFixtureRef(901)
						}
						if _, err := capturedParallelValidationRows(rows, step, plan, &log); err == nil {
							t.Fatal("foreign current log coordinates were accepted")
						}
					})
				}
			}
			view, err := capturedParallelValidationRows(rows, step, plan, nil)
			if err != nil || !reflect.DeepEqual(view, rows) {
				t.Fatal("missing actual log became proof of non-entry", err)
			}
			if _, err := selectParallelBatches(plan, view); err == nil {
				t.Fatal("nil log normalized a running member")
			}
			unplanned := append(append([]AssignmentState(nil), rows...), AssignmentState{AssignmentRef: "outside", AssignmentArtifactRef: parallelFixtureRef(77), Status: "running", DecisionRef: &decision})
			view, err = capturedParallelValidationRows(unplanned, step, plan, &ReducedRunLog{})
			if err != nil || view[3].Status != "running" {
				t.Fatal("validation view changed an unrelated row", err)
			}
		})
	}
}
