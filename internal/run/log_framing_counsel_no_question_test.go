package run

import (
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
)

func TestCompositionCounselNoQuestionConsumesFactsOnly(t *testing.T) {
	check := func(t *testing.T, root, installed, path string, prior State, _ semanticQuestionBriefV1) {
		// One-invocation boundary semantics: a cap-zero Questions result leaves
		// no Questions interaction, so the same invocation that produced it
		// dispatches Counsel and lands on the portfolio boundary.
		step := stepByRef(&prior, "framing_counsel")
		if step == nil || step.Status != "completed" || len(step.Attempts) == 0 || step.Inputs[0].ArtifactType != rawBallotWaveV2Type || stepByRef(&prior, "framing_questions") != nil || prior.PendingInteraction == nil {
			t.Fatalf("cap-zero Questions invented an answer: %+v", step)
		}
		for _, input := range step.Inputs {
			if input.ArtifactType == deliberate.SemanticAnswerPacketV1Schema {
				t.Fatal("empty Questions Counsel invented an answer packet")
			}
		}
	}
	exerciseCompositionLegacyCutoverWithAction(t, 0, false, false, "", check)
}
