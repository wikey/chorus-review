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
	"github.com/wikey/chorus-review/internal/responsecontract"
	productschema "github.com/wikey/chorus-review/schemas"
)

func questionNativeCue051(t *testing.T, path, interaction string, response any) (SingResult, error) {
	t.Helper()
	return questionNativeCueContext051(t, context.Background(), path, interaction, response)
}

func questionNativeCueContext051(t *testing.T, ctx context.Context, path, interaction string, response any) (SingResult, error) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"cue_schema": "chorus-review.cue-response.v2", "interaction_ref": interaction, "response": response})
	if err != nil {
		t.Fatal(err)
	}
	answer := filepath.Join(t.TempDir(), "answer.json")
	if err := os.WriteFile(answer, data, 0600); err != nil {
		t.Fatal(err)
	}
	return (Service{}).Cue(ctx, CueInput{RunPath: path, AnswerPath: answer})
}

func questionNativeToGeneration051(t *testing.T, profile string, zeroCap bool, contexts ...context.Context) (string, string, State) {
	t.Helper()
	ctx := context.Background()
	if len(contexts) != 0 {
		ctx = contexts[0]
	}
	root := t.TempDir()
	input, _ := managedAuthoritySingInputFor(t, root, profile, "design-review")
	if input.testPrepared != nil {
		t.Fatal("expected actual ID-only entry")
	}
	if zeroCap {
		path := filepath.Join(runFixtureConfigRoot(filepath.Join(root, "config-home")), "profiles.yaml")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		changed := bytes.ReplaceAll(raw, []byte("max_immediate_questions: 100"), []byte("max_immediate_questions: 0"))
		changed = bytes.ReplaceAll(changed, []byte("        framing_questions_display:\n            prompt_id: framing-semantic-questions-display-v1\n"), nil)
		changed = bytes.ReplaceAll(changed, []byte("        framing_question_generation:\n            prompt_id: framing-question-generation-v1\n"), nil)
		if bytes.Equal(changed, raw) {
			t.Fatal("fresh cap edit did not match")
		}
		if err = os.WriteFile(path, changed, 0600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := (Service{}).Sing(ctx, input)
	if err != nil || result.Run == nil {
		t.Fatalf("Sing: %+v %v", result, err)
	}
	path := *result.Run
	for boundary := 0; boundary < 8; boundary++ {
		state := readRunState(t, path)
		if stepByRef(&state, "framing_questions") != nil || zeroCap && stepByRef(&state, "framing_counsel") != nil {
			return root, path, state
		}
		if state.PendingInteraction != nil {
			var response any
			if state.ReviewControl.ApprovedReviewRecordRef == nil && state.ReviewControl.CurrentCandidateRef != nil {
				response = map[string]any{"response_schema": ReviewControlResponseV1, "action": "approve_review", "candidate_ref": *state.ReviewControl.CurrentCandidateRef}
			} else {
				brief, err := readJSON[framingInputBriefV1](mustReader(t, path), state.PendingInteraction.Brief)
				if err != nil || brief.Family != "framing_input" {
					t.Fatalf("unexpected pre-question interaction: %+v %v", brief, err)
				}
				response = map[string]any{"response_schema": "chorus-review.framing-input-response.v2", "action": "use_presented", "presented_input_ref": brief.Facts.PresentedInputRef}
			}
			result, err = questionNativeCueContext051(t, ctx, path, state.PendingInteraction.InteractionRef, response)
		} else {
			result, err = (Service{}).Continue(ctx, path)
		}
		if err != nil {
			t.Fatalf("boundary %d: %+v %v", boundary, result, err)
		}
	}
	t.Fatal("finite native driver did not reach Questions")
	return "", "", State{}
}

// These are actual native finite-fixture calls, not external MCP or provider quality evidence.
func Test051QuestionNativeGeneration(t *testing.T) {
	for _, variant := range []string{"aria", "contrasto", "ode", "aria-zero-cap"} {
		t.Run(variant, func(t *testing.T) {
			zero := strings.HasSuffix(variant, "-zero-cap")
			profile := strings.TrimSuffix(variant, "-zero-cap")
			root, path, state := questionNativeToGeneration051(t, profile, zero)
			step := stepByRef(&state, "framing_questions")
			reader := mustReader(t, path)
			t.Run("resolution_schema", func(t *testing.T) {
				shape, err := productschema.Read("configuration-resolution-v8.schema.json")
				if err != nil {
					t.Fatal(err)
				}
				data, err := reader.ReadBlob(state.Configuration.Resolution.Content)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := responsecontract.Validate(shape, data); err != nil {
					t.Fatalf("native recorded resolution does not match schema: %v", err)
				}
				var changed map[string]any
				if err := json.Unmarshal(data, &changed); err != nil {
					t.Fatal(err)
				}
				changed["effective_profile"].(map[string]any)["framing_strategy"] = "single_proposer"
				data, err = json.Marshal(changed)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := responsecontract.Validate(shape, data); err == nil {
					t.Fatal("resolution schema admitted retired strategy")
				}
			})
			if zero {
				// One-invocation boundary semantics: a zero cap leaves no
				// Questions interaction, so the same invocation completes the
				// raw-ballot Counsel handoff and lands on the portfolio
				// boundary.
				counsel := stepByRef(&state, "framing_counsel")
				if step != nil || counsel == nil || counsel.Status != "completed" || len(counsel.Attempts) == 0 || state.PendingInteraction == nil {
					t.Fatal("captured zero created Questions instead of completing its raw-ballot Counsel")
				}
				resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
				if err != nil {
					t.Fatal(err)
				}
				task, err := readCounselTaskInputV8(reader, state, resolution, "generalist")
				selected, selectedErr := readSelectedBallotInputV8(reader, state)
				if err != nil || selectedErr != nil || task.QuestionContext != nil || !reflect.DeepEqual(task.Findings, selected.Input.Findings) || task.OwnBallot == nil || task.OwnBallot.RoleRef != "generalist" {
					t.Fatal("captured zero lost real full-Findings/original-ballot Counsel input", err, selectedErr)
				}
				log, err := ReadReducedRunLogV2(reader, path)
				if err != nil || log.FirstUnreadable != nil {
					t.Fatal(err)
				}
				for _, entry := range log.Entries {
					if entry.StepRef != nil && *entry.StepRef == "framing_questions" {
						t.Fatal("zero recorded a Questions effect")
					}
				}
				return
			}
			count := 0
			var envelope request.ExecutorRequestV8
			for _, input := range step.Inputs {
				if input.ArtifactType != request.ExecutorRequestSchemaV8 {
					continue
				}
				data, err := reader.ReadBlob(input.Content)
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(data, &fields); err != nil {
					t.Fatal(err)
				}
				if _, ok := fields["proposal_role_instruction_ref"]; ok {
					t.Fatal("actual Questions produced retired role metadata")
				}
				candidate, err := request.DecodeCapturedExecutorRequestV8(data)
				if err != nil {
					t.Fatal(err)
				}
				if candidate.ResponseContract.ModelCallBinding != nil && candidate.ResponseContract.ModelCallBinding.ContextRef == catalog.ContextSemanticQuestions {
					count++
					envelope = candidate
				}
			}
			if count != 1 {
				t.Fatalf("completed ballot wave produced %d semantic Questions requests; want one", count)
			}

			resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
			if err != nil {
				t.Fatal(err)
			}
			record, err := readReviewAuthorityV8(reader, state)
			if err != nil {
				t.Fatal(err)
			}
			approved := ""
			for _, role := range record.FrozenRoster {
				if role.RoleID == resolution.EffectiveProfile.QuestionReviewRole {
					approved = role.DownstreamTargetRef
				}
			}
			if envelope.RoleID != resolution.EffectiveProfile.QuestionReviewRole || envelope.Target.TargetRef != approved {
				t.Fatal("actual Questions call did not inherit the approved Review role target")
			}
			if len(envelope.ReusablePrefixParts) != 2 || envelope.ReusablePrefixParts[0].Kind != request.PartKindFocus || envelope.ReusablePrefixParts[1].PartRef != "question-generation-stage-prompt" || envelope.BallotRoleInstructionRef != nil || envelope.CounselRoleInstructionRef != nil {
				t.Fatal("actual Questions activated a donor role layout")
			}
			for _, prompt := range resolution.PromptBindings {
				index := -1
				if prompt.PromptKind == catalog.PromptKindFocus {
					index = 0
				}
				if prompt.PromptKind == catalog.PromptKindFramingQuestionGeneration {
					index = 1
				}
				if index < 0 {
					continue
				}
				data, err := reader.ReadBlob(prompt.Content)
				if err != nil || !bytes.Equal(data, envelope.ReusablePrefixParts[index].Content) {
					t.Fatal("actual call did not use captured instruction bytes", err)
				}
			}
			var task request.SemanticQuestionsTaskInput
			if err = json.Unmarshal(envelope.RequestSuffixParts[0].Content, &task); err != nil {
				t.Fatal(err)
			}
			selected, err := readSelectedBallotInputV8(reader, state)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(task.Findings, selected.Input.Findings) {
				t.Fatal("actual complete selected findings changed")
			}
			ballotStep := stepByRef(&state, "framing_ballots")
			waveRef, found := publishedStepOutput(ballotStep, rawBallotWaveV2Type)
			if !found {
				t.Fatal("ballot publication absent")
			}
			wave, err := readJSON[rawBallotWaveV2](reader, waveRef)
			if err != nil {
				t.Fatal(err)
			}
			if len(task.Ballots) != len(wave.BallotRefs) || len(task.Ballots) != map[string]int{"aria": 1, "contrasto": 3, "ode": 5}[profile] {
				t.Fatal("actual Questions missed a selected ballot")
			}
			for i, ballot := range task.Ballots {
				original, err := readJSON[deliberate.RawFindingBallotResponse](reader, wave.ResponseRefs[i])
				if err != nil || ballot.RoleRef != wave.RoleIDs[i] || ballot.BallotRef != wave.BallotRefs[i] || !reflect.DeepEqual(ballot.Response, original) {
					t.Fatal("original role attribution/reasoning changed", err)
				}
			}
			log, err := ReadReducedRunLogV2(reader, path)
			if err != nil || log.FirstUnreadable != nil {
				t.Fatal("native log", err)
			}
			closedAt, callAt, calls := -1, -1, 0
			for i, entry := range log.Entries {
				if entry.StepRef == nil {
					continue
				}
				if *entry.StepRef == "framing_ballots" && entry.Kind == "stage_finished" {
					closedAt = i
				}
				if *entry.StepRef == "framing_questions" && entry.Kind == "call_authorized" {
					callAt = i
					calls++
				}
			}
			attempts := 0
			for _, item := range step.Attempts {
				if item.ArtifactType == "chorus-review.inference-attempt.v2" {
					attempts++
				}
			}
			if calls != 1 || closedAt < 0 || callAt <= closedAt || attempts != 1 {
				t.Fatalf("complete-wave barrier/call count lost: %d/%d/%d/%d", closedAt, callAt, calls, attempts)
			}
			ref, found := publishedStepOutput(step, semanticQuestionPresentationV1)
			if !found {
				t.Fatal("semantic presentation absent")
			}
			facts, err := readJSON[semanticQuestionPresentationWireV1](reader, ref)
			if err != nil {
				t.Fatal(err)
			}
			payload, err := readJSON[deliberate.SemanticQuestionsV1](reader, facts.QuestionnaireRef)
			if err != nil || len(payload.Questions) != 1 {
				t.Fatal("full generated questionnaire absent", err)
			}
			if state.PendingInteraction == nil || step.Status != "awaiting_input" || !reflect.DeepEqual(facts.PresentedQuestionRefs, []string{payload.Questions[0].QuestionRef}) {
				t.Fatal("ordered positive presentation missing")
			}
			t.Run("brief_schema", func(t *testing.T) {
				shape, err := productschema.Read("framing-questions-brief-v1.schema.json")
				if err != nil {
					t.Fatal(err)
				}
				data, err := reader.ReadBlob(state.PendingInteraction.Brief)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := responsecontract.Validate(shape, data); err != nil {
					t.Fatalf("native recorded Questions brief does not match schema: %v", err)
				}
			})
			brief, err := readJSON[semanticQuestionBriefV1](reader, state.PendingInteraction.Brief)
			if err != nil || !reflect.DeepEqual(brief.Facts, facts) {
				t.Fatal("question interaction lost recorded full result/prefix", err)
			}
			shape, _, err := capturedForwardSchema(reader, resolution, "framing-text-answers-v1")
			if err != nil || brief.ResponseSchema != shape {
				t.Fatal("question interaction lacks captured text-answer contract", err)
			}
			before := managedBytes(t, path)
			for _, rel := range []string{"input", "config-home", "review-bundle.yaml"} {
				if err = os.RemoveAll(filepath.Join(root, rel)); err != nil {
					t.Fatal(err)
				}
			}
			result, err := (Service{}).Continue(context.Background(), path)
			if err != nil || result.Status == nil || *result.Status != "awaiting_input" || !equalBytes(before, managedBytes(t, path)) {
				t.Fatalf("pending Question reopen changed managed state: %+v %v", result, err)
			}
		})
	}
}
