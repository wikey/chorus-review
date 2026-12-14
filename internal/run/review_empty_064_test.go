package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/normalize"
	"github.com/wikey/chorus-review/internal/review"
	"github.com/wikey/chorus-review/internal/store"
)

// These cases use the actual CLI, user configuration, MCP client, captured
// schemas and run log. They never read or alter a parked operator run.
func Test064EmptyReviewSupplyAcceptedPrefix(t *testing.T) {
	for _, boundary := range []string{"interaction_answered", "revision_recorded", "assignment_recorded", "step_inputs_recorded", "artifact_published"} {
		t.Run(boundary, func(t *testing.T) {
			reviewSupplyCrashAtWithResponse(t, boundary, []byte(`{"findings":[]}`))
		})
	}
}

func Test064NativeEmptyReviewReachesEmptyFraming(t *testing.T) {
	testNativeFramingInput051(t, "", "valid_empty_findings_064")
}

func Test064NativeEmptyReviewResults(t *testing.T) {
	binary, release, fixture := emptyReviewBuild064(t)
	for _, role := range []string{"systems_architect", "*"} {
		t.Run(role, func(t *testing.T) {
			_, installed, bundle, dir := emptyReviewInputs064(t, binary, release, fixture, role, false)
			initial := parallelProcessResult(t, installed, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", bundle)
			path := *initial.Run
			wantFindings := 2
			if role == "*" {
				wantFindings = 0
			}
			// The satisfied Review completed factually during sing, so the
			// completed record replaces the retired approve cue, and the
			// frozen-roster fact travels on the completion authority pin
			// instead of the listen summary's approval-era flag.
			assertEmptyReviewCandidate064(t, path, "provider_attempt", wantFindings)
			if len(heldStarts(t, dir)) != 3 {
				t.Fatal("valid empty Review manufactured a retry")
			}
			state := readRunState(t, path)
			if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil || state.Terminal == nil {
				t.Fatalf("valid empty Review lost its factual completion: %+v", state.ReviewControl)
			}
			assertEmptyReviewListen064(t, installed, path, "provider_attempt", wantFindings, false)
			before := managedBytes(t, path)
			parallelProcessResult(t, installed, "sing", "--run", path)
			if !equalBytes(before, managedBytes(t, path)) || len(heldStarts(t, dir)) != 3 {
				t.Fatal("completed empty Review reentry changed evidence or redispatched")
			}
		})
	}
}

func Test064NativeAdjustedEmptyReview(t *testing.T) {
	binary, release, fixture := emptyReviewBuild064(t)
	root, installed, bundle, dir := emptyReviewInputs064(t, binary, release, fixture, "systems_architect", true)
	initial := parallelProcessResult(t, installed, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", bundle)
	path := *initial.Run
	// The satisfied Review completed factually during sing, so the empty
	// adjustment runs against the retained decision surface cut in before
	// its final publication walk.
	cutReviewCompletionLog(t, path, "artifact_published", "review", "chorus-review.normalized-findings.v1")
	walkRetainedReviewSurface(t, path)
	if err := os.WriteFile(filepath.Join(dir, "empty-review"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	state := readRunState(t, path)
	if state.PendingInteraction == nil {
		t.Fatal("retained surface presented no review-control boundary")
	}
	answer := writeStructuredCue(t, root, "adjust.json", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": ReviewControlResponseV2, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": "systems_architect", "action": "dispatch_target", "target_ref": "systems-architect-primary"}}})
	parallelProcessResult(t, installed, "cue", path, "--answer", answer)
	walkRetainedReviewSurface(t, path)
	assertEmptyReviewCandidate064(t, path, "provider_attempt", 2)
	assertEmptyReviewListen064(t, installed, path, "provider_attempt", 2, false)
	if len(heldStarts(t, dir)) != 4 {
		t.Fatal("adjusted empty Review retried peers")
	}
}

func Test064NativeEmptyReviewSupply(t *testing.T) {
	binary, release, fixture := emptyReviewBuild064(t)
	for _, cutKind := range []string{"none", "interaction_answered", "assignment_recorded", "step_inputs_recorded", "artifact_published", "review_candidate"} {
		t.Run(cutKind, func(t *testing.T) {
			root, installed, bundle, dir := emptyReviewInputs064(t, binary, release, fixture, "", false)
			initial := parallelProcessResult(t, installed, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", bundle)
			path := *initial.Run
			// Exercise the surviving adjustment on its retained decision surface.
			cutReviewCompletionLog(t, path, "artifact_published", "review", "chorus-review.normalized-findings.v1")
			walkRetainedReviewSurface(t, path)
			if err := os.WriteFile(filepath.Join(dir, "malform-review"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			state := readRunState(t, path)
			adjust := writeStructuredCue(t, root, "adjust.json", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": ReviewControlResponseV2, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": "systems_architect", "action": "dispatch_target", "target_ref": "systems-architect-primary"}}})
			parallelProcessResult(t, installed, "cue", path, "--answer", adjust)
			state = readRunState(t, path)
			reader := mustReader(t, path)
			log, err := ReadReducedRunLogV2(reader, path)
			if err != nil || state.PendingInteraction == nil {
				t.Fatalf("no actual pending recovery: %v", err)
			}
			id := state.PendingInteraction.InteractionRef
			pending := log.State.Interactions[id].Recovery
			if pending == nil || len(pending.Failures) != 1 || pending.Failures[0].Role != "systems_architect" {
				t.Fatalf("wrong unresolved roster: %+v", pending)
			}
			failure := pending.Failures[0]
			schema := fixtureRecoveryResponseSchema(t, log.State.Interactions[id])
			file := filepath.Join(root, "empty-review.json")
			preparation := "manual"
			if cutKind != "none" {
				preparation = "local_agent_assisted"
			}
			supply := func(exact []byte) string {
				t.Helper()
				if err := os.WriteFile(file, exact, 0600); err != nil {
					t.Fatal(err)
				}
				digest := sha256.Sum256(exact)
				return writeStructuredCue(t, root, "supply.json", id, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": file, "response_sha256": hex.EncodeToString(digest[:]), "preparation": preparation}}})
			}
			if cutKind == "none" {
				for _, invalid := range []string{"", "{", `{}`, `{"findings":null}`, `{"findings":{}}`, `{"findings":[],"extra":true}`} {
					before := managedBytes(t, path)
					data, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", supply([]byte(invalid)))
					if e == nil || !bytes.Contains(data, []byte("operator_response_rejected")) {
						t.Fatalf("invalid Review supply accepted: %q %s %v", invalid, data, e)
					}
					if !equalBytes(before, managedBytes(t, path)) {
						t.Fatal("rejected supply changed managed evidence")
					}
				}
			}
			parallelProcessResult(t, installed, "cue", path, "--answer", supply([]byte(`{"findings":[]}`)))
			assertEmptyReviewCandidate064(t, path, "operator_response", 2)
			if cutKind != "none" {
				log, err = ReadReducedRunLogV2(reader, path)
				if err != nil {
					t.Fatal(err)
				}
				wire, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
				if e != nil {
					t.Fatal(e)
				}
				answerSeen, cut := false, 0
				for i, entry := range log.Entries {
					if entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == id {
						answerSeen = true
					}
					matches := entry.Kind == cutKind
					if cutKind == "review_candidate" {
						matches = entry.Kind == "artifact_published" && entry.Facts["artifact_type"] == ReviewCandidateArtifactV1
					}
					if answerSeen && matches {
						cut = i + 1
						break
					}
				}
				if cut == 0 {
					t.Fatalf("missing native %s cut", cutKind)
				}
				prefix := bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil)
				if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), prefix, 0600); e != nil {
					t.Fatal(e)
				}
				if e = os.Remove(file); e != nil {
					t.Fatal(e)
				}
				parallelProcessResult(t, installed, "sing", "--run", path)
				assertEmptyReviewCandidate064(t, path, "operator_response", 2)
			}
			assertEmptyReviewListen064(t, installed, path, "operator_response", 2, false)
			state = readRunState(t, path)
			if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil || state.Terminal == nil {
				t.Fatalf("empty operator supply did not complete factually: %+v", state.ReviewControl)
			}
			if len(heldStarts(t, dir)) != 4 {
				t.Fatal("empty operator supply or reopen launched another provider attempt")
			}
		})
	}
}

func Test064NativeEmptyReviewPublicationCuts(t *testing.T) {
	binary, release, fixture := emptyReviewBuild064(t)
	for _, boundary := range []string{"attempt_artifacts_recorded", "selected_assignment", "review_candidate"} {
		t.Run(boundary, func(t *testing.T) {
			_, installed, bundle, dir := emptyReviewInputs064(t, binary, release, fixture, "*", false)
			initial := parallelProcessResult(t, installed, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", bundle)
			path := *initial.Run
			log, err := ReadReducedRunLogV2(mustReader(t, path), path)
			if err != nil {
				t.Fatal(err)
			}
			cut := 0
			for i, entry := range log.Entries {
				match := entry.Kind == boundary
				if boundary == "selected_assignment" && entry.Kind == "assignment_recorded" {
					row, ok := entry.Facts["assignment"].(map[string]any)
					match = ok && row["status"] == "selected"
				}
				if boundary == "review_candidate" {
					match = entry.Kind == "artifact_published" && entry.Facts["artifact_type"] == ReviewCandidateArtifactV1
				}
				if match {
					cut = i + 1
				}
			}
			if cut == 0 {
				t.Fatalf("no native %s boundary", boundary)
			}
			wire, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
			if err != nil {
				t.Fatal(err)
			}
			prefix := bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil)
			if err := os.WriteFile(filepath.Join(path, store.RunLogV2Name), prefix, 0600); err != nil {
				t.Fatal(err)
			}
			if boundary == "attempt_artifacts_recorded" {
				// The shared engine repairs a missing selection only from its
				// actual accepted terminal joins. Empty bytes grant no replay.
				reader := mustReader(t, path)
				cutLog, err := ReadReducedRunLogV2(reader, path)
				if err != nil || cutLog.FirstUnreadable != nil {
					t.Fatalf("native captured-result cut: %v", err)
				}
				cutState := stateFromReducedRunLogV2(cutLog.State)
				var missing store.ContentRef
				for _, row := range cutState.AssignmentExecution.Assignments {
					if row.Status == "running" && len(row.AttemptRefs) == 0 {
						if missing.BlobRef != "" {
							t.Fatal("ambiguous missing selection")
						}
						missing = row.AssignmentArtifactRef
					}
				}
				if missing.BlobRef == "" {
					t.Fatal("native cut lacks missing selection row")
				}
				for _, outcome := range []string{"interrupted", "failed"} {
					invalid := cutLog.State
					invalid.Attempts = make(map[string]ReducedLogAttempt, len(cutLog.State.Attempts))
					changed := false
					for id, attempt := range cutLog.State.Attempts {
						if attempt.Assignment == missing {
							attempt.Outcome = outcome
							changed = true
						}
						invalid.Attempts[id] = attempt
					}
					if !changed {
						t.Fatal("native cut lacks original terminal attempt")
					}
					before := managedBytes(t, path)
					if _, _, err := projectRecordedReviewResultTail(reader, cutState, &invalid); err == nil {
						t.Fatalf("%s terminal conferred empty selection", outcome)
					}
					if !equalBytes(before, managedBytes(t, path)) {
						t.Fatal("refused result tail mutated managed evidence")
					}
				}
				for id, attempt := range cutLog.State.Attempts {
					if attempt.Assignment == missing && attempt.native != nil {
						assertStockResumeWithoutScopeRefuses057(t, installed, path, id, attempt, func() int { return len(heldStarts(t, dir)) })
						return
					}
				}
			}
			parallelProcessResult(t, installed, "sing", "--run", path)
			assertEmptyReviewCandidate064(t, path, "provider_attempt", 0)
			assertEmptyReviewListen064(t, installed, path, "provider_attempt", 0, false)
			if len(heldStarts(t, dir)) != 3 {
				t.Fatal("empty provider result was redispatched after publication cut")
			}
		})
	}
}

func Test064IdenticalEmptySuppliesKeepRoleOrigin(t *testing.T) {
	binary, release, fixture := emptyReviewBuild064(t)
	root, installed, bundle, dir := emptyReviewInputs064(t, binary, release, fixture, "", false)
	if err := os.WriteFile(filepath.Join(dir, "malform-review"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	initial := parallelProcessResult(t, installed, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", bundle)
	path := *initial.Run
	state := readRunState(t, path)
	reader := mustReader(t, path)
	log, err := ReadReducedRunLogV2(reader, path)
	if err != nil || state.PendingInteraction == nil {
		t.Fatalf("no pending native failures: %v", err)
	}
	id := state.PendingInteraction.InteractionRef
	pending := log.State.Interactions[id].Recovery
	if pending == nil || len(pending.Failures) != 3 {
		t.Fatalf("wrong unresolved roster: %+v", pending)
	}
	file := filepath.Join(root, "empty.json")
	exact := []byte(`{"findings":[]}`)
	if err := os.WriteFile(file, exact, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(exact)
	actions := []any{}
	for _, failure := range pending.Failures {
		actions = append(actions, map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": file, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual"})
	}
	answer := writeStructuredCue(t, root, "supply-all.json", id, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, log.State.Interactions[id]), "action": "resolve_assignments", "assignment_actions": actions})
	parallelProcessResult(t, installed, "cue", path, "--answer", answer)
	state = readRunState(t, path)
	if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil || state.Terminal == nil {
		t.Fatalf("all-supply answer did not complete factually: %+v", state.ReviewControl)
	}
	for _, reopen := range []bool{false, true} {
		if reopen {
			before := managedBytes(t, path)
			parallelProcessResult(t, installed, "sing", "--run", path)
			if !equalBytes(before, managedBytes(t, path)) {
				t.Fatal("completed all-supply reentry changed evidence")
			}
		}
		data, err := parallelFixtureCLI(context.Background(), installed, "listen", "--format", "json", path)
		var view ListenView
		if err != nil || json.Unmarshal(data, &view) != nil || view.Review == nil {
			t.Fatalf("cannot observe empty supplies: %s %v", data, err)
		}
		for _, selection := range view.Review.RoleSelections {
			if selection.State != "selected" || selection.SelectedResult != "empty" || selection.SelectionSource != "operator_response" || selection.SelectedOperatorResponseRef == nil {
				t.Fatalf("lost supplied-empty selection: %+v", selection)
			}
			operator, err := readJSON[OperatorStageResponseV1](reader, *selection.SelectedOperatorResponseRef)
			if err != nil {
				t.Fatal(err)
			}
			owner, err := readJSON[AssignmentV1](reader, operator.AssignmentRef)
			if err != nil || owner.RoleID != selection.Role {
				t.Fatalf("identical empty content cross-associated %s with %s: %v", selection.Role, owner.RoleID, err)
			}
			fact, err := readJSON[review.ParseFact](reader, operator.ParseFactRef)
			if err != nil || !fact.Parsed || !fact.ParsedEmpty || fact.FindingCount != 0 {
				t.Fatalf("dishonest empty supply parse fact: %+v %v", fact, err)
			}
		}
	}
	if len(heldStarts(t, dir)) != 3 {
		t.Fatal("complete all-supply answer dispatched another call")
	}
}

func Test064RecordedEmptySelectionPreservesUnresolved(t *testing.T) {
	value := store.ContentRef{BlobRef: "sha256:empty", ByteLength: 15}
	assignment := store.ContentRef{BlobRef: "sha256:assignment", ByteLength: 1}
	attempt := reviewAttemptWire{ParseStatus: "parsed", FindingCount: 0, StructuredValueRef: &value, AssignmentRef: assignment}
	for _, status := range []string{"authorized", "running", "unresolved", "superseded"} {
		row := AssignmentState{AssignmentArtifactRef: assignment, Status: status, SelectedValueRef: &value}
		if reviewAttemptWasSelected(attempt, []AssignmentState{row}) {
			t.Fatalf("historical %s empty attempt silently selected", status)
		}
	}
	if reviewAttemptWasSelected(attempt, nil) {
		t.Fatal("unrecorded empty selection was inferred")
	}
	row := AssignmentState{AssignmentArtifactRef: assignment, Status: "selected", SelectedValueRef: &value}
	if !reviewAttemptWasSelected(attempt, []AssignmentState{row}) {
		t.Fatal("recorded selected empty attempt was lost")
	}
	row.AssignmentArtifactRef.BlobRef = "sha256:other-assignment"
	if reviewAttemptWasSelected(attempt, []AssignmentState{row}) {
		t.Fatal("another assignment conferred empty selection")
	}
}

func Test064BaselinePendingEmptySupply(t *testing.T) {
	// Explicit external verification input: an offline binary built from the
	// authenticated pre-fix base, never the operator's parked run or config.
	baseline := os.Getenv("CHORUS_TEST_064_BASELINE_BINARY")
	if baseline == "" {
		t.Skip("explicit pre-fix baseline binary is needed for this compatibility witness")
	}
	binary, release, fixture := emptyReviewBuild064(t)
	// The pre-fix witness must share the current run-local generation. The
	// incoming049 parent predates the empty-selection fix;6080 uses retired v2.
	oldRelease := buildinfo.Identity{Version: "v0.0.0-issue064-baseline", Commit: "ddb27d2546543d24a97987af25f805320023ace8", OperatingSystem: "linux", Architecture: "amd64"}
	root, oldInstalled, bundle, dir := emptyReviewInputs064(t, baseline, oldRelease, fixture, "systems_architect", false)
	initial := parallelProcessResult(t, oldInstalled, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", bundle)
	path := *initial.Run
	state := readRunState(t, path)
	reader := mustReader(t, path)
	log, err := ReadReducedRunLogV2(reader, path)
	if err != nil || state.PendingInteraction == nil || state.ReviewControl.CurrentCandidateRef != nil {
		t.Fatalf("baseline did not reproduce parsed-empty recovery: %v", err)
	}
	id := state.PendingInteraction.InteractionRef
	failure := log.State.Interactions[id].Recovery.Failures[0]
	retry := writeStructuredCue(t, root, "old-retry.json", id, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"}}})
	parallelProcessResult(t, oldInstalled, "cue", path, "--answer", retry)
	state = readRunState(t, path)
	id = state.PendingInteraction.InteractionRef
	before := managedBytes(t, path)
	installed := stageParallelProcessBundle(t, t.TempDir(), productTestPath(t, "."), binary, release)
	parallelProcessResult(t, installed, "sing", "--run", path)
	if !equalBytes(before, managedBytes(t, path)) || readRunState(t, path).PendingInteraction.InteractionRef != id {
		t.Fatal("corrected build bypassed the existing pending decision")
	}
	log, err = ReadReducedRunLogV2(reader, path)
	if err != nil {
		t.Fatal(err)
	}
	failure = log.State.Interactions[id].Recovery.Failures[0]
	exact := []byte(`{"findings":[]}`)
	file := filepath.Join(root, "empty.json")
	if err := os.WriteFile(file, exact, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(exact)
	answer := writeStructuredCue(t, root, "empty-supply.json", id, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": file, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual"}}})
	parallelProcessResult(t, installed, "cue", path, "--answer", answer)
	assertEmptyReviewCandidate064(t, path, "operator_response", 2)
	assertEmptyReviewListen064(t, installed, path, "operator_response", 2, false)
	if len(heldStarts(t, dir)) != 4 {
		t.Fatal("corrected continuation relaunched historical attempts or peers")
	}
}

func emptyReviewBuild064(t *testing.T) (string, buildinfo.Identity, string) {
	t.Helper()
	root := t.TempDir()
	head := exec.Command("git", "rev-parse", "HEAD")
	head.Dir = productTestPath(t, ".")
	raw, err := head.Output()
	if err != nil {
		t.Fatal(err)
	}
	release := buildinfo.Identity{Version: "v0.0.0-issue064-empty-review", Commit: strings.TrimSpace(string(raw)), OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
	binary := filepath.Join(root, "candidate")
	command := exec.Command("go", "build", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review")
	command.Dir = productTestPath(t, ".")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build native empty Review fixture: %s %v", output, err)
	}
	return binary, release, buildFixture(t)
}

func emptyReviewInputs064(t *testing.T, binary string, release buildinfo.Identity, fixture, role string, conditional bool) (string, string, string, string) {
	t.Helper()
	root := t.TempDir()
	installed := stageParallelProcessBundle(t, root, productTestPath(t, "."), binary, release)
	bundle, _, _, dir := parallelV3ProcessInputs(t, root, fixture, 0)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "release-all"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(root, "offline-fixture")
	wire, err := os.ReadFile(wrapper)
	if err != nil {
		t.Fatal(err)
	}
	settings := "export CHORUS_FIXTURE_EMPTY_REVIEW_ROLE=" + fmt.Sprintf("%q", role) + "\n"
	if conditional {
		settings += "export CHORUS_FIXTURE_EMPTY_REVIEW_WHEN_FILE=" + fmt.Sprintf("%q", filepath.Join(dir, "empty-review")) + "\n"
	}
	wire = bytes.Replace(wire, []byte("#!/bin/sh\n"), []byte("#!/bin/sh\n"+settings), 1)
	if err := os.WriteFile(wrapper, wire, 0700); err != nil {
		t.Fatal(err)
	}
	return root, installed, bundle, dir
}

func assertEmptyReviewCandidate064(t *testing.T, path, source string, findings int) {
	t.Helper()
	state := readRunState(t, path)
	reader := mustReader(t, path)
	var candidate reviewCandidateWire
	var union normalize.Result
	var e error
	if state.ReviewControl.CompletedReviewRef != nil {
		// The satisfied Review completed factually, so its final candidate
		// lives on the completed record and its normalized preview carries
		// the final peer finding union; the review step keeps its earlier
		// publication in the append-only log as prior evidence.
		record, recordErr := readJSON[ReviewCompletionRecordV1](reader, *state.ReviewControl.CompletedReviewRef)
		if recordErr != nil || record.ProcessingOutcome != "completed" {
			t.Fatalf("empty Review lacks its completed record: %#v %v", record, recordErr)
		}
		candidate, e = readJSON[reviewCandidateWire](reader, record.FinalCandidateRef)
		if e != nil {
			t.Fatal(e)
		}
		if candidate.NormalizedPreviewRef == nil {
			t.Fatal("completed empty Review candidate lacks its normalized preview")
		}
		union, e = readJSON[normalize.Result](reader, *candidate.NormalizedPreviewRef)
		if e != nil {
			t.Fatal(e)
		}
	} else {
		if state.ReviewControl.CurrentCandidateRef == nil || state.PendingInteraction == nil {
			t.Fatalf("valid empty role did not reach Review Control: candidate=%v pending=%+v", state.ReviewControl.CurrentCandidateRef, state.PendingInteraction)
		}
		candidate = readCandidate(t, reader, state)
		union, _, e = latestNormalized(reader, state)
		if e != nil {
			t.Fatal(e)
		}
	}
	if candidate.Composition.SelectedCount != 3 || candidate.Composition.UnresolvedCount != 0 || !candidate.Composition.ApprovalReady {
		t.Fatalf("empty role lost composition: %+v", candidate.Composition)
	}
	found := false
	for _, branch := range candidate.RoleBranches {
		if branch.RoleID != "systems_architect" {
			continue
		}
		if branch.Source != source || branch.SelectedValueRef == nil || branch.SelectedTargetRef != "systems-architect-primary" {
			t.Fatalf("empty role lost origin/pin: %+v", branch)
		}
		value, err := readJSON[review.Response](reader, *branch.SelectedValueRef)
		if err != nil || len(value.Findings) != 0 {
			t.Fatalf("empty role response changed: %+v %v", value, err)
		}
		found = true
	}
	if !found {
		t.Fatal("empty architect missing from selected Candidate")
	}
	if len(union.Findings) != findings {
		t.Fatalf("peer finding union changed: findings=%d want=%d", len(union.Findings), findings)
	}
}

func assertEmptyReviewListen064(t *testing.T, installed, path, source string, findings int, frozen bool) {
	t.Helper()
	data, err := parallelFixtureCLI(context.Background(), installed, "listen", "--format", "json", path)
	var view ListenView
	if err != nil || json.Unmarshal(data, &view) != nil || view.Review == nil || view.ReviewSummary == nil {
		t.Fatalf("empty Review observation failed: %s %v", data, err)
	}
	if view.ReviewSummary.SelectedCount != 3 || view.ReviewSummary.NormalizedFindingCount != findings || view.ReviewSummary.RosterFrozen != frozen {
		t.Fatalf("empty Review observation changed composition: %+v", view.ReviewSummary)
	}
	for _, role := range view.Review.RoleSelections {
		if role.Role == "systems_architect" {
			if role.State != "selected" || role.SelectedResult != "empty" || role.SelectionSource != source {
				t.Fatalf("dishonest empty Review projection: %+v", role)
			}
			return
		}
	}
	t.Fatal("empty architect absent from LISTEN")
}
