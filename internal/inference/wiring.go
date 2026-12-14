package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Wiring placeholders substituted into the profile's argv and MCP
// configuration templates. Exact flags and shapes are launch-profile bytes
// (configuration evidence), never product source constants.
const (
	placeholderClientExecutable = "{client_executable}"
	placeholderServerBinary     = "{server_binary}"
	placeholderEvidenceDir      = "{evidence_dir}"
	placeholderWorkDir          = "{work_dir}"
	placeholderNonce            = "{nonce}"
	placeholderSchemaSHA256     = "{schema_sha256}"
	placeholderLifetimeMS       = "{lifetime_ms}"
	placeholderMCPConfig        = "{mcp_config}"
	placeholderPromptFile       = "{prompt_file}"
	placeholderForwarderShim    = "{forwarder_shim}"
)

const (
	mcpConfigFileName    = "chorus-mcp-config.json"
	promptFileName       = "rendered-prompt.txt"
	FixtureProcessKindV2 = "fixture"
)

// AttemptSpec is one dispatch through the submission boundary.
type AttemptSpec struct {
	Profile           LaunchProfile
	ProfileEvidence   ProfileEvidence
	ProfileEvidenceV2 ProfileEvidenceV2
	Target            SeamTarget
	SchemaBytes       []byte
	RenderedPrompt    []byte
	EnvelopeBytes     []byte
	// ServerBinary names the caller-owned product submission handler, not a
	// profile-selected third-party command. Product dispatch supplies itself.
	ServerBinary   string
	ForwarderShim  string
	AttemptRoot    string
	FixtureContent []byte
	// FixtureBuild is an internal, finite synchronous fixture operation. It is
	// fixture-only and exclusive with prebuilt content, never configuration.
	FixtureBuild func() ([]byte, error) `json:"-"`
	nativeRecipe *nativeRecipePreparation
}

// AttemptResult is the complete mechanical outcome of one attempt.
type AttemptResult struct {
	Attempt      Attempt
	Process      *ProcessResult
	Admitted     AdmittedSubmission
	Evidence     AttemptEvidence
	Outcome      string
	MCPConfig    []byte
	RenderedArgv []string
}

// AttemptResultV2 is the successor result with closed telemetry-free evidence.
type AttemptResultV2 struct {
	Cleanup          CleanupObservation        `json:"-"`
	CleanupDone      <-chan CleanupObservation `json:"-"`
	RecipeAssessment *LaunchAssessment         `json:"-"`
	// Scoped supervision is a live join observation. It is independent of
	// receipt adoption and never satisfies Cleanup.Established.
	ScopedSupervisionJoined bool `json:"-"`
	Attempt                 Attempt
	Process                 *ProcessResultV2
	Admitted                AdmittedSubmission
	Evidence                AttemptEvidenceV2
	Outcome                 string
	MCPConfig               []byte
	RenderedArgv            []string
}

func (spec AttemptSpec) placeholders(attempt Attempt, mcpConfigPath, promptPath string) map[string]string {
	return map[string]string{
		placeholderClientExecutable: spec.Profile.ClientExecutablePath,
		placeholderServerBinary:     spec.ServerBinary,
		placeholderEvidenceDir:      attempt.EvidenceDir,
		placeholderWorkDir:          attempt.ClientWorkDir,
		placeholderNonce:            attempt.Nonce,
		placeholderSchemaSHA256:     attempt.GenerationSchemaSHA256,
		placeholderLifetimeMS:       strconv.FormatInt(timingForAdmittedLimits(spec.Profile.Limits).operationMS, 10),
		placeholderMCPConfig:        mcpConfigPath,
		placeholderPromptFile:       promptPath,
		placeholderForwarderShim:    spec.ForwarderShim,
	}
}

func substitute(value any, placeholders map[string]string) any {
	switch typed := value.(type) {
	case string:
		out := typed
		for key, replacement := range placeholders {
			out = strings.ReplaceAll(out, key, replacement)
		}
		return out
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			result[index] = substitute(item, placeholders)
		}
		return result
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, item := range typed {
			result[key] = substitute(item, placeholders)
		}
		return result
	default:
		return value
	}
}

func renderArgv(wiring map[string]any, placeholders map[string]string) ([]string, error) {
	raw, ok := wiring["argv"].([]any)
	if !ok || len(raw) == 0 {
		return nil, errors.New("submission_wiring.argv template is required")
	}
	argv := make([]string, len(raw))
	for index, item := range raw {
		text, ok := substitute(item, placeholders).(string)
		if !ok || text == "" && index == 0 {
			return nil, errors.New("invalid submission_wiring.argv entry")
		}
		argv[index] = text
	}
	return argv, nil
}

// Native closure covers the local client lineage. Configured commands also
// need source-owned work characterization, even when all local processes exit.
// A joined no-start branch has no executed configured-server graph to establish.
func nativeAttemptCleanup(attemptID, clientRef string, attempted, startKnown, started, ownerComplete, withinBound, directoryClean bool, reason string) CleanupObservation {
	if !attempted {
		return NoLaunchCleanup(attemptID)
	}
	if reason == "" {
		reason = "external_client_completion_unestablished"
	}
	observation := CleanupObservation{AttemptID: attemptID, ClientRef: clientRef, Reason: reason}
	if startKnown && ownerComplete && withinBound && directoryClean {
		observation.State = CleanupComplete
		if started {
			observation.Reason = "finite_client_owned_work_joined"
		} else {
			observation.Reason = "finite_selected_client_no_start_joined"
		}
	}
	return observation
}

func finiteMCPServerConfig(raw []byte, serverBinary string, attempt Attempt, limits Limits) bool {
	var config struct {
		Servers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&config) != nil || len(config.Servers) != 1 || decoder.Decode(new(any)) != io.EOF {
		return false
	}
	args := []string{"mcp-submit", attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256, strconv.Itoa(limits.TimeoutMS + limits.TermGraceMS)}
	for _, server := range config.Servers {
		return server.Command == serverBinary && slices.Equal(server.Args, args)
	}
	return false
}

// RunAttempt executes one complete attempt: gate, identity, wiring render,
// client launch, admission, precedence resolution, and evidence assembly.
func RunAttempt(ctx context.Context, spec AttemptSpec) (AttemptResult, error) {
	result := AttemptResult{}
	if len(spec.FixtureContent) > 0 && spec.Profile.WiringKind != WiringInProcessFixture {
		return result, errors.New("fixture content requires in-process fixture wiring")
	}
	if spec.ServerBinary == "" && spec.Profile.WiringKind != WiringInProcessFixture {
		return result, errors.New("server binary path is required")
	}
	attempt, err := PrepareAttempt(spec.AttemptRoot, spec.SchemaBytes)
	if err != nil {
		return result, err
	}
	result.Attempt = attempt
	evidence := AttemptEvidence{Profile: spec.ProfileEvidence}
	if gateErr := GateExecutablePath(spec.Profile); gateErr != nil {
		evidence.Outcome = OutcomeLaunchRefused
		result.Evidence = evidence
		result.Outcome = OutcomeLaunchRefused
		return result, nil
	}
	if spec.Profile.WiringKind == WiringInProcessFixture {
		evidence.Identity = FixtureIdentity()
	} else {
		identity, idErr := ObserveIdentity(spec.Profile.ClientExecutablePath)
		if idErr != nil {
			evidence.Outcome = OutcomeLaunchRefused
			result.Evidence = evidence
			result.Outcome = OutcomeLaunchRefused
			return result, nil
		}
		evidence.Identity = identity
	}
	switch spec.Profile.WiringKind {
	case WiringInProcessFixture:
		monotonic := time.Now().UnixNano()
		if err = WriteStartedMarker(attempt.EvidenceDir, attempt.Nonce, MCPProtocolRevision, true); err != nil {
			return result, err
		}
		if len(spec.FixtureContent) > 0 {
			if _, err = WriteSubmission(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256, spec.SchemaBytes, spec.FixtureContent, WriterControlledFixture, monotonic); err != nil && !errors.Is(err, ErrDuplicateSubmission) {
				return result, err
			}
		}
	case WiringMCPStdio, WiringPiExtension:
		promptPath := filepath.Join(attempt.ClientWorkDir, promptFileName)
		if err = os.WriteFile(promptPath, spec.RenderedPrompt, 0o600); err != nil {
			return result, err
		}
		mcpConfigPath := filepath.Join(attempt.ClientWorkDir, mcpConfigFileName)
		placeholders := spec.placeholders(attempt, mcpConfigPath, promptPath)
		if template, ok := spec.Profile.SubmissionWiring["mcp_config"]; ok {
			rendered, marshalErr := json.Marshal(substitute(template, placeholders))
			if marshalErr != nil {
				return result, marshalErr
			}
			if err = os.WriteFile(mcpConfigPath, rendered, 0o600); err != nil {
				return result, err
			}
			result.MCPConfig = rendered
			// The exact substituted configuration bytes are digest-recorded
			// attempt evidence (contract: mcp-submission-tool-v1).
			evidence.RenderedMCPConfig = rendered
			evidence.RenderedMCPConfigSHA256 = digestHex(rendered)
		}
		argv, argvErr := renderArgv(spec.Profile.SubmissionWiring, placeholders)
		if argvErr != nil {
			return result, argvErr
		}
		result.RenderedArgv = argv
		evidence.RenderedArgv = append([]string{}, argv...)
		evidence.RenderedArgvSHA256 = digestHex([]byte(strings.Join(argv, "\x00")))
		stdin := spec.RenderedPrompt
		if source, _ := spec.Profile.SubmissionWiring["stdin_source"].(string); source == "executor_request" {
			stdin = spec.EnvelopeBytes
		}
		process := LaunchClientWithStdin(ctx, argv, spec.Profile.Environment, attempt.ClientWorkDir, spec.Profile.Limits, stdin)
		result.Process = &process
		evidence.Process = &process
	default:
		return result, fmt.Errorf("unknown wiring kind %q", spec.Profile.WiringKind)
	}
	marker, revision := ReadStartedMarker(attempt.EvidenceDir, attempt.Nonce)
	evidence.Marker, evidence.Revision = marker, revision
	admitted, readErr := ReadRecord(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256)
	result.Admitted = admitted
	recordState := RecordValid
	switch {
	case errors.Is(readErr, ErrRecordAbsent):
		recordState = RecordAbsent
	case readErr != nil:
		recordState = RecordIncomplete
	}
	input := ResolutionInput{
		MarkerPresent:  marker,
		RecordState:    recordState,
		DuplicateCount: admitted.DuplicateCount,
		Admission:      admitted.AdmissionResult,
	}
	if result.Process != nil {
		input.TimeLimitExceeded = result.Process.TimeLimitExceeded
		input.AbnormalExit = result.Process.ExitSignal != "" || (result.Process.ExitCode != nil && *result.Process.ExitCode != 0)
	}
	evidence.Outcome = ResolveOutcome(input)
	clean, cleanupErr := VerifyWorkDirCleanup(attempt.ClientWorkDir)
	evidence.CleanupClean = clean && cleanupErr == nil
	result.Evidence = evidence
	result.Outcome = evidence.Outcome
	return result, nil
}

// RunAttemptV2 executes the additive successor path. It inherits the normal
// environment without observing it and closes cleanup before returning.
func RunAttemptV2(ctx context.Context, spec AttemptSpec) (AttemptResultV2, error) {
	return runAttemptV2(ctx, spec, PrepareAttempt)
}

func runAttemptV2(ctx context.Context, spec AttemptSpec, prepare func(string, []byte) (Attempt, error)) (result AttemptResultV2, err error) {
	return runAttemptV2WithNative(ctx, spec, prepare, runNativeOwned)
}

type nativeOwnedLauncher func(context.Context, []string, string, Limits, []byte, int, int, string, string) (nativeLaunchResult, error)

func runAttemptV2WithNative(ctx context.Context, spec AttemptSpec, prepare func(string, []byte) (Attempt, error), launch nativeOwnedLauncher) (result AttemptResultV2, err error) {
	result.Cleanup = NoLaunchCleanup("")
	result.Cleanup.ClientRef = spec.Profile.ClientRef
	if spec.nativeRecipe != nil && spec.Profile.WiringKind == WiringInProcessFixture {
		return result, errors.New("native recipe cannot describe an in-process fixture")
	}
	if spec.FixtureBuild != nil && (spec.Profile.WiringKind != WiringInProcessFixture || len(spec.FixtureContent) > 0) {
		return result, errors.New("fixture builder requires exclusive in-process fixture wiring")
	}
	if len(spec.FixtureContent) > 0 && spec.Profile.WiringKind != WiringInProcessFixture {
		return result, errors.New("fixture content requires in-process fixture wiring")
	}
	if spec.ServerBinary == "" && spec.Profile.WiringKind != WiringInProcessFixture {
		return result, errors.New("server binary path is required")
	}
	attempt, err := prepare(spec.AttemptRoot, spec.SchemaBytes)
	if err != nil {
		result.Cleanup = CleanupObservation{ClientRef: spec.Profile.ClientRef, Reason: "preparation_cleanup_unestablished"}
		return result, err
	}
	result.Attempt = attempt
	evidence := AttemptEvidenceV2{Profile: spec.ProfileEvidenceV2, Submission: SubmissionEvidenceV2{RecordState: RecordAbsent}, Identity: ProcessIdentityV2{Kind: FixtureProcessKindV2}}
	if spec.Profile.WiringKind != WiringInProcessFixture {
		evidence.EnvironmentMode = "inherited_unobserved"
		evidence.Identity = externalProcessIdentityV2(spec.Profile.ClientExecutablePath, nil)
	}
	clientStarted, externalJoined := false, false
	startKnown := true
	externalAttempted := false
	selectedOperationBound := time.Time{}
	externalReason := "external_client_completion_unestablished"
	defer func() {
		evidence.Cleanup = CleanupWorkDirV2(attempt.ClientWorkDir, []string{promptFileName, mcpConfigFileName})
		result.Evidence, result.Outcome = evidence, evidence.Outcome
		result.Cleanup = NoLaunchCleanup(attempt.Nonce)
		if spec.Profile.WiringKind == WiringInProcessFixture && clientStarted {
			result.Cleanup = CleanupObservation{AttemptID: attempt.Nonce, Reason: "fixture_cleanup_operation_bound_unestablished"}
			if cleanupWithinOperationDeadline(ctx, time.Now()) {
				result.Cleanup = CleanupObservation{State: CleanupComplete, AttemptID: attempt.Nonce, Reason: "finite_fixture_joined"}
			}
		} else if externalAttempted {
			withinBound := cleanupWithinOperationDeadline(ctx, time.Now()) && !selectedOperationBound.IsZero() && time.Now().Before(selectedOperationBound)
			result.Cleanup = nativeAttemptCleanup(attempt.Nonce, spec.Profile.ClientRef, true, startKnown, clientStarted, externalJoined, withinBound, evidence.Cleanup.Clean, externalReason)
		}
		if !evidence.Cleanup.Clean {
			result.Cleanup = CleanupObservation{AttemptID: attempt.Nonce, Reason: "directory_cleanup_unestablished"}
		}
		result.Cleanup.ClientRef = spec.Profile.ClientRef
		if spec.nativeRecipe == nil {
			observeCleanupBoundary(ctx, result.Cleanup)
		}
	}()
	if gateErr := GateExecutablePath(spec.Profile); gateErr != nil {
		evidence.Outcome = OutcomeLaunchRefused
		return result, nil
	}
	if spec.Profile.WiringKind != WiringInProcessFixture && spec.nativeRecipe == nil {
		identity, idErr := ObserveIdentity(spec.Profile.ClientExecutablePath)
		if idErr != nil {
			evidence.Outcome = OutcomeLaunchRefused
			return result, nil
		}
		evidence.Identity = externalProcessIdentityV2(spec.Profile.ClientExecutablePath, &identity)
	}
	timeLimitExceeded := false
	switch spec.Profile.WiringKind {
	case WiringInProcessFixture:
		monotonic := time.Now().UnixNano()
		if err = GuardCleanupStart(ctx, func() error {
			return WriteStartedMarker(attempt.EvidenceDir, attempt.Nonce, MCPProtocolRevision, true)
		}); err != nil {
			return result, err
		}
		clientStarted = true
		// Marker success starts this finite operation irrevocably. Join its
		// builder even if cancellation follows; keep generation outside the guard.
		content := spec.FixtureContent
		if spec.FixtureBuild != nil {
			content, err = spec.FixtureBuild()
			if err != nil {
				return result, err
			}
		}
		if len(content) > 0 {
			if _, err = WriteSubmission(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256, spec.SchemaBytes, content, WriterControlledFixture, monotonic); err != nil && !errors.Is(err, ErrDuplicateSubmission) {
				return result, err
			}
		}
	case WiringMCPStdio, WiringPiExtension:
		promptPath := filepath.Join(attempt.ClientWorkDir, promptFileName)
		if err = os.WriteFile(promptPath, spec.RenderedPrompt, 0o600); err != nil {
			return result, err
		}
		mcpConfigPath := filepath.Join(attempt.ClientWorkDir, mcpConfigFileName)
		placeholders := spec.placeholders(attempt, mcpConfigPath, promptPath)
		if template, ok := spec.Profile.SubmissionWiring["mcp_config"]; ok {
			rendered, marshalErr := json.Marshal(substitute(template, placeholders))
			if marshalErr != nil {
				return result, marshalErr
			}
			if err = os.WriteFile(mcpConfigPath, rendered, 0o600); err != nil {
				return result, err
			}
			result.MCPConfig = rendered
			evidence.RenderedMCPConfig = rendered
			evidence.RenderedMCPConfigSHA256 = digestHex(rendered)
		}
		argv, argvErr := renderArgv(spec.Profile.SubmissionWiring, placeholders)
		if argvErr != nil {
			return result, argvErr
		}
		result.RenderedArgv = argv
		evidence.RenderedArgv = append([]string{}, argv...)
		evidence.RenderedArgvSHA256 = digestHex([]byte(strings.Join(argv, "\x00")))
		stdin := spec.RenderedPrompt
		if source, _ := spec.Profile.SubmissionWiring["stdin_source"].(string); source == "executor_request" {
			stdin = spec.EnvelopeBytes
		}
		var native nativeLaunchResult
		var launchErr error
		if plan := spec.nativeRecipe; plan != nil && plan.catalog {
			assessment := NativeCatalogLaunchAssessment()
			result.RecipeAssessment = &assessment
			identity, identityErr := ObserveIdentity(spec.Profile.ClientExecutablePath)
			if !nativePreparedOwnerAvailable || plan.enter == nil || identityErr != nil {
				evidence.Outcome = OutcomeLaunchRefused
				return result, nil
			}
			evidence.Identity = externalProcessIdentityV2(spec.Profile.ClientExecutablePath, &identity)
			if err := ctx.Err(); err != nil {
				return result, err
			}
			// The client receives its ordinary environment. Only the private
			// launch envelope carries those values to the client. They are
			// not recipe inputs or evidence, and the owner starts clean.
			environment := nativeLaunchEnvironment{entries: os.Environ()}
			if !validNativeRecipeEnvironment(environment.entries) {
				evidence.Outcome = OutcomeLaunchRefused
				return result, nil
			}
			attempt.CatalogSubmissionBound = finiteMCPServerConfig(result.MCPConfig, spec.ServerBinary, attempt, spec.Profile.Limits)
			result.Attempt = attempt
			binding, entryErr := plan.enter(attempt, assessment)
			if entryErr != nil {
				return result, entryErr
			}
			if !binding.Valid() || binding.AttemptNonce != attempt.Nonce || binding.RecipeID != NativeCatalogOwnerID {
				return result, errors.New("synchronized entry does not bind the native catalog launch")
			}
			native, result.ScopedSupervisionJoined, launchErr = runPreparedNativeOwner(ctx, spec, attempt, binding, argv, environment, stdin)
		} else if spec.nativeRecipe != nil {
			plan := *spec.nativeRecipe
			plan.selected.Environment = slices.Clone(plan.selected.Environment)
			if plan.productHelpers && plan.selected.Helpers != nil {
				product := []string{spec.ServerBinary}
				if spec.Profile.WiringKind == WiringPiExtension {
					product = append(product, spec.ForwarderShim)
				}
				// These paths are the actual owner and submission helpers,
				// not caller-provided observations of the expected paths.
				plan.selected.Helpers = append(product, plan.selected.Helpers...)
			}
			plan.known.facts.arguments = slices.Clone(plan.known.facts.arguments)
			for i, argument := range plan.known.facts.arguments {
				// Render the independently selected expected roles too. For
				// example, Pi's @{prompt_file} is one exact argument.
				plan.known.facts.arguments[i] = substitute(argument, placeholders).(string)
			}
			assessment, identity := prepareNativeLaunchAssessment(ctx, plan, spec.Profile, argv)
			result.RecipeAssessment = &assessment
			if identity.RegisteredPath != "" {
				evidence.Identity = externalProcessIdentityV2(spec.Profile.ClientExecutablePath, &identity)
			}
			if plan.enter == nil || !nativePreparedOwnerAvailable || assessment.Support != LaunchSupportScoped {
				evidence.Outcome = OutcomeLaunchRefused
				return result, nil
			}
			if err := ctx.Err(); err != nil {
				return result, err
			}
			environment, ready := prepareNativeCredential(plan.selected.Environment, plan.credential, spec.Profile.WiringKind, os.LookupEnv)
			if !ready {
				evidence.Outcome = OutcomeLaunchRefused
				return result, nil
			}
			// The ordered writer owns admission. Only the subsequent owner
			// release uses the physical start guard and consumes a slot.
			binding, entryErr := plan.enter(attempt, assessment)
			if entryErr != nil {
				return result, entryErr
			}
			if !binding.Valid() || binding.AttemptNonce != attempt.Nonce || binding.RecipeID != assessment.RecipeID {
				return result, errors.New("synchronized entry does not bind the prepared native recipe")
			}
			evidence.EnvironmentMode = "recipe_controlled"
			native, result.ScopedSupervisionJoined, launchErr = runPreparedNativeOwner(ctx, spec, attempt, binding, argv, environment, stdin)
		} else {
			native, launchErr = launch(ctx, argv, attempt.ClientWorkDir, spec.Profile.Limits, stdin, spec.Profile.Limits.MaxStdoutBytes, spec.Profile.Limits.MaxStderrBytes, attempt.Nonce, spec.Profile.ClientRef)
		}
		externalAttempted = true
		selectedOperationBound = native.operationBound
		clientStarted = native.start == ownerKnownStarted
		startKnown = native.start != ownerStartUnknown
		externalJoined = native.complete
		timeLimitExceeded = native.process.TimeLimitExceeded
		if externalJoined && clientStarted && !finiteMCPServerConfig(result.MCPConfig, spec.ServerBinary, attempt, spec.Profile.Limits) {
			externalJoined = false
			externalReason = "configured_server_work_uncharacterized"
		}
		if clientStarted {
			result.Process = &native.process
		}
		if native.boundary != "" {
			externalReason = native.boundary
		}
		if launchErr != nil && !native.complete {
			externalJoined = false
			externalReason = "native_external_operation_uncertain"
			var uncertain *NativeStartUncertainError
			if errors.As(launchErr, &uncertain) {
				externalReason = uncertain.Observation.Reason
			}
		}
	default:
		return result, fmt.Errorf("unknown wiring kind %q", spec.Profile.WiringKind)
	}
	marker, revision := ReadStartedMarker(attempt.EvidenceDir, attempt.Nonce)
	evidence.Marker, evidence.Revision = marker, revision
	admitted, readErr := ReadRecord(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256)
	result.Admitted = admitted
	recordState := RecordValid
	switch {
	case errors.Is(readErr, ErrRecordAbsent):
		recordState = RecordAbsent
	case readErr != nil:
		recordState = RecordIncomplete
	}
	evidence.Submission = SubmissionEvidenceV2{RecordState: recordState, DuplicateCount: admitted.DuplicateCount, AdmissionResult: admitted.AdmissionResult, RecordSHA256: admitted.RecordSHA256, SubmissionSHA256: admitted.Record.SubmissionSHA256}
	input := ResolutionInput{MarkerPresent: marker, RecordState: recordState, DuplicateCount: admitted.DuplicateCount, Admission: admitted.AdmissionResult, TimeLimitExceeded: timeLimitExceeded}
	if result.Process != nil {
		input.AbnormalExit = result.Process.ExitSignal != "" || (result.Process.ExitCode != nil && *result.Process.ExitCode != 0)
	}
	evidence.Outcome = ResolveOutcome(input)
	return result, nil
}

// LaunchClientWithStdin is LaunchClient with client stdin bytes (the rendered
// prompt, or the executor request where a fake-client profile declares it).
func LaunchClientWithStdin(ctx context.Context, argv, environment []string, workDir string, limits Limits, stdin []byte) ProcessResult {
	return launchClient(ctx, argv, environment, workDir, limits, stdin)
}
