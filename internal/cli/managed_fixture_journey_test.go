package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

func TestManagedFixtureProfileFocusAdmissionMatrix(t *testing.T) {
	activateInstalledTestBundle(t)
	for _, profile := range []string{"aria-fixture", "contrasto-fixture", "ode-fixture"} {
		for _, focus := range []string{"design-review-fixture", "implementation-readiness-fixture"} {
			profile, focus := profile, focus
			t.Run(profile+"/"+focus, func(t *testing.T) {
				root := t.TempDir()
				reviewBundle := writeManagedFixtureReviewBundle(t, root)
				installUserConfig(t, root, directCatalogYAML("/forbidden/external-client", []string{"generalist-primary"}))
				var stdout, stderr bytes.Buffer
				args := []string{"sing", "--profile", profile, "--focus", focus, "--review-bundle", reviewBundle, "--catalog", "fixture"}
				if code := Run(context.Background(), args, &stdout, &stderr); code != 0 {
					t.Fatalf("code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
				}
				var result struct {
					Run    string `json:"run"`
					Status string `json:"status"`
				}
				if err := json.Unmarshal(stdout.Bytes(), &result); err != nil || result.Status != "awaiting_input" || result.Run == "" {
					t.Fatalf("result=%s err=%v", stdout.String(), err)
				}
				assertManagedFixtureAttempts(t, result.Run)
			})
		}
	}
}

func TestIDOnlyReviewOnlyInitialV8Root(t *testing.T) {
	activateInstalledTestBundle(t)
	// The completion identity publishes a satisfied Review composition
	// automatically, so the captured adjust surface is not fresh-reachable;
	// its re-entry machinery is witnessed at walk level and the surface's
	// fresh reachability is the accepted S3 boundary.
	for _, tc := range []struct {
		name    string
		invalid bool
		symlink bool
	}{{name: "admitted"}, {name: "invalid capacity before draft", invalid: true}, {name: "out-of-root prompt", symlink: true}} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			input := filepath.Join(root, "input")
			if err := os.MkdirAll(input, 0700); err != nil {
				t.Fatal(err)
			}
			for name, body := range map[string]string{
				"spec.md":         "# Fixture feature\n\n## User Scenarios & Testing\n\n### User Story 1 - Review fixture configuration (Priority: P1)\n\nAs a contributor I want deterministic review evidence so that I can verify the fixture.\n",
				"plan.md":         "# Fixture plan\n\nImplement the bounded fixture correction.\n",
				"constitution.md": "# Fixture Constitution\n\n## Core Principles\n\n### I. Deterministic Evidence\n\nFixture evidence remains deterministic.\n",
			} {
				if err := os.WriteFile(filepath.Join(input, name), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			bundle := filepath.Join(root, "review-bundle.yaml")
			if err := os.WriteFile(bundle, []byte("review_bundle_version: 1\nsource_base_dir: "+input+"\nsources:\n  - {source_ref: spec, artifact_role: spec, file: spec.md}\n  - {source_ref: plan, artifact_role: plan, file: plan.md}\n  - {source_ref: constitution, artifact_role: constitution, file: constitution.md}\n"), 0600); err != nil {
				t.Fatal(err)
			}
			config := filepath.Dir(installUserConfig(t, root, "bad: true\n"))
			profile := `catalog_version: 4
profiles:
  - profile_id: custom
    plan_support: {goal_contract: optional, project_guidance: optional}
    review_chorus:
      roles:
        - {role_id: generalist, instruction: Downstream lens., review_instruction: Effective Review lens., ordered_inference_targets: [generalist-primary]}
      required_roles: [generalist]
      min_successful_roles: 1
      automatic_fallback_tolerance: 0
      max_parallel_calls: 0
    prompt_refs:
      persona: {prompt_id: persona-edited}
      review: {prompt_id: review-edited}
      review_control_display: {prompt_id: control-edited}
`
			if tc.invalid {
				profile = strings.Replace(profile, "      max_parallel_calls: 0\n", "      max_parallel_calls: null\n", 1)
			}
			files := map[string]string{
				"profiles.yaml":             profile,
				"focuses.yaml":              "catalog_version: 2\nfocuses:\n  - focus_id: custom\n    version: 1\n    review_prompt_ref: {prompt_id: focus-edited}\n    required_artifact_roles: [plan]\n    optional_artifact_roles: []\n",
				"prompts.yaml":              "prompt_catalog_version: 2\nprompts:\n  - {prompt_id: persona-edited, file: prompts/persona-edited.md}\n  - {prompt_id: review-edited, file: prompts/review-edited.md}\n  - {prompt_id: control-edited, file: prompts/control-edited.md}\n  - {prompt_id: focus-edited, file: prompts/focus-edited.md}\n  - {prompt_id: unselected, file: prompts/absent.md}\n",
				"prompts/persona-edited.md": "Selected persona.\n", "prompts/review-edited.md": "EDITED_REVIEW_PROMPT.\n",
				"prompts/control-edited.md": "EDITED_REVIEW_CONTROL_DISPLAY.\n", "prompts/focus-edited.md": "Selected focus.\n",
			}
			for name, data := range files {
				if err := os.WriteFile(filepath.Join(config, name), []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.symlink {
				selected := filepath.Join(config, "prompts/review-edited.md")
				outside := filepath.Join(t.TempDir(), "external-review.md")
				if err := os.WriteFile(outside, []byte(files["prompts/review-edited.md"]), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(selected); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, selected); err != nil {
					t.Fatal(err)
				}
			}
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), []string{"sing", "--profile", "custom", "--focus", "custom", "--review-bundle", bundle, "--catalog", "fixture"}, &stdout, &stderr)
			if tc.invalid || tc.symlink {
				if code == 0 {
					t.Fatalf("invalid profile input admitted: %s", stdout.String())
				}
				if _, err := os.Stat(filepath.Join(root, "storage")); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("refusal created storage or dispatched inference: %v", err)
				}
				if tc.symlink {
					original, err := os.ReadFile(filepath.Join(config, "prompts/review-edited.md"))
					if err != nil || !bytes.Equal(original, []byte(files["prompts/review-edited.md"])) {
						t.Fatalf("refusal modified presented prompt bytes: %v", err)
					}
				}
				return
			}
			if code != 0 {
				t.Fatalf("actual ID-only sing code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
			}
			var result struct {
				Run    string `json:"run"`
				Status string `json:"status"`
			}
			if err := json.Unmarshal(stdout.Bytes(), &result); err != nil || result.Run == "" || result.Status != "terminal" {
				t.Fatalf("initial result=%s err=%v", stdout.String(), err)
			}
			state := readState(t, result.Run)
			if state.Configuration.Resolution.ArtifactType != "chorus-review.configuration-resolution.v8" {
				t.Fatalf("actual root remained predecessor resolution: %+v", state.Configuration.Resolution)
			}
			reader, _, err := store.OpenReader(result.Run)
			if err != nil {
				t.Fatal(err)
			}
			content, err := reader.ReadBlob(state.Configuration.Resolution.Content)
			if err != nil {
				t.Fatal(err)
			}
			var value run.ConfigurationResolutionV8
			if err := json.Unmarshal(content, &value); err != nil || len(value.PromptBindings) != 4 || len(value.Origins) != 10 {
				t.Fatalf("actual v8 resolution=%+v err=%v", value, err)
			}
			if value.PromptBindings[2].PromptID != "review-edited" || value.ResolvedRoles[0].ReviewInstructionRef == value.ResolvedRoles[0].RoleInstructionRef {
				t.Fatalf("lost raw ID or Review override: %+v", value)
			}
			var v8Calls int
			for _, step := range state.Steps {
				for _, item := range step.Inputs {
					if item.ArtifactType == "chorus-review.executor-request.v8" {
						v8Calls++
						data, err := reader.ReadBlob(item.Content)
						if err != nil {
							t.Fatal(err)
						}
						envelope, err := request.DecodeExecutorRequestV8(data)
						if err != nil || envelope.ResponseContract.ModelCallBinding == nil || envelope.ResponseContract.ModelCallBinding.BindingSchema != catalog.ModelCallContextBindingSchemaV3 || !bytes.Contains(envelope.RenderedRequest, []byte("EDITED_REVIEW_PROMPT")) || envelope.ResponseContract.ModelCallBinding.SemanticPromptParts[3].PromptID != "review-edited" {
							t.Fatalf("actual v8 request lacks captured raw binding: %v", err)
						}
					}
				}
			}
			if v8Calls == 0 || managedFixtureProcessCount(state) != 1 {
				t.Fatalf("v8 Review calls=%d actual attempts=%d", v8Calls, managedFixtureProcessCount(state))
			}
			if state.Run.Status != "terminal" || state.Terminal == nil || state.NextStepRef != nil || state.PendingInteraction != nil {
				t.Fatalf("Review-only result did not complete: %+v", state.Run)
			}
			if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
				t.Fatalf("Review-only result bound the wrong Review authority: %+v", state.ReviewControl)
			}
			if err := os.RemoveAll(config); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(input, "plan.md")); err != nil {
				t.Fatal(err)
			}
			reader, _, err = store.OpenReader(result.Run)
			if err != nil {
				t.Fatal(err)
			}
			terminalBytes, err := reader.ReadBlob(state.Terminal.Content)
			if err != nil {
				t.Fatal(err)
			}
			var terminal struct {
				Disposition      string   `json:"disposition"`
				AcceptedRiskRefs []string `json:"accepted_risk_refs"`
				EvidenceRefs     []struct {
					ArtifactType string           `json:"artifact_type"`
					Content      store.ContentRef `json:"content"`
				} `json:"evidence_refs"`
			}
			if err = json.Unmarshal(terminalBytes, &terminal); err != nil || terminal.Disposition != "completed" || len(terminal.AcceptedRiskRefs) != 0 || len(terminal.EvidenceRefs) != 1 || terminal.EvidenceRefs[0].ArtifactType != "chorus-review.review-completion.v1" {
				t.Fatalf("Review-only terminal evidence=%+v err=%v", terminal, err)
			}
			if terminal.EvidenceRefs[0].Content != *state.ReviewControl.CompletedReviewRef {
				t.Fatalf("Review-only terminal cites foreign completion evidence: %+v", terminal.EvidenceRefs)
			}
			if len(state.Steps) != 2 {
				t.Fatalf("Review-only run fabricated a later stage: %+v", state.Steps)
			}
			found := false
			for _, step := range state.Steps {
				for _, output := range step.Outputs {
					if output.ArtifactType == terminal.EvidenceRefs[0].ArtifactType && output.Content == terminal.EvidenceRefs[0].Content {
						found = true
					}
				}
			}
			if !found {
				t.Fatalf("terminal does not cite actual Review output: %+v", terminal.EvidenceRefs)
			}
			stdout.Reset()
			stderr.Reset()
			if code = Run(context.Background(), []string{"listen", "--format", "json", result.Run}, &stdout, &stderr); code != 0 || !bytes.Contains(stdout.Bytes(), []byte(`"status":"terminal"`)) {
				t.Fatalf("captured-only Review-only listen code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestEditedUserSemanticsRunThroughVerifiedFixtureTargets(t *testing.T) {
	activateInstalledTestBundle(t)
	root := t.TempDir()
	reviewBundle := writeManagedFixtureReviewBundle(t, root)
	configPath := installUserConfig(t, root, directCatalogYAML("/forbidden/external-client", []string{"generalist-primary"}))
	configRoot := filepath.Dir(configPath)
	const roleMarker = "EDITED_USER_ROLE_MARKER: Review only the captured user semantics."
	profilesPath := filepath.Join(configRoot, "profiles.yaml")
	profiles, err := os.ReadFile(profilesPath)
	if err != nil {
		t.Fatal(err)
	}
	editedProfiles := bytes.Replace(profiles, []byte("Review as a skeptical senior generalist."), []byte(roleMarker), 1)
	if bytes.Equal(editedProfiles, profiles) {
		t.Fatal("Aria role instruction marker was not installed")
	}
	if err := os.WriteFile(profilesPath, editedProfiles, 0o600); err != nil {
		t.Fatal(err)
	}
	const promptMarker = "EDITED_USER_REVIEW_PROMPT_MARKER: Exercise the user-owned review prompt.\n"
	if err := os.WriteFile(filepath.Join(configRoot, "prompts", "plan-review-aria-v1.1.0.md"), []byte(promptMarker), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"sing", "--profile", "aria", "--focus", "design-review", "--review-bundle", reviewBundle, "--catalog", "fixture"}, &stdout, &stderr); code != 0 {
		t.Fatalf("edited user Review ingress=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	runDir := decodeResult(t, stdout.Bytes())["run"].(string)
	state := readState(t, runDir)
	if state.Run.Status != "awaiting_input" || state.PendingInteraction == nil || state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatalf("edited user Review did not reach its factual completion: %+v", state.Run)
	}
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	resolutionBytes, err := reader.ReadBlob(state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	var resolution run.ConfigurationResolutionV8
	if err := json.Unmarshal(resolutionBytes, &resolution); err != nil {
		t.Fatal(err)
	}
	if resolution.SemanticSourceClass != catalog.SemanticSourceUser || resolution.EffectiveProfile.SourceClass != catalog.SemanticSourceUser || resolution.EffectiveFocus.SourceClass != catalog.SemanticSourceUser || resolution.TargetCatalogSource != catalog.TargetCatalogSourceVerifiedFixture || resolution.FixtureExecutionBinding == nil {
		t.Fatalf("edited resolution=%#v", resolution)
	}
	if len(resolution.ResolvedRoles) != 1 {
		t.Fatalf("edited roles=%#v", resolution.ResolvedRoles)
	}
	roleBytes, err := reader.ReadBlob(resolution.ResolvedRoles[0].RoleInstructionRef)
	if err != nil || string(roleBytes) != roleMarker+"\n" {
		t.Fatalf("captured role=%q err=%v", roleBytes, err)
	}
	var selectedPrompt store.ContentRef
	for _, binding := range resolution.PromptBindings {
		if binding.PromptKind == catalog.PromptKindReview {
			selectedPrompt = binding.Content
		}
	}
	if selectedPrompt.BlobRef == "" {
		t.Fatal("edited Review prompt was not selected")
	}
	promptBytes, err := reader.ReadBlob(selectedPrompt)
	if err != nil || string(promptBytes) != promptMarker {
		t.Fatalf("captured Review prompt=%q err=%v", promptBytes, err)
	}
	var envelope request.ExecutorRequestV8
	foundRequest := false
	for _, step := range state.Steps {
		for _, input := range step.Inputs {
			if input.ArtifactType != request.ExecutorRequestSchemaV8 {
				continue
			}
			data, readErr := reader.ReadBlob(input.Content)
			if readErr != nil {
				t.Fatal(readErr)
			}
			envelope, err = request.DecodeExecutorRequestV8(data)
			if err != nil {
				t.Fatal(err)
			}
			foundRequest = true
			break
		}
		if foundRequest {
			break
		}
	}
	if !foundRequest || !bytes.Contains(envelope.RenderedRequest, []byte(roleMarker)) || !bytes.Contains(envelope.RenderedRequest, []byte(promptMarker)) || envelope.FixtureExecutionBinding == nil || *envelope.FixtureExecutionBinding != *resolution.FixtureExecutionBinding || envelope.Target.WiringKind != inference.WiringInProcessFixture {
		t.Fatalf("edited request found=%v envelope=%#v", foundRequest, envelope)
	}
	if calls := managedFixtureProcessCount(state); calls != 1 {
		t.Fatalf("edited user Review-prefix fixture call count=%d, want one Aria reviewer", calls)
	}
	assertManagedFixtureAttempts(t, runDir)
}

func writeManagedFixtureReviewBundle(t *testing.T, root string) string {
	t.Helper()
	input := filepath.Join(root, "input")
	if err := os.MkdirAll(input, 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"spec.md":         "# Fixture feature\n\n## User Scenarios & Testing\n\n### User Story 1 - Review fixture configuration (Priority: P1)\n\nAs a contributor I want deterministic review evidence so that I can verify the fixture.\n",
		"plan.md":         "# Fixture plan\n\nImplement the bounded fixture correction.\n",
		"constitution.md": "# Fixture Constitution\n\n## Core Principles\n\n### I. Deterministic Evidence\n\nFixture evidence remains deterministic.\n",
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(input, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reviewBundle := fmt.Sprintf(`review_bundle_version: 1
source_base_dir: %s
sources:
  - {source_ref: spec, artifact_role: spec, file: spec.md}
  - {source_ref: plan, artifact_role: plan, file: plan.md}
  - {source_ref: constitution, artifact_role: constitution, file: constitution.md}
goal_contract: {type: speckit, source_ref: spec}
project_guidance: {type: speckit, source_ref: constitution}
`, filepath.ToSlash(input))
	path := filepath.Join(root, "review-bundle.yaml")
	if err := os.WriteFile(path, []byte(reviewBundle), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

type managedFixtureInputSnapshot struct {
	Resolution run.ConfigurationResolutionV6
	Binding    run.BundleBindingV1
	Bytes      map[store.ContentRef][]byte
}

type managedFixtureOptionRecord struct {
	GroupRef             string   `json:"group_ref"`
	VisibleCandidateRefs []string `json:"visible_candidate_refs"`
}

type managedFixtureBrief struct {
	ImplementationBriefRef string `json:"implementation_brief_ref"`
	Elements               []struct {
		ElementRef string `json:"element_ref"`
	} `json:"elements"`
}

func managedFixtureProcessCount(state run.State) int {
	count := 0
	for _, step := range state.Steps {
		for _, ref := range step.Attempts {
			if ref.ArtifactType == run.InferenceProcessArtifactV2 {
				count++
			}
		}
	}
	return count
}

type fixtureCallCounts struct {
	Review, Grouping, Ballots, Generation, Evaluation int
}

func assertManagedFixtureAttempts(t *testing.T, runDir string) {
	t.Helper()
	state := readState(t, runDir)
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	resolutionBytes, err := reader.ReadBlob(state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	var resolution run.ConfigurationResolutionV6
	var resolutionV8 run.ConfigurationResolutionV8
	fresh := state.Configuration.Resolution.ArtifactType == "chorus-review.configuration-resolution.v8"
	if fresh {
		if err := json.Unmarshal(resolutionBytes, &resolutionV8); err != nil {
			t.Fatal(err)
		}
	} else if err := json.Unmarshal(resolutionBytes, &resolution); err != nil {
		t.Fatal(err)
	}
	bindingBytes, err := reader.ReadBlob(state.Configuration.BundleBinding.Content)
	if err != nil {
		t.Fatal(err)
	}
	var bundleBinding run.BundleBindingV1
	if err := json.Unmarshal(bindingBytes, &bundleBinding); err != nil {
		t.Fatal(err)
	}
	if fresh {
		if resolutionV8.TargetCatalogSource != catalog.TargetCatalogSourceVerifiedFixture || resolutionV8.FixtureExecutionBinding == nil || resolutionV8.FixtureExecutionBinding.TargetCatalogRef != resolutionV8.SelectedTargetCatalogRef || resolutionV8.FixtureExecutionBinding.ManifestRef != bundleBinding.ManifestRef || resolutionV8.FixtureExecutionBinding.BehaviorIdentity != catalog.ManagedFixtureBehaviorIdentityV1 {
			t.Fatalf("v8 fixture authority resolution=%#v binding=%#v", resolutionV8, bundleBinding)
		}
	} else if resolution.TargetCatalogSource != catalog.TargetCatalogSourceVerifiedFixture || resolution.FixtureExecutionBinding == nil || resolution.FixtureExecutionBinding.TargetCatalogRef != resolution.SelectedTargetCatalogRef || resolution.FixtureExecutionBinding.ManifestRef != bundleBinding.ManifestRef || resolution.FixtureExecutionBinding.BehaviorIdentity != catalog.ManagedFixtureBehaviorIdentityV1 {
		t.Fatalf("fixture authority resolution=%#v binding=%#v", resolution, bundleBinding)
	}
	attempts := 0
	observations := 0
	requests := 0
	for _, step := range state.Steps {
		for _, ref := range step.Inputs {
			if ref.ArtifactType != request.ExecutorRequestSchemaV7 && ref.ArtifactType != request.ExecutorRequestSchemaV8 {
				continue
			}
			requests++
			data, readErr := reader.ReadBlob(ref.Content)
			if readErr != nil {
				t.Fatal(readErr)
			}
			var target catalog.ResolvedTarget
			var resolutionRef store.ContentRef
			var fixtureBinding *catalog.FixtureExecutionBindingV1
			var decodeErr error
			if ref.ArtifactType == request.ExecutorRequestSchemaV8 {
				var envelope request.ExecutorRequestV8
				envelope, decodeErr = request.DecodeExecutorRequestV8(data)
				target, resolutionRef, fixtureBinding = envelope.Target, envelope.ConfigurationResolutionRef, envelope.FixtureExecutionBinding
			} else {
				var envelope request.ExecutorRequestV7
				envelope, decodeErr = request.DecodeExecutorRequestV7(data)
				target, resolutionRef, fixtureBinding = envelope.Target, envelope.ConfigurationResolutionRef, envelope.FixtureExecutionBinding
			}
			if decodeErr != nil || resolutionRef != state.Configuration.Resolution.Content || fixtureBinding == nil {
				t.Fatalf("fixture request=%s err=%v", data, decodeErr)
			}
			if fresh {
				if ref.ArtifactType != request.ExecutorRequestSchemaV8 || *fixtureBinding != *resolutionV8.FixtureExecutionBinding || run.ValidateFixtureExecutionClosureV8(resolutionV8, bundleBinding, target, fixtureBinding) != nil {
					t.Fatalf("v8 fixture request is not closed against captured resolution: %s", data)
				}
			} else if *fixtureBinding != *resolution.FixtureExecutionBinding || run.ValidateFixtureExecutionClosure(resolution, bundleBinding, target, fixtureBinding) != nil {
				t.Fatalf("fixture request=%s err=%v", data, decodeErr)
			}
		}
		for _, ref := range step.Attempts {
			data, readErr := reader.ReadBlob(ref.Content)
			if readErr != nil {
				t.Fatal(readErr)
			}
			switch ref.ArtifactType {
			case run.InferenceProcessArtifactV2:
				attempts++
				var process struct {
					Evidence inference.AttemptEvidenceV2 `json:"evidence"`
					Process  json.RawMessage             `json:"process"`
				}
				if err := json.Unmarshal(data, &process); err != nil || process.Evidence.Identity.Kind != inference.FixtureProcessKindV2 || !process.Evidence.Marker || process.Evidence.Outcome != inference.OutcomeAccepted || process.Evidence.Submission.RecordState != inference.RecordValid || process.Evidence.Submission.AdmissionResult != inference.AdmissionAccepted || process.Evidence.Submission.RecordSHA256 == "" || process.Evidence.Submission.SubmissionSHA256 == "" || len(process.Process) != 0 {
					t.Fatalf("process=%s err=%v", data, err)
				}
			case run.InferenceObservationArtifactV2:
				observations++
				var observation inference.WrapperObservationV2
				if err := json.Unmarshal(data, &observation); err != nil || observation.ExecutorKind != inference.WiringInProcessFixture || observation.OperationOutcome != "succeeded" || observation.Availability != "provider_content" {
					t.Fatalf("observation=%s err=%v", data, err)
				}
			}
		}
	}
	if attempts == 0 || observations != attempts || requests != attempts {
		t.Fatalf("managed request/process/observation counts=%d/%d/%d", requests, attempts, observations)
	}
	if state.Configuration.Resolution.ArtifactType != run.ConfigurationResolutionArtifactV6 && state.Configuration.Resolution.ArtifactType != run.ConfigurationResolutionArtifactV8 {
		t.Fatalf("configuration resolution=%#v", state.Configuration.Resolution)
	}
	for _, forbidden := range []string{"/forbidden/external-client", "mcp_stdio"} {
		stateBytes, err := testProjectedStateBytes(runDir)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(stateBytes), forbidden) {
			t.Fatalf("managed state contains forbidden external authority %q", forbidden)
		}
	}
}
