package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/wikey/chorus-review/internal/responsecontract"
	productschema "github.com/wikey/chorus-review/schemas"
)

const (
	ContextReview                   = "review.v1"
	ContextGrouping                 = "grouping.v1"
	ContextFramingBallot            = "framing_ballot.v1"
	ContextFramingRawBallot         = "framing_ballot.v2"
	ContextProblemCounsel           = "framing_problem_counsel.v2"
	ContextSemanticQuestions        = "framing_question_generation.v1"
	ContextOptionCandidatesImplicit = "option_candidates.implicit.v1"
	ContextOptionCandidatesGeneral  = "option_candidates.framed_general.v1"
	ContextOptionCandidatesAssigned = "option_candidates.framed_assigned.v1"
	ContextOptionEvaluations        = "option_evaluations.v1"
	SemanticPolicySchemaV1          = "chorus-review.semantic-policy.v1"
	ModelCallContextBindingSchemaV1 = "chorus-review.model-call-context-binding.v1"
	ModelCallContextBindingSchemaV2 = "chorus-review.model-call-context-binding.v2"
	ModelCallContextBindingSchemaV3 = "chorus-review.model-call-context-binding.v3"
)

// SemanticPolicy is the closed, stage-specific declaration consumed by a
// context validator. It is deliberately data, not a general policy language.
type SemanticPolicy struct {
	PolicySchema      string   `json:"policy_schema"`
	PolicyRef         string   `json:"policy_ref"`
	ContextRef        string   `json:"context_ref"`
	ValidatorRef      string   `json:"validator_ref"`
	RuleClasses       []string `json:"rule_classes"`
	MinimumCandidates *int     `json:"minimum_candidates,omitempty"`
	MaximumCandidates *int     `json:"maximum_candidates,omitempty"`
	AllowedEmphasis   []string `json:"allowed_emphasis,omitempty"`
	DimensionMode     string   `json:"dimension_mode,omitempty"`
	SourceMode        string   `json:"source_mode,omitempty"`
}

// StaticModelCallContract is the context-owned portion of a request binding.
// Per-call prompt composition is resolved separately from exact request parts.
type StaticModelCallContract struct {
	BindingRef            string
	ContextRef            string
	ArtifactType          string
	CanonicalDecoderRef   string
	ProjectionRef         string
	SemanticValidatorRef  string
	SemanticPolicyRef     string
	SemanticPolicySHA256  string
	SemanticPolicyBytes   []byte
	AdmissiblePromptKinds []string
}

func intValue(value int) *int { return &value }

func PromptComponentAdmitted(context, kind, identity string, content []byte) bool {
	if kind == "response-authority" {
		return identity == "submit-chorus-result-authority.v1"
	}
	if context == ContextReview {
		switch kind {
		case "persona":
			return identity == "persona-instruction@1.1.0"
		case "focus":
			return identity == "focus-implementation-readiness@1.3.0" || identity == "focus-design-review@1.2.0"
		case "profile-review":
			return identity == "plan-review-aria@1.1.0" || identity == "plan-review-contrasto@1.1.0"
		case "role-instruction":
			sum := sha256.Sum256(content)
			return strings.HasPrefix(identity, "role-instruction:") && strings.HasSuffix(identity, "@sha256:"+hex.EncodeToString(sum[:]))
		}
	}
	if kind != "stage-prompt" {
		return false
	}
	if context == ContextOptionCandidatesImplicit {
		return identity == "option-generation-aria@1.1.0"
	}
	expected := map[string]string{ContextGrouping: "remediation-grouping@1.0.0", ContextFramingBallot: "framing-ballot@1.1.0", ContextOptionCandidatesGeneral: "option-generation@1.0.0", ContextOptionCandidatesAssigned: "option-generation-assigned@1.0.0", ContextOptionEvaluations: "option-peer-evaluation@1.0.0"}
	return identity == expected[context]
}

// PromptComponentReadable admits exact predecessor identities only while
// decoding historical requests; it never authorizes new construction.
func PromptComponentReadable(context, kind, identity string, content []byte) bool {
	if PromptComponentAdmitted(context, kind, identity, content) {
		return true
	}
	key := context + "\x00" + kind + "\x00" + identity
	expected := map[string]string{
		ContextReview + "\x00focus\x00focus-implementation-readiness@1.2.0":                  "6aacb62313a47cf539c0d056b6f0abf24a5b5be1021fd7d40bd6a3ac8462a6bf",
		ContextReview + "\x00focus\x00focus-design-review@1.1.0":                             "2887886449fb0aead8686cc92610d590547ea9e455b368d2ab77d0589f92ef3b",
		ContextOptionCandidatesImplicit + "\x00stage-prompt\x00option-generation-aria@1.0.0": "cb78d5bb3c87cbd8d26a08f531aa43ebaee71254a09b56afba03ccb5c55ba92f",
	}
	want, ok := expected[key]
	if !ok {
		return false
	}
	sum := sha256.Sum256(content)
	return want == hex.EncodeToString(sum[:])
}

// Current v2 bindings admit canonical user-owned prompt pairs instead of
// treating the packaged prompt revision as a workflow selector.
func PromptComponentAdmittedV2(context, kind, identity string, content []byte) bool {
	if len(content) == 0 {
		return false
	}
	switch kind {
	case "persona", "focus", "profile-review", "stage-prompt":
		_, err := DecodePromptPair(identity)
		return err == nil
	case "role-instruction":
		if context != ContextReview {
			return false
		}
		sum := sha256.Sum256(content)
		return strings.HasPrefix(identity, "role-instruction:") && strings.HasSuffix(identity, "@sha256:"+hex.EncodeToString(sum[:]))
	case "response-authority":
		return identity == "submit-chorus-result-authority.v1"
	default:
		return false
	}
}

// PromptComponentAdmittedV3 checks instruction kinds for the selected task.
// Prompt identities are exact raw IDs. Questions admits focus and dedicated task
// instructions, not the routing role's persona or role instruction.
func PromptComponentAdmittedV3(context, kind, identity string, content []byte) bool {
	if (context != ContextReview && context != ContextFramingRawBallot && context != ContextProblemCounsel && context != ContextSemanticQuestions && context != ContextOptionCandidatesFramedGeneralV2 && context != ContextOptionCandidatesFramedAssignedV2 && context != ContextOptionEvaluationsV2) || len(content) == 0 || identity == "" {
		return false
	}
	switch kind {
	case "persona":
		return context != ContextFramingRawBallot && context != ContextSemanticQuestions && context != ContextOptionCandidatesFramedGeneralV2 && context != ContextOptionCandidatesFramedAssignedV2 && context != ContextOptionEvaluationsV2
	case "focus":
		return context != ContextOptionCandidatesFramedGeneralV2 && context != ContextOptionCandidatesFramedAssignedV2 && context != ContextOptionEvaluationsV2
	case "profile-review":
		return context == ContextReview
	case "stage-prompt":
		return context == ContextFramingRawBallot || context == ContextProblemCounsel || context == ContextSemanticQuestions || context == ContextOptionCandidatesFramedGeneralV2 || context == ContextOptionCandidatesFramedAssignedV2 || context == ContextOptionEvaluationsV2
	case "role-instruction":
		if context == ContextSemanticQuestions {
			return false
		}
		sum := sha256.Sum256(content)
		return strings.HasPrefix(identity, "role-instruction:") && strings.HasSuffix(identity, "@sha256:"+hex.EncodeToString(sum[:]))
	case "response-authority":
		return identity == "submit-chorus-result-authority.v1"
	default:
		return false
	}
}

func policyForContext(context string) (SemanticPolicy, error) {
	if policy, ok := framedOptionsPolicyForContext(context); ok {
		return policy, nil
	}
	base := func(ref, validator string, rules ...string) SemanticPolicy {
		return SemanticPolicy{PolicySchema: SemanticPolicySchemaV1, PolicyRef: ref, ContextRef: context, ValidatorRef: validator, RuleClasses: append([]string{}, rules...)}
	}
	switch context {
	case ContextReview:
		return base("review-postcanonical-none.v1", "none.v1"), nil
	case ContextGrouping:
		return base("grouping-semantic-policy.v1", "grouping-semantic-validator.v1", "complete_finding_partition", "known_unique_aliases", "same_finding_type"), nil
	case ContextFramingBallot:
		return base("framing-ballot-semantic-policy.v1", "framing-ballot-semantic-validator.v1", "complete_unit_coverage", "known_unique_units", "configured_effort_limit", "configured_amendment_limit", "known_motivating_units"), nil
	case ContextFramingRawBallot:
		return base("raw-finding-ballot-policy.v1", "raw-finding-ballot-semantic-validator.v2", "complete_finding_coverage", "known_finding_refs", "configured_effort_limit", "configured_amendment_limit", "known_motivating_findings"), nil
	case ContextProblemCounsel:
		return base("problem-counsel-policy.v2", "problem-counsel-semantic-validator.v2", "complete_finding_partition", "known_finding_refs", "unique_local_refs", "nonempty_item_finding_coverage", "per_role_priority_value_limits", "bundle_members_bound", "distinct_bundle_members", "bundle_member_minimum"), nil
	case ContextSemanticQuestions:
		return base("semantic-framing-questions-policy.v1", "semantic-framing-questions-semantic-validator.v1", "known_finding_refs", "unique_local_refs", "known_nonself_question_dependencies"), nil
	case ContextOptionCandidatesImplicit:
		value := base("option-candidates-implicit-policy.v1", "option-candidates-semantic-validator.v2", "self_declared_dimensions", "known_finding_evidence", "known_dimension_refs", "known_source_refs")
		value.MinimumCandidates, value.MaximumCandidates = intValue(0), intValue(4)
		value.AllowedEmphasis, value.DimensionMode, value.SourceMode = []string{"focused", "open"}, "self_declared", "advertised"
		return value, nil
	case ContextOptionCandidatesGeneral:
		value := base("option-candidates-framed-general-policy.v1", "option-candidates-semantic-validator.v2", "known_dimension_refs", "known_source_refs")
		value.MinimumCandidates, value.MaximumCandidates = intValue(0), intValue(2)
		value.DimensionMode, value.SourceMode = "advertised_general", "advertised"
		return value, nil
	case ContextOptionCandidatesAssigned:
		value := base("option-candidates-framed-assigned-policy.v1", "option-candidates-semantic-validator.v2", "assigned_dimension_coverage", "all_finalized_dimension_coverage", "known_source_refs")
		value.MinimumCandidates, value.MaximumCandidates = intValue(2), intValue(2)
		value.AllowedEmphasis, value.DimensionMode, value.SourceMode = []string{"focused", "integrated"}, "assigned_and_integrated", "advertised"
		return value, nil
	case ContextOptionEvaluations:
		return base("option-evaluations-semantic-policy.v1", "option-evaluations-semantic-validator.v1", "complete_peer_coverage", "known_unique_candidates", "complete_rubric"), nil
	default:
		return SemanticPolicy{}, fmt.Errorf("unknown model-call context %q", context)
	}
}

var policyDigestByRef = map[string]string{
	"semantic-framing-questions-policy.v1":        "sha256:ae42312ff1948e876f40136cb0ac475f66d019e5a0e2b3cab2c4b5b99b3be0f1",
	"review-postcanonical-none.v1":                "sha256:29d26979d1067cc5016669ea9a3230f76af4a8be0ccad5325988306d46ea4ba9",
	"grouping-semantic-policy.v1":                 "sha256:5a94ad3dd7c50baf4aa3c890223ffc4c1e8c9bd41e8a87a1e0d43eb2158acb47",
	"framing-ballot-semantic-policy.v1":           "sha256:5c9298f5ff061ebf590664e9b1288d16fa5db5b4a94d5a21c899deba276d2be8",
	"raw-finding-ballot-policy.v1":                "sha256:b38381e45511bb572ea42f71cadbb56dcc6407f5de37b44a427961e94c3d4fd5",
	"problem-counsel-policy.v2":                   "sha256:3b35f9d86174f504b4c379006929f57db643b7ffb206bea8c30414af5dfd47a8",
	"option-candidates-framed-general-policy.v2":  "sha256:ac97ef9746c58776f595f2b37c235d2cf5975a4c1f84fbf8a75e9afae79a132e",
	"option-candidates-framed-assigned-policy.v2": "sha256:0b0aa0f3df4393f5c7c55ebf29f2888cc8d2d020b8b00e6176ba06bda6219628",
	"option-evaluations-policy.v2":                "sha256:19bc9434e4d0b5f946576d674562fbb94ce5694b02aae69e823b6c54d8df2525",
	"option-candidates-implicit-policy.v1":        "sha256:b8f784260c5fde02b5829744bc0039267d8b36b6e32915b1be92cc1496e4471b",
	"option-candidates-framed-general-policy.v1":  "sha256:7a6d8adbbf415152365e11d1e8bec5399079a49e3dc2393d003c6b9d8ff6b59a",
	"option-candidates-framed-assigned-policy.v1": "sha256:8e6720225f2716f1d00688e97ef1ea4f07dc399ef08558f1fa82121b62179bcd",
	"option-evaluations-semantic-policy.v1":       "sha256:21f60fc30874d9ce7f1b24fc042e6667fe96c9c48bb2faf3d5268a7b17232690",
}

// SemanticPolicyForContext returns canonical policy bytes and verifies that a
// versioned policy ref has not silently changed meaning.
func SemanticPolicyForContext(context string) (SemanticPolicy, []byte, string, error) {
	policy, err := policyForContext(context)
	if err != nil {
		return SemanticPolicy{}, nil, "", err
	}
	data, err := json.Marshal(policy)
	if err != nil {
		return SemanticPolicy{}, nil, "", err
	}
	sum := sha256.Sum256(data)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	expected := policyDigestByRef[policy.PolicyRef]
	if expected == "" || expected != digest {
		return SemanticPolicy{}, nil, "", errors.New("semantic policy identity does not match canonical bytes")
	}
	return policy, data, digest, nil
}

// ModelCallContextFor selects context from admitted stage/profile facts. Options
// context is explicit profile data and never inferred from profile name or roster.
func ModelCallContextFor(profile Profile, artifactType string) (string, error) {
	switch artifactType {
	case ReviewArtifactType:
		return ContextReview, nil
	case GroupingArtifactType:
		return ContextGrouping, nil
	case FramingBallotArtifactType:
		return ContextFramingBallot, nil
	case RawFindingBallotArtifactType:
		return ContextFramingRawBallot, nil
	case ProblemCounselArtifactType:
		if profile.FramingChorus == nil {
			return "", errors.New("problem counsel context requires configured chorus")
		}
		return ContextProblemCounsel, nil
	case SemanticQuestionsArtifactType:
		return ContextSemanticQuestions, nil
	case OptionEvaluationsArtifactType:
		return ContextOptionEvaluations, nil
	case OptionCandidatesArtifactType:
		if profile.OptionsChorus == nil {
			return "", errors.New("Option Candidates context requires Options")
		}
		switch profile.OptionsChorus.GenerationContext {
		case "implicit":
			return ContextOptionCandidatesImplicit, nil
		case "framed_general":
			return ContextOptionCandidatesGeneral, nil
		case "framed_assigned":
			return ContextOptionCandidatesAssigned, nil
		default:
			return "", errors.New("Option Candidates generation context is unavailable")
		}
	default:
		return "", fmt.Errorf("artifact type %q has no model-call context", artifactType)
	}
}

type staticBindingSeed struct {
	binding, artifact, decoder, validator string
	promptKinds                           []string
}

var staticBindingByContext = map[string]staticBindingSeed{
	ContextSemanticQuestions:                {"semantic-framing-questions-binding.v1", SemanticQuestionsArtifactType, "semantic-framing-questions-canonical-decoder.v1", "semantic-framing-questions-semantic-validator.v1", []string{"focus", "stage-prompt", "response-authority"}},
	ContextReview:                           {"review-binding.v1", ReviewArtifactType, "review-canonical-decoder.v2", "none.v1", []string{"persona", "focus", "role-instruction", "profile-review", "response-authority"}},
	ContextGrouping:                         {"grouping-binding.v1", GroupingArtifactType, "grouping-canonical-decoder.v1", "grouping-semantic-validator.v1", []string{"stage-prompt", "response-authority"}},
	ContextFramingBallot:                    {"framing-ballot-binding.v1", FramingBallotArtifactType, "framing-ballot-canonical-decoder.v1", "framing-ballot-semantic-validator.v1", []string{"stage-prompt", "response-authority"}},
	ContextFramingRawBallot:                 {"raw-finding-ballot-binding.v2", RawFindingBallotArtifactType, "raw-finding-ballot-canonical-decoder.v2", "raw-finding-ballot-semantic-validator.v2", []string{"focus", "role-instruction", "stage-prompt", "response-authority"}},
	ContextProblemCounsel:                   {"problem-counsel-binding.v2", ProblemCounselArtifactType, "problem-counsel-canonical-decoder.v2", "problem-counsel-semantic-validator.v2", []string{"persona", "focus", "role-instruction", "stage-prompt", "response-authority"}},
	ContextOptionCandidatesImplicit:         {"option-candidates-implicit-binding.v1", OptionCandidatesArtifactType, "option-candidates-canonical-decoder.v1", "option-candidates-semantic-validator.v2", []string{"stage-prompt", "response-authority"}},
	ContextOptionCandidatesGeneral:          {"option-candidates-framed-general-binding.v1", OptionCandidatesArtifactType, "option-candidates-canonical-decoder.v1", "option-candidates-semantic-validator.v2", []string{"stage-prompt", "response-authority"}},
	ContextOptionCandidatesAssigned:         {"option-candidates-framed-assigned-binding.v1", OptionCandidatesArtifactType, "option-candidates-canonical-decoder.v1", "option-candidates-semantic-validator.v2", []string{"stage-prompt", "response-authority"}},
	ContextOptionEvaluations:                {"option-evaluations-binding.v1", OptionEvaluationsArtifactType, "option-evaluations-canonical-decoder.v1", "option-evaluations-semantic-validator.v1", []string{"stage-prompt", "response-authority"}},
	ContextOptionCandidatesFramedGeneralV2:  {"framed-option-candidates-general-binding.v2", FramedOptionCandidatesArtifactTypeV2, "framed-option-candidates-canonical-decoder.v2", "framed-option-candidates-validator.v2", []string{"role-instruction", "stage-prompt", "response-authority"}},
	ContextOptionCandidatesFramedAssignedV2: {"framed-option-candidates-assigned-binding.v2", FramedOptionCandidatesArtifactTypeV2, "framed-option-candidates-canonical-decoder.v2", "framed-option-candidates-validator.v2", []string{"role-instruction", "stage-prompt", "response-authority"}},
	ContextOptionEvaluationsV2:              {"framed-option-evaluations-binding.v2", FramedOptionEvaluationsArtifactTypeV2, "framed-option-evaluations-canonical-decoder.v2", "framed-option-evaluations-validator.v2", []string{"role-instruction", "stage-prompt", "response-authority"}},
}

// ActiveResponseSchemaEntry is one context-selected canonical/projection pair.
type ActiveResponseSchemaEntry struct {
	ContextRef, ArtifactType, CanonicalSchema, ProjectionRef, ProjectionSchema string
	CanonicalBytes, ProjectionBytes                                            []byte
	ProjectionObligations                                                      []responsecontract.Obligation
}

// ActiveModelCallContexts derives active scope directly from the closed binding map.
func ActiveModelCallContexts() []string {
	contexts := make([]string, 0, len(staticBindingByContext))
	for context := range staticBindingByContext {
		contexts = append(contexts, context)
	}
	sort.Strings(contexts)
	return contexts
}

var preparedActiveResponseSchemas, preparedActiveResponseSchemaErr = prepareActiveResponseSchemaInventory()

// ActiveResponseSchemaInventory returns the once-prepared binding-derived inventory.
func ActiveResponseSchemaInventory() ([]ActiveResponseSchemaEntry, error) {
	out := append([]ActiveResponseSchemaEntry{}, preparedActiveResponseSchemas...)
	for i := range out {
		out[i].CanonicalBytes = bytes.Clone(out[i].CanonicalBytes)
		out[i].ProjectionBytes = bytes.Clone(out[i].ProjectionBytes)
		out[i].ProjectionObligations = append([]responsecontract.Obligation{}, out[i].ProjectionObligations...)
	}
	return out, preparedActiveResponseSchemaErr
}

func prepareActiveResponseSchemaInventory() ([]ActiveResponseSchemaEntry, error) {
	out := make([]ActiveResponseSchemaEntry, 0, len(staticBindingByContext))
	var messages []string
	bindings := []StaticModelCallContract{}
	for _, context := range ActiveModelCallContexts() {
		binding, err := modelCallContractFor(context)
		if err != nil {
			messages = append(messages, context+": "+err.Error())
			continue
		}
		bindings = append(bindings, binding)
	}
	for _, binding := range bindings {
		context := binding.ContextRef
		generation, err := GenerationContractForContext(binding.ArtifactType, context)
		if err != nil {
			messages = append(messages, context+": "+err.Error())
			continue
		}
		canonical, err := productschema.Read(generation.CanonicalSchema)
		if err != nil {
			messages = append(messages, context+": "+err.Error())
			continue
		}
		options := binding.ArtifactType == OptionCandidatesArtifactType || binding.ArtifactType == OptionEvaluationsArtifactType
		canonicalObligations, canonicalIssues := responsecontract.ExtractObligations(generation.CanonicalSchema, canonical, responsecontract.ExtractOptions{RequireClosedAnchors: options})
		projectionObligations, projectionIssues := responsecontract.ExtractObligations(generation.ProjectionSchema, generation.ProjectionBytes, responsecontract.ExtractOptions{LineProjection: options, RequireClosedAnchors: options})
		issues := append(canonicalIssues, projectionIssues...)
		if options {
			projected := map[string]bool{}
			for _, obligation := range projectionObligations {
				projected[obligation.Path] = true
			}
			for _, obligation := range canonicalObligations {
				if !projected[obligation.Path] {
					issues = append(issues, responsecontract.ObligationIssue{Schema: generation.ProjectionSchema, Path: obligation.Path, Reason: "generation projection relaxes canonical required path"})
				}
			}
		}
		for _, issue := range issues {
			messages = append(messages, issue.String())
		}
		if len(issues) == 0 {
			out = append(out, ActiveResponseSchemaEntry{context, binding.ArtifactType, generation.CanonicalSchema, generation.ProjectionRef, generation.ProjectionSchema, canonical, generation.ProjectionBytes, projectionObligations})
		}
	}
	if len(messages) != 0 {
		sort.Strings(messages)
		return nil, errors.New(strings.Join(messages, "\n"))
	}
	return out, nil
}

// ModelCallContractFor prepares the active inventory before resolving a binding.
func ModelCallContractFor(context string) (StaticModelCallContract, error) {
	if preparedActiveResponseSchemaErr != nil {
		return StaticModelCallContract{}, fmt.Errorf("active response-schema preparation: %w", preparedActiveResponseSchemaErr)
	}
	return modelCallContractFor(context)
}

// ModelCallContractForArtifact resolves the context binding and requires the
// supplied artifact to match it.
func ModelCallContractForArtifact(context, artifact string) (StaticModelCallContract, error) {
	contract, err := ModelCallContractFor(context)
	if err == nil && contract.ArtifactType != artifact {
		return StaticModelCallContract{}, errors.New("model-call artifact differs from context")
	}
	return contract, err
}

func modelCallContractFor(context string) (StaticModelCallContract, error) {
	seed, ok := staticBindingByContext[context]
	if !ok {
		return StaticModelCallContract{}, fmt.Errorf("unknown model-call context %q", context)
	}
	generation, err := GenerationContractForContext(seed.artifact, context)
	if err != nil {
		return StaticModelCallContract{}, err
	}
	policy, bytes, digest, err := SemanticPolicyForContext(context)
	if err != nil {
		return StaticModelCallContract{}, err
	}
	if policy.ValidatorRef != seed.validator {
		return StaticModelCallContract{}, errors.New("semantic policy validator identity mismatch")
	}
	return StaticModelCallContract{BindingRef: seed.binding, ContextRef: context, ArtifactType: seed.artifact, CanonicalDecoderRef: seed.decoder, ProjectionRef: generation.ProjectionRef, SemanticValidatorRef: seed.validator, SemanticPolicyRef: policy.PolicyRef, SemanticPolicySHA256: digest, SemanticPolicyBytes: bytes, AdmissiblePromptKinds: seed.promptKinds}, nil
}
