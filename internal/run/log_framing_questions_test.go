package run

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

func TestCompositionZeroQuestionPolicyHandoff(t *testing.T) {
	exerciseCompositionLegacyCutover(t, 0, false, func(t *testing.T, _, _, path string, _ State, _ semanticQuestionBriefV1) {
		assertNativeQuestionsReportCause(t, path, "Questions are disabled by the captured profile.", "Questions generation returned an empty result.")
	})
}

func assertNativeQuestionsReportCause(t *testing.T, path, want, absent string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(path, "report.md"))
	if err != nil || !bytes.Contains(data, []byte(want)) || bytes.Contains(data, []byte(absent)) {
		t.Fatalf("actual REPORT Questions cause want=%q absent=%q: %s %v", want, absent, data, err)
	}
}

func TestCompositionPositiveF1StopTerminal(t *testing.T) {
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, true, "")
}

func TestCompositionFailedBallotPreservesSuccessfulPeers(t *testing.T) {
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-ballot-000004")
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "observe")
}

func TestCompositionBallotRetryRetainsSuccessfulPeers(t *testing.T) {
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-ballot-000004")
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "retry")
}

func TestCompositionThreeFailedBallotsRecoverIndependently(t *testing.T) {
	t.Setenv("CHORUS_FIXTURE_MALFORM_PREFIX", "framing-ballot-")
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "multi")
}

func TestCompositionRepeatedThreeBallotRecovery(t *testing.T) {
	t.Setenv("CHORUS_FIXTURE_MALFORM_PREFIX", "framing-ballot-")
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "multi_twice")
}

func TestCompositionThreeBallotRetryLoggedCuts(t *testing.T) {
	for _, boundary := range []string{"answer", "authorized", "started", "started_answered"} {
		t.Run(boundary, func(t *testing.T) {
			t.Setenv("CHORUS_FIXTURE_MALFORM_PREFIX", "framing-ballot-")
			exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "multi_cut_"+boundary)
		})
	}
}

func TestCompositionBallotOperatorSupply(t *testing.T) {
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-ballot-000004")
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "supply")
}

func TestCompositionBallotOperatorSupplyLoggedCuts(t *testing.T) {
	for _, boundary := range []string{"answered", "selected_row", "predecessor", "wave", "operator_output"} {
		t.Run(boundary, func(t *testing.T) {
			t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-ballot-000004")
			exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "supply_cut_"+boundary)
		})
	}
}

func TestCompositionBallotAndF1AfterLiveSourceDeletion(t *testing.T) {
	exerciseCompositionLegacyCutover(t, 4, false, func(t *testing.T, root, installed, path string, state State, _ semanticQuestionBriefV1) {
		before := managedBytes(t, path)
		for _, rel := range []string{"config-home", "input", "review-bundle.yaml"} {
			if err := os.RemoveAll(filepath.Join(root, rel)); err != nil {
				t.Fatal(err)
			}
		}
		output, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
		if e != nil || !equalBytes(before, managedBytes(t, path)) {
			t.Fatalf("captured F1 after deleted live files changed managed bytes: %s %v", output, e)
		}
	})
}

func TestCompositionBallotCompatibleRemap(t *testing.T) {
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-ballot-000004")
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "remap")
}

func testCompositionBallotHeldCapacityAndPeerOverlap(t *testing.T) {
	for _, capacity := range []int{0, 1, 3} {
		t.Run(fmt.Sprintf("capacity-%d", capacity), func(t *testing.T) { exerciseCompositionLegacyCutoverWithCapacity(t, 4, false, false, "held", capacity) })
	}
}

func TestCompositionBallotInvalidRecoveryAndStop(t *testing.T) {
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-ballot-000004")
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "invalid")
}

func TestCompositionBallotRetryLoggedCuts(t *testing.T) {
	for _, boundary := range []string{"answer", "authorized", "started"} {
		t.Run(boundary, func(t *testing.T) {
			t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-ballot-000004")
			exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "retry_cut_"+boundary)
		})
	}
}

func TestCompositionBallotInitialAndSettledSuccessorCuts(t *testing.T) {
	for _, boundary := range []string{"assignment_first", "assignment_last", "preinputs", "initial_plan", "settled", "outputs", "finished"} {
		t.Run(boundary, func(t *testing.T) {
			exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "cut_ballots_"+boundary)
		})
	}
}

func TestCompositionBallotFirstCompletedRemainingPendingCut(t *testing.T) {
	exerciseCompositionLegacyCutoverWithCapacity(t, 4, false, false, "cut_ballots_partial_first", 1)
}

func TestCompositionF1StartedBeforeInputsCut(t *testing.T) {
	exerciseCompositionLegacyCutover(t, 4, false, func(t *testing.T, root, installed, path string, state State, _ semanticQuestionBriefV1) {
		full, e := ReadReducedRunLogV2(mustReader(t, path), path)
		if e != nil || full.FirstUnreadable != nil {
			t.Fatal(e)
		}
		cut := 0
		for index, entry := range full.Entries {
			if entry.StepRef != nil && *entry.StepRef == "framing_questions" && entry.Kind == "stage_started" {
				cut = index + 1
				break
			}
		}
		if cut == 0 {
			t.Fatal("F1 first start lacks log entry")
		}
		logPath := filepath.Join(path, store.RunLogV2Name)
		data, e := os.ReadFile(logPath)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(logPath, bytes.Join(bytes.SplitAfter(data, []byte{'\n'})[:cut], nil), 0600); e != nil {
			t.Fatal(e)
		}
		out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
		if e != nil {
			t.Fatalf("F1 start cut cannot restore admitted ballot inputs: %s %v", out, e)
		}
		resumed := readRunState(t, path)
		if resumed.PendingInteraction == nil || stepByRef(&resumed, "framing_questions") == nil || len(stepByRef(&resumed, "framing_questions").Inputs) < 5 {
			t.Fatal("F1 start cut lost captured structural inputs")
		}
	})
}

func TestCompositionF1StopLogPrefixCuts(t *testing.T) {
	for _, boundary := range []string{"answered", "outcome", "stage_finished"} {
		t.Run(boundary, func(t *testing.T) {
			noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
			cut := func(t *testing.T, root, installed, path string, _ State, _ semanticQuestionBriefV1) {
				admitted, e := ReadReducedRunLogV2(mustReader(t, path), path)
				if e != nil || admitted.FirstUnreadable != nil {
					t.Fatal(e)
				}
				position := 0
				for i, entry := range admitted.Entries {
					if entry.StepRef == nil || *entry.StepRef != "framing_questions" {
						continue
					}
					if boundary == "answered" && entry.Kind == "interaction_answered" || boundary == "outcome" && entry.Kind == "artifact_published" && entry.Facts["artifact_type"] == semanticQuestionOutcomeV1 || boundary == "stage_finished" && entry.Kind == "stage_finished" {
						position = i + 1
						break
					}
				}
				if position == 0 {
					t.Fatalf("missing F1 Stop %s cut", boundary)
				}
				logPath := filepath.Join(path, store.RunLogV2Name)
				wire, e := os.ReadFile(logPath)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(logPath, bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:position], nil), 0600); e != nil {
					t.Fatal(e)
				}
				out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
				if e != nil {
					t.Fatalf("F1 Stop %s cut did not finish recorded answer: %s %v", boundary, out, e)
				}
				final := readRunState(t, path)
				if final.Run.Status != "terminal" || final.PendingInteraction != nil || stepByRef(&final, "framing_counsel") != nil {
					t.Fatalf("F1 Stop %s cut fabricated counsel or lost terminal", boundary)
				}
				for _, item := range stepByRef(&final, "framing_questions").Outputs {
					if item.ArtifactType == deliberate.SemanticAnswerPacketV1Schema {
						t.Fatalf("Stop %s fabricated an answer packet", boundary)
					}
				}
			}
			exerciseCompositionLegacyCutoverWithAction(t, 4, false, true, "", noop, cut)
		})
	}
}

func TestCompositionSemanticEmptyQuestionHandoff(t *testing.T) {
	t.Setenv("CHORUS_FIXTURE_EMPTY_TASK", "framing-question-generation-000007")
	exerciseCompositionLegacyCutover(t, 4, false, func(t *testing.T, _, _, path string, _ State, _ semanticQuestionBriefV1) {
		assertNativeQuestionsReportCause(t, path, "Questions generation returned an empty result.", "Questions are disabled by the captured profile.")
	})
}

func TestCompositionZeroQuestionLogPrefixCuts(t *testing.T) {
	for _, boundary := range []string{"ballots_finished", "counsel_started"} {
		t.Run(boundary, func(t *testing.T) {
			cut := func(t *testing.T, root, installed, path string, state State, _ semanticQuestionBriefV1) {
				admitted, e := ReadReducedRunLogV2(mustReader(t, path), path)
				if e != nil || admitted.FirstUnreadable != nil {
					t.Fatal(e)
				}
				position := 0
				for i, entry := range admitted.Entries {
					if boundary == "ballots_finished" && entry.Kind == "stage_finished" && entry.StepRef != nil && *entry.StepRef == "framing_ballots" || boundary == "counsel_started" && entry.Kind == "stage_started" && entry.StepRef != nil && *entry.StepRef == "framing_counsel" {
						position = i + 1
						break
					}
				}
				if position == 0 {
					t.Fatalf("missing no-question %s log cut", boundary)
				}
				logPath := filepath.Join(path, store.RunLogV2Name)
				wire, e := os.ReadFile(logPath)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(logPath, bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:position], nil), 0600); e != nil {
					t.Fatal(e)
				}
				output, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
				if e != nil {
					t.Fatalf("zero-question %s cut could not recover from facts: %s %v", boundary, output, e)
				}
				after := readRunState(t, path)
				counsel := stepByRef(&after, "framing_counsel")
				if after.PendingInteraction == nil || stepByRef(&after, "framing_questions") != nil || counsel == nil || counsel.Status != "completed" || len(counsel.Inputs) < 1 || counsel.Inputs[0].ArtifactType != rawBallotWaveV2Type {
					t.Fatalf("zero-question cut fabricated packet or lost its one-invocation handoff: %+v", counsel)
				}
				if _, published := publishedStepOutput(counsel, "chorus-review.counsel-wave.v1"); !published {
					t.Fatal("zero-question cut completion lost its Counsel result publication")
				}
			}
			exerciseCompositionLegacyCutover(t, 0, false, cut)
		})
	}
}

func TestCompositionPositiveF1AnswerLogPrefixCuts(t *testing.T) {
	for _, boundary := range []string{"interaction_answered", "packet", "outcome", "stage_finished", "counsel_started"} {
		t.Run(boundary, func(t *testing.T) {
			noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
			cut := func(t *testing.T, root, installed, path string, state State, _ semanticQuestionBriefV1) {
				admitted, e := ReadReducedRunLogV2(mustReader(t, path), path)
				if e != nil || admitted.FirstUnreadable != nil {
					t.Fatalf("completed F1 has invalid log: %v", e)
				}
				position := 0
				for i, entry := range admitted.Entries {
					if entry.StepRef == nil || *entry.StepRef != "framing_questions" && boundary != "counsel_started" {
						continue
					}
					matched := entry.Kind == boundary
					if boundary == "packet" {
						matched = entry.Kind == "artifact_published" && entry.Facts["artifact_type"] == deliberate.SemanticAnswerPacketV1Schema
					}
					if boundary == "outcome" {
						matched = entry.Kind == "artifact_published" && entry.Facts["artifact_type"] == semanticQuestionOutcomeV1
					}
					if boundary == "counsel_started" {
						matched = entry.Kind == "stage_started" && entry.StepRef != nil && *entry.StepRef == "framing_counsel"
					}
					if matched {
						position = i + 1
						break
					}
				}
				if position == 0 {
					for i, entry := range admitted.Entries {
						if i > len(admitted.Entries)-18 {
							t.Logf("entry %d kind=%s step=%v facts=%v", i, entry.Kind, entry.StepRef, entry.Facts)
						}
					}
					t.Fatalf("missing real F1 cut boundary %s", boundary)
				}
				logPath := filepath.Join(path, store.RunLogV2Name)
				wire, e := os.ReadFile(logPath)
				if e != nil {
					t.Fatal(e)
				}
				lines := bytes.SplitAfter(wire, []byte{'\n'})
				if len(lines) < position {
					t.Fatal("F1 cut exceeds admitted log lines")
				}
				if e = os.WriteFile(logPath, bytes.Join(lines[:position], nil), 0600); e != nil {
					t.Fatal(e)
				}
				_ = os.Remove(filepath.Join(root, "config-home", "chorus-review", "profiles.yaml"))
				_ = os.Remove(filepath.Join(root, "config-home", "chorus-review", "prompts.yaml"))
				output, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
				if e != nil {
					t.Fatalf("accepted F1 %s cut did not complete from captured log: %s %v", boundary, output, e)
				}
			}
			exerciseCompositionLegacyCutover(t, 4, false, noop, cut)
		})
	}
}

func TestCompositionPositiveF1InvalidCueIsNonretained(t *testing.T) {
	exerciseCompositionLegacyCutover(t, 4, false, func(t *testing.T, root, installed, path string, state State, brief semanticQuestionBriefV1) {
		for _, caseName := range []string{"unadvertised_action", "blank_text", "unknown_question", "stale_id", "checkpoint_shaped"} {
			answers := []deliberate.SemanticTextAnswer{}
			for _, ref := range brief.Facts.PresentedQuestionRefs {
				answers = append(answers, deliberate.SemanticTextAnswer{QuestionRef: ref, Text: "Require repeatability and a separately fixed correctness oracle for this correction."})
			}
			response := map[string]any{"response_schema": deliberate.FramingTextAnswersV1Schema, "action": "continue", "questionnaire_ref": brief.Facts.QuestionnaireRef, "answers": answers}
			interaction := state.PendingInteraction.InteractionRef
			switch caseName {
			case "unadvertised_action":
				response["action"] = "retry"
			case "blank_text":
				answers[0].Text = " \t "
			case "unknown_question":
				answers[0].QuestionRef = "unpresented-question"
			case "stale_id":
				interaction = "interaction-999999"
			case "checkpoint_shaped":
				response["checkpoint_digest"] = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
			}
			before := managedBytes(t, path)
			answer := writeStructuredCue(t, root, "invalid-"+caseName+".yaml", interaction, response)
			if raw, err := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer); err == nil {
				t.Fatalf("%s accepted invalid F1 answer: %s", caseName, raw)
			}
			if !equalBytes(before, managedBytes(t, path)) {
				t.Fatalf("%s retained rejected F1 bytes", caseName)
			}
			after := readRunState(t, path)
			if after.PendingInteraction == nil || after.PendingInteraction.InteractionRef != state.PendingInteraction.InteractionRef || after.PendingInteraction.Brief != state.PendingInteraction.Brief {
				t.Fatalf("%s changed immutable F1 presentation", caseName)
			}
		}
	})
}
