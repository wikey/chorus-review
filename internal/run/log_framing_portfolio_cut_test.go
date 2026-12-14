package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

func TestCompositionNoBuildPortfolioAcceptedLogPrefixCuts(t *testing.T) {
	for _, boundary := range []string{"answer", "first_output", "result_output", "stage_finished"} {
		t.Run(boundary, func(t *testing.T) {
			counter := filepath.Join(t.TempDir(), "actual-launches")
			t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
			noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
			after := func(t *testing.T, root, installed, path string, _ State, _ semanticQuestionBriefV1) {
				for i := 0; i < 2; i++ {
					out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
					if e != nil {
						t.Fatalf("counsel progression: %s %v", out, e)
					}
				}
				state := readRunState(t, path)
				if state.PendingInteraction == nil {
					t.Fatal("no F2a")
				}
				brief, e := readJSON[problemPortfolioBriefWireV1](mustReader(t, path), state.PendingInteraction.Brief)
				if e != nil || len(brief.Contributions) != 3 {
					t.Fatal("portfolio lacks its three Counsel contributions", e)
				}
				base, e := readJSON[deliberate.ProblemCounselV2](mustReader(t, path), brief.Contributions[0].PayloadRef)
				if e != nil {
					t.Fatal(e)
				}
				problems := []deliberate.ProblemV1{}
				for _, item := range base.Items {
					problems = append(problems, deliberate.ProblemV1{ProblemRef: item.ItemRef, Purpose: "The operator authors the purpose for the assessed work covering " + strings.Join(item.FindingRefs, ", ") + ".", Outcome: "The operator defines the completed outcome for this selected work.", Boundaries: "The operator bounds this Problem to its covered findings.", FindingRefs: append([]string{}, item.FindingRefs...), Disposition: "defer", DispositionRationale: "The operator defers this controlled Problem while preserving its finding coverage."})
				}
				portfolio := deliberate.ProblemPortfolioV1{Strategy: "Retain the selected findings for an explicit operator deferral.", ProblemCountRationale: "One controlled Problem per selected finding keeps each deferral observable.", Problems: problems}
				cue := writeStructuredCue(t, root, "cut-no-build.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": deliberate.ProblemPortfolioResponseV1Schema, "facts_ref": brief.OriginRoot, "action": "authorize_complete_portfolio", "portfolio": portfolio})
				out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue)
				if e != nil {
					t.Fatalf("baseline no-build Cue: %s %v", out, e)
				}
				logged, e := ReadReducedRunLogV2(mustReader(t, path), path)
				if e != nil || logged.FirstUnreadable != nil {
					t.Fatal(e)
				}
				completed := stateFromReducedRunLogV2(logged.State)
				calls, e := os.ReadFile(counter)
				if e != nil {
					t.Fatal(e)
				}
				position := 0
				answered := false
				outputCount := 0
				for index, item := range logged.Entries {
					if item.StepRef == nil || *item.StepRef != "framing_portfolio" {
						continue
					}
					if item.Kind == "interaction_answered" {
						answered = true
					}
					if !answered {
						continue
					}
					if item.Kind == "artifact_published" {
						outputCount++
					}
					if boundary == "answer" && item.Kind == "interaction_answered" || boundary == "first_output" && item.Kind == "artifact_published" && outputCount == 1 || boundary == "result_output" && item.Kind == "artifact_published" && outputCount == 2 || boundary == "stage_finished" && item.Kind == "stage_finished" {
						position = index + 1
						break
					}
				}
				if position == 0 {
					t.Fatalf("missing F2a log cut %s", boundary)
				}
				logPath := filepath.Join(path, store.RunLogV2Name)
				wire, e := os.ReadFile(logPath)
				if e != nil {
					t.Fatal(e)
				}
				lines := bytes.SplitAfter(wire, []byte{'\n'})
				if len(lines) < position {
					t.Fatal("cut exceeds log")
				}
				if e = os.WriteFile(logPath, bytes.Join(lines[:position], nil), 0600); e != nil {
					t.Fatal(e)
				}
				_ = os.Remove(filepath.Join(root, "config-home", "chorus-review", "profiles.yaml"))
				_ = os.Remove(filepath.Join(root, "config-home", "chorus-review", "prompts.yaml"))
				out, e = parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
				if e != nil {
					t.Fatalf("accepted F2a %s cut did not complete from captured log: %s %v", boundary, out, e)
				}
				reopened := readRunState(t, path)
				if reopened.Run.Status != "terminal" || reopened.PendingInteraction != nil || stepByRef(&reopened, "framing_unit_factor") != nil || stepByRef(&reopened, "options_input") != nil || !reflect.DeepEqual(reopened.Terminal, completed.Terminal) || !reflect.DeepEqual(stepByRef(&reopened, "framing_portfolio").Outputs, stepByRef(&completed, "framing_portfolio").Outputs) {
					t.Fatalf("accepted F2a %s cut changed publication, invented work or remained open", boundary)
				}
				afterCalls, e := os.ReadFile(counter)
				if e != nil || !bytes.Equal(calls, afterCalls) {
					t.Fatal("no-build publication launched an inference process", e)
				}
			}
			exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "", noop, after)
		})
	}
}
