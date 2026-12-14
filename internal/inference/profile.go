package inference

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

const (
	LaunchProfileRegistrationSchemaV1 = "chorus-review.client-launch-profile.v1"
	LaunchProfileRegistrationSchemaV2 = "chorus-review.client-launch-profile.v2"
	LaunchProfileRegistrationSchema   = LaunchProfileRegistrationSchemaV2
)

const (
	WiringMCPStdio         = "mcp_stdio"
	WiringPiExtension      = "pi_extension"
	WiringInProcessFixture = "in_process_fixture"
)

var ErrLaunchRefused = errors.New("launch refused")

// CleanupObservation is live runner evidence, never an admitted or stored value.
// Its zero state is unknown; directory cleanup alone cannot establish completion.
type CleanupObservation struct {
	State     CleanupState `json:"-"`
	AttemptID string       `json:"-"`
	ClientRef string       `json:"-"`
	Reason    string       `json:"-"`
	Deadline  time.Time    `json:"-"` // live wait bound; meaningful only while active
}

type NativeStartUncertainError struct{ Observation CleanupObservation }

func (e *NativeStartUncertainError) Error() string { return "selected client start is uncertain" }

type CleanupState uint8

const (
	CleanupUnknown CleanupState = iota
	CleanupActive
	CleanupComplete
)

func (o CleanupObservation) Established() bool {
	return o.State == CleanupComplete && o.AttemptID != "" && len(o.Reason) > 0 && len(o.Reason) <= 160
}

func (o CleanupObservation) ForAttempt(attemptID string) CleanupObservation {
	if o.AttemptID == "" {
		o.AttemptID = attemptID
	}
	return o
}

func NoLaunchCleanup(attemptID string) CleanupObservation {
	return CleanupObservation{State: CleanupComplete, AttemptID: attemptID, Reason: "client_not_launched"}
}

// CleanupBoundary can deny an already-authorized start. It cannot select work,
// authorize a retry or publish a semantic result. Its owner is one scheduler call.
type CleanupBoundary struct {
	GuardPrepare func(func() error) error
	GuardStart   func(func() error) error
	Observe      func(CleanupObservation)
}

type cleanupBoundaryKey struct{}

func WithCleanupBoundary(ctx context.Context, boundary CleanupBoundary) context.Context {
	return context.WithValue(ctx, cleanupBoundaryKey{}, boundary)
}

// GuardNativeEntry holds the launch-policy boundary for the ordered entry
// write without reserving a physical slot. Only release can reserve one.
func GuardNativeEntry(ctx context.Context, entry func() error) error {
	guarded := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return entry()
	}
	if boundary, ok := ctx.Value(cleanupBoundaryKey{}).(CleanupBoundary); ok && boundary.GuardPrepare != nil {
		return boundary.GuardPrepare(guarded)
	}
	return guarded()
}

func GuardCleanupStart(ctx context.Context, start func() error) error {
	guarded := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return start()
	}
	if boundary, ok := ctx.Value(cleanupBoundaryKey{}).(CleanupBoundary); ok && boundary.GuardStart != nil {
		return boundary.GuardStart(guarded)
	}
	return guarded()
}

func observeCleanupBoundary(ctx context.Context, observation CleanupObservation) {
	if boundary, ok := ctx.Value(cleanupBoundaryKey{}).(CleanupBoundary); ok && boundary.Observe != nil {
		boundary.Observe(observation)
	}
}

// Limits are the configured process-custody bounds. Chorus enforces no cost,
// token, or spend budget; the attempt time limit is decided solely by the
// controller's clock.
type Limits struct {
	TimeoutMS      int `yaml:"timeout_ms" json:"timeout_ms"`
	TermGraceMS    int `yaml:"term_grace_ms" json:"term_grace_ms"`
	MaxStdoutBytes int `yaml:"max_stdout_bytes" json:"max_stdout_bytes"`
	MaxStderrBytes int `yaml:"max_stderr_bytes" json:"max_stderr_bytes"`
}

// LaunchProfile is one registered inference-client configuration: the unit of
// provider breadth. The profile pins the registered path, never a client
// digest or version bound.
type LaunchProfile struct {
	ClientRef              string            `yaml:"client_ref" json:"client_ref"`
	WiringKind             string            `yaml:"wiring_kind" json:"wiring_kind"`
	ClientExecutablePath   string            `yaml:"client_executable_path,omitempty" json:"client_executable_path,omitempty"`
	Environment            []string          `yaml:"environment,omitempty" json:"environment,omitempty"`
	HermeticControls       map[string]any    `yaml:"hermetic_controls,omitempty" json:"hermetic_controls,omitempty"`
	ClientDeclaredControls *map[string]any   `yaml:"client_declared_controls,omitempty" json:"client_declared_controls,omitempty"`
	SubmissionWiring       map[string]any    `yaml:"submission_wiring" json:"submission_wiring"`
	Limits                 Limits            `yaml:"limits" json:"limits"`
	ClientOptions          map[string]string `yaml:"client_options" json:"client_options"`
}

// MarshalJSON preserves the predecessor v1 fields while omitting them from the
// environment-free v2 wire shape.
func (profile LaunchProfile) MarshalJSON() ([]byte, error) {
	type wire struct {
		ClientRef              string            `json:"client_ref"`
		WiringKind             string            `json:"wiring_kind"`
		ClientExecutablePath   string            `json:"client_executable_path,omitempty"`
		Environment            *[]string         `json:"environment,omitempty"`
		HermeticControls       *map[string]any   `json:"hermetic_controls,omitempty"`
		ClientDeclaredControls *map[string]any   `json:"client_declared_controls,omitempty"`
		SubmissionWiring       map[string]any    `json:"submission_wiring"`
		Limits                 Limits            `json:"limits"`
		ClientOptions          map[string]string `json:"client_options"`
	}
	value := wire{ClientRef: profile.ClientRef, WiringKind: profile.WiringKind, ClientExecutablePath: profile.ClientExecutablePath, SubmissionWiring: profile.SubmissionWiring, Limits: profile.Limits, ClientOptions: profile.ClientOptions}
	if profile.ClientDeclaredControls != nil {
		value.ClientDeclaredControls = profile.ClientDeclaredControls
	} else {
		value.Environment = &profile.Environment
		value.HermeticControls = &profile.HermeticControls
	}
	return json.Marshal(value)
}

type registrationFile struct {
	RegistrationSchema string          `yaml:"registration_schema"`
	Profiles           []LaunchProfile `yaml:"profiles"`
}

// Registration is a captured, validated launch-profile registration.
type Registration struct {
	Schema   string
	SHA256   string
	Bytes    []byte
	Profiles map[string]LaunchProfile
}

// LoadRegistration decodes and validates one explicit operator-selected
// registration file; ambient discovery is prohibited by construction.
func LoadRegistration(path string) (Registration, error) {
	if !filepath.IsAbs(path) {
		return Registration{}, errors.New("registration path must be absolute")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Registration{}, err
	}
	return DecodeRegistrationV2(raw)
}

// DecodeRegistration validates predecessor v1 bytes. The v2 reader remains
// additive until the atomic successor cutover.
func DecodeRegistration(raw []byte) (Registration, error) {
	return decodeRegistration(raw, LaunchProfileRegistrationSchemaV1)
}

// DecodeRegistrationV2 validates environment-free successor bytes.
func DecodeRegistrationV2(raw []byte) (Registration, error) {
	return decodeRegistration(raw, LaunchProfileRegistrationSchemaV2)
}

func decodeRegistration(raw []byte, expectedSchema string) (Registration, error) {
	var file registrationFile
	decoder := yaml.NewDecoder(strings.NewReader(string(raw)))
	decoder.KnownFields(true)
	if err := decoder.Decode(&file); err != nil {
		return Registration{}, fmt.Errorf("decode launch-profile registration: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err == nil {
		return Registration{}, errors.New("registration must contain one document")
	}
	if file.RegistrationSchema != expectedSchema || len(file.Profiles) == 0 {
		return Registration{}, errors.New("invalid launch-profile registration identity")
	}
	var profiles map[string]LaunchProfile
	var err error
	if expectedSchema == LaunchProfileRegistrationSchemaV2 {
		profiles, err = ValidateProfilesV2(file.Profiles)
	} else {
		profiles, err = ValidateProfiles(file.Profiles)
	}
	if err != nil {
		return Registration{}, err
	}
	sum := sha256.Sum256(raw)
	return Registration{Schema: file.RegistrationSchema, SHA256: "sha256:" + hex.EncodeToString(sum[:]), Bytes: raw, Profiles: profiles}, nil
}

// ValidateProfiles validates predecessor profiles and indexes them by client_ref.
func ValidateProfiles(list []LaunchProfile) (map[string]LaunchProfile, error) {
	return validateProfiles(list, LaunchProfileRegistrationSchemaV1)
}

// ValidateProfilesV2 validates environment-free successor profiles.
func ValidateProfilesV2(list []LaunchProfile) (map[string]LaunchProfile, error) {
	return validateProfiles(list, LaunchProfileRegistrationSchemaV2)
}

func validateProfiles(list []LaunchProfile, schema string) (map[string]LaunchProfile, error) {
	profiles := map[string]LaunchProfile{}
	for _, profile := range list {
		if err := validateProfile(profile, schema); err != nil {
			return nil, fmt.Errorf("profile %q: %w", profile.ClientRef, err)
		}
		if _, exists := profiles[profile.ClientRef]; exists {
			return nil, fmt.Errorf("duplicate client_ref %q", profile.ClientRef)
		}
		profiles[profile.ClientRef] = profile
	}
	return profiles, nil
}

// ProfileDigest is the canonical per-profile content digest recorded in
// captured resolutions and qualification evidence.
func ProfileDigest(profile LaunchProfile) (string, error) {
	encoded, err := json.Marshal(profile)
	if err != nil {
		return "", err
	}
	return digestHex(encoded), nil
}

// EvidenceFor computes the per-attempt verified configuration digests for one
// profile under a named registration digest.
func EvidenceFor(profile LaunchProfile, registrationSHA string) (ProfileEvidence, error) {
	registration := Registration{SHA256: registrationSHA, Profiles: map[string]LaunchProfile{profile.ClientRef: profile}}
	return registration.Evidence(profile.ClientRef)
}

func validateProfile(profile LaunchProfile, schema string) error {
	if profile.ClientRef == "" {
		return errors.New("client_ref is required")
	}
	switch profile.WiringKind {
	case WiringMCPStdio, WiringPiExtension:
		if !filepath.IsAbs(profile.ClientExecutablePath) || filepath.Clean(profile.ClientExecutablePath) != profile.ClientExecutablePath {
			return errors.New("client_executable_path must be a clean absolute path")
		}
	case WiringInProcessFixture:
		if profile.ClientExecutablePath != "" {
			return errors.New("fixture profiles declare no executable path")
		}
	default:
		return errors.New("unknown wiring_kind")
	}
	limits := profile.Limits
	if limits.TimeoutMS <= 0 || limits.TermGraceMS < 0 || limits.MaxStdoutBytes <= 0 || limits.MaxStderrBytes <= 0 {
		return errors.New("invalid limits")
	}
	switch schema {
	case LaunchProfileRegistrationSchemaV1:
		if profile.ClientDeclaredControls != nil {
			return errors.New("client_declared_controls belongs to profile v2")
		}
		seen := map[string]bool{}
		for _, entry := range profile.Environment {
			name, _, ok := strings.Cut(entry, "=")
			if !ok || name == "" || seen[name] || strings.ContainsAny(entry, "\x00\r\n") {
				return errors.New("invalid environment entry")
			}
			seen[name] = true
		}
	case LaunchProfileRegistrationSchemaV2:
		if profile.Environment != nil || profile.HermeticControls != nil || profile.ClientDeclaredControls == nil {
			return errors.New("profile v2 requires client_declared_controls and forbids environment and hermetic_controls")
		}
	default:
		return errors.New("unknown launch-profile schema")
	}
	return nil
}

// GateExecutablePath is the only identity gate: the registered path must
// resolve to an executable regular file. Fixture profiles are not applicable.
// Nothing gates on client version or digest; observed identity is evidence.
func GateExecutablePath(profile LaunchProfile) error {
	if profile.WiringKind == WiringInProcessFixture {
		return nil
	}
	info, err := os.Stat(profile.ClientExecutablePath)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("%w: registered path %q is missing or not executable", ErrLaunchRefused, profile.ClientExecutablePath)
	}
	return nil
}

func canonicalDigest(value any) (string, error) {
	if value == nil {
		value = map[string]any{}
	}
	encoded, err := json.Marshal(canonicalize(value))
	if err != nil {
		return "", err
	}
	return digestHex(encoded), nil
}

func canonicalize(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		ordered := make([]any, 0, len(keys)*2)
		for _, key := range keys {
			ordered = append(ordered, key, canonicalize(typed[key]))
		}
		return ordered
	case []any:
		out := make([]any, len(typed))
		for index, item := range typed {
			out[index] = canonicalize(item)
		}
		return out
	default:
		return value
	}
}

// ProfileEvidenceV2 carries environment-free successor profile evidence.
type ProfileEvidenceV2 struct {
	ClientRef                    string `json:"client_ref"`
	WiringKind                   string `json:"wiring_kind"`
	RegistrationSHA256           string `json:"registration_sha256"`
	ClientDeclaredControlsSHA256 string `json:"client_declared_controls_sha256"`
	SubmissionWiringSHA256       string `json:"submission_wiring_sha256"`
	Limits                       Limits `json:"limits"`
}

// EvidenceForV2 computes successor profile evidence without observing or
// serializing the inherited environment.
func EvidenceForV2(profile LaunchProfile, registrationSHA string) (ProfileEvidenceV2, error) {
	if _, err := ValidateProfilesV2([]LaunchProfile{profile}); err != nil {
		return ProfileEvidenceV2{}, err
	}
	controls, err := canonicalDigest(*profile.ClientDeclaredControls)
	if err != nil {
		return ProfileEvidenceV2{}, err
	}
	wiring, err := canonicalDigest(profile.SubmissionWiring)
	if err != nil {
		return ProfileEvidenceV2{}, err
	}
	return ProfileEvidenceV2{ClientRef: profile.ClientRef, WiringKind: profile.WiringKind, RegistrationSHA256: registrationSHA, ClientDeclaredControlsSHA256: controls, SubmissionWiringSHA256: wiring, Limits: profile.Limits}, nil
}

// ProfileEvidence carries the per-attempt verified digests of the profile's
// configured content.
type ProfileEvidence struct {
	ClientRef              string   `json:"client_ref"`
	WiringKind             string   `json:"wiring_kind"`
	RegistrationSHA256     string   `json:"registration_sha256"`
	EnvironmentNames       []string `json:"environment_names"`
	EnvironmentSHA256      string   `json:"environment_sha256"`
	HermeticControlsSHA256 string   `json:"hermetic_controls_sha256"`
	SubmissionWiringSHA256 string   `json:"submission_wiring_sha256"`
	Limits                 Limits   `json:"limits"`
}

// Evidence computes the verified configuration digests for one attempt.
func (r Registration) Evidence(clientRef string) (ProfileEvidence, error) {
	profile, ok := r.Profiles[clientRef]
	if !ok {
		return ProfileEvidence{}, fmt.Errorf("unregistered client_ref %q", clientRef)
	}
	sortedEnv := append([]string{}, profile.Environment...)
	sort.Strings(sortedEnv)
	names := make([]string, 0, len(sortedEnv))
	for _, entry := range sortedEnv {
		name, _, _ := strings.Cut(entry, "=")
		names = append(names, name)
	}
	controls, err := canonicalDigest(profile.HermeticControls)
	if err != nil {
		return ProfileEvidence{}, err
	}
	wiring, err := canonicalDigest(profile.SubmissionWiring)
	if err != nil {
		return ProfileEvidence{}, err
	}
	return ProfileEvidence{
		ClientRef:              profile.ClientRef,
		WiringKind:             profile.WiringKind,
		RegistrationSHA256:     r.SHA256,
		EnvironmentNames:       names,
		EnvironmentSHA256:      digestHex([]byte(strings.Join(sortedEnv, "\x00"))),
		HermeticControlsSHA256: controls,
		SubmissionWiringSHA256: wiring,
		Limits:                 profile.Limits,
	}, nil
}
