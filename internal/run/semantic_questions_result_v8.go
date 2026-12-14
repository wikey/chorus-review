package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

func prepareSemanticQuestionContextV8(reader *store.Store, state State, resolution ConfigurationResolutionV8) (semanticQuestionPresentationWireV1, wavePreparedBlob, error) {
	var facts semanticQuestionPresentationWireV1
	step := stepByRef(&state, "framing_questions")
	if step == nil {
		return facts, wavePreparedBlob{}, errors.New("Questions context lacks its current owner")
	}
	questionnaire, present := publishedStepOutput(step, catalog.SemanticQuestionsArtifactType)
	if !present || resolution.EffectiveProfile.QuestionMaxImmediate == nil {
		return facts, wavePreparedBlob{}, errors.New("Questions presentation lacks its admitted result or captured cap")
	}
	payload, err := readJSON[deliberate.SemanticQuestionsV1](reader, questionnaire)
	if err != nil {
		return facts, wavePreparedBlob{}, err
	}
	facts = semanticQuestionPresentationWireV1{Schema: semanticQuestionPresentationV1, QuestionnaireRef: questionnaire, PresentedQuestionRefs: []string{}}
	for _, input := range step.Inputs {
		if input.ArtifactType == rawBallotWaveV2Type {
			facts.BallotWaveRef = input.Content
			break
		}
	}
	for i, question := range payload.Questions {
		if i >= *resolution.EffectiveProfile.QuestionMaxImmediate {
			break
		}
		facts.PresentedQuestionRefs = append(facts.PresentedQuestionRefs, question.QuestionRef)
	}
	blob, err := prepareWaveJSON(facts)
	return facts, blob, err
}

func (semanticQuestionRecordedBindingV8) prepareWaveReaderOutput(reader *store.Store, state State, log ReducedRunLog, position wavePosition, kind string) (ArtifactRef, []wavePreparedBlob, error) {
	if kind != semanticQuestionPresentationV1 {
		return ArtifactRef{}, nil, errors.New("Questions lacks its requested reader publication")
	}
	if ref, present := publishedStepOutput(position.Owner, kind); present {
		return ArtifactRef{kind, ref}, nil, nil
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		return ArtifactRef{}, nil, err
	}
	_, blob, err := prepareSemanticQuestionContextV8(reader, state, resolution)
	return ArtifactRef{kind, blob.Ref}, []wavePreparedBlob{blob}, err
}
