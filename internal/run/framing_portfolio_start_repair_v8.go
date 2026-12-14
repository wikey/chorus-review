package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/store"
)

// A torn portfolio start projects the missing input suffix from the published
// Counsel wave. Its existing prefix and the wave's admitted bindings stand.
func (s Service) repairFramingPortfolioStartV8(writer *store.RunWriter, reader *store.Store, runDir string, state State, resolution ConfigurationResolutionV8) error {
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return err
	}
	current, exists := producer.state.Steps["framing_portfolio"]
	if !exists {
		return errors.New("portfolio start is unavailable")
	}
	if len(current.Inputs) >= current.ExpectedInputs {
		return nil
	}
	state = stateFromReducedRunLogV2(producer.state)
	counsel := stepByRef(&state, "framing_counsel")
	if counsel == nil {
		return errors.New("portfolio start Counsel is unavailable")
	}
	waveRef, found := publishedStepOutput(counsel, "chorus-review.counsel-wave.v1")
	if !found {
		return errors.New("portfolio start Counsel wave is unavailable")
	}
	wave, err := readJSON[counselWaveResultV8](reader, waveRef)
	if err != nil {
		return err
	}
	inputs, err := counselPortfolioInputsV8(counsel, wave, waveRef)
	if err != nil {
		return err
	}
	if len(current.Inputs) >= len(inputs) {
		return nil
	}
	return emitAddedStepInputsRunLogV2(writer, reader, runDir, s.now()(), "framing", "framing_portfolio", len(current.Inputs), inputs[len(current.Inputs):])
}
