package run

import (
	"bytes"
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

func counselSemanticState051(t *testing.T, profile string, zero bool) (string, State, ConfigurationResolutionV8) {
	t.Helper()
	_, path, state := questionNativeToGeneration051(t, profile, zero)
	if !zero {
		brief := questionAnswerBrief051(t, path)
		result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, questionAnswerResponse051(brief, "  Require repeatability and a separately fixed correctness oracle for this correction.\nKeep uncertainty explicit.  "))
		if err != nil || result.Outcome == "failed" {
			t.Fatalf("Cue: %+v %v", result, err)
		}
	}
	state = readRunState(t, path)
	resolution, err := readJSON[ConfigurationResolutionV8](mustReader(t, path), state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	return path, state, resolution
}
func Test051CounselSemanticPacket(t *testing.T) {
	for _, variant := range []struct {
		profile string
		roles   int
		zero    bool
	}{{"aria", 1, false}, {"contrasto", 3, false}, {"ode", 5, false}, {"aria", 1, true}} {
		name := variant.profile
		if variant.zero {
			name += "-zero"
		}
		t.Run(name, func(t *testing.T) {
			path, state, resolution := counselSemanticState051(t, variant.profile, variant.zero)
			reader := mustReader(t, path)
			calls := questionAnswerCalls051(t, path)
			selected, err := readSelectedBallotInputV8(reader, state)
			if err != nil {
				t.Fatal(err)
			}
			step := stepByRef(&state, "framing_counsel")
			var presentation semanticQuestionPresentationWireV1
			waveRef := step.Inputs[0].Content
			if !variant.zero {
				presentation, err = readJSON[semanticQuestionPresentationWireV1](reader, step.Inputs[0].Content)
				if err != nil {
					t.Fatal(err)
				}
				waveRef = presentation.BallotWaveRef
			}
			wave, err := readJSON[rawBallotWaveV2](reader, waveRef)
			if err != nil {
				t.Fatal(err)
			}
			// Role-local tasks: each recorded role receives only its own
			// original admitted ballot.
			tasks := map[string]request.CounselTaskInput{}
			for _, ref := range wave.BallotRefs {
				ballot, err := readJSON[rawFindingBallotV2](reader, ref)
				if err != nil {
					t.Fatal(err)
				}
				task, err := readCounselTaskInputV8(reader, state, resolution, ballot.RoleID)
				if err != nil {
					t.Fatalf("semantic answer packet cannot reach Counsel: %v", err)
				}
				tasks[ballot.RoleID] = task
			}
			if len(tasks) != variant.roles {
				t.Fatalf("incomplete semantic Counsel packet: %d role-local tasks", len(tasks))
			}
			task := tasks[counselWaveRoles051(t, reader, state)[0]]
			if !variant.zero && task.QuestionContext == nil || variant.zero && task.QuestionContext != nil || !reflect.DeepEqual(task.Findings, selected.Input.Findings) || !reflect.DeepEqual(task.PriorityLimits, resolution.EffectiveProfile.CounselPriorityLimits) {
				t.Fatalf("incomplete semantic Counsel packet: %+v", task)
			}
			for _, ref := range wave.BallotRefs {
				ballot, err := readJSON[rawFindingBallotV2](reader, ref)
				if err != nil {
					t.Fatal(err)
				}
				response, err := readJSON[deliberate.RawFindingBallotResponse](reader, ballot.ResponseRef)
				if err != nil {
					t.Fatal(err)
				}
				got := tasks[ballot.RoleID]
				if got.OwnBallot == nil || got.OwnBallot.BallotRef != ref || got.OwnBallot.RoleRef != ballot.RoleID || got.OwnBallot.Alias != "ballot:"+ballot.RoleID || !reflect.DeepEqual(got.OwnBallot.Response, response) || got.SupportAliases[got.OwnBallot.Alias].ContentRef != ballot.ResponseRef {
					t.Fatal("original ballot order, ownership or reasoning changed")
				}
			}
			if variant.zero {
				if task.QuestionContext != nil || step.Inputs[0].ArtifactType != rawBallotWaveV2Type || stepByRef(&state, "framing_questions") != nil {
					t.Fatal("disabled handoff fabricated context")
				}
				for _, prompt := range resolution.PromptBindings {
					if prompt.PromptKind == catalog.PromptKindFramingQuestionGeneration {
						questionAnswerRemove051(t, reader, prompt.Content)
					}
				}
				if _, err = readCounselTaskInputV8(reader, state, resolution, counselWaveRoles051(t, reader, state)[0]); err != nil {
					t.Fatalf("cap0 read unpresented questionnaire: %v", err)
				}
			} else {
				_, packet := questionAnswerPacket051(t, path)
				if len(task.QuestionContext.Questions) != 1 || !reflect.DeepEqual(task.QuestionContext.Answers, packet.Answers) {
					t.Fatal("actual question/answer lost")
				}
			}
			prepared, sources, err := readFramingConstructionInputsV8(reader, state, resolution)
			if err != nil {
				t.Fatal(err)
			}
			roles, err := readBallotRoleAuthoritiesV8(reader, state, prepared, resolution)
			if err != nil {
				t.Fatal(err)
			}
			if len(roles) != variant.roles {
				t.Fatalf("inert role constructions: got %d want %d", len(roles), variant.roles)
			}
			for i, role := range roles {
				call, err := prepareCounselCallV8(reader, state, resolution, prepared, sources, selected, tasks[role.Role.RoleID], role, state.AssignmentExecution.NextAssignmentNumber+i)
				if err != nil {
					t.Fatal(err)
				}
				envelope := call.envelope
				var rendered request.CounselTaskInput
				if len(envelope.ReusablePrefixParts) != 3 || envelope.ReusablePrefixParts[0].PartRef != "persona" || envelope.ReusablePrefixParts[1].PartRef != "focus" || envelope.ReusablePrefixParts[2].PartRef != "counsel-stage-prompt" || envelope.RequestSuffixParts[0].PartRef != "counsel-role-instruction" || string(envelope.RequestSuffixParts[0].Content) != role.Role.Instruction || envelope.RoleID != role.Role.RoleID {
					t.Fatal("Counsel active role/persona order changed")
				}
				raw := envelope.RequestSuffixParts[1].Content
				if err = json.Unmarshal(raw, &rendered); err != nil {
					t.Fatal(err)
				}
				roleTask := tasks[role.Role.RoleID]
				if rendered.OwnBallot == nil || !reflect.DeepEqual(*rendered.OwnBallot, *roleTask.OwnBallot) || !reflect.DeepEqual(rendered.QuestionContext, roleTask.QuestionContext) || !reflect.DeepEqual(rendered.PriorityLimits, roleTask.PriorityLimits) || bytes.Contains(raw, []byte(`"role_positions"`)) || bytes.Contains(raw, []byte(`"f1"`)) {
					t.Fatalf("rendered task lost evidence or includes generated positions: %s", raw)
				}
				found := false
				for _, ref := range envelope.ConstructionInputRefs {
					if ref.ArtifactType == step.Inputs[0].ArtifactType && ref.Content == step.Inputs[0].Content {
						found = true
					}
					if ref.ArtifactType == "chorus-review.framing-questions-facts.v3" {
						t.Fatal("semantic presentation mislabeled as structural facts")
					}
				}
				if !found {
					t.Fatal("missing actual presentation provenance")
				}
				if len(envelope.Sources) != len(selected.Sources)+1 || rendered.SupportAliases["selected-framing-input"].ContentRef != selected.InputRef || envelope.ResponseContract.ModelCallBinding.ContextRef != catalog.ContextProblemCounsel {
					t.Fatal("original source/context binding lost")
				}
			}
			if questionAnswerCalls051(t, path) != calls {
				t.Fatal("inert construction dispatched")
			}
		})
	}
}

// The copied publication expands the inspectable questionnaire, not model output.
// Its displayed identities remain fixed while an unpresented row is added.
func Test051CounselSemanticPresentedProjection(t *testing.T) {
	_, path, _ := questionNativeToGeneration051(t, "contrasto", false)
	brief := questionAnswerTwoRecorded051(t, path)
	reader := mustReader(t, path)
	state := readRunState(t, path)
	oldQuestionnaire := brief.Facts.QuestionnaireRef
	value, err := readJSON[deliberate.SemanticQuestionsV1](reader, oldQuestionnaire)
	if err != nil {
		t.Fatal(err)
	}
	for i := range value.Questions {
		value.Questions[i].RolePositions = []deliberate.SemanticRolePosition{{RoleRef: "generated-restatement", Position: "DO-NOT-PROJECT-GENERATED-ACCOUNT"}}
	}
	third := value.Questions[1]
	third.QuestionRef = "unpresented-third"
	third.Text = "UNPRESENTED-QUESTION-TEXT"
	value.Questions = append(value.Questions, third)
	questionRef, err := putJSON(reader, value)
	if err != nil {
		t.Fatal(err)
	}
	oldPresentation, _ := publishedStepOutput(stepByRef(&state, "framing_questions"), semanticQuestionPresentationV1)
	brief.Facts.QuestionnaireRef = questionRef
	presentationRef, err := putJSON(reader, brief.Facts)
	if err != nil {
		t.Fatal(err)
	}
	briefRef, err := putJSON(reader, brief)
	if err != nil {
		t.Fatal(err)
	}
	replacements := map[store.ContentRef]store.ContentRef{oldQuestionnaire: questionRef, oldPresentation: presentationRef, state.PendingInteraction.Brief: briefRef}
	log, err := reader.ReadRunLogV2(path)
	if err != nil {
		t.Fatal(err)
	}
	var data []byte
	for _, entry := range log.Entries {
		if entry.StepRef != nil && *entry.StepRef == "framing_questions" && (entry.Kind == "artifact_published" || entry.Kind == "interaction_requested") {
			for i, ref := range entry.Refs {
				if next, ok := replacements[ref]; ok {
					entry.Refs[i] = next
				}
			}
		}
		raw, err := json.Marshal(entry)
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, raw...)
		data = append(data, '\n')
	}
	if err = os.WriteFile(filepath.Join(path, store.RunLogV2Name), data, 0600); err != nil {
		t.Fatal(err)
	}
	response := questionAnswerResponse051(brief, "  Correct the first premise rather than force a choice.\nΩ ")
	response.Answers = append([]deliberate.SemanticTextAnswer{{QuestionRef: brief.Facts.PresentedQuestionRefs[1], Text: "Unresolved until an independent expectation exists."}}, response.Answers...)
	result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, response)
	if err != nil || result.Outcome == "failed" {
		t.Fatalf("Cue: %+v %v", result, err)
	}
	state = readRunState(t, path)
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	task, err := readCounselTaskInputV8(reader, state, resolution, counselWaveRoles051(t, reader, state)[0])
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	if len(task.QuestionContext.Questions) != 2 || !reflect.DeepEqual(task.QuestionContext.Answers, response.Answers) || bytes.Contains(raw, []byte("DO-NOT-PROJECT")) || bytes.Contains(raw, []byte("UNPRESENTED-QUESTION")) || bytes.Contains(raw, []byte(`"role_positions"`)) {
		t.Fatalf("wrong presented context or answers: %s", raw)
	}
	packetRef, _ := questionAnswerPacket051(t, path)
	for i, answer := range response.Answers {
		loc := task.SupportAliases["answer:"+answer.QuestionRef]
		want := deliberate.CounselSourceLocation{ContentRef: packetRef, Pointer: []string{"/answers/0", "/answers/1"}[i]}
		if loc != want {
			t.Fatalf("answer alias lost supplied order: %+v", loc)
		}
	}
	for i, question := range task.QuestionContext.Questions {
		want := value.Questions[i]
		if question.QuestionRef != want.QuestionRef || question.Text != want.Text || question.Premise != want.Premise || question.AskingNowReason != want.AskingNowReason || !reflect.DeepEqual(question.OfferedOutcomes, want.OfferedOutcomes) || !reflect.DeepEqual(question.Dependencies, want.Dependencies) || !reflect.DeepEqual(question.SupportRefs, want.SupportRefs) {
			t.Fatal("presented question fields changed")
		}
	}
}

func Test051CounselSemanticReadBoundaries(t *testing.T) {
	path, state, resolution := counselSemanticState051(t, "aria", false)
	reader := mustReader(t, path)
	step := stepByRef(&state, "framing_counsel")
	presentation, err := readJSON[semanticQuestionPresentationWireV1](reader, step.Inputs[0].Content)
	if err != nil {
		t.Fatal(err)
	}
	wave, err := readJSON[rawBallotWaveV2](reader, presentation.BallotWaveRef)
	if err != nil {
		t.Fatal(err)
	}
	ballotForRole, err := readJSON[rawFindingBallotV2](reader, wave.BallotRefs[0])
	if err != nil {
		t.Fatal(err)
	}
	role := ballotForRole.RoleID
	for _, change := range []string{"open Questions", "missing Counsel input", "wrong stage", "missing answer input", "structural Questions input"} {
		t.Run(change, func(t *testing.T) {
			copy := state
			copy.Steps = slices.Clone(state.Steps)
			current := stepByRef(&copy, "framing_counsel")
			switch change {
			case "open Questions":
				stepByRef(&copy, "framing_questions").Status = "running"
			case "missing Counsel input":
				current.Inputs = nil
			case "wrong stage":
				current.StageRef = "options"
			case "missing answer input":
				current.Inputs = current.Inputs[:1]
			case "structural Questions input":
				current.Inputs = slices.Clone(current.Inputs)
				current.Inputs[0].ArtifactType = "chorus-review.framing-questions-facts.v3"
			}
			if _, err := readCounselTaskInputV8(reader, copy, resolution, role); err == nil {
				t.Fatal("missing current handoff admitted")
			}
		})
	}
	for name, ref := range map[string]store.ContentRef{"presentation": step.Inputs[0].Content, "wave": presentation.BallotWaveRef, "ballot": wave.BallotRefs[0], "questionnaire": presentation.QuestionnaireRef, "answer": step.Inputs[1].Content} {
		t.Run("missing "+name, func(t *testing.T) {
			questionAnswerRemove051(t, reader, ref)
			if _, err := readCounselTaskInputV8(reader, state, resolution, role); err == nil {
				t.Fatal("missing operand admitted")
			}
		})
	}
	t.Run("JSON", func(t *testing.T) {
		ref, err := reader.PutBlob([]byte("{"))
		if err != nil {
			t.Fatal(err)
		}
		copy := state
		copy.Steps = slices.Clone(state.Steps)
		current := stepByRef(&copy, "framing_counsel")
		current.Inputs = slices.Clone(current.Inputs)
		current.Inputs[0].Content = ref
		if _, err = readCounselTaskInputV8(reader, copy, resolution, role); err == nil {
			t.Fatal("malformed presentation projected")
		}
	})
	t.Run("copied original ballot", func(t *testing.T) {
		ballot, err := readJSON[rawFindingBallotV2](reader, wave.BallotRefs[0])
		if err != nil {
			t.Fatal(err)
		}
		response, err := readJSON[deliberate.RawFindingBallotResponse](reader, ballot.ResponseRef)
		if err != nil {
			t.Fatal(err)
		}
		response.Judgments[0].Disposition = "copied recorded disposition"
		ballot.RoleID = "copied-recorded-role"
		ballot.ResponseRef, err = putJSON(reader, response)
		if err != nil {
			t.Fatal(err)
		}
		ref, err := putJSON(reader, ballot)
		if err != nil {
			t.Fatal(err)
		}
		copiedWave := wave
		copiedWave.BallotRefs = []store.ContentRef{ref}
		copiedWave.Schema = "copied recorded wave"
		copiedPresentation := presentation
		copiedPresentation.BallotWaveRef, err = putJSON(reader, copiedWave)
		if err != nil {
			t.Fatal(err)
		}
		presentationRef, err := putJSON(reader, copiedPresentation)
		if err != nil {
			t.Fatal(err)
		}
		copy := state
		copy.Steps = slices.Clone(state.Steps)
		current := stepByRef(&copy, "framing_counsel")
		current.Inputs = slices.Clone(current.Inputs)
		current.Inputs[0].Content = presentationRef
		task, err := readCounselTaskInputV8(reader, copy, resolution, ballot.RoleID)
		if err != nil || task.OwnBallot == nil || task.OwnBallot.RoleRef != ballot.RoleID || task.OwnBallot.BallotRef != ref || !reflect.DeepEqual(task.OwnBallot.Response, response) {
			t.Fatalf("original ballot data re-admitted: %+v %v", task, err)
		}
	})
	t.Run("copied typed values", func(t *testing.T) {
		packet, err := readJSON[deliberate.SemanticAnswerPacketV1](reader, step.Inputs[1].Content)
		if err != nil {
			t.Fatal(err)
		}
		packet.PacketSchema = "copied recorded marker"
		packet.QuestionnaireRef = step.Inputs[0].Content
		packet.Answers[0].Text = " "
		packet.Answers[0].QuestionRef = "copied-recorded-answer"
		ref, err := putJSON(reader, packet)
		if err != nil {
			t.Fatal(err)
		}
		copy := state
		copy.Steps = slices.Clone(state.Steps)
		current := stepByRef(&copy, "framing_counsel")
		current.Inputs = slices.Clone(current.Inputs)
		current.Inputs[1].Content = ref
		captured := resolution
		captured.EffectiveProfile.CounselPriorityLimits = map[string]int{"recorded": -1}
		task, err := readCounselTaskInputV8(reader, copy, captured, role)
		if err != nil || !reflect.DeepEqual(task.QuestionContext.Answers, packet.Answers) || !reflect.DeepEqual(task.PriorityLimits, captured.EffectiveProfile.CounselPriorityLimits) {
			t.Fatalf("captured data re-admitted: %+v %v", task, err)
		}
	})
}
