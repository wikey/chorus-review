package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

func TestSuccessorOracleKeepsPredecessorEvidenceAndSelectsOnlyV2(t *testing.T) {
	for path, want := range map[string]string{
		"schemas/generation/review-response-v1.shared.schema.json": "b21e0af2384155e480a14b7cf89838a1db410aaf027f1246526e882a7e899ade",
		"schemas/review-response-v1.schema.json":                   "1f4efd85d497e5faa4956d01d7dee3ec85bfea90b0ebb347603511d5686a819f",
	} {
		data, err := os.ReadFile(cliProductPath(t, path))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != want {
			t.Fatalf("%s changed", path)
		}
	}
	profiles, err := os.ReadFile(cliProductPath(t, "packaging/assets/review-profiles.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	focuses, err := os.ReadFile(cliProductPath(t, "packaging/assets/focuses.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	contracts, err := os.ReadFile(cliProductPath(t, "internal/catalog/generation_contracts.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(profiles), "persona-instruction, prompt_version: 1.0.0") || strings.Contains(string(focuses), "prompt_version: 1.0.0") || !strings.Contains(string(contracts), "review-response-v1-shared-v2") {
		t.Fatal("active selector retained predecessor construction")
	}
}

// Fresh v8 verifies real multi-member Options/choice/report/archive, while
// edited user Review bindings have their own exact v8 request assertion.
func TestContrastoNativeJourneyAndSeparateEditedReviewRequest(t *testing.T) {
	testNativeManagedJourneys(t, []string{"contrasto-fixture"})
	t.Run("edited-user-review-request", TestEditedUserSemanticsRunThroughVerifiedFixtureTargets)
}

// A fresh installed v8 journey and independent customized Review-only v3
// identity cut replace the predecessor v2 profile-version-23 exemplar.
func TestContrastoNativeJourneyAndSeparateCustomReviewOnlyIdentity(t *testing.T) {
	testNativeManagedJourneys(t, []string{"contrasto-fixture"})
	t.Run("custom-review-only-identity", TestIDOnlyReviewOnlyInitialV8Root)
}

func TestCustomProfileFallbackToleranceAndOrderedTargetsGovernCLIExecution(t *testing.T) {
	root := t.TempDir()
	helper := filepath.Join(t.TempDir(), "fakeclient")
	build := exec.Command("go", "build", "-o", helper, "../inference/testdata/fakeclient")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fixture client: %v\n%s", err, output)
	}
	launchCounter := filepath.Join(root, "fakeclient-launches")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", launchCounter)
	primaryWrapper := filepath.Join(root, "primary-before-initialize")
	if err := os.WriteFile(primaryWrapper, []byte("#!/bin/sh\nexport CHORUS_FIXTURE_FAIL_BEFORE_INITIALIZE=1\nexec "+strconv.Quote(helper)+" \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	targetCatalog := fmt.Sprintf(`catalog_version: 4
clients:
  - client_ref: fallback-unavailable-client
    wiring_kind: mcp_stdio
    client_executable_path: %s
    client_declared_controls: {}
    submission_wiring:
      stdin_source: executor_request
      argv: ["{client_executable}", "{mcp_config}"]
      mcp_config:
        mcpServers:
          chorus:
            command: "{server_binary}"
            args: ["mcp-submit", "{evidence_dir}", "{nonce}", "{schema_sha256}", "{lifetime_ms}"]
    limits: {timeout_ms: 20000, term_grace_ms: 200, max_stdout_bytes: 1048576, max_stderr_bytes: 1048576}
    client_options: {}
  - client_ref: fallback-healthy-client
    wiring_kind: mcp_stdio
    client_executable_path: %s
    client_declared_controls: {}
    submission_wiring:
      stdin_source: executor_request
      argv: ["{client_executable}", "{mcp_config}"]
      mcp_config:
        mcpServers:
          chorus:
            command: "{server_binary}"
            args: ["mcp-submit", "{evidence_dir}", "{nonce}", "{schema_sha256}", "{lifetime_ms}"]
    limits: {timeout_ms: 20000, term_grace_ms: 200, max_stdout_bytes: 1048576, max_stderr_bytes: 1048576}
    client_options: {}
aliases:
  - alias: fallback-primary
    realization: {client_ref: fallback-unavailable-client, model: fixture-unavailable-v2, model_options: {temperature: 0, max_output_tokens: 4096}, supported_projection_refs: [review-response-v1-shared-v2], dispatch_options: {same_prefix_follower_offset_ms: 5}}
  - alias: fallback-secondary
    realization: {client_ref: fallback-healthy-client, model: fixture-healthy-v2, model_options: {temperature: 0, max_output_tokens: 4096}, supported_projection_refs: [review-response-v1-shared-v2], dispatch_options: {same_prefix_follower_offset_ms: 5}}
`, primaryWrapper, helper)
	configPath := installReviewOnlyV3UserFixture(t, root, targetCatalog)
	profiles := `catalog_version: 4
profiles:
  - profile_id: custom-fallback
    plan_support: {goal_contract: optional, project_guidance: optional}
    review_chorus:
      roles:
        - role_id: reviewer
          instruction: Review the configured fallback chain.
          ordered_inference_targets: [fallback-primary, fallback-secondary]
      required_roles: [reviewer]
      min_successful_roles: 1
      automatic_fallback_tolerance: 1
      max_parallel_calls: 1
    prompt_refs:
      persona: {prompt_id: persona-instruction}
      review: {prompt_id: plan-review-aria}
      review_control_display: {prompt_id: review-control-display}
`
	if err := os.WriteFile(filepath.Join(filepath.Dir(configPath), "profiles.yaml"), []byte(profiles), 0o600); err != nil {
		t.Fatal(err)
	}
	activateInstalledTestBundle(t)
	reviewBundle := writeManagedFixtureReviewBundle(t, root)
	observed, _ := captureBoundaryProgress(t.Context(), []string{"sing", "--profile", "custom-fallback", "--focus", "implementation-readiness", "--review-bundle", reviewBundle}, true, nil)
	if runtime.GOOS == "darwin" {
		assertNativeFallbackRemainsGated(t, observed.Exit, []byte(observed.Stdout), observed.Stderr, launchCounter)
		return
	}
	const fallbackProgress = "Implementation Readiness · custom-fallback\n\n" +
		"Review · 1 call planned\n  reviewer — fallback-primary\n\n" +
		"1/1 settled · reviewer — no response admitted\n\n" +
		"Review · Configured fallback · 1 call planned\n  reviewer — fallback-secondary\n" +
		"1/1 settled · reviewer — response accepted\n\n" +
		"Review complete · responses accepted for 1 of 1 role\nRun complete\n"
	if observed.Exit != 0 || observed.Stderr != fallbackProgress || !strings.HasSuffix(observed.Stdout, "}\n") {
		t.Fatalf("fallback streams: %+v want stderr %q", observed, fallbackProgress)
	}
	validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", []byte(observed.Stdout))
	var result struct {
		Run    string `json:"run"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(observed.Stdout), &result); err != nil || result.Run == "" || result.Status != "terminal" {
		t.Fatalf("fallback result=%s err=%v", observed.Stdout, err)
	}
	state := readState(t, result.Run)
	if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatal("same invocation failed to publish the factual Review closure")
	}
	reader, _, err := store.OpenReader(result.Run)
	if err != nil {
		t.Fatal(err)
	}
	resolutionBytes, err := reader.ReadBlob(state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	resolution, err := runpkg.DecodeConfigurationResolutionV8(resolutionBytes)
	if err != nil || resolution.SemanticSourceClass != catalog.SemanticSourceUser || resolution.TargetCatalogSource != catalog.TargetCatalogSourceUser || resolution.FixtureExecutionBinding != nil || resolution.EffectiveProfile.ProfileID != "custom-fallback" || resolution.EffectiveProfile.AutomaticFallbackTolerance != 1 || len(resolution.ResolvedRoles) != 1 || strings.Join(resolution.ResolvedRoles[0].OrderedTargetAliases, ",") != "fallback-primary,fallback-secondary" || strings.Join(resolution.ResolvedRoles[0].OrderedTargetRefs, ",") != "fallback-primary,fallback-secondary" {
		t.Fatalf("fallback v8 resolution=%#v err=%v", resolution, err)
	}
	countBytes, err := os.ReadFile(launchCounter)
	if err != nil || string(countBytes) != "call\ncall\n" {
		t.Fatalf("fallback launches=%q err=%v", countBytes, err)
	}
	for artifactType, want := range map[string]int{runpkg.AssignmentArtifactV1: 2, runpkg.AssignmentDecisionArtifactV1: 2, runpkg.AssignmentWaveArtifactV1: 2, runpkg.ParallelCallPlanArtifactV1: 2, request.ExecutorRequestSchemaV8: 2, runpkg.ReviewAttemptArtifactV3: 2, runpkg.InferenceProcessArtifactV2: 2, runpkg.InferenceObservationArtifactV2: 2} {
		if got := cliArtifactCount(state, artifactType); got != want {
			t.Fatalf("fallback artifact %s count=%d want=%d", artifactType, got, want)
		}
	}
	type fallbackProcess struct {
		Evidence inference.AttemptEvidenceV2
		Process  *inference.ProcessResultV2
	}
	processes := map[string]fallbackProcess{}
	var attempts []struct {
		TargetRef           string                 `json:"target_ref"`
		TargetPosition      int                    `json:"target_position"`
		ResolvedTarget      catalog.ResolvedTarget `json:"resolved_target"`
		PreInferenceFailure string                 `json:"pre_inference_failure"`
		Availability        string                 `json:"availability"`
		ParseStatus         string                 `json:"parse_status"`
		FindingCount        int                    `json:"finding_count"`
	}
	reviewStep := cliStep(&state, "review")
	if reviewStep == nil {
		t.Fatal("custom fallback run omitted Review step")
	}
	for _, ref := range reviewStep.Attempts {
		data, readErr := reader.ReadBlob(ref.Content)
		if readErr != nil {
			t.Fatal(readErr)
		}
		switch ref.ArtifactType {
		case runpkg.InferenceProcessArtifactV2:
			var process fallbackProcess
			if err := json.Unmarshal(data, &process); err != nil {
				t.Fatal(err)
			}
			processes[process.Evidence.Profile.ClientRef] = process
		case runpkg.ReviewAttemptArtifactV3:
			var attempt struct {
				TargetRef           string                 `json:"target_ref"`
				TargetPosition      int                    `json:"target_position"`
				ResolvedTarget      catalog.ResolvedTarget `json:"resolved_target"`
				PreInferenceFailure string                 `json:"pre_inference_failure"`
				Availability        string                 `json:"availability"`
				ParseStatus         string                 `json:"parse_status"`
				FindingCount        int                    `json:"finding_count"`
			}
			if err := json.Unmarshal(data, &attempt); err != nil {
				t.Fatal(err)
			}
			attempts = append(attempts, attempt)
		}
	}
	primary, secondary := processes["fallback-unavailable-client"], processes["fallback-healthy-client"]
	if len(processes) != 2 || primary.Process == nil || !primary.Process.Started || primary.Process.ExitCode == nil || *primary.Process.ExitCode != 1 || primary.Evidence.Identity.Kind != "external" || primary.Evidence.Identity.RegisteredPath != primaryWrapper || primary.Evidence.Marker || primary.Evidence.Submission.RecordState != inference.RecordAbsent || primary.Evidence.Outcome != inference.OutcomeWiringFailure {
		t.Fatalf("primary fallback process=%#v", primary)
	}
	if secondary.Process == nil || !secondary.Process.Started || secondary.Evidence.Identity.Kind != "external" || secondary.Evidence.Identity.RegisteredPath != helper || !secondary.Evidence.Marker || secondary.Evidence.Submission.RecordState != inference.RecordValid || secondary.Evidence.Submission.AdmissionResult != inference.AdmissionAccepted || secondary.Evidence.Outcome != inference.OutcomeAccepted || primary.Evidence.Identity.ExecutableSHA256 == "" || primary.Evidence.Identity.ExecutableSHA256 == secondary.Evidence.Identity.ExecutableSHA256 || primary.Evidence.Profile.SubmissionWiringSHA256 != secondary.Evidence.Profile.SubmissionWiringSHA256 {
		t.Fatalf("secondary fallback process=%#v", secondary)
	}
	if len(attempts) != 2 || attempts[0].TargetRef != "fallback-primary" || attempts[0].TargetPosition != 0 || attempts[0].PreInferenceFailure != inference.OutcomeWiringFailure || attempts[0].Availability != "other_failure" || attempts[0].ParseStatus != "absent" || attempts[1].TargetRef != "fallback-secondary" || attempts[1].TargetPosition != 1 || attempts[1].PreInferenceFailure != "" || attempts[1].Availability != "provider_content" || attempts[1].ParseStatus != "parsed" || attempts[1].FindingCount != 1 {
		t.Fatalf("fallback attempts=%#v", attempts)
	}
	assignments := make([]runpkg.AssignmentV1, len(state.AssignmentExecution.Assignments))
	for index, entry := range state.AssignmentExecution.Assignments {
		data, readErr := reader.ReadBlob(entry.AssignmentArtifactRef)
		if readErr != nil || json.Unmarshal(data, &assignments[index]) != nil {
			t.Fatalf("assignment %d=%s err=%v", index, data, readErr)
		}
	}
	if len(assignments) != 2 {
		t.Fatalf("fallback assignments=%#v", assignments)
	}
	first, second := assignments[0], assignments[1]
	if first.AutomaticTargetPosition == nil || *first.AutomaticTargetPosition != 0 || first.FallbackToleranceLimit != 1 || first.FallbackUnitsConsumed != 0 || first.FallbackUnitsRemaining != 1 || first.PredecessorAssignmentRef != nil || first.AdvanceCause != "" || second.AutomaticTargetPosition == nil || *second.AutomaticTargetPosition != 1 || second.FallbackUnitsConsumed != 1 || second.FallbackUnitsRemaining != 0 || second.PredecessorAssignmentRef == nil || *second.PredecessorAssignmentRef != first.AssignmentRef || second.AdvanceCause != "automatic" || second.AdvanceTrigger != inference.OutcomeWiringFailure || first.FallbackChainRef == nil || second.FallbackChainRef == nil || *first.FallbackChainRef != *second.FallbackChainRef {
		t.Fatalf("fallback assignments=%#v", assignments)
	}
	if state.AssignmentExecution.Assignments[0].Status != "superseded" || state.AssignmentExecution.Assignments[1].Status != "selected" || state.AssignmentExecution.Assignments[1].SelectedTargetRef != "fallback-secondary" {
		t.Fatalf("fallback assignment states=%#v", state.AssignmentExecution.Assignments)
	}
}

func assertNativeFallbackRemainsGated(t *testing.T, code int, stdout []byte, stderr, launchCounter string) {
	t.Helper()
	var result struct {
		Run     string `json:"run"`
		Outcome string `json:"outcome"`
	}
	if err := json.Unmarshal(stdout, &result); err != nil || code != 1 || result.Outcome != "failed" || result.Run == "" || !strings.Contains(stderr, "native_scoped_advancement_unestablished") {
		t.Fatalf("expected scoped capacity refusal, got %d %+v: %s (%v)", code, result, stderr, err)
	}
	count, err := os.ReadFile(launchCounter)
	if err != nil || string(count) != "call\n" {
		t.Fatalf("configured fallback crossed an unsettled native boundary: %q %v", count, err)
	}
	reader, _, err := store.OpenReader(result.Run)
	if err != nil {
		t.Fatal(err)
	}
	log, err := runpkg.ReadReducedRunLogV2(reader, result.Run)
	if err != nil || log.FirstUnreadable != nil || len(log.State.Attempts) != 1 || len(log.State.AssignmentExecution.Assignments) != 1 {
		t.Fatalf("expected only the original admitted assignment and attempt: %v %+v", err, log.FirstUnreadable)
	}
	state := readState(t, result.Run)
	resolution, err := reader.ReadBlob(state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	captured, err := runpkg.DecodeConfigurationResolutionV8(resolution)
	if err != nil || captured.EffectiveProfile.AutomaticFallbackTolerance != 1 || len(captured.ResolvedRoles) != 1 || strings.Join(captured.ResolvedRoles[0].OrderedTargetRefs, ",") != "fallback-primary,fallback-secondary" {
		t.Fatalf("fallback must be configured and ordered for this refusal: %v", err)
	}
}

func TestCustomIdentityVariantsRejectBeforeStorageOrInference(t *testing.T) {
	activateInstalledTestBundle(t)
	for _, test := range []struct {
		name    string
		fixture bool
		mutate  func(*testing.T, string)
	}{
		{name: "duplicate ID", fixture: true, mutate: func(t *testing.T, root string) {
			path := filepath.Join(root, "prompts.yaml")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			data = append(data, []byte("  - prompt_id: custom-persona\n    prompt_version: 7\n    file: prompts/custom-persona.md\n")...)
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "missing prompt mapping", fixture: true, mutate: func(t *testing.T, root string) {
			path := filepath.Join(root, "prompts.yaml")
			data, _ := os.ReadFile(path)
			data = bytes.Replace(data, []byte("  - prompt_id: custom-grouping\n    prompt_version: 7\n    file: prompts/custom-grouping.md\n"), nil, 1)
			_ = os.WriteFile(path, data, 0o600)
		}},
		{name: "empty prompt", fixture: true, mutate: func(t *testing.T, root string) {
			if err := os.WriteFile(filepath.Join(root, "prompts", "custom-review.md"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "reserved fixture suffix", fixture: true, mutate: func(t *testing.T, root string) {
			for _, name := range []string{"profiles.yaml", "prompts.yaml"} {
				path := filepath.Join(root, name)
				data, _ := os.ReadFile(path)
				data = bytes.ReplaceAll(data, []byte("custom-persona"), []byte("custom-persona-fixture"))
				_ = os.WriteFile(path, data, 0o600)
			}
		}},
		{name: "invalid profile composition", fixture: true, mutate: func(t *testing.T, root string) {
			path := filepath.Join(root, "profiles.yaml")
			data, _ := os.ReadFile(path)
			data = bytes.Replace(data, []byte("    size: 2\n"), []byte("    size: 3\n"), 1)
			_ = os.WriteFile(path, data, 0o600)
		}},
		{name: "absent target ref", fixture: true, mutate: func(t *testing.T, root string) {
			path := filepath.Join(root, "profiles.yaml")
			data, _ := os.ReadFile(path)
			data = bytes.Replace(data, []byte("systems-architect-primary"), []byte("absent-custom-target"), 1)
			_ = os.WriteFile(path, data, 0o600)
		}},
		{name: "unsupported projection", mutate: func(t *testing.T, root string) {
			path := filepath.Join(root, "target-catalog.yaml")
			data, _ := os.ReadFile(path)
			const all = "review-response-v1-shared-v2, grouping-response-v1-shared, framing-ballot-response-v1-shared, option-candidates-response-v1-shared, option-candidates-implicit-shared.v1, option-candidates-framed-general-shared.v1, option-candidates-framed-assigned-shared.v1, option-evaluations-response-v1-shared"
			data = bytes.ReplaceAll(data, []byte(all), []byte("review-response-v1-shared-v2"))
			_ = os.WriteFile(path, data, 0o600)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			reviewBundle := writeManagedFixtureReviewBundle(t, root)
			configRoot, _ := installCustomCLIConfiguration(t, root)
			test.mutate(t, configRoot)
			args := []string{"sing", "--profile", "custom-chorus", "--focus", "custom-design", "--review-bundle", reviewBundle}
			if test.fixture {
				args = append(args, "--catalog", "fixture")
			}
			var stdout, stderr bytes.Buffer
			if code := Run(context.Background(), args, &stdout, &stderr); code != 1 {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
			if _, err := os.Stat(filepath.Join(root, "storage")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("invalid custom configuration created storage: %v", err)
			}
			if _, err := os.Stat(filepath.Join(configRoot, "external-launched")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("invalid custom configuration launched inference: %v", err)
			}
		})
	}
}

func TestInvalidMaxParallelCallsRejectBeforeStorageOrInference(t *testing.T) {
	activateInstalledTestBundle(t)
	helper := filepath.Join(t.TempDir(), "finite-client")
	build := exec.Command("go", "build", "-o", helper, "../inference/testdata/fakeclient")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build finite marker client: %v\n%s", err, output)
	}
	const valid = "      max_parallel_calls: 3"
	for _, test := range []struct{ name, replacement string }{
		{"valid control", valid},
		{"negative", "      max_parallel_calls: -1"},
		{"fractional", "      max_parallel_calls: 1.5"},
		{"quoted", `      max_parallel_calls: "1"`},
		{"explicit quoted int", `      max_parallel_calls: !!int "1"`},
		{"string", "      max_parallel_calls: unlimited"},
		{"null", "      max_parallel_calls: null"},
		{"overflow", "      max_parallel_calls: 999999999999999999999999999999999999"},
		{"malformed", "      max_parallel_calls: ["},
		{"omitted", ""},
		{"duplicate", valid + "\n      max_parallel_calls: 4"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			reviewBundle := writeManagedFixtureReviewBundle(t, root)
			launch := filepath.Join(root, "external-launched")
			trap := filepath.Join(root, "external-client-trap")
			if err := os.WriteFile(trap, []byte("#!/bin/sh\nprintf launched > '"+launch+"'\nexport CHORUS_FIXTURE_FAIL_BEFORE_INITIALIZE=1\nexec '"+helper+"' \"$@\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			config := installReviewOnlyV3UserFixture(t, root, directCatalogYAML(trap, []string{"generalist-primary"}))
			profile := `catalog_version: 4
profiles:
  - profile_id: custom-chorus
    plan_support: {goal_contract: optional, project_guidance: optional}
    review_chorus:
      roles:
        - {role_id: generalist, instruction: Review the supplied plan., ordered_inference_targets: [generalist-primary]}
      required_roles: [generalist]
      min_successful_roles: 1
      automatic_fallback_tolerance: 0
      max_parallel_calls: 3
    prompt_refs:
      persona: {prompt_id: persona-instruction}
      review: {prompt_id: plan-review-aria}
      review_control_display: {prompt_id: review-control-display}
`
			profileBytes := bytes.Replace([]byte(profile), []byte(valid), []byte(test.replacement), 1)
			if bytes.Equal(profileBytes, []byte(profile)) && test.replacement != valid {
				t.Fatal("capacity fixture did not change its valid control")
			}
			if err := os.WriteFile(filepath.Join(filepath.Dir(config), "profiles.yaml"), profileBytes, 0600); err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), []string{"sing", "--profile", "custom-chorus", "--focus", "implementation-readiness", "--review-bundle", reviewBundle}, &stdout, &stderr)
			if test.replacement == valid {
				if code != 0 || decodeResult(t, stdout.Bytes())["run"] == nil {
					t.Fatalf("valid profile control code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
				}
				if _, err := os.Stat(launch); err != nil {
					t.Fatalf("valid control did not reach its captured target: %v", err)
				}
				return
			}
			if code != 1 || !strings.Contains(stderr.String(), `configuration_decode_failed input_kind="profile_catalog"`) {
				t.Fatalf("invalid profile capacity code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
			}
			if _, err := os.Stat(filepath.Join(root, "storage")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("invalid capacity created storage: %v", err)
			}
			if _, err := os.Stat(launch); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("invalid capacity launched inference: %v", err)
			}
		})
	}
}

type customCLIPrompt struct {
	kind catalog.PromptKind
	id   string
}

var customCLIPrompts = []customCLIPrompt{
	{catalog.PromptKindPersona, "custom-persona"},
	{catalog.PromptKindReview, "custom-review"},
	{catalog.PromptKindFocus, "custom-focus"},
	{catalog.PromptKindReviewControlDisplay, "custom-review-control"},
	{catalog.PromptKindGrouping, "custom-grouping"},
	{catalog.PromptKindFramingBallot, "custom-ballot"},
	{catalog.PromptKindDecisionFrameDisplay, "custom-decision-frame"},
	{catalog.PromptKindOptionGeneration, "custom-option-generation"},
	{catalog.PromptKindOptionEvaluation, "custom-option-evaluation"},
	{catalog.PromptKindOptionChoiceDisplay, "custom-option-choice"},
	{catalog.PromptKindImplementationDispositionDisplay, "custom-implementation-disposition"},
	{catalog.PromptKindTerminalResponseDisplay, "custom-terminal-response"},
}

func installCustomCLIConfiguration(t *testing.T, root string) (string, map[catalog.PromptKind][]byte) {
	t.Helper()
	launchMarker := filepath.Join(cliFixtureConfigRoot(root), "external-launched")
	trap := filepath.Join(root, "external-client-trap")
	if err := os.WriteFile(trap, []byte("#!/bin/sh\nprintf launched > '"+launchMarker+"'\nexit 99\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := installUserConfig(t, root, directCatalogYAML(trap, []string{"generalist-primary", "systems-architect-primary"}))
	configRoot := filepath.Dir(configPath)
	profiles := `catalog_version: 2
profiles:
  - profile_id: custom-chorus
    version: 23
    plan_support:
      goal_contract: optional
      project_guidance: optional
    review_chorus:
      roles:
        - role_id: custom-architect
          instruction: Review the custom architecture boundary.
          ordered_inference_targets: [systems-architect-primary]
        - role_id: custom-pragmatist
          instruction: Review the smallest custom implementation.
          ordered_inference_targets: [generalist-primary]
      required_roles: [custom-architect, custom-pragmatist]
      min_successful_roles: 2
      automatic_fallback_tolerance: 1
      max_parallel_calls: 3
    framing_chorus:
      grouping_role: custom-architect
      size: 2
      required_roles: [custom-architect, custom-pragmatist]
      member_ballot_limits: {max_major_effort_selections: 2, max_boundary_amendments: 1}
      max_parallel_calls: 2
    options_chorus:
      roles: [custom-architect, custom-pragmatist]
      generation_context: framed_general
      max_candidates_per_member: 2
      max_parallel_calls: 4
    posture: {option_mode: cross_scored}
    prompt_refs:
      persona: {prompt_id: custom-persona, prompt_version: 7}
      review: {prompt_id: custom-review, prompt_version: 7}
      review_control_display: {prompt_id: custom-review-control, prompt_version: 7}
      grouping: {prompt_id: custom-grouping, prompt_version: 7}
      framing_ballot: {prompt_id: custom-ballot, prompt_version: 7}
      decision_frame_display: {prompt_id: custom-decision-frame, prompt_version: 7}
      option_generation: {prompt_id: custom-option-generation, prompt_version: 7}
      option_evaluation: {prompt_id: custom-option-evaluation, prompt_version: 7}
      option_choice_display: {prompt_id: custom-option-choice, prompt_version: 7}
      implementation_disposition_display: {prompt_id: custom-implementation-disposition, prompt_version: 7}
      terminal_response_display: {prompt_id: custom-terminal-response, prompt_version: 7}
`
	focuses := `catalog_version: 1
focuses:
  - focus_id: custom-design
    version: 1
    review_prompt_ref: {prompt_id: custom-focus, prompt_version: 7}
    required_artifact_roles: [spec, plan]
    optional_artifact_roles: [constitution]
`
	if err := os.WriteFile(filepath.Join(configRoot, "profiles.yaml"), []byte(profiles), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configRoot, "focuses.yaml"), []byte(focuses), 0o600); err != nil {
		t.Fatal(err)
	}
	var promptCatalog strings.Builder
	promptCatalog.WriteString("prompt_catalog_version: 1\nprompts:\n")
	markers := make(map[catalog.PromptKind][]byte, len(customCLIPrompts))
	for _, prompt := range customCLIPrompts {
		file := prompt.id + ".md"
		fmt.Fprintf(&promptCatalog, "  - prompt_id: %s\n    prompt_version: 7\n    file: prompts/%s\n", prompt.id, file)
		marker := []byte("CUSTOM_PROMPT_" + strings.ToUpper(string(prompt.kind)) + "\n")
		markers[prompt.kind] = marker
		if err := os.WriteFile(filepath.Join(configRoot, "prompts", file), marker, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(configRoot, "prompts.yaml"), []byte(promptCatalog.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return configRoot, markers
}
