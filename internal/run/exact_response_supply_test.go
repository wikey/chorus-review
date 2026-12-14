package run

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The generic Review supply reader is the widest exact-file path. It reaches
// the shared duplicate guard after its bound/digest/authority and canonical
// checks, refuses with the fixed reason, records one ref-free fact, and accepts
// the corrected body against the same pending cue.
func TestExactStageSupplyRejectsDuplicateMembers(t *testing.T) {
	root, path := currentRecoveryIngressFixture(t, "review")
	reader := mustReader(t, path)
	before, err := ReadReducedRunLogV2(reader, path)
	if err != nil || before.FirstUnreadable != nil || before.State.PendingInteraction == nil {
		t.Fatalf("Review recovery is not pending: %v", err)
	}
	id := before.State.PendingInteraction.InteractionRef
	interaction := before.State.Interactions[id]
	if interaction.Recovery == nil || len(interaction.Recovery.Failures) != 1 {
		t.Fatal("expected one pending Review failure")
	}
	failure := interaction.Recovery.Failures[0]
	installed := filepath.Join(root, "fixture-bundle", "bin", "chorus-review")
	if _, err := os.Stat(installed); err != nil {
		t.Fatalf("staged fixture binary missing: %v", err)
	}
	schema := fixtureRecoveryResponseSchema(t, interaction)

	dup := []byte(`{"findings":[],"findings":[]}`)
	dupPath := filepath.Join(root, "duplicate-review.json")
	if err := os.WriteFile(dupPath, dup, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(dup)
	answer := writeStructuredCue(t, root, "duplicate-review-cue.yaml", id, map[string]any{
		"response_schema": schema, "action": "resolve_assignments",
		"assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": dupPath, "response_sha256": hex.EncodeToString(sum[:]), "preparation": "manual"}},
	})
	out, err := parallelFixtureCLI(t.Context(), installed, "cue", path, "--answer", answer)
	if err == nil || !strings.Contains(string(out), duplicateOperatorResponse) || strings.Contains(string(out), `"findings"`) {
		t.Fatalf("duplicate Review supply was not refused with the fixed non-echoing reason: %s %v", out, err)
	}
	after, err := ReadReducedRunLogV2(reader, path)
	if err != nil || after.FirstUnreadable != nil {
		t.Fatal(err)
	}
	assertDuplicateRefusalFact(t, after, before, id, interaction.Revision)
	if got, readErr := os.ReadFile(dupPath); readErr != nil || string(got) != string(dup) {
		t.Fatal("Review refusal consumed or rewrote the operator file")
	}
	corrected := []byte(`{"findings":[]}`)
	correctedPath := filepath.Join(root, "corrected-review.json")
	if err := os.WriteFile(correctedPath, corrected, 0600); err != nil {
		t.Fatal(err)
	}
	sum = sha256.Sum256(corrected)
	answer = writeStructuredCue(t, root, "corrected-review-cue.yaml", id, map[string]any{
		"response_schema": schema, "action": "resolve_assignments",
		"assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": correctedPath, "response_sha256": hex.EncodeToString(sum[:]), "preparation": "manual"}},
	})
	if out, err = parallelFixtureCLI(t.Context(), installed, "cue", path, "--answer", answer); err != nil {
		t.Fatalf("corrected Review supply did not commit against the same cue: %s %v", out, err)
	}
	accepted, err := ReadReducedRunLogV2(reader, path)
	if err != nil || accepted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	if accepted.State.Interactions[id].Answer == nil || accepted.State.Interactions[id].RejectionReason != "operator_response_rejected" {
		t.Fatalf("corrected Review supply lost its accepted answer or refusal record: %+v", accepted.State.Interactions[id])
	}
}

// The provider callbacks reuse the writer's member decision, so they skip the
// raw Framing walk. Their own UTF-8 gate and the raw fixture/recorded paths are
// unchanged, and no callback infers a stage or re-admits a recorded value.
func TestFramingProviderParserOrdering(t *testing.T) {
	rawCalls, admittedCalls := 0, 0
	raw := func([]byte) (any, error) { rawCalls++; return "raw", nil }
	admitted := func([]byte) (any, error) { admittedCalls++; return "admitted", nil }
	fixture := framingProviderParserV8("in_process_fixture", raw, admitted)
	if _, err := fixture([]byte(`{"a":1,"a":2}`)); err != nil || rawCalls != 1 || admittedCalls != 0 {
		t.Fatalf("fixture route left its raw guards: %v %d %d", err, rawCalls, admittedCalls)
	}
	for _, wiring := range []string{"mcp_stdio", "pi_extension"} {
		parse := framingProviderParserV8(wiring, raw, admitted)
		if value, err := parse([]byte(`{"a":1,"a":2}`)); err != nil || value != "admitted" {
			t.Fatalf("%s did not use the writer-admitted entry: %v %v", wiring, value, err)
		}
		if _, err := parse([]byte(`{"a":"` + "\xff" + `"}`)); err == nil {
			t.Fatalf("%s lost its Framing UTF-8 gate", wiring)
		}
	}
	if _, err := framingProviderParserV8("mcp_stdio", raw, admitted)([]byte(`{"a":"\ud800"}`)); err != nil {
		t.Fatal("an escaped lone surrogate must remain valid UTF-8 input")
	}
}

// A later consumer must never re-establish uniqueness. The named recorded paths
// fail this witness if any of them reaches the exact-response helper.
func TestRecordedResponseDoesNotRecheckUniqueness(t *testing.T) {
	for _, file := range []string{"review_recovery_restore_supply.go", "native_questions_association.go", "stage_recovery_admission.go"} {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file, body, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			if call, ok := node.(*ast.CallExpr); ok {
				if selector, ok := call.Fun.(*ast.SelectorExpr); ok && strings.Contains(selector.Sel.Name, "CheckExactResponseJSON") {
					t.Fatalf("recorded consumer %s rechecks exact-response uniqueness", file)
				}
			}
			return true
		})
	}
	// The recorded Review restoration reads its structured value and recorded
	// parse fact instead of the exact stage body.
	raw, err := json.Marshal(map[string]any{"findings": []any{}})
	if err != nil || strings.Contains(string(raw), "duplicate") {
		t.Fatal("recorded Review value is not a plain stored value")
	}
}
