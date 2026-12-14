package run

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestUncoveredRequiredReviewRoleDefersFallbackToOneRecoveryInteraction(t *testing.T) {
	root := t.TempDir()
	selection := contrastoSelection(t, root, buildFixture(t), map[string]string{"systems_architect": "malformed-fallback"}, "")
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil || result.Run == nil || result.PendingInteraction == nil {
		t.Fatalf("required Review role failure: %+v %v", result, err)
	}
	reader, _, err := store.OpenReader(*result.Run)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := ReadReducedRunLogV2(reader, *result.Run)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatalf("admission: %v %+v", err, admitted.FirstUnreadable)
	}
	state := stateFromReducedRunLogV2(admitted.State)
	if state.ReviewControl.CurrentCandidateRef != nil || state.ReviewControl.RosterFrozen {
		t.Fatal("uncovered required role advanced Review control")
	}
	interaction := admitted.State.Interactions[state.PendingInteraction.InteractionRef]
	if interaction.Recovery == nil || len(interaction.Recovery.Failures) != 1 || interaction.Recovery.Failures[0].Step != "review" {
		t.Fatalf("required role did not reach shared recovery: %+v", interaction)
	}
	for _, step := range state.Steps {
		for _, group := range [][]ArtifactRef{step.Inputs, step.Attempts, step.Outputs, step.Diagnostics} {
			for _, artifact := range group {
				if strings.HasPrefix(artifact.ArtifactType, "chorus-review.assignment-recovery") {
					t.Fatalf("stage %s retained a separate recovery artifact: %s", step.StageRef, artifact.ArtifactType)
				}
			}
		}
	}
	calls := 0
	for _, entry := range admitted.Entries {
		if entry.Kind != "attempt_started" || entry.StepRef == nil || *entry.StepRef != "review" {
			continue
		}
		calls++
	}
	if calls != 6 {
		t.Fatalf("expected six Review roles and no automatic fallback attempt; got %d", calls)
	}
}
