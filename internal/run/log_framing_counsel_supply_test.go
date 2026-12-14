package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
)

func TestCompositionCounselOperatorSupplyUsesExactFailedCall(t *testing.T) {
	exerciseCurrentCounselOperatorSupply(t, false)
}

func exerciseCurrentCounselOperatorSupply(t *testing.T, capturedOnly bool) {
	if capturedOnly && os.Getenv("CHORUS_SC006_TRACE_ROOT") == "" {
		t.Setenv("CHORUS_SC006_TRACE_ROOT", t.TempDir())
	}
	launches := filepath.Join(t.TempDir(), "fakeclient-launches")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", launches)
	// One-invocation seed: the answers cue dispatches Counsel itself, so the
	// failed member is planted before the seed (first Counsel member 8).
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-counsel-000008")
	noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
	after := func(t *testing.T, root, installed, path string, prior State, _ semanticQuestionBriefV1) {
		var out []byte
		failed := readRunState(t, path)
		if failed.PendingInteraction == nil {
			t.Fatal("no counsel supply recovery")
		}
		admitted, e := ReadReducedRunLogV2(mustReader(t, path), path)
		if e != nil || admitted.FirstUnreadable != nil {
			t.Fatal(e)
		}
		pending := admitted.State.Interactions[failed.PendingInteraction.InteractionRef]
		schema := fixtureRecoveryResponseSchema(t, pending)
		recovery := pending.Recovery
		if recovery == nil || len(recovery.Failures) != 1 {
			t.Fatal("missing exact counselor failure")
		}
		var supply []byte
		for _, row := range failed.AssignmentExecution.Assignments {
			owner, e := readJSON[AssignmentV1](mustReader(t, path), row.AssignmentArtifactRef)
			if e != nil {
				t.Fatal(e)
			}
			if owner.StepRef == "framing_counsel" && row.Status == "selected" && row.SelectedValueRef != nil {
				if len(row.AttemptRefs) == 0 {
					t.Fatal("selected peer lacks provider attempt")
				}
				attempt, err := readJSON[inferenceAttemptWire](mustReader(t, path), row.AttemptRefs[len(row.AttemptRefs)-1])
				if err != nil || attempt.AdmissionFactRef == nil {
					t.Fatalf("selected peer admission: %v", err)
				}
				admission, err := readJSON[ModelCallAdmissionV1](mustReader(t, path), *attempt.AdmissionFactRef)
				if err != nil || admission.DesignatedContentRef == nil {
					t.Fatalf("selected peer original response: %v", err)
				}
				supply, e = mustReader(t, path).ReadBlob(*admission.DesignatedContentRef)
				if e != nil {
					t.Fatal(e)
				}
				break
			}
		}
		if len(supply) == 0 {
			t.Fatal("counsel has no independently admitted peer to supply")
		}
		if capturedOnly {
			deleteCapturedCounselInputs(t, root, path)
		}
		file := filepath.Join(root, "operator-counsel.json")
		if e = os.WriteFile(file, supply, 0600); e != nil {
			t.Fatal(e)
		}
		digest := sha256.Sum256(supply)
		t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
		retained := managedBytes(t, path)
		beforeCalls, err := os.ReadFile(launches)
		if err != nil || len(beforeCalls) == 0 {
			t.Fatalf("missing external launch evidence: %v", err)
		}
		bad := writeStructuredCue(t, root, "bad-supply-counsel.yaml", failed.PendingInteraction.InteractionRef, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "operator_supply_response", "response_path": file, "response_sha256": hex.EncodeToString(make([]byte, 32)), "preparation": "manual"}}})
		if out, e = parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", bad); e == nil || !equalBytes(retained, managedBytes(t, path)) {
			t.Fatalf("invalid counsel supply changed managed bytes or was accepted: %s %v", out, e)
		}
		var over map[string]any
		if err = json.Unmarshal(supply, &over); err != nil {
			t.Fatal(err)
		}
		items := over["items"].([]any)
		if len(items) <= 2 {
			t.Fatal("controlled finding partition cannot witness high limit 2")
		}
		for _, entry := range items {
			item := entry.(map[string]any)
			item["priority"] = map[string]any{"value": "high", "rationale": "Controlled high-priority supply exercises the captured per-response limit."}
		}
		overBytes, err := json.Marshal(over)
		if err != nil {
			t.Fatal(err)
		}
		overPath := filepath.Join(root, "operator-counsel-over-high.json")
		if err = os.WriteFile(overPath, overBytes, 0600); err != nil {
			t.Fatal(err)
		}
		overDigest := sha256.Sum256(overBytes)
		overCue := writeStructuredCue(t, root, "over-high-counsel.yaml", failed.PendingInteraction.InteractionRef, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "operator_supply_response", "response_path": overPath, "response_sha256": hex.EncodeToString(overDigest[:]), "preparation": "manual"}}})
		out, e = parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", overCue)
		if e == nil || !equalBytes(retained, managedBytes(t, path)) {
			t.Fatalf("over-cap supply accepted or changed managed state: %s %v", out, e)
		}
		afterCalls, err := os.ReadFile(launches)
		if err != nil || !bytes.Equal(beforeCalls, afterCalls) {
			t.Fatal("rejected supply dispatched provider", err)
		}
		wantResult, err := json.Marshal(FailedCommandResult("cue", "operator_response_rejected"))
		if err != nil || !bytes.HasPrefix(out, append(wantResult, '\n')) {
			t.Fatalf("rejection command JSON changed: %s %v", out, err)
		}
		wantDiagnostic := fmt.Sprintf("Counsel priority %q exceeds captured per-role limit 2 (received %d)", "high", len(items))
		if !bytes.Contains(out, []byte(wantDiagnostic)) {
			t.Fatalf("operator cannot see exceeded priority-value limit: %s", out)
		}
		if capturedOnly {
			assertCurrentCounselSemanticRefusal(t, root, installed, path, launches, failed, supply)
			assertCurrentCounselSupplyPreview(t, path, failed, file, hex.EncodeToString(digest[:]), false)
		}
		cue := writeStructuredCue(t, root, "supply-counsel.yaml", failed.PendingInteraction.InteractionRef, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "operator_supply_response", "response_path": file, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual"}}})
		out, e = parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue)
		if e != nil {
			t.Fatalf("exact counselor supply refused: %s %v", out, e)
		}
		afterCalls, err = os.ReadFile(launches)
		if err != nil || !bytes.Equal(beforeCalls, afterCalls) {
			t.Fatal("operator supply invented provider call", err)
		}
		selected := readRunState(t, path)
		operatorCount := 0
		for _, row := range selected.AssignmentExecution.Assignments {
			if row.OperatorResponseRef == nil {
				continue
			}
			operatorCount++
			value, err := readJSON[OperatorStageResponseV1](mustReader(t, path), *row.OperatorResponseRef)
			if err != nil || value.StageSummary.State != "selected" || value.StageSummary.ItemCount != len(items) {
				t.Errorf("supplied Counsel summary lost actual Problem count: %+v %v", value.StageSummary, err)
			}
			if capturedOnly {
				assertCurrentCounselOperatorEvidence(t, path, failed, selected, row, value, supply)
			}
		}
		if operatorCount != 1 {
			t.Fatalf("operator successors=%d, want1", operatorCount)
		}
		for _, peer := range failed.AssignmentExecution.Assignments {
			if peer.Status != "selected" {
				continue
			}
			owner, err := readJSON[AssignmentV1](mustReader(t, path), peer.AssignmentArtifactRef)
			if err != nil {
				t.Fatal(err)
			}
			if owner.StepRef != "framing_counsel" {
				continue
			}
			found := false
			for _, row := range selected.AssignmentExecution.Assignments {
				if row.AssignmentRef == peer.AssignmentRef {
					found = row.Status == "selected" && row.SelectedValueRef != nil && peer.SelectedValueRef != nil && *row.SelectedValueRef == *peer.SelectedValueRef
				}
			}
			if !found {
				t.Fatal("supply changed an independently selected peer")
			}
		}
		if stepByRef(&selected, "framing_portfolio") == nil || selected.PendingInteraction == nil {
			t.Fatal("counsel supply lost successful peers or failed F2a")
		}
	}
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "", noop, after)
}

func Test051CounselProviderPriorityDiagnostic(t *testing.T) {
	t.Setenv("CHORUS_TEST_COUNSEL_LOW_LIMIT", "0")
	launches := filepath.Join(t.TempDir(), "fakeclient-launches")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", launches)
	noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
	after := func(t *testing.T, root, installed, path string, prior State, _ semanticQuestionBriefV1) {
		out, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
		if err != nil {
			t.Fatalf("provider overage did not reach recovery: %s %v", out, err)
		}
		failed := readRunState(t, path)
		if failed.PendingInteraction == nil || stepByRef(&failed, "framing_counsel").Status != "awaiting_input" {
			t.Fatal("provider overage lost current recovery")
		}
		logged, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || logged.FirstUnreadable != nil {
			t.Fatal("unreadable provider evidence", err)
		}
		recovery := logged.State.Interactions[failed.PendingInteraction.InteractionRef].Recovery
		if recovery == nil || len(recovery.Failures) != 3 {
			t.Fatal("three independently over-cap responses not retained")
		}
		for _, failure := range recovery.Failures {
			row := failed.AssignmentExecution.Assignments[failure.AssignmentIndex]
			if len(row.AttemptRefs) != 1 {
				t.Fatalf("unexpected provider attempts: %+v", row)
			}
			attempt, err := readJSON[inferenceAttemptWire](mustReader(t, path), row.AttemptRefs[0])
			if err != nil || attempt.AdmissionFactRef == nil {
				t.Fatal("missing actual admission", err)
			}
			admission, err := readJSON[ModelCallAdmissionV1](mustReader(t, path), *attempt.AdmissionFactRef)
			if err != nil || admission.ContextRef != catalog.ContextProblemCounsel || admission.GenerationStatus != "accepted" || admission.CanonicalStatus != "accepted" || admission.SemanticStatus != "rejected" || admission.Outcome != "semantic_invalid" || admission.StructuredValueRef == nil {
				t.Fatalf("wrong first rejection boundary: %+v %v", admission, err)
			}
			wire, err := mustReader(t, path).ReadBlob(attempt.RequestRef)
			if err != nil {
				t.Fatal(err)
			}
			call, err := request.DecodeCapturedExecutorRequestV8(wire)
			if err != nil {
				t.Fatal(err)
			}
			var task request.CounselTaskInput
			if err = json.Unmarshal(call.RequestSuffixParts[1].Content, &task); err != nil {
				t.Fatal(err)
			}
			if len(task.PriorityLimits) != 3 || task.PriorityLimits["high"] != 2 || task.PriorityLimits["medium"] != 4 || task.PriorityLimits["low"] != 0 {
				t.Fatalf("actual provider request lost captured limits: %+v", task.PriorityLimits)
			}
			value, err := readJSON[deliberate.ProblemCounselV2](mustReader(t, path), *admission.StructuredValueRef)
			if err != nil || len(value.Items) == 0 {
				t.Fatal("canonical rejected candidate unavailable", err)
			}
			parse, err := readJSON[map[string]any](mustReader(t, path), attempt.ParseFactRef)
			if err != nil {
				t.Fatal(err)
			}
			wanted := fmt.Sprintf("Counsel priority %q exceeds captured per-role limit 0 (received %d)", "low", len(value.Items))
			if parse["error"] != wanted || parse["parsed"] != true || parse["outcome"] != "semantic_invalid" {
				t.Errorf("captured first-boundary diagnostic missing: %+v, want %s", parse, wanted)
			}
		}
		retained := managedBytes(t, path)
		before, err := os.ReadFile(launches)
		if err != nil {
			t.Fatal(err)
		}
		out, err = parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
		if err != nil || !equalBytes(retained, managedBytes(t, path)) {
			t.Fatalf("pending overage replay changed committed state: %s %v", out, err)
		}
		afterCalls, err := os.ReadFile(launches)
		if err != nil || !bytes.Equal(before, afterCalls) {
			t.Fatal("pending overage replayed a provider", err)
		}
	}
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "", noop, after)
}
