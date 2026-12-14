package run

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/store"
)

// These are original log-line cuts from actual native CLI runs. They exercise
// publication recovery, not a claim that a process died naturally at each cut.
func TestReviewCompletionNativePublicationRestarts(t *testing.T) {
	t.Run("review-only", func(t *testing.T) {
		binary, release, fixture := emptyReviewBuild064(t)
		_, installed, bundle, dir := emptyReviewInputs064(t, binary, release, fixture, "", false)
		initial := parallelProcessResult(t, installed, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", bundle)
		testNativeReviewCompletionRestartCuts(t, installed, *initial.Run, dir, false)
	})
	t.Run("framing-input", func(t *testing.T) {
		testNativeFramingInput051(t, "", "completion_restart")
	})
}

func testNativeReviewCompletionRestartCuts(t *testing.T, installed, path, dir string, downstream bool) {
	t.Helper()
	reader := mustReader(t, path)
	whole, err := ReadReducedRunLogV2(reader, path)
	if err != nil || whole.FirstUnreadable != nil {
		t.Fatalf("uninterrupted native log: %v", err)
	}
	original := stateFromReducedRunLogV2(whole.State)
	if original.ReviewControl.CompletedReviewRef == nil || original.ReviewControl.ApprovedReviewRecordRef != nil || len(heldStarts(t, dir)) != 3 {
		t.Fatal("native journey lacks its three-call factual completion")
	}
	logPath := filepath.Join(path, store.RunLogV2Name)
	wire, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(wire, []byte{'\n'})
	commit, closed, presented := -1, -1, -1
	for i, entry := range whole.Entries {
		if entry.StepRef == nil {
			continue
		}
		if *entry.StepRef == reviewCompletionStepRef {
			if entry.Kind == "artifact_published" && entry.Facts["artifact_type"] == ReviewCompletionArtifactV1 {
				commit = i
			}
			if entry.Kind == "stage_finished" {
				closed = i
			}
		}
		if *entry.StepRef == "framing_input" && entry.Kind == "interaction_requested" {
			presented = i
		}
	}
	if commit < 1 || closed <= commit || downstream && presented <= closed {
		t.Fatal("native log lacks the ordered completion and successor cuts")
	}
	cuts := []struct {
		name  string
		count int
	}{{"before-commit", commit}, {"after-commit", commit + 1}, {"after-closure", closed + 1}}
	if downstream {
		cuts = append(cuts, struct {
			name  string
			count int
		}{"before-framing-presentation", presented})
	}
	for _, cut := range cuts {
		t.Run(cut.name, func(t *testing.T) {
			prefix := bytes.Join(lines[:cut.count], nil)
			if err := os.WriteFile(logPath, prefix, 0600); err != nil {
				t.Fatal(err)
			}
			before, err := ReadReducedRunLogV2(reader, path)
			if err != nil || before.FirstUnreadable != nil {
				t.Fatalf("native prefix admission: %v", err)
			}
			bound := before.State.ReviewControl.CompletedReviewRef
			if (bound != nil) != (cut.count > commit) {
				t.Fatal("completion reference did not bind exactly at its committing event")
			}
			parallelProcessResult(t, installed, "sing", "--run", path)
			after, err := ReadReducedRunLogV2(reader, path)
			if err != nil || after.FirstUnreadable != nil {
				t.Fatalf("native restart admission: %v", err)
			}
			state := stateFromReducedRunLogV2(after.State)
			if !reflect.DeepEqual(original.AssignmentExecution, state.AssignmentExecution) || !reflect.DeepEqual(reviewStep(&original).Attempts, reviewStep(&state).Attempts) || len(heldStarts(t, dir)) != 3 {
				t.Fatal("completing restart changed assignment/attempt identity or redispatched settled work")
			}
			if state.ReviewControl.CompletedReviewRef == nil || *state.ReviewControl.CompletedReviewRef != *original.ReviewControl.CompletedReviewRef || state.ReviewControl.ApprovedReviewRecordRef != nil {
				t.Fatal("native restart changed the content-addressed completion or invented approval")
			}
			if !reflect.DeepEqual(state.PendingInteraction, original.PendingInteraction) || !reflect.DeepEqual(state.Terminal, original.Terminal) {
				t.Fatal("native restart changed the uninterrupted successor boundary")
			}
			if downstream && (state.PendingInteraction == nil || stepByRef(&state, "framing_ballots") != nil) || !downstream && (state.Terminal == nil || state.PendingInteraction != nil) {
				t.Fatal("restart invented a final interaction or crossed the Framing seam")
			}
			publications, completions, interactions := 0, 0, 0
			for i, entry := range after.Entries {
				if entry.Kind == "interaction_answered" {
					t.Fatal("completion restart fabricated an operator answer")
				}
				if entry.Kind == "interaction_requested" {
					interactions++
				}
				if entry.StepRef != nil && *entry.StepRef == reviewCompletionStepRef {
					if entry.Kind == "artifact_published" {
						publications++
					}
					if entry.Kind == "stage_finished" {
						completions++
					}
				}
				if cut.count > commit && i >= cut.count && entry.StepRef != nil && *entry.StepRef == "review" {
					t.Fatal("post-commit restart republished or re-executed the Review wave")
				}
			}
			wantInteractions := 0
			if downstream {
				wantInteractions = 1
			}
			if publications != 1 || completions != 1 || interactions != wantInteractions {
				t.Fatalf("restart duplicated completion or interaction: %d/%d/%d", publications, completions, interactions)
			}
			restarted, err := os.ReadFile(logPath)
			if err != nil || !bytes.HasPrefix(restarted, prefix) {
				t.Fatal("native restart rewrote its admitted prefix", err)
			}
			stable := managedBytes(t, path)
			parallelProcessResult(t, installed, "sing", "--run", path)
			if !equalBytes(stable, managedBytes(t, path)) || len(heldStarts(t, dir)) != 3 {
				t.Fatal("repeated native restart was not idempotent")
			}
		})
	}
}

// Produce the pending interaction with the accepted pre-S2 executable. No
// current-generation root is relabeled to manufacture a historical contract.
func TestReviewCompletionNativeCapturedApprovalCompatibility(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("requires the exact legacy producer whose bundle publisher uses Linux renameat2")
	}
	const baseline = "527f91ec8c498fc946706b8c7ae292d9c62aae9c"
	root := t.TempDir()
	source := filepath.Join(root, "baseline")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	archive := exec.Command("git", "archive", baseline)
	archive.Dir = productTestPath(t, ".")
	wire, err := archive.Output()
	if err != nil {
		t.Fatal("accepted baseline is required for the captured-contract witness", err)
	}
	unpack := exec.Command("tar", "--numeric-owner", "--no-same-owner", "-xf", "-", "-C", source)
	unpack.Stdin = bytes.NewReader(wire)
	if out, err := unpack.CombinedOutput(); err != nil {
		t.Fatalf("unpack baseline: %s %v", out, err)
	}
	release := buildinfo.Identity{Version: "v0.0.0-s2-approval-baseline", Commit: baseline, OperatingSystem: "linux", Architecture: "amd64"}
	binary := filepath.Join(root, "baseline-cli")
	build := exec.Command("go", "build", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review")
	build.Dir = source
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build baseline CLI: %s %v", out, err)
	}
	// The baseline's stager owns its canonical semantic-asset digests. Using
	// the candidate stager would impose the new contract on the old producer.
	oldBundle := filepath.Join(root, "baseline-bundle")
	stage := exec.Command("go", "run", "./cmd/chorus-review-bundle", "--source-root", source, "--layout", filepath.Join(source, "config/bundle-layout-v1.json"), "--binary", binary, "--output", oldBundle, "--version", release.Version, "--commit", release.Commit)
	stage.Dir = source
	if out, err := stage.CombinedOutput(); err != nil {
		t.Fatalf("stage baseline bundle: %s %v", out, err)
	}
	oldInstalled := filepath.Join(oldBundle, "bin/chorus-review")
	bundle, _, _, dir := parallelV3ProcessInputs(t, root, buildFixture(t), 0)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "release-all"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	initial := parallelProcessResult(t, oldInstalled, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", bundle)
	path := *initial.Run
	reader := mustReader(t, path)
	before, err := ReadReducedRunLogV2(reader, path)
	if err != nil || before.FirstUnreadable != nil || before.State.CapturedGraphIdentity != "" {
		t.Fatal("baseline did not produce its original captured graph", err)
	}
	state := stateFromReducedRunLogV2(before.State)
	if state.PendingInteraction == nil || state.ReviewControl.CurrentCandidateRef == nil || state.ReviewControl.CompletedReviewRef != nil {
		t.Fatal("baseline did not present its actual pending approval")
	}
	contract, err := capturedReviewControlResponseSchema(t, path, state)
	if err != nil || !bytes.Contains(contract, []byte("approve_review")) {
		t.Fatal("baseline lacks its captured approval response contract", err)
	}
	current, currentRelease, _ := emptyReviewBuild064(t)
	installed := stageParallelProcessBundle(t, t.TempDir(), productTestPath(t, "."), current, currentRelease)
	stable := managedBytes(t, path)
	parallelProcessResult(t, installed, "sing", "--run", path)
	if !equalBytes(stable, managedBytes(t, path)) || len(heldStarts(t, dir)) != 3 {
		t.Fatal("new build bypassed the old pending interaction or replayed its calls")
	}
	answer := writeStructuredCue(t, root, "captured-approval.json", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": ReviewControlResponseV1, "action": "approve_review", "candidate_ref": *state.ReviewControl.CurrentCandidateRef})
	parallelProcessResult(t, installed, "cue", path, "--answer", answer)
	final := readRunState(t, path)
	if final.Terminal == nil || final.ReviewControl.ApprovedReviewRecordRef == nil || final.ReviewControl.CompletedReviewRef != nil || len(heldStarts(t, dir)) != 3 || !reflect.DeepEqual(state.AssignmentExecution, final.AssignmentExecution) {
		t.Fatal("new build did not finish the captured approval contract truthfully")
	}
	afterContract, err := capturedReviewControlResponseSchema(t, path, final)
	if err != nil || !bytes.Equal(contract, afterContract) {
		t.Fatal("restart or answer changed the captured contract bytes", err)
	}
	parallelProcessResult(t, installed, "sing", "--run", path)
	if len(heldStarts(t, dir)) != 3 {
		t.Fatal("historically approved completion replayed settled calls")
	}
}
