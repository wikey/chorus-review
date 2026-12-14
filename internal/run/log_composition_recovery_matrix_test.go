package run

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Run only with an actual failed member and a currently advertised recovery
// interaction. The deliberately bad supply has an honest digest/path but no
// model-equivalent response. Prefer a configured but incompatible target;
// fixtures whose entire registry is compatible also reject an unconfigured
// dispatch target at the selection boundary.
func assertV8RecoveryCueMatrix(t *testing.T, installed, path, root, family string) {
	t.Helper()
	before := readRunState(t, path)
	if before.PendingInteraction == nil {
		t.Fatalf("%s lacks pending recovery", family)
	}
	id := before.PendingInteraction.InteractionRef
	reduced, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || reduced.FirstUnreadable != nil {
		t.Fatalf("%s unreadable recovery log: %v", family, e)
	}
	pending := reduced.State.Interactions[id]
	schema := fixtureRecoveryResponseSchema(t, pending)
	recovery := pending.Recovery
	if recovery == nil || len(recovery.Failures) == 0 {
		t.Fatalf("%s lacks logged recovery failures", family)
	}
	failure := recovery.Failures[0]
	if !slices.Contains(failure.Actions, "supply") {
		t.Fatalf("%s failed assignment does not advertise operator supply: %+v", family, failure.Actions)
	}
	response := func(actions ...map[string]any) map[string]any {
		all := make([]any, 0, len(recovery.Failures))
		for i, f := range recovery.Failures {
			if i < len(actions) && actions[i] != nil {
				all = append(all, actions[i])
			} else {
				all = append(all, map[string]any{"assignment_ref": f.Assignment, "action": "retry_same_target"})
			}
		}
		return map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": all}
	}
	content := []byte(`{"not_a_model_response":true}`)
	supplyPath := filepath.Join(root, family+"-invalid-supply.json")
	if e := os.WriteFile(supplyPath, content, 0600); e != nil {
		t.Fatal(e)
	}
	digest := sha256.Sum256(content)
	invalidSupply := response(map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": supplyPath, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual"})
	resolved, e := readJSON[ConfigurationResolutionV8](mustReader(t, path), before.Configuration.Resolution.Content)
	if e != nil {
		t.Fatal(e)
	}
	incompatible := ""
	for _, target := range resolved.CapturedTargetRegistry {
		if target.TargetRef != failure.Target && !slices.Contains(failure.CompatibleTargets, target.TargetRef) {
			incompatible = target.TargetRef
			break
		}
	}
	if incompatible == "" {
		incompatible = "target-outside-captured-registry"
	}
	wrongTarget := response(map[string]any{"assignment_ref": failure.Assignment, "action": "dispatch_target", "target_ref": incompatible})
	snapshot := managedBytes(t, path)
	auditDir := filepath.Join(root, "held")
	starts := len(heldStarts(t, auditDir))
	if starts == 0 {
		t.Fatalf("%s fixture did not enable all-family external call-start auditing", family)
	}
	// After the fixture's accepted retry/supply/Stop, this old interaction
	// must never be replayable even if another family question is pending.
	t.Cleanup(func() {
		after := readRunState(t, path)
		if after.PendingInteraction != nil && after.PendingInteraction.InteractionRef == id {
			t.Fatalf("%s recovery was not answered", family)
		}
		retained := managedBytes(t, path)
		acceptedStarts := len(heldStarts(t, auditDir))
		cue := writeStructuredCue(t, root, family+"-duplicate-recovery.yaml", id, response())
		if _, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e == nil || !equalBytes(retained, managedBytes(t, path)) || len(heldStarts(t, auditDir)) != acceptedStarts {
			t.Fatalf("%s duplicate Recovery Cue admitted or retained bytes: %v", family, e)
		}
		current := readRunState(t, path)
		if after.PendingInteraction == nil && current.PendingInteraction != nil || after.PendingInteraction != nil && (current.PendingInteraction == nil || *after.PendingInteraction != *current.PendingInteraction) {
			t.Fatalf("%s duplicate replaced successor pending question", family)
		}
	})
	for i, c := range []struct {
		name, id string
		body     map[string]any
	}{
		{"invalid-supply", id, invalidSupply}, {"unadvertised", id, map[string]any{"response_schema": schema, "action": "delete_run"}},
		{"stale", "interaction-000000", response()}, {"incompatible-dispatch-target", id, wrongTarget},
	} {
		cue := writeStructuredCue(t, root, fmt.Sprintf("%s-recovery-%d.yaml", family, i), c.id, c.body)
		if _, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e == nil || !equalBytes(snapshot, managedBytes(t, path)) || len(heldStarts(t, auditDir)) != starts {
			t.Fatalf("%s %s admitted or retained bytes: %v", family, c.name, e)
		}
		current := readRunState(t, path)
		if current.PendingInteraction == nil || current.PendingInteraction.InteractionRef != id || current.PendingInteraction.Brief != before.PendingInteraction.Brief {
			t.Fatalf("%s %s replaced recovery question", family, c.name)
		}
	}
}
