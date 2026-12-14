package managedfixture

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/review"
)

const vectorInputArtifact = "chorus-review.fixture-vector-input.v1"

type fixtureMarker struct {
	FixtureCase string `json:"fixture_case"`
}

type groupingFinding struct {
	Alias           string `json:"alias"`
	FindingType     string `json:"finding_type"`
	Concern         string `json:"concern"`
	Rationale       string `json:"rationale"`
	SuggestedAction string `json:"suggested_action"`
	GroupingBasis   string `json:"-"`
}

type groupingInput struct {
	Findings []groupingFinding `json:"findings"`
}

type ballotInput struct {
	Role   string               `json:"role"`
	Units  []deliberate.Unit    `json:"units"`
	Limits catalog.BallotLimits `json:"limits"`
}

type generationInput struct {
	Group                deliberate.FrameGroup   `json:"group"`
	Dimensions           []deliberate.Dimension  `json:"dimensions"`
	AssignedDimensionRef string                  `json:"assigned_dimension_ref,omitempty"`
	Constraints          []deliberate.Constraint `json:"constraints"`
	SourceRefs           []string                `json:"source_refs"`
	Sources              []request.Source        `json:"sources"`
	MaxCandidates        int                     `json:"max_candidates"`
}

type evaluationInput struct {
	Group          deliberate.FrameGroup   `json:"group"`
	Constraints    []deliberate.Constraint `json:"constraints"`
	SourceRefs     []string                `json:"source_refs"`
	Sources        []request.Source        `json:"sources"`
	PeerCandidates []deliberate.Candidate  `json:"peer_candidates"`
	Criteria       []string                `json:"criteria"`
}

type candidateResponse struct {
	Candidates       []deliberate.CandidateValue `json:"candidates"`
	StressDimensions []deliberate.Dimension      `json:"stress_dimensions"`
}

type classifications struct {
	NotSupportedBySourceMaterials  string `json:"not_supported_by_source_materials"`
	AddressesGroupConcern          string `json:"addresses_group_concern"`
	PlanSpecificImplementationPath string `json:"plan_specific_implementation_path"`
	RespectsOperatorAlignment      string `json:"respects_operator_alignment"`
	VerificationCanProveClosure    string `json:"verification_can_prove_closure"`
	ResidualRiskIsPostResolution   string `json:"residual_risk_is_post_resolution"`
	MateriallyDistinctFromPeers    string `json:"materially_distinct_from_peer_options"`
}

type evaluation struct {
	CandidateRef    string          `json:"candidate_ref"`
	Classifications classifications `json:"classifications"`
	Rationale       string          `json:"rationale"`
}

type evaluationResponse struct {
	Evaluations []evaluation `json:"evaluations"`
}

// Respond deterministically constructs controlled content from one fully typed
// request after the caller has established captured fixture authority.
func Respond(value request.ExecutorRequestV7, verified *catalog.FixtureExecutionBindingV1) ([]byte, error) {
	var validationErr error
	if value.RequestSchema == request.ExecutorRequestSchemaV8 {
		validationErr = request.ValidateExecutorRequestV8(value)
	} else {
		validationErr = request.ValidateExecutorRequestV7(value)
	}
	if validationErr != nil {
		return nil, validationErr
	}
	if verified == nil || value.FixtureExecutionBinding == nil || *verified != *value.FixtureExecutionBinding || verified.Validate() != nil {
		return nil, errors.New("managed fixture binding is absent, unequal, or unsupported")
	}
	if value.Target.WiringKind != "in_process_fixture" {
		return nil, errors.New("managed fixture target is not in-process")
	}
	binding := value.ResponseContract.ModelCallBinding
	if binding == nil || value.ResponseContract.GenerationProjection == nil {
		return nil, errors.New("managed fixture model-call contract is incomplete")
	}
	generation, err := catalog.GenerationContractForContext(value.ResponseContract.ArtifactType, binding.ContextRef)
	if err != nil || value.ResponseContract.GenerationProjection.ProjectionRef != generation.ProjectionRef || binding.GenerationProjectionRef != generation.ProjectionRef {
		return nil, errors.New("managed fixture context and generation projection differ")
	}
	if err := validateExternalVectorLayout(value); err != nil {
		return nil, err
	}
	vector, err := extractRecordedVector(value)
	if err != nil {
		return nil, err
	}
	fixtureCase, found := "", vector != nil
	if found {
		if vector.FixtureCase == "" {
			return nil, errors.New("managed fixture vector marker is invalid")
		}
		if err = verifyVectorMarkerInput(vector.Input, vector.Marker); err != nil {
			return nil, err
		}
		fixtureCase = vector.FixtureCase
		if vectorContext(fixtureCase) != binding.ContextRef {
			return nil, errors.New("managed fixture vector does not match its model-call context")
		}
	}
	return renderFixtureResponse(value, fixtureCase, found)
}

// RespondCapturedV8 renders one already-admitted captured v8 request through
// the deterministic body shared with Respond. External admission is not
// repeated here: request validation, fixture-binding equality, the captured
// vector marker digest and the current-catalog projection comparison belong to
// the initial external admission, and the captured values are projected.
func RespondCapturedV8(value request.ExecutorRequestV8) ([]byte, error) {
	if value.ResponseContract.ModelCallBinding == nil {
		return nil, errors.New("managed fixture model-call context is absent")
	}
	vector, err := extractRecordedVector(value)
	if err != nil {
		return nil, err
	}
	fixtureCase, found := "", vector != nil
	if found {
		fixtureCase = vector.FixtureCase
	}
	return renderFixtureResponse(value, fixtureCase, found)
}

// renderFixtureResponse is the single deterministic rendering body shared by
// the external and captured responder entries.
func renderFixtureResponse(value request.ExecutorRequestV7, fixtureCase string, found bool) ([]byte, error) {
	binding := value.ResponseContract.ModelCallBinding
	if value.RequestSchema == request.ExecutorRequestSchemaV8 && !found {
		switch binding.ContextRef {
		case catalog.ContextReview:
			response, e := fixtureReviewResponse(value)
			if e != nil {
				return nil, e
			}
			return encode(response, false)
		case catalog.ContextFramingRawBallot:
			return fixtureBallot(value)
		case catalog.ContextSemanticQuestions:
			return fixtureSemanticQuestions(value)
		case catalog.ContextProblemCounsel:
			return fixtureCounsel(value)
		case catalog.ContextOptionCandidatesFramedGeneralV2, catalog.ContextOptionCandidatesFramedAssignedV2:
			return fixtureGeneration(value, binding.ContextRef)
		case catalog.ContextOptionEvaluationsV2:
			return fixtureEvaluation(value)
		}
	}
	return runtimeResponse(value, binding.ContextRef, fixtureCase)
}

// recordedVector is one recorded fixture vector as captured in a request.
type recordedVector struct {
	FixtureCase string
	Marker      []byte
	Input       *request.ArtifactRef
}

// extractRecordedVector is pure extraction of the recorded fixture vector:
// it locates the vector construction input, reads the recorded marker bytes
// and strictly decodes its fixture case. It admits nothing — every external
// reproof (marker digest, vector/context equality, request or catalog
// identity) belongs to the external responder entry.
func extractRecordedVector(value request.ExecutorRequestV7) (*recordedVector, error) {
	var vectorRef *request.ArtifactRef
	for i := range value.ConstructionInputRefs {
		if value.ConstructionInputRefs[i].ArtifactType == vectorInputArtifact {
			vectorRef = &value.ConstructionInputRefs[i]
			break
		}
	}
	if vectorRef == nil {
		return nil, nil
	}
	var markerBytes []byte
	if value.ResponseContract.ModelCallBinding.ContextRef == catalog.ContextReview {
		if len(value.Sources) > 0 {
			markerBytes = value.Sources[0].Content
		}
	} else {
		for _, part := range value.RequestSuffixParts {
			if part.Kind == request.PartKindSourceContent && strings.HasPrefix(part.PartRef, "stage-input:") {
				markerBytes = part.Content
				break
			}
		}
	}
	if markerBytes == nil {
		return nil, errors.New("managed fixture vector marker is absent")
	}
	var marker fixtureMarker
	if err := decodeStrict(markerBytes, &marker); err != nil {
		return nil, errors.New("managed fixture vector marker is invalid")
	}
	return &recordedVector{FixtureCase: marker.FixtureCase, Marker: markerBytes, Input: vectorRef}, nil
}

// validateExternalVectorLayout owns new external vector shape admission. The
// captured entry locates the already-admitted marker without proving uniqueness.
func validateExternalVectorLayout(value request.ExecutorRequestV7) error {
	inputs := 0
	for _, input := range value.ConstructionInputRefs {
		if input.ArtifactType == vectorInputArtifact {
			inputs++
		}
	}
	if inputs == 0 {
		return nil
	}
	if inputs > 1 {
		return errors.New("managed fixture request has duplicate vector inputs")
	}
	if value.ResponseContract.ModelCallBinding.ContextRef == catalog.ContextReview {
		if len(value.Sources) != 1 {
			return errors.New("managed fixture Review vector requires one captured source")
		}
		return nil
	}
	if len(value.Sources) != 0 || len(value.SourceAliases) != 0 {
		return errors.New("managed fixture downstream vector carries Review sources")
	}
	markers := 0
	for _, part := range value.RequestSuffixParts {
		if part.Kind == request.PartKindSourceContent && strings.HasPrefix(part.PartRef, "stage-input:") {
			markers++
		}
	}
	if markers > 1 {
		return errors.New("managed fixture downstream vector has duplicate stage input")
	}
	return nil
}

// verifyVectorMarkerInput re-proves one recorded vector marker against its
// captured construction-input ref. This digest check belongs to external
// admission only; captured dispatch projects the recorded vector as is.
func verifyVectorMarkerInput(input *request.ArtifactRef, marker []byte) error {
	sum := sha256.Sum256(marker)
	if input.Content.BlobRef != fmt.Sprintf("sha256:%x", sum) || input.Content.ByteLength != int64(len(marker)) {
		return errors.New("managed fixture vector marker differs from captured construction input")
	}
	return nil
}

func vectorContext(name string) string {
	return map[string]string{
		"review-nonempty":                            catalog.ContextReview,
		"review-no-findings":                         catalog.ContextReview,
		"grouping-nonempty":                          catalog.ContextGrouping,
		"framing-ballot-nonempty":                    catalog.ContextFramingBallot,
		"option-candidates-implicit-nonempty":        catalog.ContextOptionCandidatesImplicit,
		"option-candidates-framed-general-nonempty":  catalog.ContextOptionCandidatesGeneral,
		"option-candidates-framed-assigned-nonempty": catalog.ContextOptionCandidatesAssigned,
		"option-candidates-implicit-zero":            catalog.ContextOptionCandidatesImplicit,
		"option-evaluations-nonempty":                catalog.ContextOptionEvaluations,
	}[name]
}

func runtimeResponse(value request.ExecutorRequestV7, context, fixtureCase string) ([]byte, error) {
	switch context {
	case catalog.ContextReview:
		if fixtureCase == "review-no-findings" {
			return encode(review.Response{Findings: []review.Finding{}}, true)
		}
		alias, quote, ok := reviewQuote(value)
		if fixtureCase == "review-nonempty" {
			alias, quote, ok = "plan", "fixture_case", true
		}
		if !ok {
			return encode(review.Response{Findings: []review.Finding{}}, false)
		}
		severity := "medium"
		return encode(review.Response{Findings: []review.Finding{{FindingType: "defect", Severity: &severity, Title: "Managed fixture finding", Concern: "The fixture input exposes one bounded defect.", Rationale: "A deterministic finding exercises ordinary Review admission.", Evidence: []review.Evidence{{SourceRef: alias, Quote: quote}}, SuggestedAction: "Apply the bounded fixture correction."}}}, fixtureCase != "")
	case catalog.ContextGrouping:
		var input groupingInput
		if err := decodeResponderInput(value, fixtureCase, &input); err != nil {
			return nil, err
		}
		units := make([]deliberate.GroupingUnitResponse, len(input.Findings))
		for i, finding := range input.Findings {
			if finding.Alias == "" || finding.FindingType == "" || finding.Concern == "" {
				return nil, errors.New("managed fixture grouping input is incomplete")
			}
			basis := finding.GroupingBasis
			if basis == "" {
				basis = "The finding forms one complete bounded unit."
			}
			units[i] = deliberate.GroupingUnitResponse{FindingAliases: []string{finding.Alias}, CanonicalConcern: finding.Concern, GroupingBasis: basis}
		}
		return encode(deliberate.GroupingResponse{Units: units}, false)
	case catalog.ContextFramingBallot:
		var input ballotInput
		if err := decodeResponderInput(value, fixtureCase, &input); err != nil {
			return nil, err
		}
		positions := make([]deliberate.BallotPosition, len(input.Units))
		for i, unit := range input.Units {
			if unit.UnitRef == "" {
				return nil, errors.New("managed fixture ballot input is incomplete")
			}
			positions[i] = deliberate.BallotPosition{UnitRef: unit.UnitRef, Disposition: "build", Rationale: "The bounded correction is ready to build.", MajorEffort: false}
		}
		return encode(deliberate.BallotResponse{Positions: positions, BoundaryAmendments: []deliberate.BoundaryAmendment{}}, fixtureCase != "")
	case catalog.ContextOptionCandidatesImplicit, catalog.ContextOptionCandidatesGeneral, catalog.ContextOptionCandidatesAssigned:
		var input generationInput
		if err := decodeResponderInput(value, fixtureCase, &input); err != nil {
			return nil, err
		}
		return generationResponse(context, input)
	case catalog.ContextOptionEvaluations:
		var input evaluationInput
		if err := decodeResponderInput(value, fixtureCase, &input); err != nil {
			return nil, err
		}
		rows := make([]evaluation, len(input.PeerCandidates))
		for i, candidate := range input.PeerCandidates {
			if candidate.CandidateRef == "" {
				return nil, errors.New("managed fixture evaluation input is incomplete")
			}
			rows[i] = positiveEvaluation(candidate.CandidateRef, "The managed fixture candidate satisfies every bounded rubric criterion.")
		}
		return encode(evaluationResponse{Evaluations: rows}, false)
	default:
		return nil, fmt.Errorf("unsupported managed fixture context %q", context)
	}
}

func generationResponse(context string, input generationInput) ([]byte, error) {
	if input.Group.GroupRef == "" {
		return nil, errors.New("managed fixture generation group is missing")
	}
	sources := append([]string{}, input.SourceRefs...)
	switch context {
	case catalog.ContextOptionCandidatesImplicit:
		if len(input.Group.FindingRefs) == 0 || len(sources) == 0 || input.MaxCandidates == 0 {
			return encode(candidateResponse{Candidates: []deliberate.CandidateValue{}, StressDimensions: []deliberate.Dimension{}}, false)
		}
		dimensions := fixtureDimensions(input.Group.GroupRef, input.Group.FindingRefs)
		candidates := dynamicImplicitCandidates(sources)
		if input.MaxCandidates < len(candidates) {
			candidates = candidates[:input.MaxCandidates]
		}
		return encode(candidateResponse{Candidates: candidates, StressDimensions: dimensions}, false)
	case catalog.ContextOptionCandidatesGeneral:
		if len(input.Dimensions) == 0 || len(sources) == 0 || input.MaxCandidates == 0 {
			return encode(candidateResponse{Candidates: []deliberate.CandidateValue{}, StressDimensions: []deliberate.Dimension{}}, false)
		}
		refs := dimensionRefs(input.Dimensions)
		candidate := goldenGeneralCandidate()
		candidate.StressDimensionRefs, candidate.SourceRefs = refs, sources
		return encode(candidateResponse{Candidates: []deliberate.CandidateValue{candidate}, StressDimensions: append([]deliberate.Dimension{}, input.Dimensions...)}, false)
	case catalog.ContextOptionCandidatesAssigned:
		if len(input.Dimensions) != 3 || input.AssignedDimensionRef == "" || len(sources) == 0 || input.MaxCandidates < 2 {
			return nil, errors.New("managed fixture assigned generation input is incomplete")
		}
		candidates := goldenAssignedCandidates()
		candidates[0].StressDimensionRefs = []string{input.AssignedDimensionRef}
		candidates[0].SourceRefs = sources
		candidates[1].StressDimensionRefs = dimensionRefs(input.Dimensions)
		candidates[1].SourceRefs = sources
		return encode(candidateResponse{Candidates: candidates, StressDimensions: append([]deliberate.Dimension{}, input.Dimensions...)}, false)
	default:
		return nil, errors.New("managed fixture generation context is unsupported")
	}
}

func fixtureDimensions(group string, evidence []string) []deliberate.Dimension {
	return []deliberate.Dimension{
		{DimensionRef: "dimension-000001", GroupRef: group, Kind: "shared_frame", Statement: "Custody remains exact.", EvidenceRefs: append([]string{}, evidence...)},
		{DimensionRef: "dimension-000002", GroupRef: group, Kind: "role_exclusive", Statement: "Validation remains strict.", EvidenceRefs: append([]string{}, evidence...)},
		{DimensionRef: "dimension-000003", GroupRef: group, Kind: "contested_disposition", Statement: "Evidence remains complete.", EvidenceRefs: append([]string{}, evidence...)},
	}
}

func dynamicImplicitCandidates(sources []string) []deliberate.CandidateValue {
	candidates := goldenImplicitCandidates()
	for i := range candidates {
		candidates[i].SourceRefs = append([]string{}, sources...)
	}
	return candidates
}

func goldenImplicitCandidates() []deliberate.CandidateValue {
	return []deliberate.CandidateValue{
		{Title: "Focused custody correction", ImplementationPathSummary: "Correct custody at the narrow boundary.", StressDimensionRefs: []string{"dimension-000001"}, Emphasis: "focused", Tradeoffs: []string{"Keeps the change narrow."}, ExpectedChanges: []string{"Correct the custody mapping."}, VerificationExpectations: []string{"Run the custody matrix."}, ResidualRisks: []string{}, SourceRefs: []string{"plan"}},
		{Title: "Focused validation correction", ImplementationPathSummary: "Strengthen validation at the input boundary.", StressDimensionRefs: []string{"dimension-000002"}, Emphasis: "focused", Tradeoffs: []string{"Adds strict rejection coverage."}, ExpectedChanges: []string{"Add the validation rule."}, VerificationExpectations: []string{"Run malformed-input tests."}, ResidualRisks: []string{}, SourceRefs: []string{"plan"}},
		{Title: "Focused evidence correction", ImplementationPathSummary: "Bind exact evidence to the generated asset.", StressDimensionRefs: []string{"dimension-000003"}, Emphasis: "focused", Tradeoffs: []string{"Adds one evidence check."}, ExpectedChanges: []string{"Record the exact generated digest."}, VerificationExpectations: []string{"Compare generated bytes."}, ResidualRisks: []string{}, SourceRefs: []string{"plan"}},
		{Title: "Open integrated correction", ImplementationPathSummary: "Apply one integrated correction across all fixture dimensions.", StressDimensionRefs: []string{"dimension-000001", "dimension-000002", "dimension-000003"}, Emphasis: "open", Tradeoffs: []string{"Touches all bounded fixture seams."}, ExpectedChanges: []string{"Integrate custody, validation, and evidence."}, VerificationExpectations: []string{"Run the complete fixture matrix."}, ResidualRisks: []string{"The integrated path has a wider review surface."}, SourceRefs: []string{"plan"}},
	}
}

func goldenGeneralCandidate() deliberate.CandidateValue {
	return deliberate.CandidateValue{Title: "General fixture correction", ImplementationPathSummary: "Apply the correction across the advertised dimensions.", StressDimensionRefs: []string{"dimension-000001", "dimension-000002", "dimension-000003"}, Emphasis: "integrated", Tradeoffs: []string{"Uses one broad candidate."}, ExpectedChanges: []string{"Apply the reviewed fixture correction."}, VerificationExpectations: []string{"Run all advertised dimension checks."}, ResidualRisks: []string{}, SourceRefs: []string{"plan"}}
}

func goldenAssignedCandidates() []deliberate.CandidateValue {
	return []deliberate.CandidateValue{
		{Title: "Assigned fixture correction", ImplementationPathSummary: "Resolve the assigned custody dimension.", StressDimensionRefs: []string{"dimension-000001"}, Emphasis: "focused", Tradeoffs: []string{"Optimizes for the assigned dimension."}, ExpectedChanges: []string{"Correct the assigned custody seam."}, VerificationExpectations: []string{"Run the assigned dimension check."}, ResidualRisks: []string{}, SourceRefs: []string{"plan"}},
		{Title: "Integrated fixture correction", ImplementationPathSummary: "Resolve all finalized fixture dimensions together.", StressDimensionRefs: []string{"dimension-000001", "dimension-000002", "dimension-000003"}, Emphasis: "integrated", Tradeoffs: []string{"Touches all finalized dimensions."}, ExpectedChanges: []string{"Integrate all bounded corrections."}, VerificationExpectations: []string{"Run the complete finalized-dimension matrix."}, ResidualRisks: []string{"The integrated correction has a wider surface."}, SourceRefs: []string{"plan"}},
	}
}

func positiveEvaluation(candidate, rationale string) evaluation {
	return evaluation{CandidateRef: candidate, Classifications: classifications{NotSupportedBySourceMaterials: "no", AddressesGroupConcern: "yes", PlanSpecificImplementationPath: "yes", RespectsOperatorAlignment: "yes", VerificationCanProveClosure: "yes", ResidualRiskIsPostResolution: "yes", MateriallyDistinctFromPeers: "yes"}, Rationale: rationale}
}

func dimensionRefs(dimensions []deliberate.Dimension) []string {
	refs := make([]string, len(dimensions))
	for i := range dimensions {
		refs[i] = dimensions[i].DimensionRef
	}
	return refs
}

func reviewQuote(value request.ExecutorRequestV7) (string, string, bool) {
	aliases := map[string]string{}
	for _, alias := range value.SourceAliases {
		if _, ok := aliases[alias.SourceRef]; !ok {
			aliases[alias.SourceRef] = alias.Alias
		}
	}
	for _, source := range value.Sources {
		alias := aliases[source.SourceRef]
		if alias == "" || len(source.Content) == 0 || !utf8.Valid(source.Content) {
			continue
		}
		for _, limit := range []int{32, 64, 128, 256, 512, 1024, 2048, 4096} {
			end := min(limit, len(source.Content))
			for end > 0 && !utf8.Valid(source.Content[:end]) {
				end--
			}
			if end > 0 && bytes.Count(source.Content, source.Content[:end]) == 1 {
				return alias, string(source.Content[:end]), true
			}
			if end == len(source.Content) {
				break
			}
		}
	}
	return "", "", false
}

func decodeStageInput(value request.ExecutorRequestV7, out any) error {
	var input []byte
	for _, part := range value.RequestSuffixParts {
		if !strings.HasPrefix(part.PartRef, "stage-input:") {
			continue
		}
		if input != nil || part.Kind != request.PartKindSourceContent {
			return errors.New("managed fixture request has invalid stage input cardinality")
		}
		input = part.Content
	}
	if input == nil {
		return errors.New("managed fixture request has no stage input")
	}
	return decodeStrict(input, out)
}

func decodeResponderInput(value request.ExecutorRequestV7, fixtureCase string, out any) error {
	if fixtureCase == "" {
		return decodeStageInput(value, out)
	}
	dimensions := fixtureDimensions("group-000001", []string{"F-000001"})
	switch typed := out.(type) {
	case *groupingInput:
		if fixtureCase != "grouping-nonempty" {
			break
		}
		*typed = groupingInput{Findings: []groupingFinding{{Alias: "F-000001", FindingType: "defect", Concern: "The fixture finding requires one bounded correction.", Rationale: "The fixture finding is bounded.", SuggestedAction: "Apply the correction.", GroupingBasis: "The sole finding forms one complete unit."}}}
		return nil
	case *ballotInput:
		if fixtureCase != "framing-ballot-nonempty" {
			break
		}
		*typed = ballotInput{Role: "radical_pragmatist", Units: []deliberate.Unit{{UnitRef: "unit-000001"}}, Limits: catalog.BallotLimits{MaxMajorEffortSelections: 1, MaxBoundaryAmendments: 1}}
		return nil
	case *generationInput:
		base := generationInput{Group: deliberate.FrameGroup{GroupRef: "group-000001", FindingRefs: []string{"F-000001"}}, SourceRefs: []string{"plan"}, Sources: []request.Source{}, MaxCandidates: 2}
		switch fixtureCase {
		case "option-candidates-implicit-nonempty":
			base.MaxCandidates = 4
		case "option-candidates-implicit-zero":
			base.MaxCandidates = 0
		case "option-candidates-framed-general-nonempty":
			base.Dimensions = dimensions
		case "option-candidates-framed-assigned-nonempty":
			base.Dimensions, base.AssignedDimensionRef = dimensions, "dimension-000001"
		default:
			break
		}
		if fixtureCase == "option-candidates-implicit-nonempty" || fixtureCase == "option-candidates-implicit-zero" || fixtureCase == "option-candidates-framed-general-nonempty" || fixtureCase == "option-candidates-framed-assigned-nonempty" {
			*typed = base
			return nil
		}
	case *evaluationInput:
		if fixtureCase != "option-evaluations-nonempty" {
			break
		}
		*typed = evaluationInput{Group: deliberate.FrameGroup{GroupRef: "group-000001", FindingRefs: []string{"F-000001"}}, SourceRefs: []string{"plan"}, Sources: []request.Source{}, PeerCandidates: []deliberate.Candidate{{CandidateRef: "candidate-000001"}}, Criteria: []string{"bounded closure"}}
		return nil
	}
	return errors.New("managed fixture vector input is unsupported for its response context")
}

func encode(value any, pretty bool) ([]byte, error) {
	var (
		data []byte
		err  error
	)
	if pretty {
		data, err = json.MarshalIndent(value, "", "  ")
	} else {
		data, err = json.Marshal(value)
	}
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func decodeStrict(data []byte, out any) error {
	if err := rejectDuplicateKeys(data); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("multiple JSON values")
		}
		return err
	}
	return nil
}

func rejectDuplicateKeys(data []byte) error {
	if !json.Valid(data) {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	var parse func() error
	parse = func() error {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return err
				}
				key := keyToken.(string)
				if seen[key] {
					return fmt.Errorf("duplicate JSON key %q", key)
				}
				seen[key] = true
				if err := parse(); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			return err
		case '[':
			for decoder.More() {
				if err := parse(); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			return err
		default:
			return errors.New("invalid JSON delimiter")
		}
	}
	return parse()
}
