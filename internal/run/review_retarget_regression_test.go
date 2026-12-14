package run

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

// The alternate is captured for QA, not listed as an automatic documentation
// target. The operator selects it for the documentation role through public Cue.
func TestReviewRetargetOutsideAutomaticListRetainsPeers(t *testing.T) {
	if path := os.Getenv("CHORUS_R2_BASELINE_CUE_RUN"); path != "" {
		before := waveManagedSnapshot(t, path)
		_, err := (Service{}).Cue(context.Background(), CueInput{RunPath: path, AnswerPath: os.Getenv("CHORUS_R2_BASELINE_CUE_ANSWER")})
		if err == nil || !strings.Contains(err.Error(), "wave recovery target is outside its captured member menu") || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
			t.Fatal("baseline did not reject the exact alternate atomically", err)
		}
		os.Exit(0)
	}
	f := newReviewRetargetFixture(t)
	root, path, reader, before := f.root, f.path, f.reader, f.state
	failure, alternate, peers, prefix := f.failure, f.alternate, f.peers, f.prefix
	if capture := os.Getenv("CHORUS_R2_BASELINE_CAPTURE"); capture != "" {
		wire, err := json.Marshal(map[string]string{"root": root, "run": path, "alternate": alternate})
		if err != nil || os.WriteFile(capture, wire, 0600) != nil {
			t.Fatal("cannot retain baseline capture", err)
		}
		// This private producer process must retain its original bundle and
		// inputs for the upgraded controller. Its parent owns the temp tree.
		os.Exit(0)
	}
	response := func(target string) map[string]any {
		return map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "dispatch_target", "target_ref": target}}}
	}
	invalid := writeStructuredCue(t, root, "r2-foreign.json", before.PendingInteraction.InteractionRef, response("uncaptured-r2-target"))
	snapshot := waveManagedSnapshot(t, path)
	if _, err := (Service{}).Cue(context.Background(), CueInput{RunPath: path, AnswerPath: invalid}); err == nil || !reflect.DeepEqual(snapshot, waveManagedSnapshot(t, path)) {
		t.Fatal("foreign target changed pending recovery", err)
	}
	answer := writeStructuredCue(t, root, "r2-retarget.json", before.PendingInteraction.InteractionRef, response(alternate))
	result, err := (Service{}).Cue(context.Background(), CueInput{RunPath: path, AnswerPath: answer})
	if err != nil {
		t.Fatalf("advertised compatible captured target outside automatic list must dispatch: %+v %v", result, err)
	}
	after := readRunState(t, path)
	if after.Terminal == nil || after.PendingInteraction != nil || after.ReviewControl.CompletedReviewRef == nil || after.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatal("successful retarget did not complete Review factually")
	}
	if got := len(roleAttempts(t, path)); got != 7 {
		t.Fatalf("got %d attempts, want six originals plus one documentation replacement", got)
	}
	counts := map[string]int{}
	documentationSelected := false
	for _, row := range after.AssignmentExecution.Assignments {
		owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if err != nil {
			t.Fatal(err)
		}
		counts[owner.RoleID] += len(row.AttemptRefs)
		if peer, ok := peers[owner.RoleID]; ok && !reflect.DeepEqual(peer, row) {
			t.Fatalf("retarget changed accepted peer %s", owner.RoleID)
		}
		if owner.RoleID == "documentation_writer" && row.Status == "selected" {
			documentationSelected = row.SelectedTargetRef == alternate && row.SelectedValueRef != nil && owner.TargetPolicySource == "recovery_pin"
			if len(row.AttemptRefs) != 1 {
				t.Fatal("replacement lacks one attempt")
			}
			attempt, err := readJSON[reviewAttemptWire](reader, row.AttemptRefs[0])
			if err != nil || attempt.Role != "documentation_writer" || attempt.TargetRef != alternate || attempt.RoutingSource != "review_remap" {
				t.Fatalf("wrong replacement attribution: %+v %v", attempt, err)
			}
		}
	}
	if !documentationSelected || counts["documentation_writer"] != 2 {
		t.Fatalf("documentation result missing or wrong count: selected=%v counts=%v", documentationSelected, counts)
	}
	for role := range peers {
		if counts[role] != 1 {
			t.Fatal("accepted peer replayed", role)
		}
	}
	postfix, err := os.ReadFile(filepath.Join(path, "run-log.jsonl"))
	if err != nil || !bytes.HasPrefix(postfix, prefix) {
		t.Fatal("retarget rewrote historical log prefix", err)
	}
	for _, row := range peers {
		if row.SelectedValueRef == nil || *row.SelectedValueRef == (store.ContentRef{}) {
			t.Fatal("lost peer selected-value identity")
		}
	}
	t.Logf("R2 selected documentation target=%s; retained peers=%d; counts=%s", alternate, len(peers), fmt.Sprint(counts))
}

type reviewRetargetFixture struct {
	root, path, alternate, installed string
	reader                           *store.Store
	state                            State
	failure                          ComputedRecoveryFailure
	peers                            map[string]AssignmentState
	prefix                           []byte
}

type reviewRetargetFixtureOption struct {
	selection func(*catalog.Prepared)
	input     func(currentReviewFixture)
	originals int
}

// problemCounselProjectionRef names the Counsel projection the compiled tree
// ships. The cross-version baseline test runs this same source against the
// accepted baseline, so the literal is resolved from the packaged fixture
// target catalog rather than pinned to one revision.
func problemCounselProjectionRef(t *testing.T) string {
	t.Helper()
	catalogBytes, err := os.ReadFile(filepath.Join("..", "..", "packaging", "assets", "fixture-target-catalog.yaml"))
	if err != nil {
		t.Fatalf("packaged fixture target catalog is unavailable: %v", err)
	}
	for _, name := range []string{"problem-counsel-v2-shared", "problem-counsel-v1-shared"} {
		if bytes.Contains(catalogBytes, []byte(name)) {
			return name
		}
	}
	t.Fatal("packaged fixture target catalog names no Counsel projection")
	return ""
}

func newReviewRetargetFixture(t *testing.T, options ...reviewRetargetFixtureOption) reviewRetargetFixture {
	t.Helper()
	root := t.TempDir()
	helper := buildFixture(t)
	selection := contrastoSelection(t, root, helper, nil, "")
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	selection.Profile.ReviewChorus.MinSuccessfulRoles = 5
	selection.Profile.ReviewChorus.AutomaticFallbackTolerance = 0
	targets := map[string]string{}
	for i := range selection.Roles {
		role := &selection.Roles[i]
		environment := []string{}
		if role.Role.RoleID == "documentation_writer" {
			environment = []string{"CHORUS_FIXTURE_FAIL_BEFORE_INITIALIZE=1"}
		}
		target := fixtureTargetV3(t, "r2-"+role.Role.RoleID, "fixture-v2", helper, environment, 20000)
		target.SupportedProjectionRefs = append(target.SupportedProjectionRefs, "raw-finding-ballot-response-v2-shared", problemCounselProjectionRef(t), "semantic-framing-questions-v1-shared")
		selection.CapturedTargets = append(selection.CapturedTargets, target)
		role.Targets = []catalog.ResolvedTarget{target}
		role.Role.OrderedTargetAliases = []string{target.TargetRef}
		targets[role.Role.RoleID] = target.TargetRef
		for j := range selection.Profile.ReviewChorus.Roles {
			if selection.Profile.ReviewChorus.Roles[j].RoleID == role.Role.RoleID {
				selection.Profile.ReviewChorus.Roles[j].OrderedTargetAliases = []string{target.TargetRef}
			}
		}
	}
	selection.Profile.ReviewChorus.RequiredRoles = []string{"systems_architect", "radical_pragmatist"}
	for _, option := range options {
		if option.selection != nil {
			option.selection(&selection)
		}
	}
	fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection)
	for _, option := range options {
		if option.input != nil {
			option.input(fixture)
		}
	}
	initial, err := (Service{}).Sing(context.Background(), fixture.Input)
	if err != nil || initial.Run == nil {
		t.Fatalf("initial native recovery: %+v %v", initial, err)
	}
	path := *initial.Run
	reader := mustReader(t, path)
	before := readRunState(t, path)
	log, err := ReadReducedRunLogV2(reader, path)
	if err != nil || log.FirstUnreadable != nil || before.PendingInteraction == nil {
		t.Fatalf("initial admitted recovery: %v", err)
	}
	pending := log.State.Interactions[before.PendingInteraction.InteractionRef]
	if pending.Recovery == nil || len(pending.Recovery.Failures) != 1 {
		t.Fatal("want one genuine failed assignment")
	}
	failure := pending.Recovery.Failures[0]
	alternate := targets["qa_contracts_engineer"]
	if failure.Role != "documentation_writer" || alternate == "" || failure.Target == alternate {
		t.Fatalf("incorrect failed role or alternate: %+v %q", failure, alternate)
	}
	peers := map[string]AssignmentState{}
	for _, row := range before.AssignmentExecution.Assignments {
		owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if err != nil {
			t.Fatal(err)
		}
		if owner.RoleID != "documentation_writer" {
			if row.Status != "selected" || len(row.AttemptRefs) != 1 {
				t.Fatalf("peer not selected exactly once: %+v", row)
			}
			peers[owner.RoleID] = row
		}
	}
	originals := 6
	for _, option := range options {
		if option.originals != 0 {
			originals = option.originals
		}
	}
	if len(peers) != 5 || len(roleAttempts(t, path)) != originals {
		t.Fatalf("want five accepted peers and %d originals", originals)
	}
	prefix, err := os.ReadFile(filepath.Join(path, "run-log.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return reviewRetargetFixture{root: root, path: path, alternate: alternate, installed: fixture.Input.ExecutablePath, reader: reader, state: before, failure: failure, peers: peers, prefix: prefix}
}
