package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

type nativeOptionsGenerationCutInputs051 struct {
	answerCut               bool
	artifactCut             bool
	prestartCut             bool
	generationSettlementCut bool
	generationPlanCut       bool
	failedCut               bool
	semanticFailureCut      bool
	recoveryCut             bool
	retrySettlementCut      bool
}

type nativeFramingFixtureInputs051 struct {
	reviewApprovalCut       string
	optionsChoiceCut        string
	implementationReportCut string
	generationCuts          nativeOptionsGenerationCutInputs051
}

func testNativeFramingInput051(t *testing.T, action, cutBoundary string, fixtureInputs ...nativeFramingFixtureInputs051) {
	t.Helper()
	if len(fixtureInputs) > 1 || len(fixtureInputs) == 1 && fixtureInputs[0].reviewApprovalCut != "" && cutBoundary != "review_approval_cut" {
		t.Fatal("Review approval fixture input requires one native approval-cut mode")
	}
	inputs := nativeFramingFixtureInputs051{}
	if len(fixtureInputs) == 1 {
		inputs = fixtureInputs[0]
	}
	if inputs.optionsChoiceCut != "" || inputs.implementationReportCut != "" || inputs.generationCuts != (nativeOptionsGenerationCutInputs051{}) {
		t.Fatal("Options fixture cuts require generated Options controls")
	}
	root := t.TempDir()
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", filepath.Join(root, "actual-launches"))
	source := productTestPath(t, ".")
	head := exec.Command("git", "rev-parse", "HEAD")
	head.Dir = source
	raw, err := head.Output()
	if err != nil {
		t.Fatal(err)
	}
	release := buildinfo.Identity{Version: "v0.0.0-spec047-framing-input", Commit: strings.TrimSpace(string(raw)), OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
	binary := filepath.Join(root, "candidate")
	build := exec.Command("go", "build", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review")
	build.Dir = source
	if output, err := buildRunTestExecutable(t, build, binary); err != nil {
		t.Fatalf("build candidate: %v %s", err, output)
	}
	fixture := buildFixture(t)
	installed := stageParallelProcessBundle(t, root, source, binary, release)
	bundle, profiles, catalog, dir := parallelV3ProcessInputs(t, root, fixture, 1)
	if os.Getenv("CHORUS_TEST_OPTIONS_BINARY_SOURCE") == "1" {
		if e := os.WriteFile(filepath.Join(root, "input", "plan.md"), []byte{'B', 'i', 'n', 'a', 'r', 'y', ' ', 0xff, 0x00, '\n'}, 0600); e != nil {
			t.Fatal(e)
		}
	}

	profile, err := os.ReadFile(profiles)
	if err != nil {
		t.Fatal(err)
	}
	if cutBoundary == "zero_review_results" || cutBoundary == "optional_review_only" {
		for _, role := range []string{"        - {role_id: product_manager, instruction: Inspect product scope., ordered_inference_targets: [product-manager-primary]}\n", "        - {role_id: documentation_writer, instruction: Inspect documentation., ordered_inference_targets: [documentation-writer-primary]}\n"} {
			profile = bytes.ReplaceAll(profile, []byte(role), nil)
		}
		profile = bytes.Replace(profile, []byte("required_roles: [systems_architect, product_manager, documentation_writer]"), []byte("required_roles: []"), 1)
		profile = bytes.Replace(profile, []byte("min_successful_roles: 3"), []byte("min_successful_roles: 1"), 1)
	} else {
		profile = bytes.Replace(profile, []byte("    prompt_refs:\n"), []byte(`    framing_strategy: component_preserving_chorus
    framing: {max_parallel_calls: 0}
    framing_chorus:
      question_review_role: systems_architect
      size: 3
      required_roles: [systems_architect, product_manager, documentation_writer]
      member_ballot_limits: {max_major_effort_selections: 1, max_boundary_amendments: 1}
      counsel_priority_limits: {high: 2, medium: 4, low: 100}
    question_policy: {max_immediate_questions: 4}
    prompt_refs:
      framing_input_display: {prompt_id: framing-display-v3}
      framing_ballot: {prompt_id: ballot-v3}
      framing_question_generation: {prompt_id: question-generation-v1}
      framing_counsel: {prompt_id: counsel-v3}
      framing_questions_display: {prompt_id: questions-v3}
      remediation_portfolio_display: {prompt_id: portfolio-v3}
`), 1)
	}
	if err := os.WriteFile(profiles, profile, 0600); err != nil {
		t.Fatal(err)
	}
	ballotPrompt := []byte("Captured ballot-v3.\n")
	displayText := "Captured input choice display.\n"
	if cutBoundary == "display_edit" {
		displayText = "Edited operator-only framing choice display.\n"
	}
	if cutBoundary == "same_prompt_bytes" {
		displayText = string(ballotPrompt)
	}
	if os.Getenv("CHORUS_TEST_FAMILY_CUE_MATRIX") == "framing_input" {
		displayText += v8CueDisplayMarker
	}
	if cutBoundary != "zero_review_results" && cutBoundary != "optional_review_only" {
		promptCatalog := filepath.Join(filepath.Dir(profiles), "prompts.yaml")
		prompts, err := os.ReadFile(promptCatalog)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"framing-display-v3", "ballot-v3", "question-generation-v1", "counsel-v3", "questions-v3", "portfolio-v3"} {
			prompts = append(prompts, []byte("  - {prompt_id: "+id+", file: prompts/"+id+".md}\n")...)
			content := []byte("Captured " + id + ".\n")
			if id == "framing-display-v3" {
				content = []byte(displayText)
			}
			if id == "question-generation-v1" || id == "counsel-v3" {
				name := "framing-question-generation-v1.md"
				if id == "counsel-v3" {
					name = "framing-problem-counsel-v1.md"
				}
				content, err = os.ReadFile(filepath.Join(source, "config", "review-semantics-source", "prompts", name))
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(filepath.Dir(profiles), "prompts", id+".md"), content, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(promptCatalog, prompts, 0600); err != nil {
			t.Fatal(err)
		}
		targets, err := os.ReadFile(catalog)
		if err != nil {
			t.Fatal(err)
		}
		targets = bytes.ReplaceAll(targets, []byte("[review-response-v1-shared-v2, grouping-"), []byte("[review-response-v1-shared-v2, raw-finding-ballot-response-v2-shared, problem-counsel-v2-shared, semantic-framing-questions-v1-shared, grouping-"))
		if err := os.WriteFile(catalog, targets, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "release-all"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if cutBoundary == "empty_source" {
		if err := os.WriteFile(filepath.Join(root, "input", "plan.md"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if cutBoundary == "zero_review_results" {
		if err := os.WriteFile(filepath.Join(dir, "malform-review"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if cutBoundary == "valid_empty_findings_064" {
		wrapper := filepath.Join(root, "offline-fixture")
		wire, e := os.ReadFile(wrapper)
		if e != nil {
			t.Fatal(e)
		}
		wire = bytes.Replace(wire, []byte("#!/bin/sh\n"), []byte("#!/bin/sh\nexport CHORUS_FIXTURE_EMPTY_REVIEW_ROLE='*'\n"), 1)
		if e = os.WriteFile(wrapper, wire, 0700); e != nil {
			t.Fatal(e)
		}
	}
	data, err := parallelFixtureCLI(context.Background(), installed, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", bundle)
	if os.Getenv("CHORUS_TEST_OPTIONS_BINARY_SOURCE") == "1" {
		if err == nil || !bytes.Contains(data, []byte("source plan content is invalid UTF-8")) || len(heldStarts(t, dir)) != 0 || nativeFramingLaunches051(t, root) != 0 {
			t.Fatalf("binary Review source escaped inherited accepted input limit: %s %v", data, err)
		}
		// The inherited Review ingress may retain a draft before refusing its
		// non-UTF-8 model request; it must never dispatch a selected call.
		return
	}
	var initial SingResult
	if err != nil || json.Unmarshal(data, &initial) != nil || initial.Run == nil {
		t.Fatalf("genuine v3 Review refused: %s %v", data, err)
	}
	path := *initial.Run
	state := readRunState(t, path)
	if cutBoundary == "completion_restart" {
		testNativeReviewCompletionRestartCuts(t, installed, path, dir, true)
		return
	}
	if cutBoundary == "zero_review_results" {
		if state.PendingInteraction == nil || state.ReviewControl.CurrentCandidateRef != nil || len(heldStarts(t, dir)) != 1 || nativeFramingLaunches051(t, root) != 1 || stepByRef(&state, "framing_input") != nil {
			t.Fatalf("zero-result Review had approval/Framing or redispatched: %+v", state)
		}
		before := managedBytes(t, path)
		fake := store.ContentRef{BlobRef: "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", ByteLength: 1}
		approval := writeStructuredCue(t, root, "forged-zero-approval.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": ReviewControlResponseV1, "action": "approve_review", "candidate_ref": fake})
		if data, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", approval); e == nil {
			t.Fatalf("zero-result Review accepted forged approval: %s", data)
		}
		if !equalBytes(before, managedBytes(t, path)) {
			t.Fatal("zero-result approval changed managed bytes")
		}
		if data, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
			t.Fatalf("zero-result Review reentry refused pending recovery: %s %v", data, e)
		}
		if !equalBytes(before, managedBytes(t, path)) || len(heldStarts(t, dir)) != 1 || nativeFramingLaunches051(t, root) != 1 {
			t.Fatal("zero-result Review reentry automatically redispatched")
		}
		pending := fixturePendingRecovery(t, path, state.PendingInteraction.InteractionRef)
		stop := writeStructuredCue(t, root, "stop-zero-review.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, pending), "action": "stop"})
		if data, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", stop); e != nil {
			t.Fatalf("zero-result Review Stop refused: %s %v", data, e)
		}
		stopped := readRunState(t, path)
		if stopped.Run.Status != "failed" || stepByRef(&stopped, "framing_input") != nil {
			t.Fatalf("zero-result Stop invented approved Review: %+v", stopped)
		}
		return
	}
	// The approve-era Review-control presentation and approval cue retired with
	// the completion basis: the satisfied Review completes factually during
	// sing and the run presents its downstream boundary directly. The
	// retained-surface recovery witnesses (operator supply rescue, control-cue
	// negatives, approval-prefix replay cuts) move to slice 3's unresolved-
	// failure recovery surface.
	if cutBoundary == "optional_review_only" {
		closed := readRunState(t, path)
		if closed.Run.Status != "terminal" || closed.Terminal == nil || closed.PendingInteraction != nil || closed.ReviewControl.CompletedReviewRef == nil || closed.ReviewControl.ApprovedReviewRecordRef != nil || stepByRef(&closed, "framing_input") != nil || stepByRef(&closed, "options_input") != nil || nativeFramingLaunches051(t, root) != 1 {
			t.Fatalf("optional singleton Review lost factual completion or invented downstream work: %+v", closed)
		}
		reader := mustReader(t, path)
		record, err := readJSON[ReviewCompletionRecordV1](reader, *closed.ReviewControl.CompletedReviewRef)
		if err != nil || record.ProcessingOutcome != "completed" || record.FinalCandidateRef.BlobRef == "" {
			t.Fatalf("optional singleton Review lacks its completed record: %+v %v", record, err)
		}
		terminal, err := reader.ReadBlob(closed.Terminal.Content)
		if err != nil || !bytes.Contains(terminal, []byte(closed.ReviewControl.CompletedReviewRef.BlobRef)) {
			t.Fatal("Review-only terminal lost its completed output", err)
		}
		before := managedBytes(t, path)
		if out, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); err != nil || !equalBytes(before, managedBytes(t, path)) || nativeFramingLaunches051(t, root) != 1 {
			t.Fatalf("Review-only reopen changed effects: %s %v", out, err)
		}
		return
	}
	if state.PendingInteraction == nil || stepByRef(&state, "framing_input") == nil {
		t.Fatalf("satisfied Review did not present its framing_input boundary during sing: %+v", state)
	}
	if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatalf("satisfied Review lacks its factual completion: %+v", state.ReviewControl)
	}
	if cutBoundary == "valid_empty_findings_064" {
		reader := mustReader(t, path)
		brief, e := readJSON[framingInputBriefV1](reader, state.PendingInteraction.Brief)
		if e != nil || brief.Family != "framing_input" || brief.Facts.Eligible || len(brief.Facts.FindingRefs) != 0 || !slices.Equal(brief.Actions, []string{"submit_alternate", "stop"}) {
			t.Fatalf("empty Review manufactured eligible findings or automatic Framing input: %+v %v", brief, e)
		}
		record, e := readJSON[ReviewCompletionRecordV1](reader, *state.ReviewControl.CompletedReviewRef)
		if e != nil || record.ProcessingOutcome != "completed" || record.FinalCandidateRef.BlobRef == "" || nativeFramingLaunches051(t, root) != 3 {
			t.Fatal("empty Review lost its factual completion or launched downstream work", e)
		}
		// The completion record carries no approval fact, so the listen
		// summary keeps its approval-era roster-frozen flag down while the
		// frozen roster travels on the completion authority pin.
		assertEmptyReviewListen064(t, installed, path, "provider_attempt", 0, false)
		return
	}
	reviewCalls := nativeFramingLaunches051(t, root)
	for _, live := range []string{filepath.Join(root, "input"), filepath.Dir(profiles)} {
		if err := os.RemoveAll(live); err != nil {
			t.Fatal(err)
		}
	}
	state = readRunState(t, path)
	if state.PendingInteraction == nil {
		t.Fatal("approved Review did not ask for selected framing input")
	}
	admitted, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatalf("cannot read admitted Framing brief: %v", err)
	}
	interaction := admitted.State.Interactions[state.PendingInteraction.InteractionRef]
	if interaction.Presentation != "framing_input" || interaction.Presented == nil || *interaction.Presented != state.PendingInteraction.Brief {
		t.Fatalf("approved Review asked %q instead of one genuine framing_input", interaction.Presentation)
	}
	if cutBoundary == "pending_collision" {
		for _, cell := range []struct{ id, presentation string }{{state.PendingInteraction.InteractionRef, "options_input"}, {fmt.Sprintf("interaction-%06d", state.Run.NextInteractionNumber), "framing_input"}} {
			writer, e := store.OpenRunWriter(path)
			if e != nil {
				t.Fatal(e)
			}
			before := managedBytes(t, path)
			stage, step := "framing", "framing_input"
			e = appendAdmittedRunLogV2(writer, mustReader(t, path), path, time.Now(), "interaction_requested", &stage, &step, []store.ContentRef{state.PendingInteraction.Brief}, map[string]any{"interaction_id": cell.id, "revision": state.Run.Revision, "presentation": cell.presentation})
			closeErr := writer.Close()
			if e == nil || closeErr != nil || !equalBytes(before, managedBytes(t, path)) {
				t.Fatalf("same-ID altered presentation or second concurrent question was retained: %s %v %v", cell.presentation, e, closeErr)
			}
		}
		return
	}
	reader := mustReader(t, path)
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range []struct{ kind, schema string }{{"raw-finding-ballot-response-v2", "raw-finding-ballot-response-v2.schema.json"}, {"raw-finding-ballot-generation-v2", "generation/raw-finding-ballot-response-v2.shared.schema.json"}} {
		ref, captured, e := capturedForwardSchema(reader, resolution, pair.kind)
		canonical, readErr := productschema.Read(pair.schema)
		if e != nil || readErr != nil || ref.BlobRef == "" || !bytes.Equal(captured, canonical) {
			t.Fatalf("ballot %s not captured before deleted-source continuation: %v %v", pair.kind, e, readErr)
		}
	}
	briefBytes, err := reader.ReadBlob(state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	var brief framingInputBriefV1
	if err := json.Unmarshal(briefBytes, &brief); err != nil || brief.Schema != forwardInteractionBriefV1 || brief.Facts.ReviewBundleRef.BlobRef == "" || brief.Facts.PresentedInputRef.BlobRef == "" {
		t.Fatalf("missing typed Framing choice facts: %+v %v", brief, err)
	}
	display, err := reader.ReadBlob(brief.DisplayPrompt)
	if err != nil || string(display) != displayText {
		t.Fatalf("actual display differs from selected deleted prompt: %q %v", display, err)
	}
	responseShape, err := reader.ReadBlob(brief.ResponseSchema)
	if err != nil || !bytes.Contains(responseShape, []byte(framingInputResponseV2)) {
		t.Fatal("Framing choice did not retain the captured product-owned response schema")
	}
	step := admitted.State.Steps["framing_input"]
	for _, want := range []store.ContentRef{brief.Facts.PresentedInputRef, brief.Facts.ReviewContextRef, brief.Facts.ReviewBundleRef, brief.DisplayPrompt, brief.ResponseSchema} {
		rooted := false
		for _, input := range step.Inputs {
			rooted = rooted || input.Content == want
		}
		if !rooted {
			t.Fatalf("actual Framing choice uses unrooted content %s", want.BlobRef)
		}
	}
	before := admitted.State.LastSequence
	startsBeforeInput := len(heldStarts(t, dir))
	callsBeforeInput := nativeFramingLaunches051(t, root)
	for _, invalid := range []struct {
		name, id string
		response map[string]any
	}{
		{"obsolete_checkpoint", brief.InteractionRef, map[string]any{"response_schema": framingInputResponseV2, "action": "use_presented", "presented_input_ref": brief.Facts.PresentedInputRef, "obsolete_checkpoint": "refuse"}},
		{"matched_invalid_ref", brief.InteractionRef, map[string]any{"response_schema": framingInputResponseV2, "action": "use_presented", "presented_input_ref": store.ContentRef{BlobRef: "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", ByteLength: 1}}},
		{"unadvertised_action", brief.InteractionRef, map[string]any{"response_schema": framingInputResponseV2, "action": "delete_run"}},
		{"stale_interaction", "interaction-999999", map[string]any{"response_schema": framingInputResponseV2, "action": "use_presented", "presented_input_ref": brief.Facts.PresentedInputRef}},
		{"empty_response", brief.InteractionRef, map[string]any{}},
	} {
		managed := managedBytes(t, path)
		candidate := writeStructuredCue(t, root, "invalid-"+invalid.name+".yaml", invalid.id, invalid.response)
		if data, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", candidate); e == nil {
			t.Fatalf("%s Framing input cue was admitted: %s", invalid.name, data)
		}
		unchanged, e := ReadReducedRunLogV2(reader, path)
		if e != nil || unchanged.FirstUnreadable != nil || unchanged.State.LastSequence != before || unchanged.State.PendingInteraction == nil || unchanged.State.PendingInteraction.InteractionRef != brief.InteractionRef || len(heldStarts(t, dir)) != startsBeforeInput || nativeFramingLaunches051(t, root) != callsBeforeInput || !equalBytes(managed, managedBytes(t, path)) {
			t.Fatalf("%s invalid Framing Cue changed managed bytes or question: %v", invalid.name, e)
		}
	}
	response := map[string]any{"response_schema": framingInputResponseV2, "action": action}
	if action != "stop" {
		response["presented_input_ref"] = brief.Facts.PresentedInputRef
	}
	if action == "submit_alternate" {
		selectedBytes, e := reader.ReadBlob(brief.Facts.PresentedInputRef)
		if e != nil {
			t.Fatal(e)
		}
		var pretty bytes.Buffer
		if e = json.Indent(&pretty, selectedBytes, "", "  "); e != nil {
			t.Fatal(e)
		}
		selectedBytes = append(pretty.Bytes(), '\n') // same typed input, distinct exact selected bytes
		selectedHash := sha256.Sum256(selectedBytes)
		attachment := []byte("Captured operator attachment for Framing.\n")
		attachHash := sha256.Sum256(attachment)
		response["alternate_input"] = map[string]any{
			"media_type": "application/json", "encoding": "base64", "byte_length": len(selectedBytes), "sha256": "sha256:" + hex.EncodeToString(selectedHash[:]), "data": base64.StdEncoding.EncodeToString(selectedBytes),
			"attachments": []any{map[string]any{"media_type": "text/plain", "encoding": "base64", "byte_length": len(attachment), "sha256": "sha256:" + hex.EncodeToString(attachHash[:]), "data": base64.StdEncoding.EncodeToString(attachment)}},
		}
	}
	if os.Getenv("CHORUS_TEST_FAMILY_CUE_MATRIX") == "framing_input" {
		assertCurrentV8CueMatrix(t, installed, path, root, "framing_input", response)
	}

	selectedCue := writeStructuredCue(t, root, "select-input.yaml", brief.InteractionRef, response)
	if data, err := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", selectedCue); err != nil {
		t.Fatalf("native Framing %s: %s %v", action, data, err)
	}
	original := readRunState(t, path)
	originalInput := stepByRef(&original, "framing_input")
	if originalInput == nil || originalInput.Status != "completed" {
		t.Fatal("selected input did not complete")
	}
	discardedCalls := 0
	if cutBoundary == "interaction_answered" || cutBoundary == "artifact_published" || cutBoundary == "stage_finished" {
		discardedCalls = nativeFramingLaunches051(t, root) - reviewCalls
		log, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || log.FirstUnreadable != nil {
			t.Fatal(err)
		}
		cut := 0
		for i, entry := range log.Entries {
			if entry.StepRef != nil && *entry.StepRef == "framing_input" && entry.Kind == cutBoundary && (cutBoundary != "artifact_published" || entry.Facts["artifact_type"] == framingInputFamilyV8.ResultType) {
				cut = i + 1
				break
			}
		}
		if cut == 0 {
			t.Fatal("selected input cut is absent", cutBoundary)
		}
		file := filepath.Join(path, store.RunLogV2Name)
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(file, bytes.Join(bytes.SplitAfter(raw, []byte{'\n'})[:cut], nil), 0600); err != nil {
			t.Fatal(err)
		}
		func() {
			unavailable := []string{}
			if os.Getenv("CHORUS_TEST_FRAMING_ACCEPTED_ORIGINALS_UNAVAILABLE") == "1" {
				interaction := log.State.Interactions[brief.InteractionRef]
				if interaction.Answer == nil || interaction.Presented == nil {
					t.Fatal("native accepted cut lacks its actual interaction coordinates")
				}
				outcomeSchema, _, e := capturedForwardSchema(reader, resolution, "interaction-outcome-v2")
				if e != nil {
					t.Fatal(e)
				}
				for _, ref := range []store.ContentRef{*interaction.Presented, brief.ResponseSchema, outcomeSchema} {
					file, e := reader.BlobPath(ref)
					if e != nil {
						t.Fatal(e)
					}
					unavailable = append(unavailable, file)
				}
				unavailable = append(unavailable, selectedCue)
				for _, file := range unavailable {
					data, e := os.ReadFile(file)
					if e != nil {
						t.Fatal(e)
					}
					info, e := os.Stat(file)
					if e != nil {
						t.Fatal(e)
					}
					if e := os.Remove(file); e != nil {
						t.Fatal(e)
					}
					defer func() {
						if e := os.WriteFile(file, data, info.Mode().Perm()); e != nil {
							t.Error(e)
						}
					}()
				}
			}
			if out, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); err != nil {
				t.Fatalf("selected input cut: %s %v", out, err)
			}
			for _, file := range unavailable {
				if _, e := os.Lstat(file); !os.IsNotExist(e) {
					t.Fatalf("accepted continuation reconstructed original %s: %v", file, e)
				}
			}
		}()
	}
	state = readRunState(t, path)
	if !slices.Equal(originalInput.Outputs, stepByRef(&state, "framing_input").Outputs) {
		t.Fatal("selected input repair changed its exact outputs")
	}
	if action == "stop" {
		stopped, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || stopped.FirstUnreadable != nil || stopped.State.Steps["framing_input"].Outcome != "stopped" || len(stopped.State.Steps) != 3 || stopped.State.Steps["review_completion"].Outcome != "completed" || state.Run.Status != "terminal" || state.Terminal == nil || state.PendingInteraction != nil || nativeFramingLaunches051(t, root) != callsBeforeInput {
			t.Fatalf("Framing Stop lost its outcome or dispatched a successor: err=%v outcome=%q steps=%d completion=%q status=%s launches=%d/%d", err, stopped.State.Steps["framing_input"].Outcome, len(stopped.State.Steps), stopped.State.Steps["review_completion"].Status, state.Run.Status, nativeFramingLaunches051(t, root), callsBeforeInput)
		}
		return
	}
	work := finishNativeFramingOnly051(t, root, installed, path)
	state = readRunState(t, path)
	if state.Run.Status != "terminal" || state.Terminal == nil || state.PendingInteraction != nil || stepByRef(&state, "framing_proposal") != nil || stepByRef(&state, "framing_unit_factor") != nil || stepByRef(&state, "options_input") != nil {
		t.Fatal("native Framing-only journey has an unexpected owner or terminal")
	}
	chosen, err := readSelectedBallotInputV8(mustReader(t, path), state)
	if err != nil || chosen.Outcome.Action != action || action == "use_presented" && chosen.InputRef != brief.Facts.PresentedInputRef || action == "submit_alternate" && chosen.InputRef == brief.Facts.PresentedInputRef {
		t.Fatal("ballots lost the selected input or alternate exact bytes", err)
	}
	captured, _, err := restorePreparedV8(mustReader(t, path), state, *reviewStep(&state))
	if err != nil {
		t.Fatal(err)
	}
	principals, err := readBallotRoleAuthoritiesV8(mustReader(t, path), state, captured, resolution)
	if err != nil || len(principals) != 3 {
		t.Fatal("ballots lost the approved captured roster", err)
	}
	pin := reviewAuthorityPinV8(state)
	if pin == nil {
		t.Fatal("ballots lost their Review authority pin")
	}
	for _, principal := range principals {
		if principal.Pin != *pin || principal.TargetRef.BlobRef == "" {
			t.Fatal("ballot principal lost its Review authority pin or target")
		}
	}
	ballot := stepByRef(&state, "framing_ballots")
	var envelope request.ExecutorRequestV8
	found := false
	for _, input := range ballot.Inputs {
		if input.ArtifactType != request.ExecutorRequestSchemaV8 {
			continue
		}
		value, err := readJSON[request.ExecutorRequestV8](mustReader(t, path), input.Content)
		if err != nil {
			t.Fatal(err)
		}
		if value.RoleID == "systems_architect" {
			envelope = value
			found = true
			break
		}
	}
	if !found || len(envelope.ReusablePrefixParts) != 2 || !bytes.Equal(envelope.ReusablePrefixParts[0].Content, []byte("Captured focus-v3.\n")) || !bytes.Equal(envelope.ReusablePrefixParts[1].Content, ballotPrompt) || len(envelope.RequestSuffixParts) < 2 || envelope.RequestSuffixParts[0].PartRef != "ballot-role-instruction" || !bytes.Equal(envelope.RequestSuffixParts[0].Content, []byte("Inspect system design.")) {
		t.Fatal("ballot lost its captured focus/stage/role instruction")
	}
	if cutBoundary == "same_prompt_bytes" {
		displayID, ballotID := "", ""
		for _, prompt := range resolution.PromptBindings {
			if prompt.PromptKind == "framing_input_display" {
				displayID = prompt.PromptID
			}
			if prompt.PromptKind == "framing_ballot" {
				ballotID = prompt.PromptID
			}
		}
		if displayID != "framing-display-v3" || ballotID != "ballot-v3" || displayID == ballotID || !bytes.Equal(display, ballotPrompt) {
			t.Fatal("same bytes collapsed distinct display/ballot prompt identities")
		}
	}
	if cutBoundary == "display_edit" && bytes.Contains(envelope.RenderedRequest, []byte(displayText)) {
		t.Fatal("display-only edit entered ballot inference")
	}
	selectedBytes, err := mustReader(t, path).ReadBlob(chosen.InputRef)
	if err != nil {
		t.Fatal(err)
	}
	exact, attached := false, false
	for _, part := range envelope.RequestSuffixParts {
		if part.PartRef == "source:selected-framing-input" && bytes.Equal(part.Content, selectedBytes) {
			exact = true
		}
		if strings.HasPrefix(part.PartRef, "source:attachment:") && bytes.Contains(part.Content, []byte("base64:")) {
			attached = true
		}
	}
	if !exact || action == "submit_alternate" && !attached {
		t.Fatal("actual ballot request lost selected bytes or captured attachment")
	}
	portfolio := stepByRef(&state, "framing_portfolio")
	if portfolio == nil || portfolio.Status != "completed" || len(portfolio.Outputs) == 0 {
		t.Fatal("native Framing lacks completed authored work")
	}
	outputRef := portfolio.Outputs[len(portfolio.Outputs)-1]
	output, err := readJSON[framingOutputWireV2](mustReader(t, path), outputRef.Content)
	if err != nil || outputRef.ArtifactType != framingOutputV2 || output.FramingInputRef != chosen.InputRef || output.PortfolioRef == nil {
		t.Fatal("native Framing output lost selected input/portfolio lineage", err)
	}
	outputFields, err := readJSON[map[string]json.RawMessage](mustReader(t, path), outputRef.Content)
	if err != nil || outputFields["single_recommendation_ref"] != nil || outputFields["unit_factor_wave_ref"] != nil {
		t.Fatal("native Framing output contains retired producer fields", err)
	}
	recorded, err := readJSON[deliberate.ProblemPortfolioV1](mustReader(t, path), *output.PortfolioRef)
	if err != nil || !reflect.DeepEqual(recorded, work) {
		t.Fatal("final Framing changed the authored portfolio", err)
	}
	terminal, err := mustReader(t, path).ReadBlob(state.Terminal.Content)
	if err != nil || !bytes.Contains(terminal, []byte(outputRef.Content.BlobRef)) {
		t.Fatal("Framing-only terminal lost its typed output", err)
	}
	beforeBytes, beforeCalls := managedBytes(t, path), nativeFramingLaunches051(t, root)
	if beforeCalls != reviewCalls+7+discardedCalls {
		t.Fatalf("native Framing launches=%d, want Review %d + ballots3 + Questions1 + Counsel3 + deliberate-rewind %d", beforeCalls, reviewCalls, discardedCalls)
	}
	t.Logf("actual launches=%d; Review=%d; deliberate-rewind extra=%d", beforeCalls, reviewCalls, discardedCalls)
	if out, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); err != nil || !equalBytes(beforeBytes, managedBytes(t, path)) || beforeCalls != nativeFramingLaunches051(t, root) {
		t.Fatalf("completed native Framing replayed effects: %s %v", out, err)
	}
	if os.Getenv("CHORUS_TEST_V8_READER") == "1" {
		assertCompositionLastFramingReader(t, path)
	}
	if os.Getenv("CHORUS_TEST_V8_ARCHIVE") == "1" {
		assertCompositionArchiveParity(t, installed, path, "")
	}
}

func nativeFramingLaunches051(t *testing.T, root string) int {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "actual-launches"))
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Count(raw, []byte{'\n'})
}

func finishNativeFramingOnly051(t *testing.T, root, installed, path string) deliberate.ProblemPortfolioV1 {
	t.Helper()
	work := deliberate.ProblemPortfolioV1{}
	for transition := 0; transition < 8; transition++ {
		state := readRunState(t, path)
		if state.Run.Status == "terminal" {
			return work
		}
		if state.PendingInteraction == nil {
			if out, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); err != nil {
				t.Fatalf("native Framing continuation: %s %v", out, err)
			}
			continue
		}
		log, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || log.FirstUnreadable != nil {
			t.Fatal(err)
		}
		var response map[string]any
		switch log.State.Interactions[state.PendingInteraction.InteractionRef].Presentation {
		case "framing_questions":
			brief, err := readJSON[semanticQuestionBriefV1](mustReader(t, path), state.PendingInteraction.Brief)
			if err != nil {
				t.Fatal(err)
			}
			answers := []deliberate.SemanticTextAnswer{}
			for _, ref := range brief.Facts.PresentedQuestionRefs {
				answers = append(answers, deliberate.SemanticTextAnswer{QuestionRef: ref, Text: "Require repeatability and a separately fixed correctness oracle for this correction."})
			}
			response = map[string]any{"response_schema": deliberate.FramingTextAnswersV1Schema, "action": "continue", "questionnaire_ref": brief.Facts.QuestionnaireRef, "answers": answers}
		case "framing_portfolio":
			brief, err := readJSON[problemPortfolioBriefWireV1](mustReader(t, path), state.PendingInteraction.Brief)
			if err != nil || len(brief.Contributions) != 3 {
				t.Fatal("native portfolio lacks its original Counsel contributions", err)
			}
			advice, err := readJSON[deliberate.ProblemCounselV2](mustReader(t, path), brief.Contributions[0].PayloadRef)
			if err != nil || len(advice.Items) != 3 {
				t.Fatal("controlled Counsel lacks three Problems", err)
			}
			instructions := "Require a fixed expected result and compare actual evidence before closure."
			work = deliberate.ProblemPortfolioV1{Strategy: "Resolve each selected finding with an explicitly scoped verification correction.", ProblemCountRationale: "One Problem per independent finding.", Problems: []deliberate.ProblemV1{}}
			for i, item := range advice.Items {
				work.Problems = append(work.Problems, deliberate.ProblemV1{ProblemRef: fmt.Sprintf("selected-problem-%d", i+1), Purpose: "The operator authors the purpose for the assessed work covering " + strings.Join(item.FindingRefs, ", ") + ".", Outcome: "The operator defines the completed outcome for this selected work.", Boundaries: "The operator bounds this Problem to its covered findings.", Instructions: &instructions, FindingRefs: append([]string{}, item.FindingRefs...), Disposition: "build", DispositionRationale: "The operator selects this bounded correction and its verification."})
			}
			response = map[string]any{"response_schema": deliberate.ProblemPortfolioResponseV1Schema, "facts_ref": brief.OriginRoot, "action": "authorize_complete_portfolio", "portfolio": work, "preparation": "manual"}
		default:
			t.Fatalf("unexpected native Framing boundary: %+v", state.PendingInteraction)
		}
		answer := writeStructuredCue(t, root, fmt.Sprintf("native-framing-%d.yaml", transition), state.PendingInteraction.InteractionRef, response)
		if out, err := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer); err != nil {
			t.Fatalf("native Framing answer: %s %v", out, err)
		}
	}
	t.Fatal("native Framing did not reach its last enabled stage")
	return work
}
