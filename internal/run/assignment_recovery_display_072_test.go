package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

// Inspect the actual pending presentation, not a reconstructed recovery menu.
// Wording checks protect branch selection. Semantic review separately checks
// that each branch's meaning agrees with its complete response contract.
func assert072RecoveryDisplay(t *testing.T, path string) assignmentRecoveryBriefV1 {
	t.Helper()
	state := readRunState(t, path)
	if state.PendingInteraction == nil {
		t.Fatal("missing pending assignment recovery")
	}
	reader := mustReader(t, path)
	brief, err := readJSON[assignmentRecoveryBriefV1](reader, state.PendingInteraction.Brief)
	if err != nil || brief.Label.Type != "assignment_recovery" || len(brief.Facts.Unresolved) == 0 {
		t.Fatal("missing recorded recovery facts", err)
	}
	selected, err := capturedPromptContentRef(reader, state, catalog.PromptKindReviewControlDisplay)
	if err != nil || selected != brief.DisplayPrompt {
		t.Fatal("recovery did not use the selected captured display", err)
	}
	display, err := reader.ReadBlob(brief.DisplayPrompt)
	if err != nil {
		t.Fatal(err)
	}
	recovery, control := split072Display(t, display)
	for _, required := range []string{"resolve_assignments", "retry_same_target", "operator_supply_response", "dispatch_target", "per-assignment", "stop"} {
		if !strings.Contains(recovery, required) {
			t.Fatalf("assignment-recovery display lacks %q", required)
		}
	}
	for _, forbidden := range []string{"adjust_roles", "omit_role", "downstream pin"} {
		if strings.Contains(recovery, forbidden) {
			t.Fatalf("assignment recovery acquired Review Control obligation %q", forbidden)
		}
	}
	if !strings.Contains(control, "adjust_roles") || !strings.Contains(control, "processing fact") {
		t.Fatal("shared display lost genuine Review Control meaning")
	}
	factsSchema, err := reader.ReadBlob(brief.FactsSchema)
	if err != nil {
		t.Fatal(err)
	}
	scoped := brief.Facts.FactsSchema == scopedAssignmentRecoveryFacts
	facts, err := json.Marshal(brief.Facts)
	if scoped {
		// Preserve the captured v2 risk fields during validation instead of
		// reconstructing the facts from the shared v1 projection.
		captured, e := readJSON[struct {
			Facts json.RawMessage `json:"facts"`
		}](reader, state.PendingInteraction.Brief)
		facts, err = captured.Facts, e
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := responsecontract.Validate(factsSchema, facts); err != nil {
		t.Fatal("displayed facts violate captured schema", err)
	}
	responseSchema, err := reader.ReadBlob(brief.ResponseSchema)
	if err != nil {
		t.Fatal(err)
	}
	scopedRetries := map[string]store.ContentRef{}
	if scoped {
		for _, member := range brief.Facts.Unresolved {
			if containsString(member.AvailableActions, "retry_same_target") {
				scopedRetries["retry-"+member.AssignmentID] = member.AssignmentRef
			}
		}
		if !brief.Facts.StopAvailable || len(brief.Choices) != len(scopedRetries)+1 || containsString(brief.Facts.AvailableActions, "retry_all") || containsString(brief.Facts.AvailableActions, "dispatch_target") {
			t.Fatal("scoped recovery lost Stop or exact per-member retry choices")
		}
	} else if !brief.Facts.StopAvailable || len(brief.Choices) != 2 {
		t.Fatal("recovery lost retry-all or Stop")
	}
	seenStop := false
	for _, choice := range brief.Choices {
		wire, err := json.Marshal(choice.ResponseValue)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := responsecontract.Validate(responseSchema, wire); err != nil {
			t.Fatalf("advertised %s violates captured response schema: %v", choice.ChoiceRef, err)
		}
		if scoped {
			var answer assignmentRecoveryResponseV1
			if err := json.Unmarshal(wire, &answer); err != nil {
				t.Fatal(err)
			}
			if choice.ChoiceRef == "stop" {
				seenStop = answer.Action == "stop"
				continue
			}
			if ref, ok := scopedRetries[choice.ChoiceRef]; !ok || answer.Action != "resolve_assignments" || len(answer.AssignmentActions) != 1 || answer.AssignmentActions[0].Action != "retry_same_target" || answer.AssignmentActions[0].AssignmentRef != ref {
				t.Fatalf("scoped choice %s did not bind one exact retry", choice.ChoiceRef)
			}
			delete(scopedRetries, choice.ChoiceRef)
		}
	}
	if scoped && (!seenStop || len(scopedRetries) != 0) {
		t.Fatal("scoped choices did not present Stop and every individual retry")
	}
	responseIdentity := "chorus-review.assignment-recovery-response.v1"
	if scoped {
		responseIdentity = scopedAssignmentRecoveryResponse
	}
	if _, err := responsecontract.Validate(responseSchema, fmt.Appendf(nil, `{"response_schema":%q,"action":"adjust_roles"}`, responseIdentity)); err == nil {
		t.Fatal("recovery admitted Review Control's action")
	}
	for _, member := range brief.Facts.Unresolved {
		if scoped && !reflect.DeepEqual(member.CompatibleTargetRefs, []string{member.CurrentTargetRef}) {
			t.Fatalf("scoped assignment %s advertised a different target", member.AssignmentID)
		}
		want := []string{"retry_same_target"}
		if len(member.SourceAttemptRefs) != 0 {
			want = append(want, "operator_supply_response")
		}
		for _, target := range member.CompatibleTargetRefs {
			if target != member.CurrentTargetRef {
				want = append(want, "dispatch_target")
				break
			}
		}
		if !reflect.DeepEqual(member.AvailableActions, want) {
			t.Fatalf("assignment %s menu=%v want=%v", member.AssignmentID, member.AvailableActions, want)
		}
	}
	return brief
}

func split072Display(t *testing.T, display []byte) (string, string) {
	t.Helper()
	text := string(display)
	for _, required := range []string{"Use only the section that matches the interaction type in the brief.", "stop and wait for substantive operator engagement", "Do not select a choice"} {
		if !strings.Contains(text, required) {
			t.Fatalf("captured display lacks interaction/authority guard %q", required)
		}
	}
	_, tail, ok := strings.Cut(text, "## Assignment recovery\n")
	if !ok {
		t.Fatal("captured display has no assignment-recovery branch")
	}
	recovery, control, ok := strings.Cut(tail, "## Review Control\n")
	if !ok {
		t.Fatal("captured display has no separate Review Control branch")
	}
	return recovery, control
}

func Test072ReviewRecoveryDisplayAndDispatchPreservePeer(t *testing.T) {
	root := t.TempDir()
	helper := buildFixture(t)
	selected, _ := fixtureSelection(t, root, helper, "review")
	bad := fixtureTargetV3(t, "bad-review", "bad-review-client", helper, []string{"CHORUS_FIXTURE_MALFORM_TASK=review"}, 15000)
	healthy := fixtureTargetV3(t, "healthy-review", "healthy-review-client", helper, nil, 15000)
	base := selected.Roles[0].Role
	selected.Roles = nil
	selected.CapturedTargets = []catalog.ResolvedTarget{bad, healthy}
	selected.Profile.ReviewChorus = catalog.ReviewChorus{MinSuccessfulRoles: 3, MaxParallelCalls: 1}
	for i := 0; i < 3; i++ {
		role := base
		role.RoleID = fmt.Sprintf("display-role-%d", i+1)
		targets := []catalog.ResolvedTarget{bad, healthy}
		if i == 2 {
			targets = []catalog.ResolvedTarget{healthy}
		}
		role.OrderedTargetAliases = nil
		for _, target := range targets {
			role.OrderedTargetAliases = append(role.OrderedTargetAliases, target.TargetRef)
		}
		selected.Roles = append(selected.Roles, catalog.PreparedRole{Role: role, Targets: targets})
		selected.Profile.ReviewChorus.Roles = append(selected.Profile.ReviewChorus.Roles, role)
		selected.Profile.ReviewChorus.RequiredRoles = append(selected.Profile.ReviewChorus.RequiredRoles, role.RoleID)
	}
	var hold string
	if runtime.GOOS == "darwin" {
		// Do not use serial fallback to construct native mixed recovery.
		// All three current actors enter before any returns its result.
		hold = t.TempDir()
		t.Setenv("CHORUS_FIXTURE_PARALLEL_DIR", hold)
		t.Setenv("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX", "review")
		t.Setenv("CHORUS_FIXTURE_COOPERATIVE_HOLD", "1")
		selected.Profile.ReviewChorus.MaxParallelCalls = 3
	}
	fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selected)
	ctx := context.Background()
	if hold != "" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(t.Context())
		released := make(chan error, 1)
		go func() {
			deadline := time.NewTimer(10 * time.Second)
			defer deadline.Stop()
			poll := time.NewTicker(10 * time.Millisecond)
			defer poll.Stop()
			for {
				wire, _ := os.ReadFile(filepath.Join(hold, "events"))
				if bytes.Count(wire, []byte("start review ")) == 3 {
					err := os.WriteFile(filepath.Join(hold, "release-all"), nil, 0600)
					if err != nil {
						cancel()
					}
					released <- err
					return
				}
				select {
				case <-ctx.Done():
					released <- ctx.Err()
					return
				case <-deadline.C:
					released <- fmt.Errorf("three native actors did not enter before release")
					cancel()
					return
				case <-poll.C:
				}
			}
		}()
		defer func() {
			cancel()
			if err := <-released; err != nil {
				t.Error(err)
			}
		}()
	}
	initial, err := (Service{}).Sing(ctx, fixture.Input)
	if err != nil || initial.Run == nil {
		t.Fatal("actual mixed Review", err)
	}
	path := *initial.Run
	before := readRunState(t, path)
	brief := assert072RecoveryDisplay(t, path)
	if len(brief.Facts.Unresolved) != 2 || before.ReviewControl.CompletedReviewRef != nil || before.ReviewControl.CurrentCandidateRef != nil {
		t.Fatal("unresolved Review invented a completed Review or lost failures")
	}
	var peer AssignmentState
	for _, row := range before.AssignmentExecution.Assignments {
		if row.Status == "selected" {
			peer = row
		}
	}
	if peer.SelectedValueRef == nil || len(peer.AttemptRefs) != 1 {
		t.Fatal("fixture lacks one admitted peer")
	}
	// The run owns its selected bytes. A later live-file edit is not a repair
	// of this pending capture and must not change its displayed instructions.
	original, err := mustReader(t, path).ReadBlob(brief.DisplayPrompt)
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range fixture.InputPaths {
		if filepath.Base(input) == "fixture-review-control.md" {
			if err := os.WriteFile(input, []byte("contradictory live replacement"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := (Service{}).Continue(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	retained := assert072RecoveryDisplay(t, path)
	captured, err := mustReader(t, path).ReadBlob(retained.DisplayPrompt)
	if err != nil || retained.DisplayPrompt != brief.DisplayPrompt || !bytes.Equal(captured, original) {
		t.Fatal("pending recovery reinterpreted a live display", err)
	}
	actions := []any{}
	for _, failure := range brief.Facts.Unresolved {
		actions = append(actions, map[string]any{"assignment_ref": failure.AssignmentRef, "action": "dispatch_target", "target_ref": peer.SelectedTargetRef})
	}
	wantAttempts := 5
	if hold != "" {
		if brief.Facts.FactsSchema != scopedAssignmentRecoveryFacts {
			t.Fatal("native Review did not capture its scoped authority")
		}
		snapshot := questionAnswerLog051(t, path)
		events := filepath.Join(hold, "events")
		started, err := os.ReadFile(events)
		if err != nil || bytes.Count(started, []byte("start review ")) != 3 {
			t.Fatal("native Review did not enter exactly three finite clients", err)
		}
		if _, err := submitReviewCue(t, path, before.PendingInteraction.InteractionRef, map[string]any{"response_schema": scopedAssignmentRecoveryResponse, "action": "resolve_assignments", "assignment_actions": actions}); err == nil || !bytes.Equal(snapshot, questionAnswerLog051(t, path)) {
			t.Fatal("native retarget was not rejected before any effect", err)
		}
		response := []byte(`{"findings":[{"finding_type":"defect","severity":"medium","title":"Repair","concern":"Repair concern.","rationale":"Repair rationale.","evidence":[{"source_ref":"plan","quote":"plan evidence"}],"suggested_action":"Repair action."}]}`)
		supplied := filepath.Join(root, "repair.json")
		if err := os.WriteFile(supplied, response, 0600); err != nil {
			t.Fatal(err)
		}
		actions = nil
		for _, failure := range brief.Facts.Unresolved {
			actions = append(actions, map[string]any{"assignment_ref": failure.AssignmentRef, "action": "operator_supply_response", "response_path": supplied, "response_sha256": fmt.Sprintf("%x", sha256.Sum256(response)), "preparation": "manual"})
		}
		if _, err := submitReviewCue(t, path, before.PendingInteraction.InteractionRef, map[string]any{"response_schema": scopedAssignmentRecoveryResponse, "action": "resolve_assignments", "assignment_actions": actions}); err != nil {
			t.Fatal("scoped non-launch Review supply", err)
		}
		if got, err := os.ReadFile(events); err != nil || !bytes.Equal(started, got) {
			t.Fatal("retarget refusal or operator supply entered another client", err)
		}
		wantAttempts = 3
	} else if _, err := submitReviewCue(t, path, before.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": actions}); err != nil {
		t.Fatal("advertised operator-selected dispatch", err)
	}
	after := readRunState(t, path)
	if after.ReviewControl.CompletedReviewRef == nil || after.Terminal == nil || after.PendingInteraction != nil {
		t.Fatal("selected dispatch did not reach factual Review completion")
	}
	found := false
	for _, row := range after.AssignmentExecution.Assignments {
		if row.AssignmentArtifactRef == peer.AssignmentArtifactRef {
			found = true
			if !reflect.DeepEqual(row, peer) {
				t.Fatal("selected dispatch changed or redispatched admitted peer")
			}
		}
	}
	log, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || log.FirstUnreadable != nil || len(log.State.Attempts) != wantAttempts || !found {
		t.Fatal("recovery changed the prior peer or lost its expected number of attempts", err)
	}
}

func Test072CustomRecoveryDisplayIsCapturedExactly(t *testing.T) {
	root := t.TempDir()
	selected, _ := fixtureSelection(t, root, buildFixture(t), "echo")
	custom := []byte("# Operator-selected custom display\nPreserve these exact bytes.\n")
	selected.Contracts.ResolutionDisplay = custom
	fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selected)
	initial, err := (Service{}).Sing(context.Background(), fixture.Input)
	if err != nil || initial.Run == nil {
		t.Fatal(err)
	}
	path := *initial.Run
	state := readRunState(t, path)
	brief, err := readJSON[genericBrief](mustReader(t, path), state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	captured, err := mustReader(t, path).ReadBlob(brief.DisplayPrompt)
	if err != nil || !bytes.Equal(captured, custom) {
		t.Fatal("custom display was replaced or augmented", err)
	}
	if _, err := (Service{}).Continue(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	if state.PendingInteraction.Brief != readRunState(t, path).PendingInteraction.Brief {
		t.Fatal("existing custom capture was rewritten")
	}
}
