package run_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/archive"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// Test055CounselRecordedEvidenceLiveCaptureArchive holds the three run-side
// E-19 consumer cases over a fresh recorded v2 run: live Listen projection,
// generic archive capture, and ListenFromReader over the opened archive. The
// recorded Counsel wave carries an admitted sentinel payload whose
// classification and finding partition would FAIL fresh admission (its first
// item names a foreign finding and both items repeat the same coverage), so a
// hidden second admission — in listen, capture, or the archive reader —
// fails this test. The report-side consumer cases live in internal/report.
func Test055CounselRecordedEvidenceLiveCaptureArchive(t *testing.T) {
	runDir, wave, _ := counsel055RecordedRunFixture(t)

	t.Run("live", func(t *testing.T) {
		data, _, err := run.Listen(runDir, "json")
		if err != nil {
			t.Fatalf("live listen refused a recorded v2 Counsel run: %v", err)
		}
		var view run.ListenView
		if err := json.Unmarshal(data, &view); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, location := range view.EvidenceLocations {
			if location.ArtifactType == "chorus-review.counsel-wave.v1" && location.Content.BlobRef == wave.BlobRef {
				found = true
			}
		}
		if !found {
			t.Fatalf("live listen lost the recorded Counsel wave: %+v", view.EvidenceLocations)
		}
		reader, _, err := store.OpenReader(runDir)
		if err != nil {
			t.Fatal(err)
		}
		counsel055AssertSentinel(t, reader, wave)
	})

	before, err := os.ReadFile(filepath.Join(runDir, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "captured.chorus")
	result, err := archive.Create(context.Background(), runDir, out)
	if err != nil {
		t.Fatalf("generic capture refused a recorded v2 Counsel run: %v", err)
	}

	t.Run("capture", func(t *testing.T) {
		if result.RunID != "66666666-6666-4666-8666-666666666666" {
			t.Fatalf("capture recorded the wrong run: %+v", result)
		}
		after, err := os.ReadFile(filepath.Join(runDir, store.RunLogV2Name))
		if err != nil {
			t.Fatal(err)
		}
		if string(before) != string(after) {
			t.Fatal("capture mutated the live run log")
		}
	})

	t.Run("archive", func(t *testing.T) {
		// The opened archive must serve the recorded v2 evidence with the
		// live run directory gone: no Counsel-specific machinery, no
		// re-admission, and the sentinel payload bytes preserved.
		if err := os.RemoveAll(runDir); err != nil {
			t.Fatal(err)
		}
		file, err := archive.Open(out)
		if err != nil {
			t.Fatal(err)
		}
		counsel055AssertSentinel(t, file, wave)
		data, err := run.ListenFromReader(file, file.RunID(), "archive", file.Path(), file.LogLocator(), "json")
		if err != nil {
			t.Fatalf("archived listen refused a recorded v2 Counsel run: %v", err)
		}
		var view run.ListenView
		if err := json.Unmarshal(data, &view); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, location := range view.EvidenceLocations {
			if location.ArtifactType == "chorus-review.counsel-wave.v1" && location.Content.BlobRef == wave.BlobRef {
				found = true
			}
		}
		if !found {
			t.Fatalf("archived listen lost the recorded Counsel wave: %+v", view.EvidenceLocations)
		}
	})
}

// counsel055AssertSentinel reads the recorded wave (following its payload
// pointer) and proves the stored bytes still fail fresh admission: the
// readers must project recorded v2 content without any decoder, policy or
// note-sufficiency gate.
func counsel055AssertSentinel(t *testing.T, reader interface {
	ReadBlob(ref store.ContentRef) ([]byte, error)
}, wave store.ContentRef) {
	t.Helper()
	data, err := reader.ReadBlob(wave)
	if err != nil {
		t.Fatal(err)
	}
	var waveWire struct {
		Roles []struct {
			ResponseRef store.ContentRef `json:"response_ref"`
		} `json:"roles"`
	}
	payloadRef := wave
	if json.Unmarshal(data, &waveWire) == nil && len(waveWire.Roles) == 1 && waveWire.Roles[0].ResponseRef.BlobRef != "" {
		payloadRef = waveWire.Roles[0].ResponseRef
	}
	stored, err := reader.ReadBlob(payloadRef)
	if err != nil {
		t.Fatal(err)
	}
	var value deliberate.ProblemCounselV2
	if err := json.Unmarshal(stored, &value); err != nil {
		t.Fatal(err)
	}
	if value.Items[0].FindingRefs[1] != "finding-foreign" || value.Bundles[0].BundleRef != "bundle-1" {
		t.Fatalf("stored sentinel changed: %+v", value)
	}
	if err := deliberate.ValidateAdmittedProblemCounselV2(value, []string{"finding-1"}, map[string]int{"high": 1, "low": 100}); err == nil {
		t.Fatal("stored sentinel no longer fails fresh admission; a reader re-admitted the recorded value")
	}
}

func counsel055Ptr(text string) *string { return &text }

// counsel055RecordedRunFixture builds a fresh recorded run carrying one
// completed framing_counsel step whose Counsel wave embeds an admitted
// sentinel payload that would fail fresh admission. The captured v8
// configuration resolution is compiled from scratch over synthetic catalog
// blobs, so the live listen projection exercises the genuine captured-
// configuration path; the Counsel content is authored directly and never
// admitted by any machinery.
func counsel055RecordedRunFixture(t *testing.T) (string, store.ContentRef, store.ContentRef) {
	t.Helper()
	storageRoot := filepath.Join(t.TempDir(), "storage")
	storage, _, err := store.OpenWriter(storageRoot)
	if err != nil {
		t.Fatal(err)
	}
	const runID = "66666666-6666-4666-8666-666666666666"
	runDir := filepath.Join(storageRoot, runID)
	for _, dir := range []string{runDir, filepath.Join(runDir, "blobs"), filepath.Join(runDir, "blobs", "sha256")} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(runDir, "writer.lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	writer, err := store.OpenRunWriter(runDir)
	if err != nil {
		t.Fatal(err)
	}
	storage, err = storage.BoundRun(runDir)
	if err != nil {
		t.Fatal(err)
	}
	put := func(value any) store.ContentRef {
		t.Helper()
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		ref, err := storage.PutBlob(encoded)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	raw := func(text string) store.ContentRef {
		return put(text)
	}
	user := catalog.SemanticSourceUser
	refRoot := raw("root configuration")
	refProfile := raw("profiles catalog")
	refFocus := raw("focus catalog")
	refPrompts := raw("prompts catalog")
	refTarget := raw("targets catalog")
	refBundle := raw("review bundle source map")
	refBinding := put(map[string]any{"bundle_binding_schema": "chorus-review.bundle-binding.v1"})
	refFocusPrompt := raw("focus prompt")
	refPersonaPrompt := raw("persona prompt")
	refReviewPrompt := raw("review prompt")
	refControlPrompt := raw("review control display prompt")
	resolution := run.ConfigurationResolutionV8{
		ConfigurationResolutionSchema: run.ConfigurationResolutionSchemaV8,
		BundleBindingRef:              refBinding,
		RootConfigurationRef:          refRoot,
		SemanticSourceClass:           user,
		Origins: []catalog.ConfigurationOriginV1{
			{OriginID: "configuration-origin-000001", InputKind: catalog.ConfigurationInputRoot, OriginClass: catalog.OriginClassUser, AbsolutePath: "/fixture/root.yaml", ContentRef: refRoot},
			{OriginID: "configuration-origin-000002", InputKind: catalog.ConfigurationInputProfileCatalog, OriginClass: catalog.OriginClassUser, AbsolutePath: "/fixture/profiles.yaml", ContentRef: refProfile},
			{OriginID: "configuration-origin-000003", InputKind: catalog.ConfigurationInputFocusCatalog, OriginClass: catalog.OriginClassUser, AbsolutePath: "/fixture/focuses.yaml", ContentRef: refFocus},
			{OriginID: "configuration-origin-000004", InputKind: catalog.ConfigurationInputPromptCatalog, OriginClass: catalog.OriginClassUser, AbsolutePath: "/fixture/prompts.yaml", ContentRef: refPrompts},
			{OriginID: "configuration-origin-000005", InputKind: catalog.ConfigurationInputTargetCatalog, OriginClass: catalog.OriginClassUser, AbsolutePath: "/fixture/targets.yaml", ContentRef: refTarget},
			{OriginID: "configuration-origin-000006", InputKind: catalog.ConfigurationInputPrompt, OriginClass: catalog.OriginClassUser, AbsolutePath: "/fixture/prompts/focus.md", ContentRef: refFocusPrompt},
			{OriginID: "configuration-origin-000007", InputKind: catalog.ConfigurationInputPrompt, OriginClass: catalog.OriginClassUser, AbsolutePath: "/fixture/prompts/persona.md", ContentRef: refPersonaPrompt},
			{OriginID: "configuration-origin-000008", InputKind: catalog.ConfigurationInputPrompt, OriginClass: catalog.OriginClassUser, AbsolutePath: "/fixture/prompts/review.md", ContentRef: refReviewPrompt},
			{OriginID: "configuration-origin-000009", InputKind: catalog.ConfigurationInputPrompt, OriginClass: catalog.OriginClassUser, AbsolutePath: "/fixture/prompts/review-control-display.md", ContentRef: refControlPrompt},
			{OriginID: "configuration-origin-000010", InputKind: catalog.ConfigurationInputReviewBundle, OriginClass: catalog.OriginClassPresented, AbsolutePath: "/fixture/review-bundle.yaml", ContentRef: refBundle},
		},
		EffectiveProfile: run.EffectiveProfileV8{ProfileID: "default", ProfileCatalogRef: refProfile, ProfileCatalogSchemaRef: refRoot, ResolvedProfileRef: refProfile, PersonaPromptRef: refPersonaPrompt, ReviewPromptRef: refReviewPrompt, ReviewMaxParallelCalls: 1, AutomaticFallbackTolerance: 0, SourceClass: user, OriginRef: "configuration-origin-000002"},
		EffectiveFocus:   run.EffectiveFocusV8{FocusID: "default", FocusVersion: 1, FocusCatalogRef: refFocus, FocusCatalogSchemaRef: refRoot, ResolvedFocusRef: refFocus, FocusPromptRef: refFocusPrompt, SourceClass: user, OriginRef: "configuration-origin-000003"},
		PromptCatalogRef: refPrompts, PromptCatalogSchemaRef: refRoot,
		PromptBindings: []catalog.CompiledPromptV3{
			{PromptKind: catalog.PromptKindFocus, PromptID: "focus-prompt", SourceClass: user, PromptCatalogRef: refPrompts, OriginRef: "configuration-origin-000006", Content: refFocusPrompt},
			{PromptKind: catalog.PromptKindPersona, PromptID: "persona-prompt", SourceClass: user, PromptCatalogRef: refPrompts, OriginRef: "configuration-origin-000007", Content: refPersonaPrompt},
			{PromptKind: catalog.PromptKindReview, PromptID: "review-prompt", SourceClass: user, PromptCatalogRef: refPrompts, OriginRef: "configuration-origin-000008", Content: refReviewPrompt},
			{PromptKind: catalog.PromptKindReviewControlDisplay, PromptID: "review-control-display-prompt", SourceClass: user, PromptCatalogRef: refPrompts, OriginRef: "configuration-origin-000009", Content: refControlPrompt},
		},
		SelectedTargetCatalogRef:    refTarget,
		SelectedTargetCatalogSHA256: strings.TrimPrefix(refTarget.BlobRef, "sha256:"),
		CapturedTargetRegistryRef:   refRoot,
		CapturedTargetRegistry: []run.ResolvedTargetV4{{
			TargetRef: "target-1", ClientRef: "client-1", WiringKind: "cli",
			ClientProfileSHA256: "sha256:" + strings.Repeat("a", 64),
			ResolvedTargetRef:   refRoot, ResolvedClientRef: refRoot, SupportedProjectionRefs: []string{"projection-1"},
		}},
		ResolvedRoles: []run.ResolvedRoleV8{{
			MemberID: "member-1", RoleID: "reviewer", RoleInstructionRef: refRoot, ReviewInstructionRef: refRoot,
			OrderedTargetAliases: []string{"target-1"}, OrderedTargetRefs: []string{"target-1"}, MemberCompatibleTargetRefs: []string{"target-1"}, RequiredDownstreamProjectionRefs: []string{},
		}},
		ReviewConstructionBinding: run.ReviewConstructionBindingV2{
			ConstructionID:   run.SuccessorReviewConstructionID,
			PersonaPromptRef: refPersonaPrompt, FocusPromptRef: refFocusPrompt, ReviewPromptRef: refReviewPrompt,
			CanonicalReviewSchemaRef: refRoot, GenerationProjectionRef: refRoot, ResponseAuthorityRef: refRoot, SourcePresentationContractRef: refRoot,
		},
		ResponseContractRegistry: []run.ArtifactRef{{ArtifactType: "chorus-review.response-contract.v1", Content: refRoot}},
		DeliberationBinding:      []run.ArtifactRef{{ArtifactType: "chorus-review.deliberation-binding.v1", Content: refRoot}},
		ReviewBundleRef:          refBundle,
		TargetCatalogSource:      catalog.TargetCatalogSourceUser,
	}
	refResolution := put(resolution)

	support := map[string]store.ContentRef{
		"perspective": put(map[string]any{"text": "perspective source"}),
		"item":        put(map[string]any{"text": "Problem source"}),
		"advice":      put(map[string]any{"text": "advice source"}),
	}
	value := deliberate.ProblemCounselV2{
		Perspective: deliberate.ProblemCounselPerspective{ItemRef: "perspective", Text: "Keep the decision space explicit.", SupportRefs: []deliberate.CounselSourceLocation{{ContentRef: support["perspective"], Pointer: "/text"}}},
		Items: []deliberate.ProblemCounselItem{
			{ItemRef: "problem-joint", FindingRefs: []string{"finding-1", "finding-foreign"}, ResolutionBasis: "answer_directed", Disposition: deliberate.CounselAssessment{Value: "build", Rationale: "rationale"}, Priority: deliberate.CounselAssessment{Value: "high", Rationale: "rationale"}, Effort: deliberate.CounselEffort{Estimate: "unknown", Basis: "basis", Uncertainty: "uncertainty"}, Advice: []deliberate.ProblemCounselAdvice{{ItemRef: "advice-1", Text: "advice", Rationale: "rationale", SupportRefs: []deliberate.CounselSourceLocation{{ContentRef: support["advice"], Pointer: "/text"}}}}, SupportRefs: []deliberate.CounselSourceLocation{{ContentRef: support["item"], Pointer: "/text"}}},
			{ItemRef: "problem-repeat", FindingRefs: []string{"finding-1"}, ResolutionBasis: "investigation_led", Disposition: deliberate.CounselAssessment{Value: "defer", Rationale: "rationale"}, Priority: deliberate.CounselAssessment{Value: "low", Rationale: "rationale"}, Effort: deliberate.CounselEffort{Estimate: "unknown", Basis: "basis", Uncertainty: "uncertainty"}},
		},
		Bundles: []deliberate.ProblemCounselBundle{{BundleRef: "bundle-1", ItemRefs: []string{"problem-joint", "problem-repeat"}, Rationale: "Both corrections touch the same release boundary.", Boundaries: "Each item keeps its own disposition and priority."}},
	}
	if err := deliberate.ValidateAdmittedProblemCounselV2(value, []string{"finding-1"}, map[string]int{"high": 1, "low": 100}); err == nil {
		t.Fatal("sentinel must fail fresh admission to detect a hidden second admission")
	}
	payload := put(value)
	request := put(map[string]any{"request_schema": "chorus-review.executor-request.v8"})
	admission := put(map[string]any{"admission_schema": "chorus-review.model-call-admission.v1", "request_ref": request, "structured_value_ref": payload})
	wave := put(map[string]any{
		"wave_schema": "chorus-review.counsel-wave.v1",
		"roles":       []any{map[string]any{"role_id": "reviewer", "assignment_ref": nil, "request_ref": request, "admission_ref": admission, "response_ref": payload}},
	})

	entries := []struct {
		kind       string
		step, tier *string
		refs       []store.ContentRef
		facts      map[string]any
	}{
		{"run_created", nil, nil, []store.ContentRef{refRoot, refProfile, refTarget, refFocus, refPrompts, refBundle, refBinding, refResolution, refRoot},
			map[string]any{"run_id": runID, "layout_generation": run.RunLocalLayoutGeneration, "revision": 1, "pre_dispatch_blocked": false, "source_count": 0, "source_base_dir": "/fixture", "configuration_artifact_type": run.ConfigurationResolutionArtifactV8}},
		{"run_configured", nil, nil, []store.ContentRef{refResolution, refBinding, refRoot}, map[string]any{"configuration_identity": "counsel-evidence-1"}},
		{"step_planned", counsel055Ptr("framing_counsel"), counsel055Ptr("framing"), []store.ContentRef{}, map[string]any{"stage": "framing", "step": "framing_counsel", "planned_input_count": 0}},
		{"stage_started", counsel055Ptr("framing_counsel"), counsel055Ptr("framing"), []store.ContentRef{}, map[string]any{"stage": "framing", "step": "framing_counsel", "initial_input_count": 0}},
		{"artifact_published", counsel055Ptr("framing_counsel"), counsel055Ptr("framing"), []store.ContentRef{wave}, map[string]any{"step": "framing_counsel", "output_index": 0, "artifact_type": "chorus-review.counsel-wave.v1"}},
		{"stage_finished", counsel055Ptr("framing_counsel"), counsel055Ptr("framing"), []store.ContentRef{wave}, map[string]any{"stage": "framing", "step": "framing_counsel", "outcome": "completed"}},
	}
	for index, spec := range entries {
		encoded, err := json.Marshal(spec.facts)
		if err != nil {
			t.Fatal(err)
		}
		layout := ""
		if index == 0 {
			layout = run.RunLocalLayoutGeneration
		}
		entry, err := store.NewRunLogEntryV2(index+1, time.Unix(int64(index)+1, 0), spec.kind, spec.step, spec.tier, spec.refs, encoded, layout)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.AppendRunLogV2(entry, nil, func(store.RunLogEntryV2) error { return nil }); err != nil {
			t.Fatalf("%s: %v", spec.kind, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return runDir, wave, payload
}
