package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

// A genuine configuration must satisfy the downstream compatibility check at
// creation. Simulate an unusable captured registry only at the pure preparation
// boundary: a replacement response must not silently select the healthy peer.
func TestReviewSupplyPreparationRefusesUnusableCapturedRoute(t *testing.T) {
	root := t.TempDir()
	selection := contrastoSelection(t, root, buildFixture(t), map[string]string{"documentation_writer": "malformed-fallback"}, "")
	selection.Profile.ReviewChorus.MinSuccessfulRoles = len(selection.Roles)
	declareCurrent := func(target *catalog.ResolvedTarget) {
		for _, projection := range []string{"raw-finding-ballot-response-v2-shared", "semantic-framing-questions-v1-shared", "problem-counsel-v2-shared"} {
			if !containsString(target.SupportedProjectionRefs, projection) {
				target.SupportedProjectionRefs = append(target.SupportedProjectionRefs, projection)
			}
		}
	}
	for i := range selection.Roles {
		for j := range selection.Roles[i].Targets {
			declareCurrent(&selection.Roles[i].Targets[j])
		}
	}
	for i := range selection.CapturedTargets {
		declareCurrent(&selection.CapturedTargets[i])
	}
	input := newCurrentBallotFixture(t, filepath.Join(root, "storage"), selection, len(selection.Roles), 3).Input
	initial, err := (Service{}).Sing(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	reader, _, err := store.OpenReader(*initial.Run)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := ReadReducedRunLogV2(reader, *initial.Run)
	if err != nil {
		t.Fatal(err)
	}
	id := admitted.State.PendingInteraction.InteractionRef
	recovery := admitted.State.Interactions[id].Recovery
	if recovery == nil || len(recovery.Failures) != 1 {
		t.Fatalf("Review failure absent: %+v", recovery)
	}
	before, err := os.ReadFile(filepath.Join(*initial.Run, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	exact := []byte(`{"findings":[{"finding_type":"defect","severity":"medium","title":"Repair","concern":"Concern.","rationale":"Rationale.","evidence":[{"source_ref":"plan","quote":"plan"}],"suggested_action":"Action."}]}`)
	path := filepath.Join(root, "repair.json")
	if err = os.WriteFile(path, exact, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(exact)
	failure := recovery.Failures[0]
	action := assignmentRecoveryActionV1{AssignmentRef: failure.Assignment, Action: "operator_supply_response", ResponsePath: path, ResponseSHA256: hex.EncodeToString(digest[:]), Preparation: "manual"}
	state := readRunState(t, *initial.Run)
	failures, err := (reviewCallsRecordedBindingV8{}).waveRecoveryFailures(reader, state)
	if err != nil || len(failures) != 1 || failures[0].AssignmentContent != failure.Assignment {
		t.Fatal("actual current failed supply member", err)
	}
	prepared, err := readCapturedReviewExecutionV8(reader, state)
	if err != nil {
		t.Fatal(err)
	}
	prepared.CapturedTargets = append([]catalog.ResolvedTarget(nil), prepared.CapturedTargets...)
	for i := range prepared.CapturedTargets {
		if prepared.CapturedTargets[i].TargetRef == failure.Target {
			prepared.CapturedTargets[i].SupportedProjectionRefs = []string{catalog.SuccessorReviewProjectionRef}
		}
	}
	if _, err = prepareStageSupplyV8(reader, state, prepared, failures[0], action); err == nil || !strings.Contains(err.Error(), "captured route cannot serve") {
		t.Fatalf("unusable captured route was replaced by a compatible peer: %v", err)
	}
	after, readErr := os.ReadFile(filepath.Join(*initial.Run, store.RunLogV2Name))
	if readErr != nil || !bytes.Equal(before, after) {
		t.Fatalf("refused preparation changed accepted log: %v", readErr)
	}
	blobRef := store.ContentRef{BlobRef: "sha256:" + hex.EncodeToString(digest[:]), ByteLength: int64(len(exact))}
	if _, readErr = reader.ReadBlob(blobRef); readErr == nil {
		t.Fatal("refused Review content was retained")
	}
}
