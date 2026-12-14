package cli

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/archive"
	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

var archiveFixtureRuns = map[string]string{
	"terminal": "../../testdata/m2-archive/content/terminal/storage/runs/d76d655e-032b-4a7e-a942-504e42920d8d",
	"awaiting": "../../testdata/m2-archive/content/awaiting-input/storage/runs/4e9ab05f-0b5f-44da-acb1-a505a709d192",
}

func TestOperatorRepairSurvivesReviewTerminalReportListenAndArchive(t *testing.T) {
	root := t.TempDir()
	args := fixtureArgs(t, root, "malformed")
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, args...), &stdout, &stderr); code != 0 {
		t.Fatalf("sing=%d %s", code, stderr.String())
	}
	initial := decodeResult(t, stdout.Bytes())
	runPath := initial["run"].(string)
	paired := []dualWrittenBoundary{captureDualWrittenBoundary(t, runPath, "Service.Cue", "review-repair/before-answer")}
	stateBytes, _ := testProjectedStateBytes(runPath)
	state, _ := runpkg.DecodeState(stateBytes)
	repair := []byte(`{"findings":[{"finding_type":"defect","severity":"medium","title":"Repair","concern":"Concern.","rationale":"Rationale.","evidence":[{"source_ref":"plan","quote":"plan"}],"suggested_action":"Action."}]}`)
	repairPath := filepath.Join(root, "repair.json")
	_ = os.WriteFile(repairPath, repair, 0o600)
	digest := sha256.Sum256(repair)
	reader, _, readErr := store.OpenReader(runPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	admitted, readErr := runpkg.ReadReducedRunLogV2(reader, runPath)
	if readErr != nil || admitted.FirstUnreadable != nil {
		t.Fatalf("review recovery missing: %v %+v", readErr, admitted.FirstUnreadable)
	}
	interaction := admitted.State.Interactions[state.PendingInteraction.InteractionRef]
	presentation := interaction.Recovery
	if presentation == nil || len(presentation.Failures) != 1 {
		t.Fatalf("expected one failed Review call: %+v", presentation)
	}
	var sourceRef store.ContentRef
	for _, source := range state.SourcePackage.SourceRecords {
		if source.SourceRef == "plan" && source.Materialization.Content != nil {
			sourceRef = *source.Materialization.Content
		}
	}
	if sourceRef.BlobRef == "" {
		t.Fatal("captured source was not recorded")
	}
	sourcePath, err := reader.BlobPath(sourceRef)
	if err != nil || !strings.HasPrefix(sourcePath, runPath+string(os.PathSeparator)+"blobs"+string(os.PathSeparator)) {
		t.Fatalf("captured source escaped run-local store: %s %v", sourcePath, err)
	}
	if err = os.Remove(filepath.Join(root, "input", "plan.md")); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(filepath.Join(root, "storage", "blobs")); !os.IsNotExist(err) {
		t.Fatalf("shared blob tree was used: %v", err)
	}
	data, err := reader.ReadBlob(sourceRef)
	if err != nil || string(data) != "plan" {
		t.Fatalf("run-local source bytes were lost: %q %v", data, err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"sing", "--run", runPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("continuation with missing source=%d %s", code, stderr.String())
	}
	answerPath := filepath.Join(root, "repair-cue.json")
	answer, _ := json.Marshal(map[string]any{"cue_schema": "chorus-review.cue-response.v2", "interaction_ref": state.PendingInteraction.InteractionRef, "response": map[string]any{"response_schema": reviewFixtureRecoverySchema(t, interaction), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": presentation.Failures[0].Assignment, "action": "operator_supply_response", "response_path": repairPath, "response_sha256": fmt.Sprintf("%x", digest), "preparation": "local_agent_assisted"}}}})
	_ = os.WriteFile(answerPath, answer, 0o600)
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"cue", runPath, "--answer", answerPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("repair cue=%d %s", code, stderr.String())
	}
	paired = append(paired, captureDualWrittenBoundary(t, runPath, "Service.Cue", "review-completed/operator-supplied"))
	stateBytes, _ = testProjectedStateBytes(runPath)
	state, _ = runpkg.DecodeState(stateBytes)
	if state.Run.Status != "terminal" || state.Terminal == nil || state.PendingInteraction != nil {
		t.Fatalf("completed Review-only run did not terminate from captured content: status=%s pending=%v terminal=%v", state.Run.Status, state.PendingInteraction, state.Terminal)
	}
	if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatalf("completed Review-only run bound the wrong Review authority: %+v", state.ReviewControl)
	}
	for _, step := range state.Steps {
		if step.StageRef != "review" {
			t.Fatalf("Review-only run invented downstream stage %s", step.StageRef)
		}
	}
	for _, entry := range admitted.Entries {
		if bytes.Contains([]byte(fmt.Sprint(entry.Facts)), []byte("approve_review")) {
			t.Fatalf("completed journey recorded an approval turn: kind=%s facts=%v", entry.Kind, entry.Facts)
		}
	}
	_ = os.Remove(repairPath)
	var operator runpkg.OperatorStageResponseV1
	for _, assignment := range state.AssignmentExecution.Assignments {
		if assignment.OperatorResponseRef != nil {
			operatorBytes, operatorErr := reader.ReadBlob(*assignment.OperatorResponseRef)
			if operatorErr != nil || json.Unmarshal(operatorBytes, &operator) != nil || operator.AdmissionFactRef == nil {
				t.Fatalf("operator evidence=%s err=%v", operatorBytes, operatorErr)
			}
		}
	}
	var failedAttemptRef store.ContentRef
	if len(operator.SourceAttemptRefs) != 0 {
		failedAttemptRef = operator.SourceAttemptRefs[0]
	}
	failedAttempt, failedAttemptErr := reader.ReadBlob(failedAttemptRef)
	exact, exactErr := reader.ReadBlob(operator.ExactResponseRef)
	authorship, authorshipErr := reader.ReadBlob(*operator.AdmissionFactRef)
	if failedAttemptRef.BlobRef == "" || failedAttemptErr != nil || len(failedAttempt) == 0 || exactErr != nil || !bytes.Equal(exact, repair) || authorshipErr != nil || !bytes.Contains(authorship, []byte(`"authorship":"operator"`)) {
		t.Fatalf("failed=%#v attempt=%s exact=%s authorship=%s errors=%v/%v/%v", failedAttemptRef, failedAttempt, exact, authorship, failedAttemptErr, exactErr, authorshipErr)
	}
	paired = append(paired, captureDualWrittenBoundary(t, runPath, "ListenFromReader", "review-completed/before-live-listen"))
	live, _, err := runpkg.Listen(runPath, "json")
	paired = append(paired, captureDualWrittenBoundary(t, runPath, "report.Render", "review-completed/before-report-read"))
	report, _ := os.ReadFile(filepath.Join(runPath, "report.md"))
	validateCLIJSON(t, "../../schemas/listen-result-v2.schema.json", live)
	if err != nil || !bytes.Contains(live, []byte(`"operator_selected_count":1`)) || !bytes.Contains(live, []byte(`"admission_status":"contract_valid"`)) || !bytes.Contains(live, []byte(`"authority_source":"operator_cue"`)) || !bytes.Contains(live, []byte(`"roster_frozen":false`)) || !bytes.Contains(report, []byte("operator_response")) || !bytes.Contains(report, []byte("operator_cue")) || !bytes.Contains(report, []byte(failedAttemptRef.BlobRef)) || !bytes.Contains(report, []byte(operator.ExactResponseRef.BlobRef)) || !bytes.Contains(report, []byte(operator.AdmissionFactRef.BlobRef)) {
		t.Fatalf("live=%s report=%s err=%v", live, report, err)
	}
	if len(paired) < 4 || len(paired[0].Entries) >= len(paired[1].Entries) || len(paired[1].Entries) != len(paired[2].Entries) || len(paired[2].Entries) != len(paired[3].Entries) {
		t.Fatalf("repair/completion fixture prefixes are not distinct and frozen: %d/%d/%d/%d", len(paired[0].Entries), len(paired[1].Entries), len(paired[2].Entries), len(paired[3].Entries))
	}
	archivePath := filepath.Join(root, "operator-completed.chorus")
	stdout.Reset()
	stderr.Reset()
	if code := runArchive(context.Background(), []string{runPath, "--output", archivePath}, &stdout, &stderr); code != 0 {
		t.Fatalf("archive=%d %s", code, stderr.String())
	}
	paired = append(paired, captureDualWrittenBoundary(t, runPath, "archive.Open", "review-completed/foreign-archive-ingress"))
	verified, err := archive.Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(verified.AdmittedRunState(), paired[len(paired)-1].State) {
		t.Fatal("foreign archive log reduction differs from paired live v2 prefix")
	}
	for name, ref := range map[string]store.ContentRef{"failed attempt": failedAttemptRef, "exact replacement": operator.ExactResponseRef, "operator admission": *operator.AdmissionFactRef} {
		if _, readErr := verified.ReadBlob(ref); readErr != nil {
			t.Fatalf("archive omitted %s %s: %v", name, ref.BlobRef, readErr)
		}
	}
	paired = append(paired, captureDualWrittenBoundary(t, runPath, "archive.listen", "review-completed/foreign-archive-listen"))
	portable, _, err := listenArchive(archivePath, "json")
	validateCLIJSON(t, "../../schemas/listen-result-v2.schema.json", portable)
	if err != nil || !bytes.Contains(portable, []byte(`"operator_selected_count":1`)) || !bytes.Contains(portable, []byte(`"admission_status":"contract_valid"`)) || !bytes.Contains(portable, []byte(`"authority_source":"operator_cue"`)) || !bytes.Contains(portable, []byte(`"roster_frozen":false`)) {
		t.Fatalf("portable=%s err=%v", portable, err)
	}
}

func TestCompletedReviewSurvivesReportListenAndArchiveAfterSourceDeletion(t *testing.T) {
	root := t.TempDir()
	args := fixtureArgs(t, root, "review")
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, args...), &stdout, &stderr); code != 0 {
		t.Fatalf("sing code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	initial := decodeResult(t, stdout.Bytes())
	runPath := initial["run"].(string)
	stateBytes, _ := testProjectedStateBytes(runPath)
	state, err := runpkg.DecodeState(stateBytes)
	if err != nil {
		t.Fatal(err)
	}
	if state.Run.Status != "terminal" || state.PendingInteraction != nil || state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatalf("clean Review-only run did not complete: status=%s pending=%v completed=%v", state.Run.Status, state.PendingInteraction, state.ReviewControl.CompletedReviewRef)
	}
	if err := os.Remove(filepath.Join(root, "input", "plan.md")); err != nil {
		t.Fatal(err)
	}
	report, err := os.ReadFile(filepath.Join(runPath, "report.md"))
	live, _, listenErr := runpkg.Listen(runPath, "json")
	validateCLIJSON(t, "../../schemas/listen-result-v2.schema.json", live)
	if err != nil || listenErr != nil || !bytes.Contains(report, []byte("outcome `\"completed\"`")) || !bytes.Contains(report, []byte("chorus-review.target-catalog.v4")) || bytes.Contains(report, []byte("chorus-review.target-catalog.v3")) || !bytes.Contains(live, []byte(`"roster_frozen":false`)) || !bytes.Contains(live, []byte(`"artifact_type":"chorus-review.target-catalog.v4"`)) {
		t.Fatalf("report=%s live=%s err=%v/%v", report, live, err, listenErr)
	}
	archivePath := filepath.Join(root, "completed.chorus")
	stdout.Reset()
	stderr.Reset()
	if code := runArchive(context.Background(), []string{runPath, "--output", archivePath}, &stdout, &stderr); code != 0 {
		t.Fatalf("archive code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	portable, _, err := listenArchive(archivePath, "json")
	validateCLIJSON(t, "../../schemas/listen-result-v2.schema.json", portable)
	if err != nil || !bytes.Contains(portable, []byte(`"roster_frozen":false`)) {
		t.Fatalf("portable=%s err=%v", portable, err)
	}
}

func TestCueRejectsRelocatedCapturedBundleBeforeRunMutation(t *testing.T) {
	root := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "malformed")...), &stdout, &stderr); code != 0 {
		t.Fatalf("sing=%d stderr=%s", code, stderr.String())
	}
	runPath := decodeResult(t, stdout.Bytes())["run"].(string)
	stateBytes, err := testProjectedStateBytes(runPath)
	if err != nil {
		t.Fatal(err)
	}
	state, err := runpkg.DecodeState(stateBytes)
	if err != nil {
		t.Fatal(err)
	}
	reader, _, err := store.OpenReader(runPath)
	if err != nil {
		t.Fatal(err)
	}
	bindingBytes, err := reader.ReadBlob(state.Configuration.BundleBinding.Content)
	if err != nil {
		t.Fatal(err)
	}
	var binding runpkg.BundleBindingV1
	if err = json.Unmarshal(bindingBytes, &binding); err != nil {
		t.Fatal(err)
	}
	admitted, err := runpkg.ReadReducedRunLogV2(reader, runPath)
	if err != nil || admitted.FirstUnreadable != nil || state.PendingInteraction == nil {
		t.Fatalf("malformed recovery missing: %v %+v", err, admitted.FirstUnreadable)
	}
	recovery := admitted.State.Interactions[state.PendingInteraction.InteractionRef].Recovery
	if recovery == nil || len(recovery.Failures) != 1 {
		t.Fatalf("recovery facts=%#v", recovery)
	}
	answerPath := filepath.Join(root, "retry-after-relocation.json")
	answer, _ := json.Marshal(map[string]any{"cue_schema": "chorus-review.cue-response.v2", "interaction_ref": state.PendingInteraction.InteractionRef, "response": map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "retry_same_target"}}}})
	if err = os.WriteFile(answerPath, answer, 0o600); err != nil {
		t.Fatal(err)
	}
	before := snapshotTree(t, runPath)
	if err = os.Rename(binding.PhysicalRoot, binding.PhysicalRoot+"-moved"); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"cue", runPath, "--answer", answerPath}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "bundle_relocated") {
		t.Fatalf("cue=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if !equalTree(before, snapshotTree(t, runPath)) {
		t.Fatal("bundle-custody rejection mutated the run")
	}
}

func TestCompletedReviewSurvivesReplayRestoreAndArchiveAfterSourceDeletion(t *testing.T) {
	root := t.TempDir()
	args := fixtureArgs(t, root, "review")
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, args...), &stdout, &stderr); code != 0 {
		t.Fatalf("first sing code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	initial := decodeResult(t, stdout.Bytes())
	firstPath, ok := initial["run"].(string)
	if !ok || firstPath == "" {
		t.Fatalf("initial run missing: %v", initial)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"sing", "--run", firstPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("same-run sing code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	result := decodeResult(t, stdout.Bytes())
	if result["run"] != firstPath {
		t.Fatalf("same-run replay changed root: initial=%s resumed=%v", firstPath, result["run"])
	}
	runPath := result["run"].(string)
	if result["status"] != "terminal" || result["report"] != filepath.Join(runPath, "report.md") {
		t.Fatalf("result=%v", result)
	}
	if err := os.Remove(filepath.Join(root, "input", "plan.md")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runpkg.Listen(runPath, "json"); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(root, "completed.chorus")
	stdout.Reset()
	stderr.Reset()
	if code := runArchive(context.Background(), []string{runPath, "--output", archivePath}, &stdout, &stderr); code != 0 {
		t.Fatalf("archive code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	portable, _, err := listenArchive(archivePath, "json")
	validateCLIJSON(t, "../../schemas/listen-result-v2.schema.json", portable)
	if err != nil || !bytes.Contains(portable, []byte(`"status":"terminal"`)) || !bytes.Contains(portable, []byte(`"pending_interaction":null`)) || !bytes.Contains(portable, []byte(`"roster_frozen":false`)) {
		t.Fatalf("portable=%s err=%v", portable, err)
	}
}

func TestDerivedOperationsUseOnlyRelocatedLiveOrVerifiedArchiveLocator(t *testing.T) {
	root := os.Getenv("CHORUS_SC006_TRACE_ROOT")
	if root == "" {
		root = t.TempDir()
	} else if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "review")...), &stdout, &stderr); code != 0 {
		t.Fatalf("sing=%d stderr=%s", code, stderr.String())
	}
	oldRun := decodeResult(t, stdout.Bytes())["run"].(string)
	stateBytes, _ := testProjectedStateBytes(oldRun)
	state, _ := runpkg.DecodeState(stateBytes)
	reader, _, err := store.OpenReader(oldRun)
	if err != nil {
		t.Fatal(err)
	}
	bindingBytes, err := reader.ReadBlob(state.Configuration.BundleBinding.Content)
	if err != nil {
		t.Fatal(err)
	}
	var binding runpkg.BundleBindingV1
	if err = json.Unmarshal(bindingBytes, &binding); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(root, "review-bundle.yaml"), filepath.Join(root, "config-home"), filepath.Join(root, "input")} {
		if err = os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
	}
	obsoleteBundleRoot := filepath.Join(root, "obsolete-bundle-root")
	obsoleteExecutableBundle := filepath.Join(root, "obsolete-executable-bundle")
	operationCWD := filepath.Join(root, "operation-cwd")
	archivePath := filepath.Join(operationCWD, "relocated.chorus")
	for path, data := range map[string][]byte{
		filepath.Join(obsoleteBundleRoot, "bundle-manifest.json"):                                    []byte("obsolete explicit bundle root\n"),
		filepath.Join(obsoleteExecutableBundle, "share", "chorus-review", "config", "profiles.yaml"): []byte("obsolete executable-relative bundle\n"),
		filepath.Join(operationCWD, "config", "config.yaml"):                                         []byte("obsolete repository/cwd configuration\n"),
		filepath.Join(operationCWD, "state.yaml"):                                                    []byte("obsolete cwd state\n"),
	} {
		if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CHORUS_BUNDLE_ROOT", obsoleteBundleRoot)
	priorExecutablePath := executablePath
	executableDiscoveryCalls := 0
	executablePath = func() (string, error) {
		executableDiscoveryCalls++
		return filepath.Join(obsoleteExecutableBundle, "bin", "chorus-review"), nil
	}
	t.Cleanup(func() { executablePath = priorExecutablePath })
	if marker := os.Getenv("CHORUS_SC006_TRACE_MARKER"); marker != "" {
		obsoletePaths := strings.Join([]string{filepath.Join(root, "storage"), archivePath, filepath.Base(archivePath), binding.PhysicalRoot}, "\n") + "\n"
		if err = os.WriteFile(marker+".obsolete-paths", []byte(obsoletePaths), 0o600); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(marker+".capture-complete", nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	relocatedRoot := filepath.Join(root, "relocated-storage")
	if err = os.Rename(filepath.Join(root, "storage"), relocatedRoot); err != nil {
		t.Fatal(err)
	}
	runPath := filepath.Join(relocatedRoot, filepath.Base(oldRun))
	t.Setenv("HOME", filepath.Join(root, "unrelated-home"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "unrelated-config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "unrelated-data"))
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"sing", "--run", runPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("relocated continuation=%d stderr=%s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"listen", "--format", "json", runPath}, &stdout, &stderr); code != 0 || !bytes.Contains(stdout.Bytes(), []byte(`"source_kind":"live_run"`)) {
		t.Fatalf("relocated listen=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	liveBefore := snapshotTree(t, runPath)
	if _, _, err := listenArchive(runPath, "json"); err == nil {
		t.Fatal("archive-only listener accepted a live-run directory")
	}
	if liveAfter := snapshotTree(t, runPath); !equalTree(liveBefore, liveAfter) {
		t.Fatal("archive-only listener mutated the rejected live run")
	}
	liveForkRoot := filepath.Join(root, "relocated-live-fork")
	stdout.Reset()
	stderr.Reset()
	if code := runFork(context.Background(), []string{runPath, "--storage-root", liveForkRoot}, &stdout, &stderr); code != 1 || !bytes.Contains(stdout.Bytes(), []byte(`"failure_code":"fork_restoration_deferred"`)) {
		t.Fatalf("relocated live fork refusal=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if _, err := os.Stat(liveForkRoot); !os.IsNotExist(err) {
		t.Fatal("relocated fork refusal created destination")
	}
	t.Chdir(operationCWD)
	stdout.Reset()
	stderr.Reset()
	if code := runArchive(context.Background(), []string{runPath, "--output", "relocated.chorus"}, &stdout, &stderr); code != 0 {
		t.Fatalf("relative archive=%d stderr=%s", code, stderr.String())
	}
	var archived ArchiveResult
	if err = json.Unmarshal(stdout.Bytes(), &archived); err != nil || archived.Archive == nil || *archived.Archive != archivePath {
		t.Fatalf("archive result=%#v err=%v", archived, err)
	}
	if err = os.RemoveAll(relocatedRoot); err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(binding.PhysicalRoot); err != nil {
		t.Fatal(err)
	}
	if marker := os.Getenv("CHORUS_SC006_TRACE_MARKER"); marker != "" {
		if err = os.WriteFile(marker+".archive-relocated", nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	archiveLocator := filepath.Join(root, "captured-snapshot.data")
	if err = os.Rename(archivePath, archiveLocator); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"listen", "--format", "json", archiveLocator}, &stdout, &stderr); code != 0 || !bytes.Contains(stdout.Bytes(), []byte(`"source_kind":"portable_archive"`)) {
		t.Fatalf("archive listen=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	archiveForkRoot := filepath.Join(root, "archive-only-fork")
	stdout.Reset()
	stderr.Reset()
	if code := runFork(context.Background(), []string{archiveLocator, "--storage-root", archiveForkRoot}, &stdout, &stderr); code != 1 || !bytes.Contains(stdout.Bytes(), []byte(`"failure_code":"fork_restoration_deferred"`)) {
		t.Fatalf("archive-only fork refusal=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if _, err := os.Stat(archiveForkRoot); !os.IsNotExist(err) {
		t.Fatal("archive fork refusal created destination")
	}
	answerPath := filepath.Join(root, "archive-cue.json")
	if err = os.WriteFile(answerPath, []byte(`{"cue_schema":"chorus-review.cue-response.v2","interaction_ref":"interaction-000001","response":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []struct {
		name string
		run  func(*bytes.Buffer, *bytes.Buffer) int
		dest string
	}{
		{name: "continue archive", run: func(out, errout *bytes.Buffer) int {
			return (Handler{}).runSing(context.Background(), []string{"--run", archiveLocator}, out, errout)
		}},
		{name: "cue archive", run: func(out, errout *bytes.Buffer) int {
			return (Handler{}).runCue(context.Background(), []string{archiveLocator, "--answer", answerPath}, out, errout)
		}},
		{name: "archive archive", dest: filepath.Join(root, "nested.chorus"), run: func(out, errout *bytes.Buffer) int {
			return runArchive(context.Background(), []string{archiveLocator, "--output", filepath.Join(root, "nested.chorus")}, out, errout)
		}},
	} {
		t.Run(invalid.name, func(t *testing.T) {
			var out, errout bytes.Buffer
			if code := invalid.run(&out, &errout); code == 0 {
				t.Fatalf("invalid locator pairing succeeded: stdout=%s stderr=%s", out.String(), errout.String())
			}
			if invalid.dest != "" {
				if _, statErr := os.Stat(invalid.dest); !os.IsNotExist(statErr) {
					t.Fatalf("invalid locator pairing created %s", invalid.dest)
				}
			}
		})
	}
	if executableDiscoveryCalls != 0 {
		t.Fatalf("derived operations consulted executable-relative bundle discovery %d times", executableDiscoveryCalls)
	}
}

func TestVerifiedArchiveRejectsDigestValidCapturedCrossRefMismatch(t *testing.T) {
	root := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "review")...), &stdout, &stderr); code != 0 {
		t.Fatalf("sing=%d stderr=%s", code, stderr.String())
	}
	runPath := decodeResult(t, stdout.Bytes())["run"].(string)
	validArchive := filepath.Join(root, "valid.chorus")
	stdout.Reset()
	stderr.Reset()
	if code := runArchive(context.Background(), []string{runPath, "--output", validArchive}, &stdout, &stderr); code != 0 {
		t.Fatalf("archive=%d stderr=%s", code, stderr.String())
	}
	mismatchedArchive := filepath.Join(root, "mismatched.chorus")
	verified, err := archive.Open(validArchive)
	if err != nil {
		t.Fatal(err)
	}
	missingRef := verified.AdmittedRunState().Configuration.Catalogs.ReviewProfiles.BlobRef
	rewriteArchiveOmittingBlob(t, validArchive, mismatchedArchive, missingRef)
	if _, err := archive.Open(mismatchedArchive); err == nil {
		t.Fatal("semantically mismatched archive exposed a reader")
	} else {
		var invalid *archive.InvalidError
		if !errors.As(err, &invalid) || invalid.Stage != 4 || !strings.Contains(invalid.Reason, "archive log reference absent") {
			t.Fatalf("archive rejection=%v", err)
		}
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"listen", mismatchedArchive}, &stdout, &stderr); code == 0 {
		t.Fatal("semantically mismatched archive was inspected")
	}
	forkRoot := filepath.Join(root, "mismatched-archive-fork")
	stdout.Reset()
	stderr.Reset()
	if code := runFork(context.Background(), []string{mismatchedArchive, "--storage-root", forkRoot}, &stdout, &stderr); code == 0 {
		t.Fatal("semantically mismatched archive was forked")
	}
	if _, err := os.Stat(forkRoot); !os.IsNotExist(err) {
		t.Fatal("semantically mismatched archive created a fork destination")
	}
}

func rewriteArchiveOmittingBlob(t *testing.T, source, destination, missingRef string) {
	t.Helper()
	input, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	reader := tar.NewReader(input)
	var manifest archive.Manifest
	type member struct {
		name string
		data []byte
	}
	members := []member{}
	for {
		header, readErr := reader.Next()
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			t.Fatal(readErr)
		}
		data, readErr := io.ReadAll(reader)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if header.Name == "manifest.json" {
			if readErr = json.Unmarshal(data, &manifest); readErr != nil {
				t.Fatal(readErr)
			}
			continue
		}
		members = append(members, member{name: header.Name, data: data})
	}
	found := false
	for i := range manifest.Members {
		declared := manifest.Members[i]
		if declared.BlobRef == nil || *declared.BlobRef != missingRef {
			continue
		}
		if members[i].name != declared.Path {
			t.Fatal("archive member order differs from manifest")
		}
		manifest.PayloadByteLength -= declared.ByteLength
		manifest.Members = append(manifest.Members[:i], manifest.Members[i+1:]...)
		members = append(members[:i], members[i+1:]...)
		found = true
		break
	}
	if !found {
		t.Fatalf("archive does not carry referenced blob %s", missingRef)
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	manifestBytes = append(manifestBytes, '\n')
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	writer := tar.NewWriter(output)
	write := func(name string, data []byte) {
		t.Helper()
		header := &tar.Header{Name: name, Mode: 0o600, Uid: 0, Gid: 0, Size: int64(len(data)), ModTime: time.Unix(0, 0).UTC(), Typeflag: tar.TypeReg, Format: tar.FormatUSTAR}
		if writeErr := writer.WriteHeader(header); writeErr != nil {
			t.Fatal(writeErr)
		}
		if _, writeErr := writer.Write(data); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	write("manifest.json", manifestBytes)
	for _, current := range members {
		write(current.name, current.data)
	}
	if err = writer.Close(); err == nil {
		err = output.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestArchiveCommandUsageInterruptCollisionAndInvalidListenDiagnostic(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runArchive(context.Background(), []string{"run"}, &stdout, &stderr); code != 2 || stdout.Len() != 0 {
		t.Fatalf("usage code=%d stdout=%s", code, stdout.String())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stdout.Reset()
	stderr.Reset()
	if code := runArchive(ctx, []string{archiveFixtureRuns["terminal"], "--output", filepath.Join(t.TempDir(), "x.chorus")}, &stdout, &stderr); code != 130 || stdout.Len() != 0 {
		t.Fatalf("interrupt code=%d stdout=%s", code, stdout.String())
	}
	output := filepath.Join(t.TempDir(), "exists.chorus")
	if err := os.WriteFile(output, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runArchive(t.Context(), []string{archiveFixtureRuns["terminal"], "--output", output}, &stdout, &stderr); code != 1 {
		t.Fatal(code)
	}
	var result ArchiveResult
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil || result.FailureCode == nil || *result.FailureCode != "archive_destination_exists" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	data, _ := os.ReadFile(output)
	if string(data) != "keep" {
		t.Fatal("destination replaced")
	}
	_, _, err := listenArchive(filepath.Join(oqFixturePath(t), "corrupt-member.chorus"), "json")
	var invalid *archive.InvalidError
	if !errors.As(err, &invalid) || invalid.Stage != 2 {
		t.Fatalf("invalid=%v", err)
	}
	diagnostic := "listen: " + err.Error()
	if !strings.HasPrefix(diagnostic, "listen: archive invalid at stage 2: ") {
		t.Fatal(diagnostic)
	}
}

func oqFixturePath(t *testing.T) string {
	t.Helper()
	path := "../../testdata/m2-archive/format"
	if _, err := os.Stat(path); err != nil {
		t.Skip(err)
	}
	return path
}
