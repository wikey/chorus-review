package run

import (
	"errors"
	"github.com/wikey/chorus-review/internal/store"
)

// Select the logged publication of the completed owner. Its contents are
// admitted data, not another opportunity to prove the producer's bindings.
func readOptionsCompletedFramingV8(reader *store.Store, log ReducedRunLog, state State) (framingOutputWireV2, store.ContentRef, error) {
	var zero framingOutputWireV2
	owner := "framing_portfolio"
	step := stepByRef(&state, owner)
	closed, ok := log.Steps[owner]
	if !ok || step == nil || step.Status != "completed" || closed.Status != "closed" || closed.Outcome != "completed" {
		return zero, store.ContentRef{}, errors.New("Options input needs a completed framing owner")
	}
	ref, found := publishedStepOutput(step, framingOutputV2)
	if !found {
		return zero, store.ContentRef{}, errors.New("Options input framing output is unavailable")
	}
	output, err := readJSON[framingOutputWireV2](reader, ref)
	if err != nil {
		return zero, store.ContentRef{}, err
	}
	if output.PortfolioRef == nil {
		return zero, store.ContentRef{}, errors.New("Options input portfolio data is unavailable")
	}
	return output, ref, nil
}

func optionsFramingOriginV8(state State, output framingOutputWireV2) (origin string, originRoot store.ContentRef, presentedWork store.ContentRef, err error) {
	counsel := stepByRef(&state, "framing_counsel")
	if counsel == nil {
		return "", store.ContentRef{}, store.ContentRef{}, errors.New("Options input Counsel data is unavailable")
	}
	wave, found := publishedStepOutput(counsel, "chorus-review.counsel-wave.v1")
	if !found {
		return "", store.ContentRef{}, store.ContentRef{}, errors.New("Options input Counsel wave is unavailable")
	}
	return problemOriginCounselV1, wave, *output.PortfolioRef, nil
}
