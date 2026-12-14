package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/store"
)

func framingQuestionsInputsV8(reader *store.Store, ballot StepState, waveRef store.ContentRef) ([]ArtifactRef, error) {
	if len(ballot.Inputs) < 2 {
		return nil, errors.New("Questions handoff lacks its recorded ballot inputs")
	}
	wave, err := readJSON[rawBallotWaveV2](reader, waveRef)
	if err != nil {
		return nil, err
	}
	inputs := []ArtifactRef{ballot.Inputs[0], ballot.Inputs[1], {"chorus-review.review-record.v2", wave.ApprovedRosterRef}, {rawBallotWaveV2Type, waveRef}}
	for _, ref := range wave.BallotRefs {
		inputs = append(inputs, ArtifactRef{rawFindingBallotV2Type, ref})
	}
	return inputs, nil
}
