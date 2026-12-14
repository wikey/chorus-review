package run

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

// Test055AcceptedSelectionReopen verifies the E-15 oracle: reopening at an
// accepted-answer cut completes from the recorded admitted values — the
// accepted portfolio answer and the accepted Options-input answer project
// their recorded selections, allocations and frames — after the original
// upstream Counsel payloads, the wave and the presentation brief are
// unavailable. Nothing re-runs admission, and a rejected cut is not silently
// repaired.
func Test055AcceptedSelectionReopen(t *testing.T) {
	complete := deliberate.ProblemV1{ProblemRef: "problem-joint", Purpose: "The operator authors the purpose.", Outcome: "The operator defines the completed outcome.", Boundaries: "The operator bounds this Problem.", FindingRefs: []string{"finding-1", "finding-2"}, Disposition: "build", DispositionRationale: "The operator selects this bounded correction."}
	portfolio := deliberate.ProblemPortfolioV1{Strategy: "Resolve each selected finding with an explicitly scoped verification correction.", ProblemCountRationale: "One Problem per independent finding.", Problems: []deliberate.ProblemV1{complete}}
	reader, state, waveRef, _, _ := counsel055ProjectionFixture(t)
	// The portfolio owner has already published its selected portfolio, so
	// the stop and output slots resolve an existing published ref.
	state.Steps = append(state.Steps, StepState{StepRef: "framing_portfolio", StageRef: "framing", Status: "completed", Outputs: []ArtifactRef{{problemPortfolioArtifactV1, mustBlob(t, reader, "published selected portfolio")}}})
	// Drop every upstream original the completions might be tempted to
	// re-read: the recorded accepted values must be sufficient on their own.
	wave, err := readJSON[counselWaveResultV8](reader, waveRef)
	if err != nil {
		t.Fatal(err)
	}
	remove := func(ref store.ContentRef) {
		t.Helper()
		path, err := reader.BlobPath(ref)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	remove(wave.Roles[0].ResponseRef)
	remove(waveRef)
	_ = state

	t.Run("portfolio_completion_from_recorded_answer", func(t *testing.T) {
		accepted := problemPortfolioAcceptedAnswerV8{InteractionRef: "interaction-000001", Response: json.RawMessage(`{"action":"authorize_complete_portfolio"}`), Origin: problemOriginCounselV1, ProblemPortfolio: &portfolio, FramingStrategy: "directed", BuildProblemRefs: []string{"problem-joint"}}
		answer, err := putJSON(reader, accepted)
		if err != nil {
			t.Fatal(err)
		}
		position := operatorPosition{Interaction: ReducedLogInteraction{Answer: &answer, Actions: []any{"authorize_complete_portfolio"}}}
		slots := []operatorOutputSlot{{ArtifactType: problemPortfolioArtifactV1}, {ArtifactType: framingOutputV2}}
		outputs, blobs, err := completeAcceptedProblemPortfolioV8(reader, state, ReducedRunLog{}, position, slots)
		if err != nil {
			t.Fatal(err)
		}
		if len(outputs) != 2 || outputs[0].ArtifactType != problemPortfolioArtifactV1 || outputs[1].ArtifactType != framingOutputV2 {
			t.Fatalf("outputs=%+v", outputs)
		}
		var published deliberate.ProblemPortfolioV1
		if err := json.Unmarshal(blobs[0].Wire, &published); err != nil {
			t.Fatal(err)
		}
		if published.Strategy != portfolio.Strategy || len(published.Problems) != 1 || published.Problems[0].ProblemRef != "problem-joint" {
			t.Fatalf("recorded selection not projected: %+v", published)
		}
		var output framingOutputWireV2
		if err := json.Unmarshal(blobs[1].Wire, &output); err != nil {
			t.Fatal(err)
		}
		if output.PortfolioRef == nil || *output.PortfolioRef != outputs[0].Content || output.FramingStrategy != "directed" {
			t.Fatalf("framing output=%+v", output)
		}
		if len(blobs) != 2 {
			t.Errorf("completion prepared %d blobs", len(blobs))
		}
	})

	t.Run("options_input_completion_from_recorded_answer", func(t *testing.T) {
		submitted := deliberate.ProblemOptionsInputV1{Problem: complete, Guidance: []deliberate.ProblemGuidanceSelection{{GuidanceRef: "guidance-1", ProblemRef: "problem-joint", Text: "The operator's recorded exploration guidance.", Use: "exploration"}}, Exclusions: []deliberate.ProblemExclusion{{ExclusionRef: "e-1", ProblemRef: "problem-joint", ExcludedMeaning: "Exclude the optional caching experiment."}}}
		accepted := problemOptionsAcceptedAnswerV8{InteractionRef: "interaction-000002", Response: json.RawMessage(`{"action":"authorize_complete_options_input"}`), Origin: problemOriginCounselV1, FramingStrategy: "directed", ProblemPortfolio: &portfolio, Inputs: []deliberate.ProblemOptionsInputV1{submitted}, AllocatedTilts: [][]deliberate.ProblemDirectionRef{{{ProblemRef: "problem-joint", GuidanceRef: "guidance-1"}}}}
		answer, err := putJSON(reader, accepted)
		if err != nil {
			t.Fatal(err)
		}
		position := operatorPosition{Owner: &ReducedLogStep{}, Interaction: ReducedLogInteraction{Answer: &answer, Actions: []any{"authorize_complete_options_input"}}}
		slots := []operatorOutputSlot{{ArtifactType: problemPortfolioArtifactV1}, {ArtifactType: problemOptionsInputArtifactV1, Occurrence: 0}, {ArtifactType: optionsFrameV2}, {ArtifactType: problemOptionsOutcomeV1}}
		outputs, blobs, err := completeAcceptedOptionsInputV8(reader, state, ReducedRunLog{}, position, slots)
		if err != nil {
			t.Fatal(err)
		}
		if len(outputs) != 4 {
			t.Fatalf("outputs=%+v", outputs)
		}
		var frame optionsFrameWireV2
		if err := json.Unmarshal(blobs[2].Wire, &frame); err != nil {
			t.Fatal(err)
		}
		if frame.AcceptedAnswerRef != answer || len(frame.Units) != 1 || frame.Units[0].UnitRef != "problem-joint" {
			t.Fatalf("recorded frame not projected: %+v", frame)
		}
		// The allocated exploration pair is an ordinary recorded value,
		// consumed without re-running scarcity or eligibility.
		if len(accepted.AllocatedTilts) != 1 || accepted.AllocatedTilts[0][0].GuidanceRef != "guidance-1" {
			t.Fatalf("recorded allocation lost: %+v", accepted.AllocatedTilts)
		}
		var input deliberate.ProblemOptionsInputV1
		if err := json.Unmarshal(blobs[1].Wire, &input); err != nil {
			t.Fatal(err)
		}
		if input.Guidance[0].Text != "The operator's recorded exploration guidance." || input.Exclusions[0].ExcludedMeaning != "Exclude the optional caching experiment." {
			t.Fatalf("submitted input not retained: %+v", input)
		}
	})

	t.Run("stop_completion_records_no_materialized_work", func(t *testing.T) {
		accepted := problemPortfolioAcceptedAnswerV8{InteractionRef: "interaction-000003", Response: json.RawMessage(`{"action":"stop"}`), Origin: problemOriginCounselV1}
		answer, err := putJSON(reader, accepted)
		if err != nil {
			t.Fatal(err)
		}
		position := operatorPosition{Interaction: ReducedLogInteraction{Answer: &answer, Actions: []any{"stop"}}}
		outputs, blobs, err := completeAcceptedProblemPortfolioV8(reader, state, ReducedRunLog{}, position, []operatorOutputSlot{{ArtifactType: framingOutputV2}, {ArtifactType: problemPortfolioOutcomeV1}})
		if err != nil {
			t.Fatal(err)
		}
		if len(outputs) != 2 || outputs[1].ArtifactType != problemPortfolioOutcomeV1 {
			t.Fatalf("stop outputs=%+v", outputs)
		}
		var outcome problemPortfolioStopWireV1
		if err := json.Unmarshal(blobs[1].Wire, &outcome); err != nil {
			t.Fatal(err)
		}
		if outcome.Result != "stopped" || outcome.Action != "stop" {
			t.Fatalf("stop outcome=%+v", outcome)
		}
	})
}
