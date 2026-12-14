package report

import (
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/run"
)

func Test051FramingOutputCompletionUsesCurrentOwner(t *testing.T) {
	for _, mode := range []string{"completed_portfolio", "pending_portfolio", "later_pending_owner", "later_completed_input_only"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture()
			f.state.Configuration.Resolution.ArtifactType = run.ConfigurationResolutionArtifactV8
			output := f.blobs.put(map[string]any{"output_schema": "chorus-review.framing-output.v2", "framing_strategy": "literal-admitted-strategy"})
			artifact := run.ArtifactRef{ArtifactType: "chorus-review.framing-output.v2", Content: output}
			owner := run.StepState{StepRef: "framing_portfolio", StageRef: "framing", Status: "completed", Outputs: []run.ArtifactRef{artifact}}
			if mode == "pending_portfolio" {
				owner.Status = "pending"
			}
			f.state.Steps = append(f.state.Steps, owner)
			if strings.HasPrefix(mode, "later_") {
				later := run.StepState{StepRef: "current-framing-owner", StageRef: "framing", Status: "pending", Inputs: []run.ArtifactRef{artifact}}
				if mode == "later_completed_input_only" {
					later.Status = "completed"
				}
				f.state.Steps = append(f.state.Steps, later)
			}
			result, err := renderProjection(f.snapshot(f.state, false))
			if err != nil {
				t.Fatal(err)
			}
			text := string(result)
			complete := mode == "completed_portfolio"
			if strings.Contains(text, "Completed selected Framing output:") != complete || strings.Contains(text, "Selected Framing output published; stage completion pending:") == complete {
				t.Fatalf("Framing output completion differs from its current recorded owner: %s", text)
			}
			if !strings.Contains(text, "literal-admitted-strategy") {
				t.Fatal("observer discarded the recorded value's literal strategy")
			}
		})
	}
}
