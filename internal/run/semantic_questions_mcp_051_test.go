package run

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"go.yaml.in/yaml/v3"
)

func questionMCPToGeneration051(t *testing.T, profile string, beforeApproval ...func(string, State)) (string, string, State) {
	t.Helper()
	return questionMCPWithConfig051(t, profile, nil, beforeApproval...)
}

func questionMCPWithConfig051(t *testing.T, profile string, configure func(string), beforeApproval ...func(string, State)) (string, string, State) {
	t.Helper()
	return questionMCPUntil051(t, profile, configure, "framing_questions", beforeApproval...)
}

func questionMCPUntil051(t *testing.T, profile string, configure func(string), stopStep string, beforeApproval ...func(string, State)) (string, string, State) {
	t.Helper()
	if stopStep != "review" && stopStep != "framing_input" && stopStep != "framing_questions" && stopStep != "framing_counsel" {
		t.Fatal("unsupported actual native stop boundary")
	}
	root, input := questionMCPInput051(t, profile, configure)
	result, err := (Service{}).Sing(context.Background(), input)
	if err != nil || result.Run == nil {
		t.Fatalf("external Sing: %+v %v", result, err)
	}
	path := *result.Run
	for boundary := 0; boundary < 8; boundary++ {
		state := readRunState(t, path)
		if stepByRef(&state, stopStep) != nil {
			return root, path, state
		}
		if state.PendingInteraction != nil {
			if len(beforeApproval) > 0 {
				beforeApproval[0](path, state)
				beforeApproval = beforeApproval[1:]
				continue
			}
			brief, e := readJSON[framingInputBriefV1](mustReader(t, path), state.PendingInteraction.Brief)
			if e != nil || brief.Family != "framing_input" {
				t.Fatalf("unexpected pre-Question interaction: %+v %v", brief, e)
			}
			response := map[string]any{"response_schema": "chorus-review.framing-input-response.v2", "action": "use_presented", "presented_input_ref": brief.Facts.PresentedInputRef}
			result, err = questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, response)
		} else {
			result, err = (Service{}).Continue(context.Background(), path)
		}
		if err != nil {
			t.Fatalf("external boundary %d: %+v %v", boundary, result, err)
		}
	}
	t.Fatal("external driver did not reach", stopStep)
	return "", "", State{}
}

// Current public inputs only; construction remains the product's Service.Sing.
func questionMCPInput051(t *testing.T, profile string, configure func(string)) (string, SingInput) {
	t.Helper()
	root := t.TempDir()
	client := buildFixture(t)
	input, _ := managedAuthoritySingInputFor(t, root, profile, "design-review")
	if input.testPrepared != nil {
		t.Fatal("expected public ID-only entry")
	}
	reviewBundle, err := os.ReadFile(input.Selection.ReviewBundlePath)
	if err != nil {
		t.Fatal(err)
	}
	_, _, targetPath, held := parallelProcessInputsSource(t, root, client, true)
	if err = os.WriteFile(input.Selection.ReviewBundlePath, reviewBundle, 0600); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.ReplaceAll(raw, []byte("[review-response-v1-shared-v2, grouping-"), []byte("[review-response-v1-shared-v2, raw-finding-ballot-response-v2-shared, semantic-framing-questions-v1-shared, problem-counsel-v2-shared, framed-option-candidates-general-v2-shared, framed-option-candidates-assigned-v2-shared, framed-option-evaluations-v2-shared, grouping-"))
	if bytes.Equal(changed, raw) {
		t.Fatal("fixture projection extension did not match")
	}
	var targets map[string]any
	if err = yaml.Unmarshal(changed, &targets); err != nil {
		t.Fatal(err)
	}
	aliases := targets["aliases"].([]any)
	for _, alias := range []string{"generalist-primary", "security-research-primary", "engineering-manager-primary"} {
		aliases = append(aliases, map[string]any{"alias": alias, "realization": aliases[0].(map[string]any)["realization"]})
	}
	targets["aliases"] = aliases
	changed, err = yaml.Marshal(targets)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(targetPath, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(held, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(held, "release-all"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	capture := filepath.Join(root, "captured-requests")
	if err = os.Mkdir(capture, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHORUS_FIXTURE_CAPTURE_DIR", capture)
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", filepath.Join(root, "calls"))
	input.Selection.FixtureCatalog = false
	if configure != nil {
		configure(root)
	}
	return root, input
}

func Test051QuestionMCPGeneration(t *testing.T) {
	for _, variant := range []string{"aria", "contrasto", "ode", "aria-empty", "aria-invalid"} {
		t.Run(variant, func(t *testing.T) {
			profile := strings.Split(variant, "-")[0]
			t.Setenv("CHORUS_FIXTURE_EMPTY_TASK", "")
			t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
			t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", "")
			t.Setenv("CHORUS_FIXTURE_SEMANTIC_BAD_TASK", "")
			if variant == "aria-empty" {
				t.Setenv("CHORUS_FIXTURE_EMPTY_TASK", "framing-question-generation-000003")
			}
			if variant == "aria-invalid" {
				t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-question-generation-000003")
			}
			root, path, state := questionMCPToGeneration051(t, profile)
			reader := mustReader(t, path)
			step := stepByRef(&state, "framing_questions")
			log, err := ReadReducedRunLogV2(reader, path)
			if err != nil || log.FirstUnreadable != nil {
				t.Fatal(err)
			}
			closed, called, calls := -1, -1, 0
			for i, entry := range log.Entries {
				if entry.StepRef == nil {
					continue
				}
				if *entry.StepRef == "framing_ballots" && entry.Kind == "stage_finished" {
					closed = i
				}
				if *entry.StepRef == "framing_questions" && entry.Kind == "call_authorized" {
					called = i
					calls++
				}
			}
			attempts := 0
			for _, ref := range step.Attempts {
				if ref.ArtifactType == "chorus-review.inference-attempt.v2" {
					attempts++
				}
			}
			if closed < 0 || called <= closed || calls != 1 || attempts != 1 {
				t.Fatalf("external barrier/call/attempt: %d/%d/%d/%d", closed, called, calls, attempts)
			}
			payloads, err := filepath.Glob(filepath.Join(root, "captured-requests", "payload-*.json"))
			if err != nil {
				t.Fatal(err)
			}
			observed := 0
			for _, p := range payloads {
				raw, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				var outer struct {
					ExecutorRequest *request.ExecutorRequestV8 `json:"executor_request"`
				}
				if err = json.Unmarshal(raw, &outer); err != nil {
					t.Fatal(err)
				}
				var envelope request.ExecutorRequestV8
				if outer.ExecutorRequest != nil {
					envelope = *outer.ExecutorRequest
				} else {
					if err = json.Unmarshal(raw, &envelope); err != nil {
						t.Fatal(err)
					}
				}
				binding := envelope.ResponseContract.ModelCallBinding
				if binding == nil || binding.ContextRef != catalog.ContextSemanticQuestions {
					continue
				}
				observed++
				if len(envelope.ReusablePrefixParts) != 2 || envelope.ReusablePrefixParts[0].Kind != request.PartKindFocus || envelope.ReusablePrefixParts[1].PartRef != "question-generation-stage-prompt" {
					t.Fatal("external Questions activated donor instructions")
				}
				var task request.SemanticQuestionsTaskInput
				if err = json.Unmarshal(envelope.RequestSuffixParts[0].Content, &task); err != nil {
					t.Fatal(err)
				}
				ballotStep := stepByRef(&state, "framing_ballots")
				waveRef, ok := publishedStepOutput(ballotStep, rawBallotWaveV2Type)
				if !ok {
					t.Fatal("no original ballot publication")
				}
				wave, err := readJSON[rawBallotWaveV2](reader, waveRef)
				if err != nil {
					t.Fatal(err)
				}
				if len(task.Ballots) != map[string]int{"aria": 1, "contrasto": 3, "ode": 5}[profile] || len(task.Ballots) != len(wave.BallotRefs) {
					t.Fatal("external packet lacks complete selected ballot wave")
				}
				for i, b := range task.Ballots {
					original, err := readJSON[deliberate.RawFindingBallotResponse](reader, wave.ResponseRefs[i])
					if err != nil || b.BallotRef != wave.BallotRefs[i] || b.RoleRef != wave.RoleIDs[i] || !reflect.DeepEqual(b.Response, original) {
						t.Fatal("external packet changed original ballot", err)
					}
				}
			}
			if observed != 1 {
				t.Fatalf("external client received %d Questions requests", observed)
			}
			launches, err := os.ReadFile(filepath.Join(root, "calls"))
			if err != nil || bytes.Count(launches, []byte("call\n")) != len(payloads) {
				t.Fatal("external launch/capture inventory differs", err)
			}
			t.Logf("external MCP launches=%d; Questions requests=%d; Questions inference attempts=%d", len(payloads), observed, attempts)
			if variant == "aria-invalid" {
				if state.PendingInteraction == nil {
					t.Fatal("captured refusal lacks recovery interaction")
				}
				interaction := log.State.Interactions[state.PendingInteraction.InteractionRef]
				if interaction.Recovery == nil || len(interaction.Recovery.Failures) != 1 {
					t.Fatal("captured refusal is not assignment recovery")
				}
			} else {
				ref, ok := publishedStepOutput(step, semanticQuestionPresentationV1)
				if !ok {
					t.Fatal("MCP result did not publish semantic presentation")
				}
				presentation, err := readJSON[semanticQuestionPresentationWireV1](reader, ref)
				if err != nil {
					t.Fatal(err)
				}
				value, err := readJSON[deliberate.SemanticQuestionsV1](reader, presentation.QuestionnaireRef)
				if err != nil {
					t.Fatal(err)
				}
				if variant == "aria-empty" {
					// One-invocation boundary semantics: an empty external
					// result leaves no Questions interaction, so the same
					// invocation completes Counsel and lands on the portfolio
					// boundary.
					counsel := stepByRef(&state, "framing_counsel")
					if len(value.Questions) != 0 || len(presentation.PresentedQuestionRefs) != 0 || state.PendingInteraction == nil || step.Status != "completed" || counsel == nil || counsel.Status != "completed" || len(counsel.Attempts) == 0 {
						t.Fatal("empty external result did not hand off through Counsel")
					}
					return
				}
				if len(value.Questions) != 1 || len(value.Questions[0].RolePositions) != map[string]int{"aria": 1, "contrasto": 3, "ode": 5}[profile] || state.PendingInteraction == nil {
					t.Fatal("external result lost generated question or role attribution")
				}
			}
			before := managedBytes(t, path)
			result, err := (Service{}).Continue(context.Background(), path)
			if err != nil || result.Status == nil || *result.Status != "awaiting_input" || !equalBytes(before, managedBytes(t, path)) {
				t.Fatalf("external pending reopen mutated state: %+v %v", result, err)
			}
		})
	}
}
