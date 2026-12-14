package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestCompositionCounselSupplyAcceptedRowPrefixRestoresSelectedSuccessor(t *testing.T) {
	// One-invocation boundary semantics: the answers Cue dispatches Counsel in
	// the same invocation, so the failed member is planted before the seed.
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-counsel-000008")
	noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
	after := func(t *testing.T, root, installed, path string, prior State, _ semanticQuestionBriefV1) {
		pending := readRunState(t, path)
		if pending.PendingInteraction == nil {
			t.Fatal("no recovery")
		}
		admitted, e := ReadReducedRunLogV2(mustReader(t, path), path)
		if e != nil || admitted.FirstUnreadable != nil {
			t.Fatal(e)
		}
		interaction := admitted.State.Interactions[pending.PendingInteraction.InteractionRef]
		failure := interaction.Recovery
		if failure == nil || len(failure.Failures) != 1 {
			t.Fatal("one failed role expected")
		}
		var supply []byte
		for _, row := range pending.AssignmentExecution.Assignments {
			owner, err := readJSON[AssignmentV1](mustReader(t, path), row.AssignmentArtifactRef)
			if err != nil {
				t.Fatal(err)
			}
			if owner.StepRef == "framing_counsel" && row.Status == "selected" && row.SelectedValueRef != nil {
				if len(row.AttemptRefs) == 0 {
					t.Fatal("selected peer lacks original provider attempt")
				}
				attempt, err := readJSON[inferenceAttemptWire](mustReader(t, path), row.AttemptRefs[len(row.AttemptRefs)-1])
				if err != nil || attempt.AdmissionFactRef == nil {
					t.Fatal("selected peer lacks admission", err)
				}
				admission, err := readJSON[ModelCallAdmissionV1](mustReader(t, path), *attempt.AdmissionFactRef)
				if err != nil || admission.DesignatedContentRef == nil {
					t.Fatal("selected peer lacks original wire response", err)
				}
				supply, err = mustReader(t, path).ReadBlob(*admission.DesignatedContentRef)
				if err != nil {
					t.Fatal(err)
				}
				break
			}
		}
		if len(supply) == 0 {
			t.Fatal("no admitted counselor value")
		}
		file := filepath.Join(root, "exact-counsel-supply.json")
		if e = os.WriteFile(file, supply, 0600); e != nil {
			t.Fatal(e)
		}
		digest := sha256.Sum256(supply)
		t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
		cue := writeStructuredCue(t, root, "supply-cut-counsel.yaml", pending.PendingInteraction.InteractionRef, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, interaction), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Failures[0].Assignment, "action": "operator_supply_response", "response_path": file, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual"}}})
		out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue)
		if e != nil {
			t.Fatalf("baseline supply: %s %v", out, e)
		}
		complete, e := ReadReducedRunLogV2(mustReader(t, path), path)
		if e != nil || complete.FirstUnreadable != nil {
			t.Fatal(e)
		}
		answered, cut := false, 0
		for i, item := range complete.Entries {
			if item.Kind == "interaction_answered" && item.StepRef != nil && *item.StepRef == "framing_counsel" {
				answered = true
			}
			if answered && item.Kind == "assignment_recorded" {
				cut = i + 1
				break
			}
		}
		if cut == 0 {
			t.Fatal("no accepted supply row prefix")
		}
		locator := filepath.Join(path, store.RunLogV2Name)
		raw, e := os.ReadFile(locator)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(locator, bytes.Join(bytes.SplitAfter(raw, []byte{'\n'})[:cut], nil), 0600); e != nil {
			t.Fatal(e)
		}
		out, e = parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
		if e != nil {
			t.Fatalf("accepted supply row prefix stranded selected counselor: %s %v", out, e)
		}
		restored := readRunState(t, path)
		if restored.PendingInteraction == nil || stepByRef(&restored, "framing_portfolio") == nil {
			t.Fatal("recovered supply prefix did not reach F2a")
		}
	}
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "", noop, after)
}
