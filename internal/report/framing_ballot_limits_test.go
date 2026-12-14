package report

import (
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/run"
)

func TestRawBallotRejectionDetailRendersFromExactParseEvidence(t *testing.T) {
	for _, detail := range []string{"raw ballot exceeds captured whole-ballot limits (major-effort selections: 3 > 2; boundary amendments: 2 > 1)", "raw ballot finding order differs at 0", "untrusted `detail`\nnext line"} {
		t.Run(detail, func(t *testing.T) {
			f := newFixture()
			parse := f.blobs.put(map[string]any{"parsed": false, "outcome": "canonical_invalid", "error": detail})
			attempt := f.blobs.put(map[string]any{"attempt_schema": "chorus-review.inference-attempt.v2", "task_ref": "framing-ballot-000004", "context_ref": "framing_ballot.v2", "role": "systems_architect", "target_ref": "plan", "availability": "provider_content", "parse_status": "malformed", "parse_fact_ref": parse})
			state := cloneState(f.state)
			state.Steps = append(state.Steps, run.StepState{StepRef: "framing_ballots", StageRef: "framing", Status: "awaiting_input", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{{ArtifactType: "chorus-review.inference-attempt.v2", Content: attempt}}, Outputs: []run.ArtifactRef{}, Diagnostics: []run.ArtifactRef{}})
			data, err := renderProjection(f.snapshot(state, false))
			if err != nil || !strings.Contains(string(data), "Ballot rejection: "+md(detail)) || !strings.Contains(string(data), "parse fact") {
				t.Fatalf("exact safe diagnostic is missing: %v\n%s", err, data)
			}
		})
	}
}
