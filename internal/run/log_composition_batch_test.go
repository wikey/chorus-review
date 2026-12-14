package run

import (
	"crypto/sha256"
	"fmt"
	"github.com/wikey/chorus-review/internal/store"
	"testing"
)

// The held native families test 0/1/N and peer release against their logged
// original positions.
func TestCompositionNativeBatchMatrix(t *testing.T) {
	t.Run("review", testV8ReviewProcessCapturedCapacityAndDrift)
	t.Run("ballots", testCompositionBallotHeldCapacityAndPeerOverlap)
	t.Run("counsel", testCompositionCounselCapturedCapacityHoldsRealClients)
	t.Run("options_generation", testCompositionSingleOptionsHeldGenerationCapacity)
	t.Run("options_evaluation", testCompositionChorusHeldEvaluationCapacity)
}

// A seven-unit Options family is one 21-call plan at the stage cap, not seven
// implicit three-call plans. Held native dispatch remains a separate witness.
func TestCompositionWholeOptionsFamilyPartitionsSevenUnits(t *testing.T) {
	ref := func(label string) store.ContentRef {
		hash := sha256.Sum256([]byte(label))
		return store.ContentRef{BlobRef: fmt.Sprintf("sha256:%x", hash), ByteLength: int64(len(label))}
	}
	for _, cap := range []int{0, 1, 3, 4, 9, 32} {
		t.Run(fmt.Sprintf("cap-%d", cap), func(t *testing.T) {
			calls := make([]parallelCallInput, 0, 21)
			for unit := 0; unit < 7; unit++ {
				for member := 0; member < 3; member++ {
					name := fmt.Sprintf("unit-%d-member-%d", unit, member)
					calls = append(calls, parallelCallInput{TaskRef: name, PrefixKey: name, AssignmentRef: ref(name)})
				}
			}
			for _, family := range []string{"options_generation", "options_evaluation"} {
				plan, e := buildParallelCallPlan(parallelPlanInput{StageRef: "options", CallFamilyRef: family, Mode: "profile_policy", ConfiguredMaxParallelCalls: cap, AssignmentWaveRef: ref("wave-" + family)}, calls)
				if e != nil {
					t.Fatal(e)
				}
				expected := []int{21}
				if cap == 1 {
					expected = make([]int, 21)
					for i := range expected {
						expected[i] = 1
					}
				}
				if cap == 3 {
					expected = []int{3, 3, 3, 3, 3, 3, 3}
				}
				if cap == 4 {
					expected = []int{4, 4, 4, 4, 4, 1}
				}
				if cap == 9 {
					expected = []int{9, 9, 3}
				}
				if len(plan.Batches) != len(expected) {
					t.Fatalf("%s cap %d produced %d batches, want %d", family, cap, len(plan.Batches), len(expected))
				}
				next := 0
				for i, batch := range plan.Batches {
					if len(batch.Calls) != expected[i] {
						t.Fatalf("%s batch %d contains %d calls", family, i, len(batch.Calls))
					}
					for _, call := range batch.Calls {
						if call.CallPosition != next+1 || call.TaskRef != calls[next].TaskRef {
							t.Fatalf("%s lost original unit/member position %d: %+v", family, next, call)
						}
						next++
					}
				}
				if next != 21 {
					t.Fatalf("%s planned %d/21", family, next)
				}
			}
		})
	}
}
