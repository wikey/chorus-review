package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/store"
)

// An initial call step can reopen between recording its start and its root
// inputs. The source stages must be complete, and no call or output may exist.
func isTornOptionsCallStartV8(log ReducedRunLog, stepRef string, step ReducedLogStep) bool {
	count := 3
	if stepRef == "options_evaluate" {
		count = 4
	} else if stepRef != "options_generate" {
		return false
	}
	if step.Stage != "options" || step.Status != "open" || step.ExpectedInputs != count || len(step.Inputs) >= count || len(step.Attempts) != 0 || len(step.Outputs) != 0 {
		return false
	}
	for _, attempt := range log.Attempts {
		if attempt.Step == stepRef {
			return false
		}
	}
	input := log.Steps["options_input"]
	if input.Status != "closed" || input.Outcome != "completed" {
		return false
	}
	if stepRef == "options_evaluate" {
		generation := log.Steps["options_generate"]
		if generation.Status != "closed" || generation.Outcome != "completed" {
			return false
		}
	}
	return true
}

// Published roots stay in place. Only missing roots are taken from completed
// source stages, and their content is read later if new calls need it.
func (s Service) ensureOptionsCallRootsV8(writer *store.RunWriter, reader *store.Store, dir string, state State, stepRef string) error {
	count := 3
	if stepRef == "options_evaluate" {
		count = 4
	}
	first := 0
	step := stepByRef(&state, stepRef)
	if step != nil {
		first = len(step.Inputs)
		if first >= count {
			return nil
		}
	}
	roots := make([]ArtifactRef, count)
	if first < 3 {
		input := stepByRef(&state, "options_input")
		if input == nil || input.Status != "completed" {
			return errors.New("Options generation lacks a directly completed input selection")
		}
		for i, kind := range []string{optionsFrameV2, problemOptionsOutcomeV1} {
			if i < first {
				continue
			}
			ref, ok := publishedStepOutput(input, kind)
			if !ok {
				return errors.New("Options initial roots lack published " + kind)
			}
			roots[i] = ArtifactRef{kind, ref}
		}
		for _, input := range input.Inputs {
			if input.ArtifactType == "chorus-review.cue-response.v2" {
				roots[2] = input
				break
			}
		}
		if roots[2].Content.BlobRef == "" {
			return errors.New("Options initial roots lack their accepted answer")
		}
	}
	if count == 4 {
		generation := stepByRef(&state, "options_generate")
		if generation == nil || generation.Status != "completed" {
			return errors.New("Options evaluation lacks completed generation wave")
		}
		ref, ok := publishedStepOutput(generation, optionsGenerationWaveV2)
		if !ok {
			return errors.New("Options evaluation lacks published generation wave")
		}
		roots[3] = ArtifactRef{optionsGenerationWaveV2, ref}
	}
	if step == nil {
		return ensureStageStartedRunLogV2(writer, reader, dir, s.now()(), "options", stepRef, roots...)
	}
	return emitAddedStepInputsRunLogV2(writer, reader, dir, s.now()(), "options", stepRef, first, roots[first:])
}
