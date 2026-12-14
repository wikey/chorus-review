package cli

import (
	"testing"

	"github.com/wikey/chorus-review/internal/run"
)

// Installed Aria uses one member for the common Framing stages, followed by
// generated-only Options and a separate factual report.
func TestPackagedAriaGeneratedOnlyJourney(t *testing.T) {
	testNativeManagedJourneys(t, []string{"aria-fixture"})
}

func cliStep(state *run.State, ref string) *run.StepState {
	for i := range state.Steps {
		if state.Steps[i].StepRef == ref {
			return &state.Steps[i]
		}
	}
	return nil
}

func cliArtifactCount(state run.State, artifactType string) int {
	count := 0
	for _, step := range state.Steps {
		for _, group := range [][]run.ArtifactRef{step.Inputs, step.Attempts, step.Outputs, step.Diagnostics} {
			for _, ref := range group {
				if ref.ArtifactType == artifactType {
					count++
				}
			}
		}
	}
	return count
}
