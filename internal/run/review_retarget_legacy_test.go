package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// This test compiles the accepted baseline, not a hand-written approximation of
// its call menu. Only the controller-owned fixture test is added to that source.
func TestReviewRetargetBaselinePendingRun(t *testing.T) {
	const baseline = "3fcdd557850fe5ea8efe0ea5d8531739acef502f"
	product := productTestPath(t, ".")
	command := exec.Command("git", "cat-file", "-e", baseline+"^{tree}")
	command.Dir = product
	if output, err := command.CombinedOutput(); err != nil {
		t.Skipf("baseline object required for cross-version fixture is unavailable: %v %s", err, output)
	}
	root := t.TempDir()
	source := filepath.Join(root, "baseline")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	command = exec.Command("git", "archive", baseline)
	command.Dir = product
	archive, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	command = exec.Command("tar", "--numeric-owner", "--no-same-owner", "-xf", "-", "-C", source)
	command.Stdin = bytes.NewReader(archive)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatal(err, string(output))
	}
	run := func(dir string, argv ...string) []byte {
		t.Helper()
		command := exec.Command(argv[0], argv[1:]...)
		command.Dir = dir
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("baseline fixture command %v: %v\n%s", argv, err, output)
		}
		return output
	}
	objects := bytes.TrimSpace(run(product, "git", "rev-parse", "--git-path", "objects"))
	objectPath := string(objects)
	if !filepath.IsAbs(objectPath) {
		objectPath = filepath.Join(product, objectPath)
	}
	// A private read-only-object view needs no reflogs or guessed committer
	// identity. Avoid Git's host/user discovery and its NSS/DNS probes.
	if err := os.MkdirAll(filepath.Join(source, ".git/objects/info"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, ".git/objects/info/alternates"), []byte(objectPath+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(source, ".git/refs/heads"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"HEAD": "ref: refs/heads/r2-baseline\n", "refs/heads/r2-baseline": baseline + "\n", "config": "[core]\n\trepositoryformatversion = 0\n\tbare = false\n\tworktree = " + source + "\n"} {
		if err := os.WriteFile(filepath.Join(source, ".git", name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run(source, "git", "read-tree", baseline)
	oracle, err := os.ReadFile(filepath.Join(product, "internal/run/review_retarget_regression_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	// The producer exits immediately after capturing its pending recovery.
	// Keep the unreachable post-recovery assertion compilable against the
	// pre-completion state type, while the candidate test retains its factual
	// completion assertion.
	completionAssertion := []byte(`after.Terminal == nil || after.PendingInteraction != nil || after.ReviewControl.CompletedReviewRef == nil || after.ReviewControl.ApprovedReviewRecordRef != nil`)
	if !bytes.Contains(oracle, completionAssertion) {
		t.Fatal("baseline fixture adaptation no longer matches")
	}
	oracle = bytes.Replace(oracle, completionAssertion, []byte("after.PendingInteraction == nil"), 1)
	if err := os.WriteFile(filepath.Join(source, "internal/run/review_retarget_regression_test.go"), oracle, 0600); err != nil {
		t.Fatal(err)
	}
	producer := filepath.Join(root, "baseline.test")
	run(source, "go", "test", "-c", "-buildvcs=false", "-trimpath", "-o", producer, "./internal/run")
	capture := filepath.Join(root, "captured.json")
	command = exec.Command(producer, "-test.run=^TestReviewRetargetOutsideAutomaticListRetainsPeers$", "-test.timeout=120s", "-test.v")
	command.Dir = filepath.Join(source, "internal/run")
	command.Env = append(os.Environ(), "CHORUS_R2_BASELINE_CAPTURE="+capture)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("baseline public capture failed: %v\n%s", err, output)
	}
	var saved map[string]string
	data, err := os.ReadFile(capture)
	if err != nil || json.Unmarshal(data, &saved) != nil || saved["run"] == "" || saved["alternate"] == "" {
		t.Fatal("baseline failed to publish its generated fixture address", err)
	}
	path := saved["run"]
	reader := mustReader(t, path)
	before := readRunState(t, path)
	admitted, err := ReadReducedRunLogV2(reader, path)
	if err != nil || admitted.FirstUnreadable != nil || before.PendingInteraction == nil {
		t.Fatal("candidate cannot read baseline pending run", err)
	}
	pending := admitted.State.Interactions[before.PendingInteraction.InteractionRef]
	if pending.Recovery == nil || len(pending.Recovery.Failures) != 1 {
		t.Fatal("baseline did not produce a single unresolved documentation role")
	}
	failure := pending.Recovery.Failures[0]
	if len(failure.CompatibleTargets) != 1 || containsString(failure.CompatibleTargets, saved["alternate"]) {
		t.Fatalf("fixture is not the actual baseline narrow-menu case: %+v", failure)
	}
	prefix, err := os.ReadFile(filepath.Join(path, "run-log.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	immutable := map[string][32]byte{}
	if err := filepath.WalkDir(filepath.Join(path, "blobs"), func(p string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		wire, err := os.ReadFile(p)
		if err == nil {
			immutable[p] = sha256.Sum256(wire)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	peers := map[store.ContentRef]AssignmentState{}
	for _, row := range before.AssignmentExecution.Assignments {
		if row.Status == "selected" {
			peers[row.AssignmentArtifactRef] = row
		}
	}
	if len(peers) != 5 {
		t.Fatal("baseline did not retain five selected peers")
	}
	answer := writeStructuredCue(t, root, "legacy-flash.json", before.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "dispatch_target", "target_ref": saved["alternate"]}}})
	// The same actual baseline controller rejects the advertised alternate.
	probe := exec.Command(producer, "-test.run=^TestReviewRetargetOutsideAutomaticListRetainsPeers$", "-test.timeout=120s")
	probe.Dir = filepath.Join(source, "internal/run")
	probe.Env = append(os.Environ(), "CHORUS_R2_BASELINE_CUE_RUN="+path, "CHORUS_R2_BASELINE_CUE_ANSWER="+answer)
	if output, err := probe.CombinedOutput(); err != nil {
		t.Fatalf("baseline rejection probe: %v\n%s", err, output)
	}
	if _, err := (Service{}).Cue(context.Background(), CueInput{RunPath: path, AnswerPath: answer}); err != nil {
		t.Fatal("upgraded controller rejected original pending captured target", err)
	}
	after := readRunState(t, path)
	if after.PendingInteraction == nil || len(roleAttempts(t, path)) != 7 {
		t.Fatal("legacy retarget did not reach one replacement and operator boundary")
	}
	selected := false
	for _, row := range after.AssignmentExecution.Assignments {
		if peer, exists := peers[row.AssignmentArtifactRef]; exists && !reflect.DeepEqual(peer, row) {
			t.Fatal("legacy retarget changed a selected peer")
		}
		owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if err != nil {
			t.Fatal(err)
		}
		if owner.RoleID == "documentation_writer" && row.Status == "selected" {
			selected = row.SelectedTargetRef == saved["alternate"]
		}
	}
	if !selected {
		t.Fatal("legacy documentation role did not select the chosen captured alternate")
	}
	for p, sum := range immutable {
		wire, err := os.ReadFile(p)
		if err != nil || sha256.Sum256(wire) != sum {
			t.Fatal("legacy retarget changed historical immutable content", p, err)
		}
	}
	wire, err := os.ReadFile(filepath.Join(path, "run-log.jsonl"))
	if err != nil || !bytes.HasPrefix(wire, prefix) {
		t.Fatal("legacy retarget rewrote its old log prefix", err)
	}
	if _, err := (Service{}).Continue(context.Background(), path); err != nil || len(roleAttempts(t, path)) != 7 {
		t.Fatal("legacy reopen refused or replayed an already selected call", err)
	}
}
