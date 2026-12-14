package run

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func TestQuestionsZeroGraphUsesActualRawBallotsAndNoQuestionOwner(t *testing.T) {
	for _, profile := range []string{"aria", "contrasto"} {
		t.Run(profile, func(t *testing.T) {
			_, path, state := questionMCPUntil051(t, profile, func(root string) {
				file := filepath.Join(runFixtureConfigRoot(filepath.Join(root, "config-home")), "profiles.yaml")
				raw, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				changed := bytes.ReplaceAll(raw, []byte("max_immediate_questions: 100"), []byte("max_immediate_questions: 0"))
				changed = bytes.ReplaceAll(changed, []byte("        framing_questions_display:\n            prompt_id: framing-semantic-questions-display-v1\n"), nil)
				changed = bytes.ReplaceAll(changed, []byte("        framing_question_generation:\n            prompt_id: framing-question-generation-v1\n"), nil)
				if bytes.Equal(changed, raw) {
					t.Fatal("fresh captured zero edit did not match")
				}
				if err := os.WriteFile(file, changed, 0600); err != nil {
					t.Fatal(err)
				}
			}, "framing_input")
			reader := mustReader(t, path)
			brief, err := readJSON[framingInputBriefV1](reader, state.PendingInteraction.Brief)
			if err != nil {
				t.Fatal(err)
			}
			answer, err := json.Marshal(map[string]any{"cue_schema": "chorus-review.cue-response.v2", "interaction_ref": state.PendingInteraction.InteractionRef, "response": map[string]any{"response_schema": framingInputResponseV2, "action": "use_presented", "presented_input_ref": brief.Facts.PresentedInputRef}})
			if err != nil {
				t.Fatal(err)
			}
			if result, err := (Service{}).cueAnswer(context.Background(), path, answer); err != nil || !result.continueAfterCue {
				t.Fatal("native admission", result, err)
			}
			writer, reader, state, warnings, dir, err := openLockedRun(path)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			ctx, err := withRestoredCleanup(context.Background(), writer, reader, dir)
			if err != nil {
				t.Fatal(err)
			}
			resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
			if err != nil {
				t.Fatal(err)
			}
			invoke := func() State {
				t.Helper()
				if result, err := (Service{}).runBuiltinStageGraph(ctx, writer, reader, dir, warnings, resolution, RunReviewCompletionGraphIdentityV1, nil); err != nil || result.FailureCode != nil {
					t.Fatal("actual zero graph", result, err)
				}
				log, err := ReadReducedRunLogV2(reader, dir)
				if err != nil || log.FirstUnreadable != nil {
					t.Fatal(err)
				}
				for _, entry := range log.Entries {
					if entry.StepRef != nil && *entry.StepRef == "framing_questions" {
						t.Fatal("zero graph recorded Questions effects")
					}
				}
				current := stateFromReducedRunLogV2(log.State)
				if stepByRef(&current, "framing_questions") != nil {
					t.Fatal("zero graph created Questions owner")
				}
				return current
			}
			state = invoke()
			ballots, counsel := stepByRef(&state, "framing_ballots"), stepByRef(&state, "framing_counsel")
			if ballots == nil || ballots.Status != "completed" || counsel == nil || counsel.Status != "completed" || state.PendingInteraction == nil || len(counsel.Inputs) < 1 || counsel.Inputs[0].ArtifactType != rawBallotWaveV2Type || len(counsel.Attempts) == 0 {
				t.Fatal("zero direct handoff was not a single genuine raw-ballot operand")
			}
			root, exists := publishedStepOutput(ballots, rawBallotWaveV2Type)
			if !exists || counsel.Inputs[0].Content != root {
				t.Fatal("zero handoff differs from actual selected Raw wave")
			}
			wave, err := readJSON[rawBallotWaveV2](reader, root)
			if err != nil || len(wave.BallotRefs) == 0 {
				t.Fatal("zero reader lost original ballots", err)
			}
			type recordedBallot struct {
				ballot rawFindingBallotV2
				ref    store.ContentRef
			}
			ballotByRole := map[string]recordedBallot{}
			for _, ref := range wave.BallotRefs {
				ballot, err := readJSON[rawFindingBallotV2](reader, ref)
				if err != nil {
					t.Fatal(err)
				}
				ballotByRole[ballot.RoleID] = recordedBallot{ballot: ballot, ref: ref}
			}
			tasksByRole := map[string]request.CounselTaskInput{}
			selected, err := readSelectedBallotInputV8(reader, state)
			if err != nil {
				t.Fatal(err)
			}
			for roleID, recorded := range ballotByRole {
				task, err := readCounselTaskInputV8(reader, state, resolution, roleID)
				if err != nil || task.QuestionContext != nil {
					t.Fatal("zero reader invented Questions context", task, err)
				}
				if err != nil || !reflect.DeepEqual(task.Findings, selected.Input.Findings) {
					t.Fatal("zero reader lost complete Findings", err)
				}
				response, err := readJSON[deliberate.RawFindingBallotResponse](reader, recorded.ballot.ResponseRef)
				if err != nil || task.OwnBallot == nil || task.OwnBallot.RoleRef != roleID || task.OwnBallot.Alias != "ballot:"+roleID || task.OwnBallot.BallotRef != recorded.ref || !reflect.DeepEqual(task.OwnBallot.Response, response) || task.SupportAliases["ballot:"+roleID].ContentRef != recorded.ballot.ResponseRef {
					t.Fatal("zero reader changed original own-ballot attribution/bytes", err)
				}
				tasksByRole[roleID] = task
			}
			for _, cap := range []*int{nil, func() *int { v := 1; return &v }()} {
				foreign := resolution
				foreign.EffectiveProfile.QuestionMaxImmediate = cap
				for roleID := range ballotByRole {
					if _, err := readCounselTaskInputV8(reader, state, foreign, roleID); err == nil {
						t.Fatal("nil/positive cap authorized zero bypass")
					}
				}
			}
			foreign := state
			foreign.Steps = slices.Clone(state.Steps)
			owner := stepByRef(&foreign, "framing_counsel")
			owner.Inputs = slices.Clone(owner.Inputs)
			owner.Inputs[0].Content = selected.InputRef
			for roleID := range ballotByRole {
				if _, err := readCounselTaskInputV8(reader, foreign, resolution, roleID); err == nil {
					t.Fatal("foreign raw root authorized disabled handoff")
				}
			}
			state = invoke()
			state = invoke()
			if stepByRef(&state, "framing_counsel").Status != "completed" || state.PendingInteraction == nil || stepByRef(&state, "framing_portfolio") == nil {
				t.Fatal("zero Counsel failed to reach actual authoring after one healthy yield")
			}
			requests := 0
			seenRoles := map[string]bool{}
			counsel = stepByRef(&state, "framing_counsel")
			for _, input := range counsel.Inputs {
				if input.ArtifactType != request.ExecutorRequestSchemaV8 {
					continue
				}
				envelope, err := readJSON[request.ExecutorRequestV8](reader, input.Content)
				if err != nil {
					t.Fatal(err)
				}
				if envelope.ResponseContract.ArtifactType != catalog.ProblemCounselArtifactType {
					continue
				}
				for _, part := range envelope.RequestSuffixParts {
					if part.Kind == request.PartKindSourceContent && bytes.HasPrefix([]byte(part.PartRef), []byte("counsel-task:")) {
						var actual request.CounselTaskInput
						if err := json.Unmarshal(part.Content, &actual); err != nil {
							t.Fatal(err)
						}
						expected := tasksByRole[envelope.RoleID]
						if actual.QuestionContext != nil || len(actual.Findings) != len(expected.Findings) || actual.OwnBallot == nil || actual.OwnBallot.RoleRef != envelope.RoleID || !bytes.Contains(part.Content, []byte(`"own_ballot"`)) || bytes.Contains(part.Content, []byte("question_context")) || bytes.Contains(part.Content, []byte("role_positions")) || bytes.Contains(part.Content, []byte(`"ballots"`)) {
							t.Fatal("zero request serialized fabricated questions or peer ballots")
						}
						seenRoles[envelope.RoleID] = true
						requests++
					}
				}
			}
			if requests != len(ballotByRole) || len(seenRoles) != len(ballotByRole) {
				t.Fatal("zero Counsel did not call each original role once", requests, len(ballotByRole))
			}
		})
	}
}

func TestQuestionsZeroTornStartRejectsCurrentContradictionsBeforeRequiredBody(t *testing.T) {
	ref := store.ContentRef{BlobRef: "actual-raw-wave", ByteLength: 15}
	step := ReducedLogStep{Stage: "framing", Started: true, Status: "open", ExpectedInputs: 1}
	log := ReducedRunLog{Steps: map[string]ReducedLogStep{"framing_counsel": step, "framing_ballots": {Stage: "framing", Status: "closed", Outcome: "completed", Result: &ref, Outputs: []ArtifactRef{{rawBallotWaveV2Type, ref}}}}}
	for _, fault := range []string{"question-owner", "foreign-result", "raw-open", "attempt", "call", "output", "wrong-boundary"} {
		t.Run(fault, func(t *testing.T) {
			current := log
			current.Steps = map[string]ReducedLogStep{}
			for key, value := range log.Steps {
				current.Steps[key] = value
			}
			child := step
			switch fault {
			case "question-owner":
				current.Steps["framing_questions"] = ReducedLogStep{Stage: "framing", Status: "closed"}
			case "foreign-result":
				parent := current.Steps["framing_ballots"]
				foreign := store.ContentRef{BlobRef: "foreign", ByteLength: 7}
				parent.Result = &foreign
				current.Steps["framing_ballots"] = parent
			case "raw-open":
				parent := current.Steps["framing_ballots"]
				parent.Status = "open"
				current.Steps["framing_ballots"] = parent
			case "attempt":
				current.Attempts = map[string]ReducedLogAttempt{"current": {Step: "framing_counsel"}}
			case "call":
				current.Calls = []ReducedLogCall{{Step: "framing_counsel"}}
			case "output":
				child.Outputs = []ArtifactRef{{"fake", ref}}
			case "wrong-boundary":
				child.ExpectedInputs = 2
			}
			accepted, err := isTornDisabledCounselStartV8(nil, current, "framing_counsel", child)
			if accepted || err != nil {
				t.Fatal("contradictory current prefix reached a missing configuration body or authorized repair", accepted, err)
			}
		})
	}
}
