package run

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"go.yaml.in/yaml/v3"
)

func darwinPendingCatalogReview057(t *testing.T) (currentReviewFixture, string, inference.Limits) {
	t.Helper()
	root := t.TempDir()
	selection := fallbackSelection(t, root, buildFixture(t), "schema-invalid", 0)
	limits := inference.Limits{TimeoutMS: 14000, TermGraceMS: 0, MaxStdoutBytes: 12345, MaxStderrBytes: 6789}
	for i := range selection.Roles[0].Targets {
		selection.Roles[0].Targets[i].Client.Limits = limits
	}
	// CapturedTargets describes additional catalog entries. The copied role
	// targets must agree with those entries before we admit the fixture.
	for i := range selection.CapturedTargets {
		selection.CapturedTargets[i].Client.Limits = limits
	}
	fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection)
	started, err := (Service{}).Sing(t.Context(), fixture.Input)
	if err != nil || started.Run == nil || started.PendingInteraction == nil {
		t.Fatalf("actual Darwin Review did not reach named recovery: %v", err)
	}
	return fixture, *started.Run, limits
}

func TestDarwinScopedRetryRetainsCapturedLimits057(t *testing.T) {
	fixture, run, limits := darwinPendingCatalogReview057(t)
	reader := mustReader(t, run)
	before, err := ReadReducedRunLogV2(reader, run)
	if err != nil || before.FirstUnreadable != nil || before.State.PendingInteraction == nil || len(before.State.Attempts) != 1 {
		t.Fatalf("initial scoped attempt not captured: %v", err)
	}
	id := before.State.PendingInteraction.InteractionRef
	pending := before.State.Interactions[id].Recovery
	if pending == nil || pending.RecoverySchema != scopedRecoveryInteractionSchema || len(pending.Failures) != 1 || !containsString(pending.Failures[0].Actions, "retry") {
		t.Fatal("native fixture did not offer the exact same-target retry")
	}
	failure := pending.Failures[0]
	for _, path := range fixture.InputPaths {
		if filepath.Base(path) != "target-catalog.yaml" {
			continue
		}
		var changed catalog.TargetCatalog
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal(data, &changed); err != nil {
			t.Fatal(err)
		}
		for i := range changed.Clients {
			changed.Clients[i].Limits = inference.Limits{TimeoutMS: 3600001, TermGraceMS: 7, MaxStdoutBytes: 111, MaxStderrBytes: 222}
		}
		data, err = yaml.Marshal(changed)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	fresh, err := (Service{}).Sing(context.Background(), fixture.Input)
	var limitErr *inference.ClientLimitError
	if err == nil || !errors.As(err, &limitErr) || fresh.Run != nil {
		t.Fatal("fresh catalog did not reject the changed over-ceiling limit", err)
	}
	response := map[string]any{"response_schema": scopedAssignmentRecoveryResponse, "action": "resolve_assignments", "assignment_actions": []any{
		map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"},
	}}
	if _, err := submitReviewCue(t, run, id, response); err != nil {
		t.Fatal("native named retry could not use its captured call", err)
	}
	after, err := ReadReducedRunLogV2(reader, run)
	if err != nil || after.FirstUnreadable != nil || len(after.State.Attempts) != 2 {
		t.Fatal("native retry lost the first attempt or launched additional work", err)
	}
	state := stateFromReducedRunLogV2(after.State)
	step := stepByRef(&state, "review")
	if step == nil {
		t.Fatal("native retry lost the Review step")
	}
	var matches int
	for _, item := range step.Attempts {
		if item.ArtifactType != ReviewAttemptArtifactV3 {
			continue
		}
		attempt, err := readJSON[reviewAttemptWire](reader, item.Content)
		if err != nil {
			t.Fatal(err)
		}
		if attempt.RecoveryInteractionRef != id {
			continue
		}
		matches++
		if attempt.TargetRef != failure.Target || attempt.ResolvedTarget.Client.Limits != limits || attempt.ProcessObservationRef == nil {
			t.Fatal("retry reached a different target or used the current catalog limits")
		}
		wire, err := reader.ReadBlob(attempt.RequestRef)
		if err != nil {
			t.Fatal(err)
		}
		captured, err := request.DecodeExecutorRequestV8(wire)
		if err != nil || captured.Target.TargetRef != failure.Target || captured.Target.Client.Limits != limits {
			t.Fatal("native request lost captured target or limits", err)
		}
		process, err := readJSON[inferenceProcessRecordV2](reader, *attempt.ProcessObservationRef)
		if err != nil || process.Evidence.Profile.Limits != limits || process.Process == nil || !process.Process.Started {
			t.Fatal("actual native process did not use captured limits", err)
		}
	}
	if matches != 1 {
		t.Fatalf("found %d actual bound named retries", matches)
	}
}

func TestDarwinCapturedBundleCustody057(t *testing.T) {
	fixture, run, _ := darwinPendingCatalogReview057(t)
	reader := mustReader(t, run)
	state := readRunState(t, run)
	binding, err := readJSON[BundleBindingV1](reader, state.Configuration.BundleBinding.Content)
	if err != nil || binding.Release.OperatingSystem != "darwin" || binding.Release.Architecture != "arm64" {
		t.Fatal("actual native run did not capture verified bundle identity", err)
	}
	if err := validateBundleCustody(binding, ""); err != nil {
		t.Fatal("exact native bundle refused", err)
	}
	for _, tc := range []struct {
		name string
		edit func(*BundleBindingV1)
	}{
		{"root", func(b *BundleBindingV1) { b.RootIdentity.Inode++ }},
		{"manifest", func(b *BundleBindingV1) { b.ManifestSHA256 = strings.Repeat("f", 64) }},
		{"layout", func(b *BundleBindingV1) { b.SourceLayoutSHA256 = strings.Repeat("f", 64) }},
		{"release", func(b *BundleBindingV1) { b.Release.Version = "v-other" }},
		{"member", func(b *BundleBindingV1) { b.SelectedMembers[0].SHA256 = strings.Repeat("f", 64) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := binding
			changed.SelectedMembers = append([]bundle.Member(nil), binding.SelectedMembers...)
			tc.edit(&changed)
			if validateBundleCustody(changed, "") == nil {
				t.Fatal("different captured native custody was accepted")
			}
		})
	}
	if validateBundleCustody(binding, "LICENSE") == nil || validateBundleCustody(binding, "share/chorus-review/executors/missing.mjs") == nil {
		t.Fatal("native bundle accepted a missing or non-adapter member as an adapter")
	}
	expectedRoot, err := filepath.EvalSymlinks(filepath.Dir(filepath.Dir(fixture.Input.ExecutablePath)))
	if err != nil || binding.PhysicalRoot != expectedRoot {
		t.Fatal("mutation target is not the fixture-owned bundle", err)
	}
	adapter := filepath.Join(binding.PhysicalRoot, "share/chorus-review/executors/pi-shim/extension.mjs")
	data, err := os.ReadFile(adapter)
	if err != nil || len(data) == 0 {
		t.Fatal("fixture did not stage the actual adapter", err)
	}
	data[0] ^= 1
	if err := os.WriteFile(adapter, data, 0644); err != nil {
		t.Fatal(err)
	}
	if validateBundleCustody(binding, "") == nil {
		t.Fatal("altered native adapter was accepted")
	}
	data[0] ^= 1
	if err := os.WriteFile(adapter, data, 0644); err != nil {
		t.Fatal(err)
	}
	if err := validateBundleCustody(binding, ""); err != nil {
		t.Fatal("exact restored byte control failed", err)
	}
	if err := os.Rename(binding.PhysicalRoot, binding.PhysicalRoot+"-moved"); err != nil {
		t.Fatal(err)
	}
	if validateBundleCustody(binding, "") == nil {
		t.Fatal("relocated captured native root was accepted")
	}
}
