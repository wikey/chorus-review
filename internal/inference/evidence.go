package inference

import (
	"encoding/json"
	"errors"
	"regexp"
)

// Attempt outcomes: mechanically distinct, resolved under the declared total
// precedence order. Transient-versus-terminal classification of failures is
// deliberately absent (manual triage per the open ruling item).
const (
	OutcomeAccepted          = "accepted"
	OutcomeSchemaInvalid     = "schema_invalid_submission"
	OutcomeNoSubmission      = "no_submission"
	OutcomeDuplicate         = "duplicate_submission"
	OutcomeIncompleteRecord  = "incomplete_record"
	OutcomeWiringFailure     = "wiring_failure"
	OutcomeTimeLimitExceeded = "time_limit_exceeded"
	OutcomeLaunchRefused     = "launch_refused"
	OutcomeProcessFailure    = "process_failure"
)

// NormativeOutcomes is the authoritative closed catalog of attempt outcomes.
// Exhaustiveness tests key off this list so a future outcome cannot join the
// resolver without an explicit action expectation (spec 031 SC-003).
var NormativeOutcomes = []string{
	OutcomeAccepted,
	OutcomeSchemaInvalid,
	OutcomeNoSubmission,
	OutcomeDuplicate,
	OutcomeIncompleteRecord,
	OutcomeWiringFailure,
	OutcomeTimeLimitExceeded,
	OutcomeLaunchRefused,
	OutcomeProcessFailure,
}

// ResolutionInput carries the mechanical facts the precedence order consumes.
type ResolutionInput struct {
	LaunchRefused     bool
	MarkerPresent     bool
	RecordState       string // absent | incomplete | valid
	DuplicateCount    int
	Admission         string
	TimeLimitExceeded bool
	AbnormalExit      bool
}

const (
	RecordAbsent     = "absent"
	RecordIncomplete = "incomplete"
	RecordValid      = "valid"
)

// ResolveOutcome applies the declared total precedence order. A valid
// admitted record with abnormal client exit is accepted with process evidence
// attached; candidate custody is independent of exit. time_limit_exceeded
// outranks wiring_failure (spec 031 FR-003): a launched client that runs the
// full limit without reaching the channel may have billed, so it must never
// classify into a fallback-trigger outcome.
func ResolveOutcome(in ResolutionInput) string {
	switch {
	case in.LaunchRefused:
		return OutcomeLaunchRefused
	case in.TimeLimitExceeded && in.RecordState != RecordValid:
		return OutcomeTimeLimitExceeded
	case !in.MarkerPresent && in.RecordState == RecordAbsent:
		return OutcomeWiringFailure
	case in.RecordState == RecordAbsent:
		return OutcomeNoSubmission
	case in.RecordState == RecordIncomplete:
		return OutcomeIncompleteRecord
	case in.DuplicateCount > 0:
		return OutcomeDuplicate
	case in.Admission == AdmissionSchemaInvalid:
		return OutcomeSchemaInvalid
	case in.AbnormalExit && in.Admission != AdmissionAccepted:
		return OutcomeProcessFailure
	case in.Admission == AdmissionAccepted:
		return OutcomeAccepted
	default:
		return OutcomeProcessFailure
	}
}

// HostDeclared holds facts the client reported about itself: labeled
// corroboration, never verified identity, never an admission gate, and never
// parsed against a closed vocabulary.
type HostDeclared struct {
	VersionSelfDescription string   `json:"version_self_description,omitempty"`
	Diagnostics            []string `json:"diagnostics,omitempty"`
	RedactionCount         int      `json:"redaction_count"`
	RedactionRuleset       string   `json:"redaction_ruleset"`
}

const redactionRuleset = "credential-redaction-v1"
const maxDiagnosticBytes = 64 << 10
const maxDiagnostics = 32

var redactionPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(Authorization[ \t]*:[ \t]*Bearer[ \t]+)[A-Za-z0-9._~+/-]{8,1000}=*`),
	regexp.MustCompile(`(?i)(ANTHROPIC_API_KEY|CLAUDE_CODE_OAUTH_TOKEN|OPENAI_API_KEY)([ \t]*=[ \t]*)[^ \t\r\n"',;]{8,1000}`),
	regexp.MustCompile(`sk-[A-Za-z0-9_-]{8,1000}`),
}

// NewHostDeclared bounds and credential-redacts client-reported material.
func NewHostDeclared(version string, diagnostics []string) HostDeclared {
	declared := HostDeclared{RedactionRuleset: redactionRuleset}
	declared.VersionSelfDescription, declared.RedactionCount = redact(version, declared.RedactionCount)
	for index, diagnostic := range diagnostics {
		if index >= maxDiagnostics {
			break
		}
		if len(diagnostic) > maxDiagnosticBytes {
			diagnostic = diagnostic[:maxDiagnosticBytes]
		}
		var redacted string
		redacted, declared.RedactionCount = redact(diagnostic, declared.RedactionCount)
		declared.Diagnostics = append(declared.Diagnostics, redacted)
	}
	return declared
}

// redactStream credential-redacts one bounded byte stream at capture time.
func redactStream(data []byte) ([]byte, int) {
	if len(data) == 0 {
		return data, 0
	}
	value, count := redact(string(data), 0)
	return []byte(value), count
}

func redact(value string, count int) (string, int) {
	for _, pattern := range redactionPatterns {
		value = pattern.ReplaceAllStringFunc(value, func(match string) string {
			count++
			return "<redacted:credential-v1>"
		})
	}
	return value, count
}

// AttemptEvidence separates verified facts from host-declared facts for one
// inference-client attempt.
type AttemptEvidence struct {
	Profile                 ProfileEvidence  `json:"profile"`
	Identity                ObservedIdentity `json:"identity"`
	Marker                  bool             `json:"server_started"`
	Revision                string           `json:"protocol_revision,omitempty"`
	Process                 *ProcessResult   `json:"-"`
	RenderedMCPConfig       []byte           `json:"rendered_mcp_config,omitempty"`
	RenderedMCPConfigSHA256 string           `json:"rendered_mcp_config_sha256,omitempty"`
	RenderedArgv            []string         `json:"rendered_argv,omitempty"`
	RenderedArgvSHA256      string           `json:"rendered_argv_sha256,omitempty"`
	CleanupClean            bool             `json:"work_dir_cleanup_clean"`
	Outcome                 string           `json:"outcome"`
	HostDeclared            HostDeclared     `json:"host_declared"`
}

// ProcessIdentityV2 discriminates external pre-launch identity from an
// in-process fixture without inventing executable facts for the fixture.
type ProcessIdentityV2 struct {
	Kind             string        `json:"kind"`
	RegisteredPath   string        `json:"registered_path,omitempty"`
	ResolvedPath     string        `json:"resolved_path,omitempty"`
	ExecutableSHA256 string        `json:"executable_sha256,omitempty"`
	FileIdentity     *FileIdentity `json:"file_identity,omitempty"`
}

func externalProcessIdentityV2(registeredPath string, observed *ObservedIdentity) ProcessIdentityV2 {
	identity := ProcessIdentityV2{Kind: "external", RegisteredPath: registeredPath}
	if observed != nil {
		file := observed.FileIdentity
		identity.ResolvedPath = observed.Realpath
		identity.ExecutableSHA256 = observed.ExecutableSHA256
		identity.FileIdentity = &file
	}
	return identity
}

// SubmissionEvidenceV2 records only Go-observed submission custody facts.
type SubmissionEvidenceV2 struct {
	RecordState      string `json:"record_state"`
	DuplicateCount   int    `json:"duplicate_count"`
	AdmissionResult  string `json:"admission_result,omitempty"`
	RecordSHA256     string `json:"record_sha256,omitempty"`
	SubmissionSHA256 string `json:"submission_sha256,omitempty"`
}

// AttemptEvidenceV2 is the closed environment-free process-v2 evidence block.
type AttemptEvidenceV2 struct {
	Profile                 ProfileEvidenceV2    `json:"profile"`
	Identity                ProcessIdentityV2    `json:"identity"`
	EnvironmentMode         string               `json:"environment_mode,omitempty"`
	Marker                  bool                 `json:"server_started"`
	Revision                string               `json:"protocol_revision,omitempty"`
	RenderedMCPConfig       []byte               `json:"rendered_mcp_config,omitempty"`
	RenderedMCPConfigSHA256 string               `json:"rendered_mcp_config_sha256,omitempty"`
	RenderedArgv            []string             `json:"rendered_argv,omitempty"`
	RenderedArgvSHA256      string               `json:"rendered_argv_sha256,omitempty"`
	Submission              SubmissionEvidenceV2 `json:"submission"`
	Cleanup                 CleanupResult        `json:"cleanup"`
	Outcome                 string               `json:"outcome"`
}

// QualificationRecord is the FR-008 evidence entity: qualification attaches
// to the route and launch profile, labeled with the observed client identity
// at qualification time. A later in-service client version change does not by
// itself invalidate it.
type QualificationRecord struct {
	QualificationSchema string           `json:"qualification_schema"`
	RouteRef            string           `json:"route_ref"`
	ProfileSHA256       string           `json:"profile_sha256"`
	ClientRef           string           `json:"client_ref"`
	ObservedIdentity    ObservedIdentity `json:"observed_identity"`
	VersionLabel        string           `json:"version_label_host_declared"`
	EvidenceRefs        []string         `json:"evidence_refs"`
}

const QualificationRecordSchema = "chorus-review.qualification-record.v1"

// NewQualificationRecord enforces the mandatory attachment: route, profile
// registration digest, client identity, and evidence references must all be
// present.
func NewQualificationRecord(routeRef string, profile ProfileEvidence, identity ObservedIdentity, versionLabel string, evidenceRefs []string) (QualificationRecord, error) {
	if routeRef == "" || profile.RegistrationSHA256 == "" || profile.ClientRef == "" || len(evidenceRefs) == 0 {
		return QualificationRecord{}, errors.New("qualification record requires route, profile, and evidence attachment")
	}
	if identity.FileIdentity.Kind == "" {
		return QualificationRecord{}, errors.New("qualification record requires observed client identity")
	}
	return QualificationRecord{
		QualificationSchema: QualificationRecordSchema,
		RouteRef:            routeRef,
		ProfileSHA256:       profile.RegistrationSHA256,
		ClientRef:           profile.ClientRef,
		ObservedIdentity:    identity,
		VersionLabel:        versionLabel,
		EvidenceRefs:        evidenceRefs,
	}, nil
}

// SeamTarget names the configured target identity the observation carries.
type SeamTarget struct {
	TargetRef              string
	Provider               string
	Model                  string
	API                    string
	ExecutorKind           string
	CanonicalSchemaSHA256  string
	ProjectionRef          string
	GenerationSchemaSHA256 string
	GenerationEnforcement  string
}

// Observation maps one resolved attempt onto the preserved internal seam
// consumed by the run layer. Accepted attempts carry byte-identical candidate
// content; every failure outcome maps to a failed observation with its
// outcome name as the error code and no candidate. No field gains semantic
// authority.
func Observation(target SeamTarget, admitted AdmittedSubmission, evidence AttemptEvidence) WrapperObservation {
	observation := WrapperObservation{
		SchemaVersion:             1,
		WrapperSchema:             "chorus-review.inference-observation.v1",
		ExecutorKind:              target.ExecutorKind,
		Model:                     target.Model,
		ConfiguredIdentity:        WrapperIdentity{TargetRef: target.TargetRef, Provider: target.Provider, Model: target.Model, API: target.API},
		CanonicalSchemaSHA256:     target.CanonicalSchemaSHA256,
		SchemaSHA256:              target.CanonicalSchemaSHA256,
		ProjectionRef:             target.ProjectionRef,
		GenerationSchemaSHA256:    target.GenerationSchemaSHA256,
		GenerationEnforcement:     target.GenerationEnforcement,
		GenerationTransformation:  "none",
		GenerationObservability:   "submission_record",
		ProviderContentProvenance: "submission_record_arguments",
		Usage:                     json.RawMessage(`{}`),
		CallCount:                 1,
	}
	if evidence.Outcome == OutcomeAccepted {
		observation.Availability = "provider_content"
		observation.OperationOutcome = "succeeded"
		observation.ProviderContent = admitted.Content
		return observation
	}
	observation.Availability = "other_failure"
	observation.OperationOutcome = "failed"
	observation.ErrorCode = evidence.Outcome
	// PreInferenceFailure is trigger evidence, not an outcome label: the run
	// layer populates it only on initial Review dispatch (spec 031 FR-001);
	// downstream dispatch evidence keeps it empty.
	if evidence.Outcome == OutcomeLaunchRefused || evidence.Outcome == OutcomeWiringFailure {
		observation.CallCount = 0
	}
	return observation
}

// ObservationV2 maps a successor attempt onto the telemetry-free seam. The
// initial Review layer, rather than this mechanical mapper, stamps any
// pre_inference_failure trigger.
func ObservationV2(target SeamTarget, admitted AdmittedSubmission, evidence AttemptEvidenceV2) WrapperObservationV2 {
	observation := WrapperObservationV2{
		SchemaVersion:               2,
		WrapperSchema:               "chorus-review.inference-observation.v2",
		ExecutorKind:                target.ExecutorKind,
		Model:                       target.Model,
		ConfiguredIdentity:          WrapperIdentity{TargetRef: target.TargetRef, Provider: target.Provider, Model: target.Model, API: target.API},
		CanonicalSchemaSHA256:       target.CanonicalSchemaSHA256,
		SchemaSHA256:                target.CanonicalSchemaSHA256,
		ProjectionRef:               target.ProjectionRef,
		GenerationSchemaSHA256:      target.GenerationSchemaSHA256,
		GenerationEnforcement:       target.GenerationEnforcement,
		GenerationTransformation:    "none",
		GenerationObservability:     "submission_record",
		DesignatedContentProvenance: "submission_record_arguments",
	}
	if evidence.Outcome == OutcomeAccepted {
		observation.Availability = "provider_content"
		observation.OperationOutcome = "succeeded"
		observation.ProviderContent = admitted.Content
		return observation
	}
	observation.Availability = "other_failure"
	observation.OperationOutcome = "failed"
	observation.ErrorCode = evidence.Outcome
	return observation
}
