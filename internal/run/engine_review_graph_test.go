package run

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

func TestReviewGraphPublicRepeatedAdjustmentAndAcceptedTerminalTail(t *testing.T) {
	// The approve_review cells retired with the approval-era publication basis: a
	// satisfied Review completes factually during sing, so operator approval no
	// longer roots a review-record tail. The retained decision surface (the
	// legacy-identity walk over the cut completion log) still owns repeated
	// public adjustment, the stop tail, and the accepted-prefix replay witness.
	// The public Cue admission handler accepts each answer; the retained
	// surface itself continues under the legacy identity because the public
	// Continue walks the captured completion identity, which re-completes a
	// satisfied review factually. Slice 3 owns making this surface reachable for
	// genuinely unresolved failures.
	for _, cut := range []bool{false, true} {
		t.Run(fmt.Sprintf("stop/accepted-cut=%t", cut), func(t *testing.T) {
			root := t.TempDir()
			path, _, _, _, fixture := presentRetainedReviewControl(t)
			reader := mustReader(t, path)
			for i := 0; i < 2; i++ {
				state := readRunState(t, path)
				brief, err := readJSON[reviewControlBriefWire](mustReader(t, path), state.PendingInteraction.Brief)
				if err != nil {
					t.Fatal(err)
				}
				fact := brief.Facts.RoleFacts[0]
				answer := writeStructuredCue(t, root, fmt.Sprintf("adjust-%d.yaml", i), state.PendingInteraction.InteractionRef, map[string]any{"response_schema": ReviewControlResponseV2, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": fact.RoleID, "action": "dispatch_target", "target_ref": fact.CompatibleTargetRefs[0]}}})
				body, err := os.ReadFile(answer)
				if err != nil {
					t.Fatal(err)
				}
				accepted, err := (Service{}).cueAnswer(context.Background(), path, body)
				if err != nil || !accepted.continueAfterCue {
					t.Fatalf("actual public adjustment %d: %+v %v", i, accepted, err)
				}
				walkRetainedReviewSurface(t, path)
				if readRunState(t, path).PendingInteraction == nil {
					t.Fatalf("retained surface lost its successor presentation after adjustment %d", i)
				}
			}
			before := readRunState(t, path)
			admitted, err := ReadReducedRunLogV2(reader, path)
			if err != nil || admitted.FirstUnreadable != nil {
				t.Fatal(err)
			}
			response := map[string]any{"response_schema": ReviewControlResponseV2, "action": "stop"}
			answer := writeStructuredCue(t, root, "terminal.yaml", before.PendingInteraction.InteractionRef, response)
			body, err := os.ReadFile(answer)
			if err != nil {
				t.Fatal(err)
			}
			if cut {
				// This is the actual public Cue admission handler's returned one-ref
				// prefix, deliberately cut before its ordinary continuation walk.
				accepted, err := (Service{}).cueAnswer(context.Background(), path, body)
				if err != nil || !accepted.continueAfterCue {
					t.Fatalf("actual admitted-only terminal cut: %+v %v", accepted, err)
				}
				resolution, err := readJSON[ConfigurationResolutionV8](reader, before.Configuration.Resolution.Content)
				if err != nil {
					t.Fatal(err)
				}
				_, schema, _, err := interactionContractRefs(reader, before, *reviewStep(&before))
				if err != nil {
					t.Fatal(err)
				}
				for _, ref := range []store.ContentRef{before.PendingInteraction.Brief, schema, resolution.ReviewConstructionBinding.PersonaPromptRef} {
					p, err := reader.BlobPath(ref)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
						t.Fatal(err)
					}
				}
				for _, name := range fixture.InputPaths {
					if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
						t.Fatal(err)
					}
				}
				header, err := decodeStrict[cueHeader](body)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := prepareReviewControlAnswerV8(reader, before, admitted.State, header, body); err == nil {
					t.Fatal("matched fresh Review admission succeeded with selected original sources removed")
				}
				walkRetainedReviewSurface(t, path)
			} else {
				accepted, err := (Service{}).cueAnswer(context.Background(), path, body)
				if err != nil || !accepted.continueAfterCue {
					t.Fatalf("actual public stop admission: %+v %v", accepted, err)
				}
				walkRetainedReviewSurface(t, path)
			}
			state := readRunState(t, path)
			if len(roleAttempts(t, path)) != 3 || state.PendingInteraction != nil {
				t.Fatal("public Review graph duplicated owner/start or retained pending work")
			}
			for _, step := range state.Steps {
				if step.StageRef != "review" {
					t.Fatalf("public Review graph fabricated a non-review step %s", step.StageRef)
				}
			}
			if state.Run.Status != "failed" || state.Terminal != nil {
				t.Fatal("Review Stop changed failed/no-terminal-result contract")
			}
			snapshot := waveManagedSnapshot(t, path)
			walkRetainedReviewSurface(t, path)
			if !reflect.DeepEqual(snapshot, waveManagedSnapshot(t, path)) {
				t.Fatal("completed public Review repeated effects")
			}
		})
	}
}

func TestFreshSingRefusesPrivatePredecessorFixtureBeforeStorage(t *testing.T) {
	root := filepath.Join(t.TempDir(), "uncreated-storage")
	called := false
	service := Service{NewID: func() (string, error) { called = true; return "private-path-entered", nil }}
	_, err := service.Sing(context.Background(), SingInput{testPrepared: &catalog.Prepared{}, testStorageRoot: root})
	if err == nil || !strings.Contains(err.Error(), "predecessor private execution fixture") || called {
		t.Fatal("private predecessor pipeline entered", err, called)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("private fixture refusal touched storage", err)
	}
}
