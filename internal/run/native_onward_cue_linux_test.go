package run

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func TestNativeOnwardLockedCue057(t *testing.T) {
	root, source := t.TempDir(), productTestPath(t, ".")
	release := buildinfo.Identity{Version: "v0.0.0-spec057-cue", Commit: "4e4054a0faef87fd1706b4e3623e6fefb7508455", OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
	binary := filepath.Join(root, "candidate")
	buildCtx, stop := context.WithTimeout(t.Context(), 60*time.Second)
	defer stop()
	build := exec.CommandContext(buildCtx, "go", "build", "-mod=readonly", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review")
	build.Dir = source
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build actual test CLI: %s %v", out, err)
	}
	installed := stageParallelProcessBundle(t, root, source, binary, release)
	pinned, err := bundle.OpenSession(filepath.Dir(filepath.Dir(installed)))
	if err != nil {
		t.Fatal(err)
	}
	testNativeOnwardPublisher057(t, pinned, func(dir string, scope nativeOnwardScope, id string, revision int64) {
		answerPath := filepath.Join(root, "answer.yaml")
		blob, err := prepareWaveJSON(&scope)
		if err != nil {
			t.Fatal(err)
		}
		answer := nativeOnwardResponse{nativeOnwardResponseSchema, "stop", revision, blob.Ref.BlobRef}
		sink := newReviewProgressCapture()
		cue := func(answer nativeOnwardResponse) (SingResult, error) {
			t.Helper()
			body, err := json.Marshal(answer)
			if err != nil {
				t.Fatal(err)
			}
			wire := fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", id, body)
			if err := os.WriteFile(answerPath, []byte(wire), 0600); err != nil {
				t.Fatal(err)
			}
			return (Service{}).Cue(attachReviewProgressCapture(t.Context(), sink), CueInput{RunPath: dir, AnswerPath: answerPath})
		}
		logPath := filepath.Join(dir, store.RunLogV2Name)
		before, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		stale := answer
		stale.Revision++
		if _, err := cue(stale); err == nil || !strings.Contains(err.Error(), "revision and action") {
			t.Fatalf("stale response did not reach exact locked rejection: %v", err)
		}
		after, err := os.ReadFile(logPath)
		if err != nil || string(after) != string(before) {
			t.Fatalf("stale answer changed the recorded prefix: %v", err)
		}
		stopped, err := cue(answer)
		if err != nil || stopped.Status == nil || *stopped.Status != "failed" || stopped.NativeRecovery == nil || stopped.NativeRecovery.Disclosure != nil || len(stopped.NativeRecovery.Outstanding) != 1 {
			t.Fatalf("locked stop lost its retained uncertainty or effect boundary: %+v %v", stopped, err)
		}
		r, _, err := store.OpenReader(dir)
		if err != nil {
			t.Fatal(err)
		}
		prefix, err := ReadReducedRunLogV2(r, dir)
		if err != nil || prefix.FirstUnreadable != nil || prefix.State.PendingInteraction != nil || len(prefix.State.Attempts) != 1 {
			t.Fatalf("locked stop changed existing attempts or left its choice open: %v %v", prefix.FirstUnreadable, err)
		}
		if frames := sink.snapshot(); len(frames) != 0 {
			t.Fatalf("onward refusal or Stop fabricated call activity: %q", frames)
		}
	})
	t.Run("proceed on the exact recorded graph", func(t *testing.T) {
		testNativeOnwardPublisher057(t, pinned, func(dir string, scope nativeOnwardScope, id string, revision int64) {
			member := scope.Members[0]
			description := OperationDescription{ID: "controlled-onward", Kind: StepKindWave, StageRef: scope.Stage, StepRef: scope.Step, Wave: onwardCueTestWave{scope}}
			recipeID := member.Assessment.RecipeID
			s := Service{
				StageGraph: func(ConfigurationResolutionV8) (StageGraph, error) {
					return StageGraph{Entry: description.ID, Operations: []OperationDescription{description}}, nil
				},
				nativeRecipeFor: func(catalog.ResolvedTarget) *inference.NativeRecipe { return &inference.NativeRecipe{ID: recipeID} },
			}
			blob, err := prepareWaveJSON(&scope)
			if err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(nativeOnwardResponse{nativeOnwardResponseSchema, "proceed", revision, blob.Ref.BlobRef})
			if err != nil {
				t.Fatal(err)
			}
			wire := []byte(fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", id, body))
			logPath := filepath.Join(dir, store.RunLogV2Name)
			before, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			sink := newReviewProgressCapture()
			ctx := attachReviewProgressCapture(t.Context(), sink)
			recipeID = "new-recipe-outside-offered-scope"
			if _, err := s.cueAnswer(ctx, dir, wire); err == nil || !strings.Contains(err.Error(), "eligibility or risk changed") {
				t.Fatalf("recipe drift did not reach the exact locked refusal: %v", err)
			}
			after, err := os.ReadFile(logPath)
			if err != nil || string(after) != string(before) {
				t.Fatalf("stale proceed added a recorded effect: %v", err)
			}
			recipeID = member.Assessment.RecipeID
			accepted, err := s.cueAnswer(ctx, dir, wire)
			if err != nil || !accepted.continueAfterCue || accepted.NativeRecovery == nil || accepted.NativeRecovery.Disclosure != nil || len(sink.snapshot()) != 0 {
				t.Fatalf("exact locked proceed did not authorize its stored choice: %+v %v", accepted, err)
			}
			r, _, err := store.OpenReader(dir)
			if err != nil {
				t.Fatal(err)
			}
			prefix, err := ReadReducedRunLogV2(r, dir)
			if err != nil || prefix.FirstUnreadable != nil || prefix.State.PendingInteraction != nil || len(prefix.State.Attempts) != 1 || newNativeOnwardGate(prefix.State, scope.Step, scope.Wave, scope.Plan) == nil {
				t.Fatalf("admitted choice did not reopen at the exact no-entry boundary: %v %v", err, prefix.FirstUnreadable)
			}
		})
	})
}

// This fixture supplies a controlled graph owner and captured request. The
// production Cue performs plan validation, row and decision joins, typed
// response admission and synchronized append. No process is started here.
type onwardCueTestWave struct{ scope nativeOnwardScope }

func (b onwardCueTestWave) locateWave(r *store.Store, state State, log ReducedRunLog) (wavePosition, error) {
	member := b.scope.Members[0]
	wave, err := readJSON[AssignmentWaveV1](r, b.scope.Wave)
	if err != nil {
		return wavePosition{}, err
	}
	plan, err := readJSON[ParallelCallPlanV1](r, b.scope.Plan)
	if err != nil {
		return wavePosition{}, err
	}
	owner, err := readJSON[AssignmentV1](r, member.Assignment)
	if err != nil {
		return wavePosition{}, err
	}
	row := log.AssignmentExecution.Assignments[1]
	return wavePosition{Owner: stepByRef(&state, b.scope.Step), WaveRef: b.scope.Wave, Wave: &wave, WaveStatus: "authorized", Plan: &plan, PlanRef: b.scope.Plan, Members: []waveMemberPosition{{Owner: owner, Row: row, Request: member.Request}}}, nil
}

func (b onwardCueTestWave) hydrateWaveMember(_ *store.Store, _ State, position wavePosition, member waveMemberPosition) (waveCallV8, error) {
	call := stageCall{TaskRef: member.Owner.TaskRef, Role: member.Owner.RoleID, AssignmentRef: member.Row.AssignmentArtifactRef, DecisionRef: *member.Row.DecisionRef, WaveRef: position.WaveRef, Target: catalog.ResolvedTarget{TargetRef: b.scope.Members[0].Target, WiringKind: inference.WiringMCPStdio}}
	return waveCallV8{call: call, requestRef: member.Request, envelope: request.ExecutorRequestV3{AssignmentRef: call.AssignmentRef, AssignmentDecisionRef: call.DecisionRef}}, nil
}
