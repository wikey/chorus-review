package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

func (problemPortfolioRecordedBindingV8) prepareOperatorPresentation(reader *store.Store, state State, log ReducedRunLog, description OperationDescription) (preparedOperatorPresentation, error) {
	fail := func(err error) (preparedOperatorPresentation, error) { return preparedOperatorPresentation{}, err }
	resolution, err := operatorPresentationResolution(reader, state, description)
	if err != nil {
		return fail(err)
	}
	current, exists := log.Steps["framing_portfolio"]
	if !exists {
		return fail(errors.New("portfolio lacks completed counsel handoff"))
	}
	var inputs []ArtifactRef
	if len(current.Inputs) < current.ExpectedInputs {
		counsel := stepByRef(&state, "framing_counsel")
		if counsel == nil {
			return fail(errors.New("portfolio start Counsel is unavailable"))
		}
		waveRef, found := publishedStepOutput(counsel, "chorus-review.counsel-wave.v1")
		if !found {
			return fail(errors.New("portfolio start Counsel wave is unavailable"))
		}
		wave, err := readJSON[counselWaveResultV8](reader, waveRef)
		if err != nil {
			return fail(err)
		}
		inputs, err = counselPortfolioInputsV8(counsel, wave, waveRef)
		if err != nil {
			return fail(err)
		}
	}
	views, err := readProblemPortfolioOriginV8(reader, state, resolution)
	if err != nil {
		return fail(err)
	}
	var display store.ContentRef
	for _, prompt := range resolution.PromptBindings {
		if prompt.PromptKind == catalog.PromptKindRemediationPortfolioDisplay {
			display = prompt.Content
		}
	}
	if display.BlobRef == "" {
		return fail(errors.New("portfolio display is not captured"))
	}
	response, _, err := capturedForwardSchema(reader, resolution, "problem-portfolio-response-v1")
	if err != nil {
		return fail(err)
	}
	id := fmt.Sprintf("interaction-%06d", state.Run.NextInteractionNumber)
	brief := problemPortfolioBriefWireV1{Schema: problemPortfolioBriefV1, InteractionRef: id, StageRef: "framing", StepRef: "framing_portfolio", Family: "framing_portfolio", Origin: views.Origin, OriginRoot: views.OriginRoot, QuestionContext: views.QuestionContext, PresentedFindings: views.PresentedFindings, Contributions: views.Contributions, Actions: []string{"authorize_base_refinement", "authorize_complete_portfolio", "stop"}, DisplayPrompt: display, ResponseSchema: response}
	blob, err := prepareWaveJSON(brief)
	if err != nil {
		return fail(err)
	}
	return preparedOperatorPresentation{InteractionID: id, Inputs: inputs, Blobs: []wavePreparedBlob{blob}, Brief: blob.Ref}, nil
}
