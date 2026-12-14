package request

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

// t051OptionsSpec pairs one Options model-call context with its build-owned
// artifact, prompt kind, captured stage prompt and canonical schema.
type t051OptionsSpec struct {
	Context  string
	Artifact string
	Kind     catalog.PromptKind
	PromptID string
	Stage    string
	Schema   string
}

func t051OptionsSpecFor(context string) t051OptionsSpec {
	switch context {
	case catalog.ContextOptionCandidatesFramedAssignedV2:
		return t051OptionsSpec{Context: catalog.ContextOptionCandidatesFramedAssignedV2, Artifact: catalog.FramedOptionCandidatesArtifactTypeV2, Kind: catalog.PromptKindOptionGeneration, PromptID: "options-generation-assigned-custom-v3", Stage: "../run/testdata/options-generation-assigned-v3.md", Schema: "framed-option-candidates-v2.schema.json"}
	case catalog.ContextOptionEvaluationsV2:
		return t051OptionsSpec{Context: catalog.ContextOptionEvaluationsV2, Artifact: catalog.FramedOptionEvaluationsArtifactTypeV2, Kind: catalog.PromptKindOptionEvaluation, PromptID: "options-evaluation-custom-v3", Stage: "../run/testdata/options-evaluation-v3.md", Schema: "framed-option-evaluations-v2.schema.json"}
	default:
		return t051OptionsSpec{Context: catalog.ContextOptionCandidatesFramedGeneralV2, Artifact: catalog.FramedOptionCandidatesArtifactTypeV2, Kind: catalog.PromptKindOptionGeneration, PromptID: "option-prompt-custom-v3", Stage: "../run/testdata/options-generation-general-v3.md", Schema: "framed-option-candidates-v2.schema.json"}
	}
}

// t051OptionsConstruction builds one complete captured Options construction
// for a context. The captured generation projection comes from the admitted
// catalog contract; callers may substitute their own captured value.
func t051OptionsConstruction(t *testing.T, context string) (OptionsConstructionV8, OptionsSourceLocationV8) {
	t.Helper()
	spec := t051OptionsSpecFor(context)
	base := successorV7Input(t, false).ReviewConstructionInputV3
	base.ProfileID, base.FocusID = "custom", "custom"
	base.PersonaPrompt, base.FocusPrompt = nil, nil
	base.PersonaPromptIdentity, base.FocusPromptIdentity, base.ReviewPromptIdentity = "", "", ""
	base.Role.Instruction = "Downstream Options role lens, with a separate identity."
	base.Role.ReviewInstruction = "Captured Review-only role lens."
	stage, err := os.ReadFile(spec.Stage)
	if err != nil {
		t.Fatal(err)
	}
	schema := schemaBytes(t, spec.Schema)
	contract, err := catalog.GenerationContractForContext(spec.Artifact, spec.Context)
	if err != nil {
		t.Fatal(err)
	}
	base.Target.SupportedProjectionRefs = append(base.Target.SupportedProjectionRefs, contract.ProjectionRef)
	target, err := json.Marshal(base.Target)
	if err != nil {
		t.Fatal(err)
	}
	base.ResolvedTargetRef = contentRefForTest(target)
	base.ReviewPrompt, base.CanonicalSchema = stage, schema
	base.CanonicalResponseContractRef = contentRefForTest(schema)
	base.GenerationProjectionRef = contentRefForTest(contract.ProjectionBytes)
	base.GenerationProjection = GenerationProjection{ProjectionRef: contract.ProjectionRef, CanonicalSHA256: "sha256:" + contract.CanonicalSHA256, GenerationSchemaSHA256: "sha256:" + contract.ProjectionSHA256, GenerationSchema: bytes.Clone(contract.ProjectionBytes), Enforcement: catalog.EnforcementSubmissionTool}
	origin, err := catalog.ConfigurationOriginID(7)
	if err != nil {
		t.Fatal(err)
	}
	prompt := catalog.CompiledPromptV3{PromptKind: spec.Kind, PromptID: spec.PromptID, SourceClass: catalog.SemanticSourceUser, PromptCatalogRef: contentRefForTest([]byte("options prompt catalog")), OriginRef: origin, Content: contentRefForTest(stage), Bytes: bytes.Clone(stage)}
	source := PresentedSourceV2{DurableSourceRef: "captured-options-problem", Alias: "selected-problem", ArtifactRole: "chorus-review.problem-options-input.v1", Content: []byte(`{"problem":{"problem_ref":"p1"}}`)}
	base.Sources = []PresentedSourceV2{source}
	construction := OptionsConstructionV8{ReviewConstructionInputV3: base, Prompt: prompt, EffectiveReviewInstructionRef: contentRefForTest([]byte(base.Role.EffectiveReviewInstruction())), RoleInstructionRef: contentRefForTest([]byte(base.Role.Instruction)), TaskRef: "options-p1-member-1", TargetCatalogSource: catalog.TargetCatalogSourceUser}
	location := OptionsSourceLocationV8{Alias: source.Alias, SourceRef: source.DurableSourceRef, ArtifactRole: source.ArtifactRole}
	return construction, location
}

// t051ProblemOptionsInput is one complete submitted Problem input with
// qualified guidance, supplied provenance, a scoped exclusion with empty
// provenance, optional instructions and an explicit empty exclusion set.
func t051ProblemOptionsInput() deliberate.ProblemOptionsInputV1 {
	counsel := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("d", 64), ByteLength: 12}
	instructions := "Keep the retained timeout boundary"
	return deliberate.ProblemOptionsInputV1{
		Problem: deliberate.ProblemV1{ProblemRef: "p1", Purpose: "Resolve the selected concern", Outcome: "The concern is resolved", Boundaries: "Stay within the selected findings", Instructions: &instructions, FindingRefs: []string{"finding-a"}, Disposition: "build", DispositionRationale: "Operator selected this work"},
		Guidance: []deliberate.ProblemGuidanceSelection{{
			GuidanceRef: "g1", ProblemRef: "p1", Text: "Explore the retry budget interplay",
			Qualifications: []string{"Only within the retained timeout boundary"},
			Use:            "exploration",
			CounselRefs:    []deliberate.CounselItemRef{{ContributionRef: counsel, ItemRef: "advice-1"}},
		}},
		Exclusions: []deliberate.ProblemExclusion{{ExclusionRef: "x1", ProblemRef: "p1", ExcludedMeaning: "Ruled out: rewriting the storage layer", CounselRefs: []deliberate.CounselItemRef{}}},
	}
}

// Test051OptionsUseSuppliedCapturedProjection witnesses that Options request
// construction projects the captured generation projection supplied with the
// construction instead of re-deriving one from target policy: the captured
// bytes win verbatim and independently, while the external decoder retains the
// canonical identity boundary for non-catalog projections.
func Test051OptionsUseSuppliedCapturedProjection(t *testing.T) {
	construction, location := t051OptionsConstruction(t, catalog.ContextOptionCandidatesFramedGeneralV2)
	captured := GenerationProjection{
		ProjectionRef:          "captured-options-projection-sentinel",
		CanonicalSHA256:        "sha256:" + strings.Repeat("b", 64),
		GenerationSchemaSHA256: "sha256:" + strings.Repeat("c", 64),
		GenerationSchema:       []byte(`{"captured":true}`),
		Enforcement:            catalog.EnforcementSubmissionTool,
	}
	construction.GenerationProjection = captured
	construction.GenerationProjectionRef = contentRefForTest(captured.GenerationSchema)
	input := OptionsGenerationInputV8{UnitRef: "p1", Content: t051ProblemOptionsInput(), SourceLocations: []OptionsSourceLocationV8{location}, MaximumCandidates: 2}
	value, wire, err := BuildFramedOptionsGenerationV8(construction, input)
	if err != nil {
		t.Fatalf("Options construction re-derived its projection from target policy instead of projecting the captured value: %v", err)
	}
	if value.ResponseContract.GenerationProjection == nil || !reflect.DeepEqual(*value.ResponseContract.GenerationProjection, captured) {
		t.Fatal("captured generation projection was not projected verbatim")
	}
	// The projection is copied, not shared, with the construction evidence.
	captured.GenerationSchema[0] = ' '
	if !reflect.DeepEqual(value.ResponseContract.GenerationProjection.GenerationSchema, []byte(`{"captured":true}`)) {
		t.Fatal("captured generation projection aliases construction memory")
	}
	// The external decoder still owns canonical identity and refuses a
	// non-catalog captured projection; construction itself does not re-prove it.
	if _, err = DecodeExecutorRequestV8(wire); err == nil {
		t.Fatal("external decoder admitted a non-catalog captured projection")
	}
}

// Test051OptionsBuildersDoNotReadmitAdmittedInput proves with sentinel values
// that the builders render admitted work, peers, rubric and counts without
// re-admitting them: candidate count, rubric text, peer identity and captured
// canonical schema are projected as supplied. Their first admission belongs
// to result/supply ingress and configuration admission, and the external
// decoder still refuses an envelope whose captured schema diverges.
func Test051OptionsBuildersDoNotReadmitAdmittedInput(t *testing.T) {
	construction, location := t051OptionsConstruction(t, catalog.ContextOptionCandidatesFramedGeneralV2)
	// The old compiler builder refused an over-limit candidate count here.
	overLimit := OptionsGenerationInputV8{UnitRef: "p1", Content: t051ProblemOptionsInput(), SourceLocations: []OptionsSourceLocationV8{location}, MaximumCandidates: 5}
	if _, wire, err := BuildFramedOptionsGenerationV8(construction, overLimit); err != nil {
		t.Fatalf("admitted candidate count was re-admitted by construction: %v", err)
	} else if _, err = DecodeExecutorRequestV8(wire); err != nil {
		t.Fatalf("envelope with admitted candidate count lost external validity: %v", err)
	}

	evaluationConstruction, evaluationLocation := t051OptionsConstruction(t, catalog.ContextOptionEvaluationsV2)
	// The old builder refused an incomplete rubric, duplicate peers and foreign
	// peer sources here; those values are admitted at result/supply ingress.
	peer := OptionsEvaluationPeerV8{CandidateRef: "candidate-a", UnitRef: "p1", Content: json.RawMessage(`{"title":"Candidate A","source_refs":["unpresented-source"]}`)}
	repeated := peer
	evaluation := OptionsEvaluationInputV8{UnitRef: "p1", Content: t051ProblemOptionsInput(), SourceLocations: []OptionsSourceLocationV8{evaluationLocation}, PeerCandidates: []OptionsEvaluationPeerV8{peer, repeated}, Criteria: []string{"invented"}}
	value, wire, err := BuildFramedOptionsEvaluationV8(evaluationConstruction, evaluation)
	if err != nil {
		t.Fatalf("admitted peers or rubric were re-admitted by construction: %v", err)
	}
	decoded, err := DecodeExecutorRequestV8(wire)
	if err != nil {
		t.Fatalf("envelope with admitted peers lost external validity: %v", err)
	}
	var projected OptionsEvaluationInputV8
	if err = json.Unmarshal(bytes.TrimSpace(decoded.RequestSuffixParts[1].Content), &projected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(projected.Criteria, []string{"invented"}) || len(projected.PeerCandidates) != 2 || projected.PeerCandidates[1].CandidateRef != "candidate-a" {
		t.Fatal("admitted rubric or peer roster was not projected verbatim")
	}
	if value.ResponseContract.ModelCallBinding.ContextRef != catalog.ContextOptionEvaluationsV2 {
		t.Fatal("evaluation selected the wrong build-owned context metadata")
	}

	// The old builder refused a captured canonical schema that diverged from
	// the catalog mapping; configuration admission owns that identity.
	diverged := evaluationConstruction
	diverged.CanonicalSchema = []byte(`{"type":"object","properties":{"captured":{"type":"boolean"}},"additionalProperties":false}`)
	diverged.CanonicalResponseContractRef = contentRefForTest(diverged.CanonicalSchema)
	if _, divergedWire, err := BuildFramedOptionsEvaluationV8(diverged, evaluation); err != nil {
		t.Fatalf("captured canonical schema was re-validated by construction: %v", err)
	} else if _, err = DecodeExecutorRequestV8(divergedWire); err == nil {
		t.Fatal("external decoder admitted a diverged captured canonical schema")
	}

	// External negatives are retained at the decoder, not reconstructed here.
	if _, err = DecodeExecutorRequestV8([]byte("not-json")); err == nil {
		t.Fatal("malformed external envelope was decoded")
	}
	valid, validWire, err := BuildFramedOptionsGenerationV8(construction, overLimit)
	if err != nil {
		t.Fatal(err)
	}
	valid.SourceAliases[0].Alias = "other-problem"
	tampered, err := json.Marshal(valid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DecodeExecutorRequestV8(tampered); err == nil {
		t.Fatal("foreign source alias was admitted by the external decoder")
	}
	if _, err = DecodeExecutorRequestV8(validWire); err != nil {
		t.Fatalf("original captured envelope lost external validity: %v", err)
	}
}

// Test051OptionsPureSourceRendering pairs the retained guarded source entry
// with the pure renderer Options uses: genuinely unavailable content stays
// distinct from empty data, admitted sources render without alias
// re-admission, and the guarded external entry still refuses invalid
// inventories.
func Test051OptionsPureSourceRendering(t *testing.T) {
	empty := PresentedSourceV2{DurableSourceRef: "a", Alias: "one", ArtifactRole: "role", Content: []byte{}}
	unavailable := empty
	unavailable.DurableSourceRef, unavailable.Alias, unavailable.Content = "b", "two", nil
	// The guarded entry keeps its admission checks for external callers.
	if err := validatePresentedSourcesV2([]PresentedSourceV2{empty, empty}); err == nil {
		t.Fatal("guarded source entry admitted a duplicate alias")
	}
	blank := empty
	blank.Alias = ""
	if err := validatePresentedSourcesV2([]PresentedSourceV2{blank}); err == nil {
		t.Fatal("guarded source entry admitted an empty alias")
	}
	// Genuinely unavailable content remains a real fault in the pure renderer.
	if _, err := renderFramingSourceParts([]PresentedSourceV2{unavailable}); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("unavailable source content was not distinguished from empty data: %v", err)
	}
	// Options projects admitted sources without re-running alias admission.
	duplicate := PresentedSourceV2{DurableSourceRef: "c", Alias: "one", ArtifactRole: "role", Content: []byte("advice")}
	construction, location := t051OptionsConstruction(t, catalog.ContextOptionCandidatesFramedGeneralV2)
	duplicate.Alias = construction.Sources[0].Alias
	construction.Sources = append(append([]PresentedSourceV2{}, construction.Sources...), duplicate)
	input := OptionsGenerationInputV8{UnitRef: "p1", Content: t051ProblemOptionsInput(), SourceLocations: []OptionsSourceLocationV8{location}, MaximumCandidates: 2}
	value, wire, err := BuildFramedOptionsGenerationV8(construction, input)
	if err != nil {
		t.Fatalf("admitted duplicate-alias sources were re-adjudicated by construction: %v", err)
	}
	if len(value.Sources) != 2 || !bytes.Contains(value.RenderedRequest, duplicate.Content) {
		t.Fatal("admitted source was not projected into the request")
	}
	// The external decoder still owns the bijective alias map.
	if _, err = DecodeExecutorRequestV8(wire); err == nil {
		t.Fatal("external decoder admitted a duplicate alias map")
	}
	unavailableConstruction, unavailableLocation := t051OptionsConstruction(t, catalog.ContextOptionCandidatesFramedGeneralV2)
	unavailableConstruction.Sources = []PresentedSourceV2{unavailable}
	if _, _, err = BuildFramedOptionsGenerationV8(unavailableConstruction, OptionsGenerationInputV8{UnitRef: "p1", Content: t051ProblemOptionsInput(), SourceLocations: []OptionsSourceLocationV8{unavailableLocation}, MaximumCandidates: 2}); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("Options rendering concealed an unavailable source: %v", err)
	}
}
