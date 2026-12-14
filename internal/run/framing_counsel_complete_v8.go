package run

import (
	"errors"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

// The published wave supplies addresses. Counsel's recorded inputs retain the
// question and answer artifact types for both initial and repaired handoffs.
func counselPortfolioInputsV8(counsel *StepState, wave counselWaveResultV8, waveRef store.ContentRef) ([]ArtifactRef, error) {
	if len(counsel.Inputs) == 0 || wave.PacketRef != nil && len(counsel.Inputs) < 2 {
		return nil, errors.New("Counsel portfolio handoff lacks its recorded question input types")
	}
	inputs := []ArtifactRef{{counsel.Inputs[0].ArtifactType, wave.FactsRef}}
	if wave.PacketRef != nil {
		inputs = append(inputs, ArtifactRef{counsel.Inputs[1].ArtifactType, *wave.PacketRef})
	}
	inputs = append(inputs, ArtifactRef{"chorus-review.review-record.v2", wave.ApprovedRosterRef}, ArtifactRef{"chorus-review.counsel-wave.v1", waveRef})
	for _, role := range wave.Roles {
		inputs = append(inputs, ArtifactRef{catalog.ProblemCounselArtifactType, role.ResponseRef})
	}
	return inputs, nil
}
