package run

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	"go.yaml.in/yaml/v3"
)

// Test056CapturedLimitUse never dispatches its over-ceiling sentinel. It
// begins with an actual captured request and changes only its target binding.
func Test056CapturedLimitUse(t *testing.T) {
	root := t.TempDir()
	selection := contrastoSelection(t, root, buildFixture(t), map[string]string{"documentation_writer": "malformed-fallback"}, "")
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection)
	initial, err := (Service{}).Sing(context.Background(), fixture.Input)
	if err != nil || initial.Run == nil {
		t.Fatalf("initial sing: %+v %v", initial, err)
	}
	reader, _, err := store.OpenReader(*initial.Run)
	if err != nil {
		t.Fatal(err)
	}
	state := readRunState(t, *initial.Run)
	step := stepByRef(&state, "review")
	if step == nil {
		t.Fatal("missing review step")
	}
	var observed request.ExecutorRequestV8
	found := false
	for _, artifact := range step.Attempts {
		if artifact.ArtifactType != ReviewAttemptArtifactV3 {
			continue
		}
		attempt, err := readJSON[reviewAttemptWire](reader, artifact.Content)
		if err != nil {
			t.Fatal(err)
		}
		wire, err := reader.ReadBlob(attempt.RequestRef)
		if err != nil {
			t.Fatal(err)
		}
		observed, err = request.DecodeExecutorRequestV8(wire)
		if err != nil {
			t.Fatal(err)
		}
		found = true
		break
	}
	if !found {
		t.Fatal("no actual request captured")
	}
	sentinel := inference.Limits{TimeoutMS: 3600001, TermGraceMS: 0, MaxStdoutBytes: 1234, MaxStderrBytes: 2345}
	observed.Target.Client.Limits = sentinel
	observed.Target.ClientProfileSHA256, err = inference.ProfileDigest(observed.Target.Client)
	if err != nil {
		t.Fatal(err)
	}
	targetBytes, err := json.Marshal(observed.Target)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(targetBytes)
	observed.ResolvedTargetRef = store.ContentRef{BlobRef: "sha256:" + hex.EncodeToString(sum[:]), ByteLength: int64(len(targetBytes))}
	wire, err := json.Marshal(observed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = request.DecodeExecutorRequestV8(wire); err != nil {
		t.Fatalf("structural validating reader re-admitted policy: %v", err)
	}
	captured, err := request.DecodeCapturedExecutorRequestV8(wire)
	if err != nil || captured.Target.Client.Limits != sentinel {
		t.Fatalf("captured decoder changed sentinel: %v", err)
	}
	evidence, err := inference.EvidenceForV2(captured.Target.Client, captured.Target.ClientProfileSHA256)
	if err != nil || evidence.Limits != sentinel {
		t.Fatalf("evidence projection changed sentinel: %+v %v", evidence, err)
	}
	var path string
	for _, p := range fixture.InputPaths {
		if filepath.Base(p) == "target-catalog.yaml" {
			path = p
		}
	}
	if path == "" {
		t.Fatal("user catalog path missing")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fresh catalog.TargetCatalog
	if err = yaml.Unmarshal(raw, &fresh); err != nil {
		t.Fatal(err)
	}
	matched := false
	for i := range fresh.Clients {
		if fresh.Clients[i].ClientRef == captured.Target.Client.ClientRef {
			fresh.Clients[i].Limits = sentinel
			matched = true
		}
	}
	if !matched {
		t.Fatal("captured client absent from fresh catalog")
	}
	raw, err = yaml.Marshal(fresh)
	if err != nil {
		t.Fatal(err)
	}
	_, err = catalog.DecodeTargetCatalogV4ForSource(raw, catalog.TargetCatalogSourceUser)
	var limitErr *inference.ClientLimitError
	if !errors.As(err, &limitErr) || limitErr.Field != "timeout_ms" {
		t.Fatalf("matched fresh admission did not refuse sentinel: %v", err)
	}
}

func Test056CapturedLimitContinuation(t *testing.T) {
	root := t.TempDir()
	selection := contrastoSelection(t, root, buildFixture(t), map[string]string{"documentation_writer": "malformed-fallback"}, "")
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	original := inference.Limits{TimeoutMS: 20000, TermGraceMS: 0, MaxStdoutBytes: 1048576, MaxStderrBytes: 1048576}
	for i := range selection.Roles {
		for j := range selection.Roles[i].Targets {
			selection.Roles[i].Targets[j].Client.Limits = original
		}
	}
	fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection)
	var path string
	for _, p := range fixture.InputPaths {
		if filepath.Base(p) == "target-catalog.yaml" {
			path = p
		}
	}
	if path == "" {
		t.Fatal("fixture did not expose its user catalog path")
	}
	initial, err := (Service{}).Sing(context.Background(), fixture.Input)
	if err != nil || initial.Run == nil {
		t.Fatalf("initial sing: %+v %v", initial, err)
	}
	reader, _, err := store.OpenReader(*initial.Run)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := ReadReducedRunLogV2(reader, *initial.Run)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatalf("initial log: %v", err)
	}
	state := stateFromReducedRunLogV2(admitted.State)
	if state.PendingInteraction == nil {
		t.Fatal("fixture did not reach Review recovery")
	}
	id := state.PendingInteraction.InteractionRef
	interaction := admitted.State.Interactions[id]
	if interaction.Recovery == nil || len(interaction.Recovery.Failures) != 1 {
		t.Fatalf("unexpected recovery: %+v", interaction)
	}
	failure := interaction.Recovery.Failures[0]
	offered := false
	for _, action := range failure.Actions {
		if action == "retry" {
			offered = true
		}
	}
	if !offered {
		t.Fatalf("retry was not offered: %+v", failure.Actions)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var edited catalog.TargetCatalog
	if err = yaml.Unmarshal(raw, &edited); err != nil {
		t.Fatal(err)
	}
	for i := range edited.Clients {
		edited.Clients[i].Limits = inference.Limits{TimeoutMS: 3600001, TermGraceMS: 7, MaxStdoutBytes: 111, MaxStderrBytes: 222}
	}
	changed, err := yaml.Marshal(edited)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, changed, 0600); err != nil {
		t.Fatal(err)
	}
	fresh, err := (Service{}).Sing(context.Background(), fixture.Input)
	var limitErr *inference.ClientLimitError
	if err == nil || !errors.As(err, &limitErr) || fresh.Run != nil {
		t.Fatalf("fresh admission did not refuse changed catalog: %+v %v", fresh, err)
	}

	answer := map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, interaction), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"}}}
	retried, err := submitReviewCue(t, *initial.Run, id, answer)
	if err != nil || retried.Run == nil {
		t.Fatalf("retry: %+v %v", retried, err)
	}
	after := readRunState(t, *initial.Run)
	review := stepByRef(&after, "review")
	if review == nil {
		t.Fatal("missing review step")
	}
	found := false
	for _, artifact := range review.Attempts {
		if artifact.ArtifactType != ReviewAttemptArtifactV3 {
			continue
		}
		attempt, err := readJSON[reviewAttemptWire](reader, artifact.Content)
		if err != nil {
			t.Fatal(err)
		}
		if attempt.RecoveryInteractionRef != id {
			continue
		}
		if attempt.TargetRef != failure.Target || attempt.ResolvedTarget.Client.Limits != original || attempt.ProcessObservationRef == nil {
			t.Fatalf("retry did not retain original target/limits: %+v", attempt)
		}
		requestBytes, err := reader.ReadBlob(attempt.RequestRef)
		if err != nil {
			t.Fatal(err)
		}
		capturedRequest, err := request.DecodeExecutorRequestV8(requestBytes)
		if err != nil || capturedRequest.Target.TargetRef != failure.Target || capturedRequest.Target.Client.Limits != original {
			t.Fatalf("retry request lost original target/limits: %v", err)
		}
		process, err := readJSON[inferenceProcessRecordV2](reader, *attempt.ProcessObservationRef)
		if err != nil {
			t.Fatal(err)
		}
		if process.Evidence.Profile.Limits != original || process.Process == nil || !process.Process.Started {
			t.Fatalf("retry process did not use original limits: %+v", process)
		}
		found = true
	}
	if !found {
		t.Fatal("no recorded retry dispatch")
	}
}
