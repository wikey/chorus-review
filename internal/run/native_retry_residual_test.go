package run

import (
	"fmt"
	"testing"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

// Model two residual origins to exercise the selector independently of map
// iteration order. The native CLI fixtures establish the real ingress/effects.
func TestSettledScopedResidualOrder057(t *testing.T) {
	for _, tc := range []struct {
		name    string
		change  func(*ReducedRunLog, *StepState, [3]store.ContentRef)
		want    int
		refusal bool
	}{
		{"newest recorded residual", nil, 1, false},
		{"input order not map order", func(_ *ReducedRunLog, step *StepState, _ [3]store.ContentRef) {
			step.Inputs[0], step.Inputs[1] = step.Inputs[1], step.Inputs[0]
		}, 0, false},
		{"current failure wins", func(log *ReducedRunLog, _ *StepState, _ [3]store.ContentRef) {
			log.AssignmentExecution.Assignments[2].Status = "unresolved"
		}, -1, false},
		{"active wave wins", func(log *ReducedRunLog, _ *StepState, _ [3]store.ContentRef) {
			log.AssignmentExecution.Waves[2].Status = "authorized"
		}, -1, false},
		{"active wave before input publication", func(log *ReducedRunLog, _ *StepState, _ [3]store.ContentRef) {
			log.Waves["newly recorded"] = ReducedLogWave{Step: "options_generate", Status: "authorized"}
		}, -1, false},
		{"unfinished artifact prevents redisclosure", func(log *ReducedRunLog, _ *StepState, _ [3]store.ContentRef) { log.PendingAttemptArtifact = "pending" }, -1, false},
		{"latest omitted row now resolved", func(log *ReducedRunLog, _ *StepState, _ [3]store.ContentRef) {
			log.AssignmentExecution.Assignments[1].Status = "superseded"
		}, 0, false},
		{"latest scope was for a different owner", func(log *ReducedRunLog, _ *StepState, _ [3]store.ContentRef) {
			log.Interactions["1"].Requested.Step = "options_evaluate"
		}, 0, false},
		{"mismatched older wave", func(log *ReducedRunLog, _ *StepState, waves [3]store.ContentRef) {
			log.AssignmentWaves[log.AssignmentExecution.Assignments[1].AssignmentArtifactRef] = waves[0]
		}, -1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const stage, owner = "options", "options_generate"
			log := newReducedRunLog()
			log.Steps[owner] = ReducedLogStep{Stage: stage}
			step := StepState{StepRef: owner, StageRef: stage, Status: "running"}
			var waves [3]store.ContentRef
			for i := range waves {
				wave, assignment := parallelFixtureRef(110+i), parallelFixtureRef(120+i)
				waves[i] = wave
				step.Inputs = append(step.Inputs, ArtifactRef{AssignmentWaveArtifactV1, wave})
				name := fmt.Sprintf("wave-%d", i)
				log.Waves[name] = ReducedLogWave{Step: owner, Status: "complete"}
				log.AssignmentExecution.Waves = append(log.AssignmentExecution.Waves, AssignmentWaveState{WaveRef: name, ArtifactRef: wave, Status: "complete"})
				status := "unresolved"
				if i == 2 {
					status = "selected"
				}
				log.AssignmentExecution.Assignments = append(log.AssignmentExecution.Assignments, AssignmentState{AssignmentArtifactRef: assignment, Status: status})
				log.AssignmentWaves[assignment] = wave
				start := attemptResultBinding{Attempt: name, Sequence: i + 1}
				log.Attempts[name] = ReducedLogAttempt{Assignment: assignment, Wave: wave, Step: owner, Status: "complete", start: &start, native: &nativeAttemptEntry{sequence: i + 1, assessment: inference.NativeCatalogLaunchAssessment()}}
			}
			for i := 0; i < 2; i++ {
				id := fmt.Sprint(i)
				ref := parallelFixtureRef(130 + i)
				// Each accepted subset selected its first member and omitted
				// the current unresolved row in its own recovery wave.
				log.Interactions[id] = ReducedLogInteraction{
					Requested: &recordedInteractionRequest{Stage: stage, Step: owner}, Answer: &ref, Capture: &ref,
					Recovery:    &ComputedRecoveryInteraction{RecoverySchema: scopedRecoveryInteractionSchema, Wave: waves[i], Failures: []ComputedRecoveryFailure{{Step: owner, AssignmentIndex: 2}, {Step: owner, AssignmentIndex: i, Assignment: log.AssignmentExecution.Assignments[i].AssignmentArtifactRef}}},
					ScopedRetry: &acceptedScopedRetry{Wave: waves[i+1], Members: []scopedRetryMember{{AssignmentIndex: 2}}},
				}
			}
			if tc.change != nil {
				tc.change(&log, &step, waves)
			}
			selected, err := newestSettledScopedResidual(log, &step, waves[2])
			var want store.ContentRef
			if tc.want >= 0 {
				want = waves[tc.want]
			}
			if (err != nil) != tc.refusal || selected != want {
				t.Fatalf("selected %+v, want %+v, refusal=%v: %v", selected, want, tc.refusal, err)
			}
		})
	}
}
