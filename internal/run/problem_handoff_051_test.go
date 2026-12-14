package run

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

// Test051ProblemAuthoringCompletionProjection witnesses the native Problem
// authoring correction boundary at unit level. The synthetic reduced-log
// fixtures are artificial: they carry only the effects this boundary owns.
// Publication and terminal effects are exercised, but these are not managed
// model journeys. Real native evidence is owed after the asset tranche.
func Test051ProblemAuthoringCompletionProjection(t *testing.T) {
	fixed := time.Unix(100, 0)
	shape, err := productschema.Read("options-frame-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	problemShape, err := productschema.Read("problem-options-input-response-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}

	// runFixture builds one admitted run prefix without any framing history.
	runFixture := choiceRunFixture
	// answerOptionsInput presents and answers the retained Options cue from a
	// hand-built accepted answer blob. The presented brief ref deliberately
	// names no stored blob: the answered event alone must reach the answer.
	answerOptionsInput := func(t *testing.T, writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, answer problemOptionsAcceptedAnswerV8, action string, published []ArtifactRef) store.ContentRef {
		t.Helper()
		outputRef, err := reader.PutBlob([]byte("framing-output"))
		if err != nil {
			t.Fatal(err)
		}
		if err = ensureStageStartedRunLogV2(writer, reader, runDir, at, "options", "options_input", ArtifactRef{framingOutputV2, outputRef}); err != nil {
			t.Fatal(err)
		}
		if len(published) > 0 {
			if err = emitAddedStepOutputsRunLogV2(writer, reader, runDir, at, "options", "options_input", 0, published); err != nil {
				t.Fatal(err)
			}
		}
		briefRef, err := reader.PutBlob([]byte("unused presentation bytes"))
		if err != nil {
			t.Fatal(err)
		}
		if err = appendAdmittedRunLogV2(writer, reader, runDir, at, "interaction_requested", stringPtr("options"), stringPtr("options_input"), []store.ContentRef{briefRef}, map[string]any{"interaction_id": "interaction-000001", "revision": 1, "presentation": "options_input"}); err != nil {
			t.Fatal(err)
		}
		answer.FramingOutputRef = outputRef
		answer.InteractionRef = "interaction-000001"
		answer.FramingInputRef = mustBlob(t, reader, "framing-input")
		answer.SelectionRef = mustBlob(t, reader, "selection")
		answer.ConfigurationRef = mustBlob(t, reader, "configuration")
		canonical, err := json.Marshal(answer)
		if err != nil {
			t.Fatal(err)
		}
		answerRef, err := reader.PutBlob(canonical)
		if err != nil {
			t.Fatal(err)
		}
		if err = emitAnsweredInteractionRunLogV2(writer, reader, runDir, at, "options", "options_input", "interaction-000001", action, answerRef); err != nil {
			t.Fatal(err)
		}
		return answerRef
	}

	// Synthetic unavailable old schema: accepted-answer completion must not
	// fetch it. The real schema above remains the test's publication oracle.
	schemaBlob := func(t *testing.T, reader *store.Store) store.ContentRef {
		return store.ContentRef{BlobRef: "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff", ByteLength: 1}
	}

	t.Run("torn Options start reopens from the logged Problem portfolio", func(t *testing.T) {
		owner := "framing_portfolio"
		writer, reader, runDir := runFixture(t)
		root := mustBlob(t, reader, "published framing output")
		if err := ensureStageStartedRunLogV2(writer, reader, runDir, fixed, "framing", owner); err != nil {
			t.Fatal(err)
		}
		if err := emitAddedStepOutputsRunLogV2(writer, reader, runDir, fixed, "framing", owner, 0, []ArtifactRef{{framingOutputV2, root}}); err != nil {
			t.Fatal(err)
		}
		if err := appendAdmittedRunLogV2(writer, reader, runDir, fixed, "stage_finished", stringPtr("framing"), &owner, []store.ContentRef{root}, map[string]string{"stage": "framing", "step": owner, "outcome": "completed"}); err != nil {
			t.Fatal(err)
		}
		if err := appendAdmittedRunLogV2(writer, reader, runDir, fixed, "stage_started", stringPtr("options"), stringPtr("options_input"), []store.ContentRef{}, map[string]any{"stage": "options", "step": "options_input", "initial_input_count": 1}); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		writer, err := store.OpenRunWriter(runDir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = writer.Close() })
		if _, err = runLogProducerFor(writer, reader, runDir); err != nil {
			t.Fatalf("%s torn start refused: %v", owner, err)
		}
		if err = emitAddedStepInputsRunLogV2(writer, reader, runDir, fixed, "options", "options_input", 0, []ArtifactRef{{framingOutputV2, root}}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("torn portfolio start projects the admitted wave and preserves its prefix", func(t *testing.T) {
		writer, reader, runDir := runFixture(t)
		wave := counselWaveResultV8{Schema: "admitted-wave-marker", FactsRef: mustBlob(t, reader, "facts"), ApprovedRosterRef: mustBlob(t, reader, "roster"), Roles: []counselRoleResultV8{{RoleID: "role", ResponseRef: mustBlob(t, reader, "response")}}}
		waveRef, err := putJSON(reader, wave)
		if err != nil {
			t.Fatal(err)
		}
		if err = ensureStageStartedRunLogV2(writer, reader, runDir, fixed, "framing", "framing_counsel", ArtifactRef{semanticQuestionPresentationV1, wave.FactsRef}); err != nil {
			t.Fatal(err)
		}
		if err = emitAddedStepOutputsRunLogV2(writer, reader, runDir, fixed, "framing", "framing_counsel", 0, []ArtifactRef{{"chorus-review.counsel-wave.v1", waveRef}}); err != nil {
			t.Fatal(err)
		}
		if err = appendAdmittedRunLogV2(writer, reader, runDir, fixed, "stage_finished", stringPtr("framing"), stringPtr("framing_counsel"), []store.ContentRef{waveRef}, map[string]string{"stage": "framing", "step": "framing_counsel", "outcome": "completed"}); err != nil {
			t.Fatal(err)
		}
		if err = appendAdmittedRunLogV2(writer, reader, runDir, fixed, "stage_started", stringPtr("framing"), stringPtr("framing_portfolio"), []store.ContentRef{}, map[string]any{"stage": "framing", "step": "framing_portfolio", "initial_input_count": 4}); err != nil {
			t.Fatal(err)
		}
		// Artificial admitted prefix, intentionally different from a newly
		// reconstructed prefix. Repair appends missing effects only.
		prefix := ArtifactRef{"admitted-prefix", mustBlob(t, reader, "prefix")}
		if err = appendAdmittedRunLogV2(writer, reader, runDir, fixed, "step_inputs_recorded", stringPtr("framing"), stringPtr("framing_portfolio"), []store.ContentRef{prefix.Content}, map[string]any{"step": "framing_portfolio", "first_index": 0, "inputs": []ArtifactRef{prefix}}); err != nil {
			t.Fatal(err)
		}
		if err = (Service{Now: func() time.Time { return fixed }}).repairFramingPortfolioStartV8(writer, reader, runDir, State{}, ConfigurationResolutionV8{}); err != nil {
			t.Fatal(err)
		}
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		inputs := producer.state.Steps["framing_portfolio"].Inputs
		if len(inputs) != 4 || inputs[0] != prefix || inputs[2].Content != waveRef || inputs[3].Content != wave.Roles[0].ResponseRef {
			t.Fatalf("admitted prefix or projected suffix lost: %+v", inputs)
		}
	})

	t.Run("source projection preserves equal-body role identity and original bytes", func(t *testing.T) {
		reader, _, err := store.OpenWriter(t.TempDir() + "/store")
		if err != nil {
			t.Fatal(err)
		}
		original := []byte(`{"units":[],"original_marker":[]}`)
		payloadRef, err := reader.PutBlob(original)
		if err != nil {
			t.Fatal(err)
		}
		var payload deliberate.ProblemCounselV2
		if err = json.Unmarshal(original, &payload); err != nil {
			t.Fatal(err)
		}
		// Synthetic admitted extra field: the complete original is displayed,
		// rather than re-encoded through a narrower Go struct or re-admitted.
		first, err := presentProblemCounselContributionV2(counselRoleResultV8{RoleID: "first", AdmissionRef: mustBlob(t, reader, "first admission"), ResponseRef: payloadRef}, payload, original)
		if err != nil {
			t.Fatal(err)
		}
		second, err := presentProblemCounselContributionV2(counselRoleResultV8{RoleID: "second", AdmissionRef: mustBlob(t, reader, "second admission"), ResponseRef: payloadRef}, payload, original)
		if err != nil || first.ContributionRef == second.ContributionRef || first.PayloadRef != second.PayloadRef || !bytes.Equal(first.Payload, original) || !bytes.Equal(second.Payload, original) {
			t.Fatalf("original contribution identity or bytes lost: %+v %+v %v", first, second, err)
		}
	})

	t.Run("fresh domain decoder uses the canonical schema and keeps explicit empty arrays", func(t *testing.T) {
		reader, _, err := store.OpenWriter(t.TempDir() + "/store")
		if err != nil {
			t.Fatal(err)
		}
		outputRef, err := reader.PutBlob([]byte("framing-output"))
		if err != nil {
			t.Fatal(err)
		}
		outputWire, err := json.Marshal(outputRef)
		if err != nil {
			t.Fatal(err)
		}
		prefix := `{"response_schema":"chorus-review.problem-options-input-response.v1","framing_output_ref":` + string(outputWire) + `,"action":`
		// The no-build response keeps its explicit empty submitted-input list
		// on the wire: [] selects nothing, not every submitted input.
		noBuild := []byte(prefix + `"authorize_complete_options_input","portfolio":{"strategy":"S","problem_count_rationale":"R","problems":[{"problem_ref":"problem-v1-1","purpose":"p","outcome":"o","boundaries":"b","finding_refs":["f-1"],"disposition":"defer","disposition_rationale":"why"}]},"inputs":[]}`)
		response, err := deliberate.DecodeProblemOptionsInput(noBuild, problemShape)
		if err != nil {
			t.Fatal(err)
		}
		if response.Action != "authorize_complete_options_input" || response.ResponseSchema != deliberate.ProblemOptionsInputResponseV1Schema || len(response.Inputs) != 0 {
			t.Fatalf("canonical no-build response lost its explicit empty input list: %+v %v", response, err)
		}
		stop, err := deliberate.DecodeProblemOptionsInput([]byte(prefix+`"stop"}`), problemShape)
		if err != nil || stop.Action != "stop" || len(stop.Inputs) != 0 {
			t.Fatalf("canonical stop response was not admitted: %+v %v", stop, err)
		}
		if _, err = deliberate.DecodeProblemOptionsInput([]byte(`{"response_schema":"chorus-review.problem-options-input-response.v1","action":"stop"}`), problemShape); err == nil {
			t.Fatal("response without its framing output passed the canonical schema")
		}
	})

	t.Run("accepted answer blob preserves raw bytes and normalized work", func(t *testing.T) {
		reader, _, err := store.OpenWriter(t.TempDir() + "/store")
		if err != nil {
			t.Fatal(err)
		}
		raw := []byte(`{"response_schema":"chorus-review.problem-options-input-response.v1","framing_output_ref":{"blob_ref":"sha256:0000000000000000000000000000000000000000000000000000000000000000","byte_length":1},"action":"authorize_complete_options_input","inputs":[],"guidance":[]}`)
		portfolio := deliberate.ProblemPortfolioV1{Strategy: "strategy", ProblemCountRationale: "rationale", Problems: []deliberate.ProblemV1{}}
		input := deliberate.ProblemOptionsInputV1{Problem: deliberate.ProblemV1{ProblemRef: "problem-v1-1", Purpose: "purpose", Outcome: "outcome", Boundaries: "boundaries", FindingRefs: []string{}, Disposition: "build", DispositionRationale: "why"}, Guidance: []deliberate.ProblemGuidanceSelection{}}
		accepted := problemOptionsAcceptedAnswerV8{CueSchema: "chorus-review.problem-options-input-brief.v1", InteractionRef: "interaction-000001", Response: raw, Origin: problemOriginCounselV1, FramingStrategy: "component_preserving_chorus", ProblemPortfolio: &portfolio, Inputs: []deliberate.ProblemOptionsInputV1{input}, AllocatedTilts: [][]deliberate.ProblemDirectionRef{{}}}
		canonical, err := json.Marshal(accepted)
		if err != nil {
			t.Fatal(err)
		}
		ref, err := reader.PutBlob(canonical)
		if err != nil {
			t.Fatal(err)
		}
		value, err := readJSON[problemOptionsAcceptedAnswerV8](reader, ref)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(value.Response, raw) {
			t.Fatalf("raw response bytes were not preserved: %s", value.Response)
		}
		if !strings.Contains(string(canonical), `"inputs":[]`) || !strings.Contains(string(canonical), `"guidance":[]`) {
			t.Fatal("explicit empty arrays were dropped from the accepted answer blob")
		}
		if value.ProblemPortfolio == nil || len(value.Inputs) != 1 || value.Inputs[0].Problem.ProblemRef != "problem-v1-1" || len(value.AllocatedTilts) != 1 {
			t.Fatalf("normalized admitted work was lost: %+v", value)
		}
	})

	t.Run("completion replays the accepted answer without the original presentation", func(t *testing.T) {
		writer, reader, runDir := runFixture(t)
		at := fixed
		portfolio := deliberate.ProblemPortfolioV1{Strategy: "strategy", ProblemCountRationale: "rationale", Problems: []deliberate.ProblemV1{{ProblemRef: "problem-v1-1", Purpose: "purpose", Outcome: "outcome", Boundaries: "boundaries", FindingRefs: []string{}, Disposition: "build", DispositionRationale: "why"}}}
		input := deliberate.ProblemOptionsInputV1{Problem: portfolio.Problems[0], Guidance: []deliberate.ProblemGuidanceSelection{{GuidanceRef: "g-1", ProblemRef: "problem-v1-1", Text: "explore", Qualifications: []string{}, Use: "exploration"}}}
		pair := deliberate.ProblemDirectionRef{ProblemRef: "problem-v1-1", GuidanceRef: "g-1"}
		accepted := problemOptionsAcceptedAnswerV8{CueSchema: "chorus-review.problem-options-input-brief.v1", Response: []byte(`{"response_schema":"chorus-review.problem-options-input-response.v1","action":"authorize_complete_options_input"}`), Origin: problemOriginCounselV1, FramingStrategy: "component_preserving_chorus", ProblemPortfolio: &portfolio, Inputs: []deliberate.ProblemOptionsInputV1{input}, AllocatedTilts: [][]deliberate.ProblemDirectionRef{[]deliberate.ProblemDirectionRef{pair}}}
		answerRef := answerOptionsInput(t, writer, reader, runDir, at, accepted, "authorize_complete_options_input", nil)
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		state := stateFromReducedRunLogV2(producer.state)
		resolution := ConfigurationResolutionV8{EffectiveProfile: EffectiveProfileV8{FramingStrategy: "component_preserving_chorus"}, DeliberationBinding: []ArtifactRef{{"chorus-review.options-frame-v2.schema", schemaBlob(t, reader)}}}
		if _, err = runStageComponent051(t, Service{Now: func() time.Time { return at }}, context.Background(), writer, reader, runDir, nil, state, resolution, optionsInputOperationDescription()); err != nil {
			t.Fatal(err)
		}
		producer, err = runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		step := producer.state.Steps["options_input"]
		closed := producer.state.Steps["options_input"]
		if step.Status != "closed" || closed.Outcome != "completed" || len(step.Outputs) != 4 || step.Outputs[0].ArtifactType != problemPortfolioArtifactV1 || step.Outputs[1].ArtifactType != problemOptionsInputArtifactV1 || step.Outputs[2].ArtifactType != optionsFrameV2 || step.Outputs[3].ArtifactType != problemOptionsOutcomeV1 {
			t.Fatalf("torn selected suffix was not published once: %+v", step)
		}
		if closed.Result == nil || *closed.Result != step.Outputs[3].Content {
			t.Fatalf("closed result does not name the published outcome")
		}
		frame, err := readJSON[optionsFrameWireV2](reader, step.Outputs[2].Content)
		if err != nil {
			t.Fatal(err)
		}
		frameBytes, err := reader.ReadBlob(step.Outputs[2].Content)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = responsecontract.Validate(shape, frameBytes); err != nil {
			t.Fatalf("published frame is not schema valid: %v", err)
		}
		if len(frame.Units) != 1 || frame.Units[0].UnitRef != "problem-v1-1" || frame.Units[0].ContentRef != step.Outputs[1].Content || frame.Units[0].Origin != "operator_authored" || frame.AcceptedAnswerRef != answerRef || frame.FramingStrategy != "component_preserving_chorus" {
			t.Fatalf("frame unit does not project the submitted Problem input: %+v", frame)
		}
		selected, err := readSelectedOptionsFrameV8(reader, producer.state, stateFromReducedRunLogV2(producer.state), resolution)
		if err != nil {
			t.Fatal(err)
		}
		if len(selected.Contents) != 1 || selected.Contents[0].Problem.ProblemRef != "problem-v1-1" || len(selected.AllocatedTilts) != 1 || len(selected.AllocatedTilts[0]) != 1 || selected.AllocatedTilts[0][0] != pair || selected.Origin != problemOriginCounselV1 {
			t.Fatalf("projection lost recorded work or allocated pairs: %+v", selected)
		}
	})

	t.Run("existing published refs win over recomputation", func(t *testing.T) {
		writer, reader, runDir := runFixture(t)
		at := fixed
		portfolio := deliberate.ProblemPortfolioV1{Strategy: "other bytes than the admitted value", Problems: []deliberate.ProblemV1{{ProblemRef: "problem-v1-1", Purpose: "purpose", Outcome: "outcome", Boundaries: "boundaries", FindingRefs: []string{}, Disposition: "build", DispositionRationale: "why"}}}
		publishedPortfolio, err := putJSON(reader, portfolio)
		if err != nil {
			t.Fatal(err)
		}
		publishedFrame, err := reader.PutBlob([]byte(`{"options_frame_schema":"chorus-review.options-frame.v2"}`))
		if err != nil {
			t.Fatal(err)
		}
		publishedOutcome, err := putJSON(reader, interactionOutcomeV2{Schema: problemOptionsOutcomeV1, InteractionRef: "interaction-000001", Action: "authorize_complete_options_input", ResultRefs: []ArtifactRef{}, Result: "selected"})
		if err != nil {
			t.Fatal(err)
		}
		publishedInput, err := putJSON(reader, deliberate.ProblemOptionsInputV1{Problem: portfolio.Problems[0], Guidance: []deliberate.ProblemGuidanceSelection{}})
		if err != nil {
			t.Fatal(err)
		}
		accepted := problemOptionsAcceptedAnswerV8{CueSchema: "chorus-review.problem-options-input-brief.v1", Response: []byte(`{"response_schema":"chorus-review.problem-options-input-response.v1","action":"authorize_complete_options_input"}`), Origin: problemOriginCounselV1, FramingStrategy: "component_preserving_chorus", ProblemPortfolio: &portfolio, Inputs: []deliberate.ProblemOptionsInputV1{{Problem: portfolio.Problems[0], Guidance: []deliberate.ProblemGuidanceSelection{}}}, AllocatedTilts: [][]deliberate.ProblemDirectionRef{{}}}
		answerOptionsInput(t, writer, reader, runDir, at, accepted, "authorize_complete_options_input", []ArtifactRef{{problemPortfolioArtifactV1, publishedPortfolio}, {problemOptionsInputArtifactV1, publishedInput}, {optionsFrameV2, publishedFrame}, {problemOptionsOutcomeV1, publishedOutcome}})
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		state := stateFromReducedRunLogV2(producer.state)
		resolution := ConfigurationResolutionV8{EffectiveProfile: EffectiveProfileV8{FramingStrategy: "component_preserving_chorus"}, DeliberationBinding: []ArtifactRef{{"chorus-review.options-frame-v2.schema", schemaBlob(t, reader)}}}
		if _, err = runStageComponent051(t, Service{Now: func() time.Time { return at }}, context.Background(), writer, reader, runDir, nil, state, resolution, optionsInputOperationDescription()); err != nil {
			t.Fatal(err)
		}
		producer, err = runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		step := producer.state.Steps["options_input"]
		if step.Status != "closed" || step.Outcome != "completed" || len(step.Outputs) != 4 || step.Outputs[2].Content != publishedFrame || step.Outputs[0].Content != publishedPortfolio {
			t.Fatalf("existing published refs were recomputed or dropped: %+v", step)
		}
		if producer.state.LastSequence < 5 {
			t.Fatal("stage finish was not appended")
		}
	})

	t.Run("selected frame projects published values with old context unavailable", func(t *testing.T) {
		reader, _, err := store.OpenWriter(t.TempDir() + "/store")
		if err != nil {
			t.Fatal(err)
		}
		portfolio := deliberate.ProblemPortfolioV1{Strategy: "strategy", ProblemCountRationale: "rationale", Problems: []deliberate.ProblemV1{{ProblemRef: "problem-v1-1", Purpose: "purpose", Outcome: "outcome", Boundaries: "boundaries", FindingRefs: []string{}, Disposition: "build", DispositionRationale: "why"}}}
		input := deliberate.ProblemOptionsInputV1{Problem: portfolio.Problems[0], Guidance: []deliberate.ProblemGuidanceSelection{}}
		portfolioRef, err := putJSON(reader, portfolio)
		if err != nil {
			t.Fatal(err)
		}
		inputRef, err := putJSON(reader, input)
		if err != nil {
			t.Fatal(err)
		}
		answer := problemOptionsAcceptedAnswerV8{CueSchema: "chorus-review.problem-options-input-brief.v1", InteractionRef: "interaction-000001", Response: []byte(`{"action":"authorize_complete_options_input"}`), Origin: problemOriginCounselV1, OriginRoot: portfolioRef, FramingStrategy: "component_preserving_chorus", Inputs: []deliberate.ProblemOptionsInputV1{input}, AllocatedTilts: [][]deliberate.ProblemDirectionRef{{}}}
		answerRef, err := putJSON(reader, answer)
		if err != nil {
			t.Fatal(err)
		}
		frame := optionsFrameWireV2{Schema: optionsFrameV2, PortfolioRef: portfolioRef, FramingStrategy: "component_preserving_chorus", AcceptedAnswerRef: answerRef, AcceptedResponseRef: &answerRef, Units: []optionsFrameUnitWireV2{{UnitRef: "problem-v1-1", ContentRef: inputRef, Origin: "operator_authored", Changes: []any{}}}}
		frameRef, err := putJSON(reader, frame)
		if err != nil {
			t.Fatal(err)
		}
		outcomeRef, err := putJSON(reader, interactionOutcomeV2{Schema: problemOptionsOutcomeV1, InteractionRef: "interaction-000001", AnswerRef: answerRef, Action: "authorize_complete_options_input", ResultRefs: []ArtifactRef{{optionsFrameV2, frameRef}}, Result: "selected"})
		if err != nil {
			t.Fatal(err)
		}
		configuration, err := reader.PutBlob([]byte("configuration"))
		if err != nil {
			t.Fatal(err)
		}
		outputRef, err := reader.PutBlob([]byte("framing-output"))
		if err != nil {
			t.Fatal(err)
		}
		// Only the published projection values exist: no original brief,
		// Counsel wave or framing-input/selection context.
		step := StepState{StepRef: "options_input", StageRef: "options", Status: "completed", Inputs: []ArtifactRef{{framingOutputV2, outputRef}, {"chorus-review.cue-response.v2", answerRef}}, Outputs: []ArtifactRef{{problemPortfolioArtifactV1, portfolioRef}, {problemOptionsInputArtifactV1, inputRef}, {optionsFrameV2, frameRef}, {problemOptionsOutcomeV1, outcomeRef}}}
		state := State{Configuration: ConfigurationState{Resolution: ArtifactRef{ConfigurationResolutionArtifactV8, configuration}}, Steps: []StepState{step}}
		log := ReducedRunLog{Steps: map[string]ReducedLogStep{"options_input": {Status: "closed", Outcome: "completed", Result: &outcomeRef}}}
		selected, err := readSelectedOptionsFrameV8(reader, log, state, ConfigurationResolutionV8{})
		if err != nil {
			t.Fatal(err)
		}
		if selected.Contents[0].Problem.ProblemRef != "problem-v1-1" || selected.Work.Strategy != portfolio.Strategy || selected.Origin != problemOriginCounselV1 || selected.AcceptedAnswerRef != answerRef || len(selected.AllocatedTilts) != 1 || len(selected.AllocatedTilts[0]) != 0 {
			t.Fatalf("projection depends on unavailable original context: %+v", selected)
		}
		// Artificial admitted-value sentinels, not a naturally reachable
		// crash: later consumers project values rather than proving them again.
		frame.Schema = "admitted-frame-marker"
		frameRef, err = putJSON(reader, frame)
		if err != nil {
			t.Fatal(err)
		}
		outcomeRef, err = putJSON(reader, interactionOutcomeV2{Schema: "admitted-outcome-marker", Result: "admitted-result-marker"})
		if err != nil {
			t.Fatal(err)
		}
		state.Steps[0].Outputs = []ArtifactRef{{optionsFrameV2, frameRef}, {problemOptionsOutcomeV1, outcomeRef}}
		selected, err = readSelectedOptionsFrameV8(reader, log, state, ConfigurationResolutionV8{})
		if err != nil || selected.Frame.Schema != frame.Schema || selected.Outcome.Result != "admitted-result-marker" {
			t.Fatalf("reader re-admitted logged values: %+v, %v", selected, err)
		}
	})

	t.Run("stop publishes only the stop outcome", func(t *testing.T) {
		writer, reader, runDir := runFixture(t)
		at := fixed
		accepted := problemOptionsAcceptedAnswerV8{CueSchema: "chorus-review.problem-options-input-brief.v1", InteractionRef: "interaction-000001", Response: []byte(`{"response_schema":"chorus-review.problem-options-input-response.v1","action":"stop","inputs":[]}`), Origin: problemOriginCounselV1, FramingStrategy: "component_preserving_chorus", Inputs: []deliberate.ProblemOptionsInputV1{}, AllocatedTilts: [][]deliberate.ProblemDirectionRef{}}
		answerOptionsInput(t, writer, reader, runDir, at, accepted, "stop", nil)
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		state := stateFromReducedRunLogV2(producer.state)
		resolution := ConfigurationResolutionV8{EffectiveProfile: EffectiveProfileV8{FramingStrategy: "component_preserving_chorus"}, DeliberationBinding: []ArtifactRef{{"chorus-review.options-frame-v2.schema", schemaBlob(t, reader)}}}
		result, err := runStageComponent051(t, Service{Now: func() time.Time { return at }}, context.Background(), writer, reader, runDir, nil, state, resolution, optionsInputOperationDescription())
		if err != nil || result.Outcome != "succeeded" {
			t.Fatalf("Stop completion failed: %v", err)
		}
		producer, err = runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		step := producer.state.Steps["options_input"]
		if step.Status != "closed" || step.Outcome != "stopped" || len(step.Outputs) != 1 || step.Outputs[0].ArtifactType != problemOptionsOutcomeV1 {
			t.Fatalf("Stop fabricated work or lost its outcome: %+v", step)
		}
		outcome, err := readJSON[interactionOutcomeV2](reader, step.Outputs[0].Content)
		if err != nil || outcome.Result != "stopped" || len(outcome.ResultRefs) != 0 {
			t.Fatalf("Stop outcome differs from a distinct final cancellation: %+v %v", outcome, err)
		}
		if _, started := producer.state.Steps["options_generate"]; started {
			t.Fatal("Stop published a generation step")
		}
		if _, err := runStageComponent051(t, Service{Now: func() time.Time { return at }}, context.Background(), writer, reader, runDir, nil, state, resolution, terminalComponent051("options-input-stop", "options", "options_input")); err != nil {
			t.Fatal(err)
		}
		if producer.state.Status != "terminal" || producer.state.Terminal == nil {
			t.Fatalf("Stop did not close the run: status=%s", producer.state.Status)
		}
	})

	t.Run("no-build closes before generation with zero units", func(t *testing.T) {
		writer, reader, runDir := runFixture(t)
		at := fixed
		portfolio := deliberate.ProblemPortfolioV1{Strategy: "strategy", ProblemCountRationale: "rationale", Problems: []deliberate.ProblemV1{{ProblemRef: "problem-v1-1", Purpose: "purpose", Outcome: "outcome", Boundaries: "boundaries", FindingRefs: []string{}, Disposition: "defer", DispositionRationale: "why"}}}
		accepted := problemOptionsAcceptedAnswerV8{CueSchema: "chorus-review.problem-options-input-brief.v1", Response: []byte(`{"response_schema":"chorus-review.problem-options-input-response.v1","action":"authorize_complete_options_input","inputs":[]}`), Origin: problemOriginCounselV1, FramingStrategy: "component_preserving_chorus", ProblemPortfolio: &portfolio, Inputs: []deliberate.ProblemOptionsInputV1{}, AllocatedTilts: [][]deliberate.ProblemDirectionRef{}}
		answerOptionsInput(t, writer, reader, runDir, at, accepted, "authorize_complete_options_input", nil)
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		state := stateFromReducedRunLogV2(producer.state)
		resolution := ConfigurationResolutionV8{EffectiveProfile: EffectiveProfileV8{FramingStrategy: "component_preserving_chorus"}, DeliberationBinding: []ArtifactRef{{"chorus-review.options-frame-v2.schema", schemaBlob(t, reader)}}}
		result, err := runStageComponent051(t, Service{Now: func() time.Time { return at }}, context.Background(), writer, reader, runDir, nil, state, resolution, optionsInputOperationDescription())
		if err != nil || result.Outcome != "succeeded" {
			t.Fatalf("no-build completion failed: %v", err)
		}
		producer, err = runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		step := producer.state.Steps["options_input"]
		if step.Status != "closed" || step.Outcome != "no_build" || len(step.Outputs) != 3 || step.Outputs[0].ArtifactType != problemPortfolioArtifactV1 || step.Outputs[1].ArtifactType != optionsFrameV2 || step.Outputs[2].ArtifactType != problemOptionsOutcomeV1 {
			t.Fatalf("no-build suffix was not published once: %+v", step)
		}
		frame, err := readJSON[optionsFrameWireV2](reader, step.Outputs[1].Content)
		if err != nil || frame.Schema != optionsFrameV2 || len(frame.Units) != 0 {
			t.Fatalf("no-build frame is not empty: %+v %v", frame, err)
		}
		if _, started := producer.state.Steps["options_generate"]; started {
			t.Fatal("no-build published a generation step")
		}
		if _, err := runStageComponent051(t, Service{Now: func() time.Time { return at }}, context.Background(), writer, reader, runDir, nil, state, resolution, terminalComponent051("options-input-no-build", "options", "options_input")); err != nil {
			t.Fatal(err)
		}
		if producer.state.Status != "terminal" || producer.state.Terminal == nil {
			t.Fatalf("no-build did not close the run: status=%s", producer.state.Status)
		}
	})

	t.Run("missing admitted data fails the completion", func(t *testing.T) {
		writer, reader, runDir := runFixture(t)
		at := fixed
		outputRef, err := reader.PutBlob([]byte("framing-output"))
		if err != nil {
			t.Fatal(err)
		}
		if err = ensureStageStartedRunLogV2(writer, reader, runDir, at, "options", "options_input", ArtifactRef{framingOutputV2, outputRef}); err != nil {
			t.Fatal(err)
		}
		briefRef, err := reader.PutBlob([]byte("unused presentation bytes"))
		if err != nil {
			t.Fatal(err)
		}
		if err = appendAdmittedRunLogV2(writer, reader, runDir, at, "interaction_requested", stringPtr("options"), stringPtr("options_input"), []store.ContentRef{briefRef}, map[string]any{"interaction_id": "interaction-000001", "revision": 1, "presentation": "options_input"}); err != nil {
			t.Fatal(err)
		}
		missingAnswer := mustBlob(t, reader, "not the admitted answer value")
		if err = emitAnsweredInteractionRunLogV2(writer, reader, runDir, at, "options", "options_input", "interaction-000001", "authorize_complete_options_input", missingAnswer); err != nil {
			t.Fatal(err)
		}
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		state := stateFromReducedRunLogV2(producer.state)
		resolution := ConfigurationResolutionV8{EffectiveProfile: EffectiveProfileV8{FramingStrategy: "component_preserving_chorus"}, DeliberationBinding: []ArtifactRef{{"chorus-review.options-frame-v2.schema", schemaBlob(t, reader)}}}
		if _, err = runStageComponent051(t, Service{Now: func() time.Time { return at }}, context.Background(), writer, reader, runDir, nil, state, resolution, optionsInputOperationDescription()); err == nil || !strings.Contains(err.Error(), "unavailable") {
			t.Fatalf("missing admitted answer blob was silently repaired: %v", err)
		}
		producer, err = runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		if step := producer.state.Steps["options_input"]; len(step.Outputs) != 0 || step.Status != "open" {
			t.Fatalf("failed completion published side effects: %+v", step)
		}
		// An answered blob without its admitted work value is an artificial
		// contradiction on a fresh prefix: it must also fail rather than
		// re-materialize work.
		writer2, reader2, runDir2 := runFixture(t)
		answerOptionsInput(t, writer2, reader2, runDir2, at, problemOptionsAcceptedAnswerV8{CueSchema: "chorus-review.problem-options-input-brief.v1", Response: []byte(`{"action":"authorize_complete_options_input"}`), Origin: problemOriginCounselV1, FramingStrategy: "component_preserving_chorus", Inputs: []deliberate.ProblemOptionsInputV1{}, AllocatedTilts: [][]deliberate.ProblemDirectionRef{}}, "authorize_complete_options_input", nil)
		producer2, err := runLogProducerFor(writer2, reader2, runDir2)
		if err != nil {
			t.Fatal(err)
		}
		state2 := stateFromReducedRunLogV2(producer2.state)
		if _, err = runStageComponent051(t, Service{Now: func() time.Time { return at }}, context.Background(), writer2, reader2, runDir2, nil, state2, resolution, optionsInputOperationDescription()); err == nil || !strings.Contains(err.Error(), "admitted work value") {
			t.Fatalf("contradictory answered blob was re-materialized: %v", err)
		}
	})

	for _, tc := range []struct{ name, disposition, outcome string }{
		{"no build", "defer", "no_build"},
		{"framing only build", "build", "completed"},
	} {
		t.Run("portfolio completion/"+tc.name, func(t *testing.T) {
			writer, reader, runDir := runFixture(t)
			at := fixed
			portfolio := deliberate.ProblemPortfolioV1{Strategy: "strategy", ProblemCountRationale: "rationale", Problems: []deliberate.ProblemV1{{ProblemRef: "problem-v1-1", Purpose: "purpose", Outcome: "outcome", Boundaries: "boundaries", FindingRefs: []string{}, Disposition: tc.disposition, DispositionRationale: "why"}}}
			if err = ensureStageStartedRunLogV2(writer, reader, runDir, at, "framing", "framing_portfolio", ArtifactRef{"chorus-review.counsel-wave.v1", mustBlob(t, reader, "wave")}); err != nil {
				t.Fatal(err)
			}
			briefRef, err := reader.PutBlob([]byte("unused presentation bytes"))
			if err != nil {
				t.Fatal(err)
			}
			if err = appendAdmittedRunLogV2(writer, reader, runDir, at, "interaction_requested", stringPtr("framing"), stringPtr("framing_portfolio"), []store.ContentRef{briefRef}, map[string]any{"interaction_id": "interaction-000001", "revision": 1, "presentation": "framing_portfolio"}); err != nil {
				t.Fatal(err)
			}
			accepted := problemPortfolioAcceptedAnswerV8{CueSchema: "chorus-review.problem-portfolio-brief.v1", InteractionRef: "interaction-000001", Response: []byte(`{"action":"authorize_complete_portfolio"}`), Origin: problemOriginCounselV1, FramingStrategy: "component_preserving_chorus", ConfigurationRef: mustBlob(t, reader, "configuration"), FramingInputRef: mustBlob(t, reader, "framing-input"), SelectionRef: mustBlob(t, reader, "selection"), ProblemPortfolio: &portfolio, BuildProblemRefs: []string{}, BoundCandidateRefs: []store.ContentRef{}}
			if tc.disposition == "build" {
				accepted.BuildProblemRefs = []string{"problem-v1-1"}
			}
			canonical, err := json.Marshal(accepted)
			if err != nil {
				t.Fatal(err)
			}
			answerRef, err := reader.PutBlob(canonical)
			if err != nil {
				t.Fatal(err)
			}
			if err = emitAnsweredInteractionRunLogV2(writer, reader, runDir, at, "framing", "framing_portfolio", "interaction-000001", "authorize_complete_portfolio", answerRef); err != nil {
				t.Fatal(err)
			}
			producer, err := runLogProducerFor(writer, reader, runDir)
			if err != nil {
				t.Fatal(err)
			}
			state := stateFromReducedRunLogV2(producer.state)
			resolution := ConfigurationResolutionV8{EffectiveProfile: EffectiveProfileV8{FramingStrategy: "component_preserving_chorus"}, DeliberationBinding: []ArtifactRef{{"chorus-review.options-frame-v2.schema", schemaBlob(t, reader)}}}
			result, err := runStageComponent051(t, Service{Now: func() time.Time { return at }}, context.Background(), writer, reader, runDir, nil, state, resolution, problemPortfolioOperationDescription())
			if err != nil || result.Outcome != "succeeded" {
				t.Fatalf("native portfolio no-build completion failed: %v", err)
			}
			producer, err = runLogProducerFor(writer, reader, runDir)
			if err != nil {
				t.Fatal(err)
			}
			step := producer.state.Steps["framing_portfolio"]
			if step.Status != "closed" || step.Outcome != tc.outcome || len(step.Outputs) != 2 || step.Outputs[0].ArtifactType != problemPortfolioArtifactV1 || step.Outputs[1].ArtifactType != framingOutputV2 {
				t.Fatalf("native portfolio completion did not publish its recorded work once: %+v", step)
			}
			published, err := readJSON[deliberate.ProblemPortfolioV1](reader, step.Outputs[0].Content)
			if err != nil || published.Strategy != portfolio.Strategy || len(published.Problems) != 1 {
				t.Fatalf("recorded normalized portfolio was not published: %+v %v", published, err)
			}
			output, err := readJSON[framingOutputWireV2](reader, step.Outputs[1].Content)
			if err != nil || output.Schema != framingOutputV2 || output.FramingStrategy != "component_preserving_chorus" || output.PortfolioRef == nil || *output.PortfolioRef != step.Outputs[0].Content {
				t.Fatalf("existing framing output envelope lost the native portfolio: %+v %v", output, err)
			}
			endpoint := "problem-no-build"
			if tc.outcome == "completed" {
				endpoint = "framing-only-completion"
			}
			if _, err := runStageComponent051(t, Service{Now: func() time.Time { return at }}, context.Background(), writer, reader, runDir, nil, state, resolution, terminalComponent051(endpoint, "framing", "framing_portfolio")); err != nil {
				t.Fatal(err)
			}
			if producer.state.Status != "terminal" || producer.state.Terminal == nil {
				t.Fatalf("portfolio did not close the run: status=%s", producer.state.Status)
			}
			for _, forbidden := range []string{"framing_unit_factor", "options_input", "options_generate"} {
				if _, exists := producer.state.Steps[forbidden]; exists {
					t.Fatalf("final Framing result created %s", forbidden)
				}
			}
			sequence := producer.state.LastSequence
			if _, err = runStageComponent051(t, Service{Now: func() time.Time { return at }}, context.Background(), writer, reader, runDir, nil, stateFromReducedRunLogV2(producer.state), resolution, problemPortfolioOperationDescription()); err != nil {
				t.Fatal(err)
			}
			if producer.state.LastSequence != sequence {
				t.Fatal("terminal completion replay appended another effect")
			}
		})
	}
}

func mustBlob(t *testing.T, reader *store.Store, value string) store.ContentRef {
	t.Helper()
	ref, err := reader.PutBlob([]byte(value))
	if err != nil {
		t.Fatal(err)
	}
	return ref
}
