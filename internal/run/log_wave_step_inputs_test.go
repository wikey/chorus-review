package run

import (
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestPlannedStepAndWaveAddedInputsStayInOriginalOrder(t *testing.T) {
	// Current v3 splits the old combined Framing/Options steps into real owners.
	testCompositionChorusOptionsInput(t, true, func(t *testing.T, _, _, path string, _ store.ContentRef) {
		state := readRunState(t, path)
		reader := mustReader(t, path)
		logged, err := reader.ReadRunLogV2(path)
		if err != nil || logged.FirstUnreadable != nil {
			t.Fatal("admit actual current prefix", err)
		}
		computed, err := ReduceRunLog(logged.Entries)
		if err != nil {
			t.Fatal(err)
		}
		ordered := []string{}
		for _, step := range state.Steps {
			ordered = append(ordered, step.StepRef)
			if !reflect.DeepEqual(computed.Steps[step.StepRef].Inputs, step.Inputs) {
				t.Fatal("recorded input order changed", step.StepRef)
			}
		}
		if !reflect.DeepEqual(computed.StepOrder, ordered) {
			t.Fatal("planned step changed original order")
		}
		planned, framingStart, optionsStart, optionsInteraction, added := 0, 0, 0, 0, 0
		for index, entry := range logged.Entries {
			if entry.StepRef == nil {
				continue
			}
			step := *entry.StepRef
			if entry.Kind == "step_planned" && step == "framing_input" {
				planned = entry.Sequence
			}
			if entry.Kind == "stage_started" && step == "framing_input" {
				framingStart = entry.Sequence
			}
			if entry.Kind == "stage_started" && step == "options_input" {
				optionsStart = entry.Sequence
			}
			if entry.Kind == "interaction_requested" && step == "options_input" {
				optionsInteraction = entry.Sequence
			}
			if entry.Kind == "step_inputs_recorded" && step == "framing_ballots" {
				added++
			}
			if entry.Kind != "step_inputs_recorded" && entry.Kind != "stage_started" {
				continue
			}
			prefix, err := ReduceRunLog(logged.Entries[:index+1])
			if err != nil {
				t.Fatal(err)
			}
			captured := prefix.Steps[step].Inputs
			final := stepByRef(&state, step)
			if final == nil || len(final.Inputs) < len(captured) || !reflect.DeepEqual(final.Inputs[:len(captured)], captured) {
				t.Fatal("published prefix/batch was reordered or replaced", step, entry.Sequence)
			}
		}
		if planned == 0 || framingStart <= planned || optionsStart <= framingStart || optionsInteraction <= optionsStart || added == 0 {
			t.Fatalf("current planned/wave-added/no-call order: planned=%d framing=%d options=%d interaction=%d batches=%d", planned, framingStart, optionsStart, optionsInteraction, added)
		}
		input := stepByRef(&state, "options_input")
		if input == nil || input.Status != "completed" || len(input.Attempts) != 0 {
			t.Fatal("no-call Options input invented model attempts")
		}
		// One-invocation semantics: the same cue dispatches the distinct
		// generation owner after the no-call input completes.
		generate := stepByRef(&state, "options_generate")
		if generate == nil || generate.Status != "completed" || len(generate.Attempts) == 0 {
			t.Fatal("Options generation owner missing after the one-invocation cue")
		}
	})
}
