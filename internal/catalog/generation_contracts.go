package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/inference"
	productschema "github.com/wikey/chorus-review/schemas"
)

const (
	EnforcementSubmissionTool                   = "submission_tool_v1"
	ReviewArtifactType                          = "chorus-review.review-response.v1"
	SuccessorReviewProjectionRef                = "review-response-v1-shared-v2"
	GroupingArtifactType                        = "chorus-review.grouping-response.v1"
	FramingBallotArtifactType                   = "chorus-review.framing-ballot-response.v1"
	RawFindingBallotArtifactType                = "chorus-review.raw-finding-ballot-response.v2"
	RawFindingBallotProjectionRef               = "raw-finding-ballot-response-v2-shared"
	ProblemCounselArtifactType                  = "chorus-review.problem-counsel.v2"
	ProblemCounselProjectionRef                 = "problem-counsel-v2-shared"
	SemanticQuestionsArtifactType               = "chorus-review.semantic-framing-questions.v1"
	SemanticQuestionsProjectionRef              = "semantic-framing-questions-v1-shared"
	OptionCandidatesArtifactType                = "chorus-review.option-candidates-response.v1"
	OptionCandidatesImplicitProjectionRef       = "option-candidates-implicit-shared.v1"
	OptionCandidatesFramedGeneralProjectionRef  = "option-candidates-framed-general-shared.v1"
	OptionCandidatesFramedAssignedProjectionRef = "option-candidates-framed-assigned-shared.v1"
	OptionEvaluationsArtifactType               = "chorus-review.option-evaluations-response.v1"
)

// GenerationContract is one compiled, stage-owned canonical-to-projection
// binding. The product exposes only stage-owned switch-selected bindings
// rather than discovering projection files at runtime.
type GenerationContract struct {
	ArtifactType     string
	CanonicalSchema  string
	CanonicalSHA256  string
	ProjectionRef    string
	ProjectionSchema string
	ProjectionSHA256 string
	ProjectionBytes  []byte
}

// GenerationContractFor resolves one of the reviewed static bindings and
// verifies the embedded projection bytes before returning a private copy.
func GenerationContractFor(artifactType string) (GenerationContract, error) {
	var contract GenerationContract
	switch artifactType {
	case ReviewArtifactType:
		contract = GenerationContract{artifactType, "review-response-v1.schema.json", ReviewSchemaDigest, SuccessorReviewProjectionRef, "generation/review-response-v1.shared-v2.schema.json", "1884372e476792e26c613cad94af37165a849fcdad9fc7780cf72f8a16454f01", nil}
	case GroupingArtifactType:
		contract = GenerationContract{artifactType, "v4-grouping-response-v1.schema.json", "2622a684bf2c61098697bcc8f0ca86de35dfb92b84568fe9b47a96208c4d8cb7", "grouping-response-v1-shared", "generation/v4-grouping-response-v1.shared.schema.json", "3ea515638c38267cc843cdb42c91b21c07d9dcf433bd7bc1b251b58930e343e6", nil}
	case FramingBallotArtifactType:
		contract = GenerationContract{artifactType, "v4-framing-ballot-response-v1.schema.json", "beefd3aaeb0577cfe8884f50f33e12a33262d25446306281c97c2f1330d29b4c", "framing-ballot-response-v1-shared", "generation/v4-framing-ballot-response-v1.shared.schema.json", "4d7cc92df1bb8ae3964b08a3e32f2e8724284e8918a834e7e307bc629a17e46d", nil}
	case RawFindingBallotArtifactType:
		contract = GenerationContract{artifactType, "raw-finding-ballot-response-v2.schema.json", "5393a5418cb824eb38ae733783fc89db2ba9275c24b5284fe97a5f2f6d343d1b", RawFindingBallotProjectionRef, "generation/raw-finding-ballot-response-v2.shared.schema.json", "180f95f8cec84fe19ea06abc850ce9523de60f476989446b30f10a953c6af3dd", nil}
	case ProblemCounselArtifactType:
		contract = GenerationContract{artifactType, "problem-counsel-v2.schema.json", "1ce73ec220c25005432f22346a980afe1c85f079ceb324b816f1d0d86fb3ec4c", ProblemCounselProjectionRef, "generation/problem-counsel-v2.shared.schema.json", "e86fbbea27b85e19901e829461e0b15eedbeda14e26c8f1502524b1fb0da9246", nil}
	case SemanticQuestionsArtifactType:
		contract = GenerationContract{artifactType, "semantic-framing-questions-v1.schema.json", "d9754cd5f78caeed12294595a65f1051f7374370e8388e8b2128cc83160939f4", SemanticQuestionsProjectionRef, "generation/semantic-framing-questions-v1.shared.schema.json", "b5c1360b1ceb2517260d3062b42c0a5d7bf9d8c9a06359b460ed3e501f76ee3a", nil}
	case OptionCandidatesArtifactType:
		contract = GenerationContract{artifactType, "v4-option-candidates-response-v1.schema.json", "e61bf66acdc11ef471bc3a28e006f7905e2cb1ff9f08b23a70d6f777064938d5", "option-candidates-response-v1-shared", "generation/v4-option-candidates-response-v1.shared.schema.json", "e01dcb325a191326178471106aa084675f7376072a9c8bb2409003e0ad85598a", nil}
	case OptionEvaluationsArtifactType:
		contract = GenerationContract{artifactType, "v4-option-evaluations-response-v1.schema.json", "e4b565296399a4cffeaf52c7684df8afb178eee6f940b589eeddd83362597c20", "option-evaluations-response-v1-shared", "generation/v4-option-evaluations-response-v1.shared.schema.json", "23b94523ade54478f5f140bb2950431cddd5821596ee02de811700fae0b98058", nil}
	default:
		return GenerationContract{}, fmt.Errorf("artifact type %q has no generation projection", artifactType)
	}
	projection, err := productschema.Read(contract.ProjectionSchema)
	if err != nil {
		return GenerationContract{}, err
	}
	if digestBytes(projection) != contract.ProjectionSHA256 {
		return GenerationContract{}, errors.New("embedded generation projection digest mismatch")
	}
	contract.ProjectionBytes = bytes.Clone(projection)
	return contract, nil
}

// GenerationContractForContext selects the context-specific active projection.
// The broad Option Candidates projection remains available only through the
// historical artifact-only resolver.
func GenerationContractForContext(artifactType, context string) (GenerationContract, error) {
	if artifactType == FramedOptionCandidatesArtifactTypeV2 || artifactType == FramedOptionEvaluationsArtifactTypeV2 {
		var contract GenerationContract
		switch {
		case artifactType == FramedOptionCandidatesArtifactTypeV2 && context == ContextOptionCandidatesFramedGeneralV2:
			contract = GenerationContract{artifactType, "framed-option-candidates-v2.schema.json", "3431b20948a494f61cc7f51c1f9c0b16e011e07bfa9dad8396cc6717683da3de", FramedOptionCandidatesGeneralProjectionRefV2, "generation/framed-option-candidates-general-v2.shared.schema.json", "d310ba8a4d5556bb1986e342e844433f3c14c366b76d3e03342882c28c57eb30", nil}
		case artifactType == FramedOptionCandidatesArtifactTypeV2 && context == ContextOptionCandidatesFramedAssignedV2:
			contract = GenerationContract{artifactType, "framed-option-candidates-v2.schema.json", "3431b20948a494f61cc7f51c1f9c0b16e011e07bfa9dad8396cc6717683da3de", FramedOptionCandidatesAssignedProjectionRefV2, "generation/framed-option-candidates-assigned-v2.shared.schema.json", "6a84f769b74a9fd8fdf89c9396a4dfa2cb90ffc84af63ef5fbaf49d92d37d072", nil}
		case artifactType == FramedOptionEvaluationsArtifactTypeV2 && context == ContextOptionEvaluationsV2:
			contract = GenerationContract{artifactType, "framed-option-evaluations-v2.schema.json", "f63d70301b2033987f9bbadd839d4c529a89e6104f45889bb3f7b2e7b43f7744", FramedOptionEvaluationsProjectionRefV2, "generation/framed-option-evaluations-v2.shared.schema.json", "a75037062a9802002ba8d1ce5c7d2ca392b227157a8ddbcb00cbdb0fd0aec48b", nil}
		default:
			return GenerationContract{}, errors.New("framed Options context does not match response artifact")
		}
		projection, err := productschema.Read(contract.ProjectionSchema)
		if err != nil || digestBytes(projection) != contract.ProjectionSHA256 {
			return GenerationContract{}, errors.Join(errors.New("framed Options generation projection digest mismatch"), err)
		}
		contract.ProjectionBytes = bytes.Clone(projection)
		return contract, nil
	}
	if artifactType != OptionCandidatesArtifactType {
		expected := map[string]string{ReviewArtifactType: ContextReview, GroupingArtifactType: ContextGrouping, FramingBallotArtifactType: ContextFramingBallot, RawFindingBallotArtifactType: ContextFramingRawBallot, ProblemCounselArtifactType: ContextProblemCounsel, SemanticQuestionsArtifactType: ContextSemanticQuestions, OptionEvaluationsArtifactType: ContextOptionEvaluations}[artifactType]
		if expected == "" || context != expected {
			return GenerationContract{}, errors.New("model-call context does not match artifact type")
		}
		return GenerationContractFor(artifactType)
	}
	contract := GenerationContract{ArtifactType: artifactType, CanonicalSchema: "v4-option-candidates-response-v1.schema.json", CanonicalSHA256: "e61bf66acdc11ef471bc3a28e006f7905e2cb1ff9f08b23a70d6f777064938d5"}
	switch context {
	case ContextOptionCandidatesImplicit:
		contract.ProjectionRef, contract.ProjectionSchema, contract.ProjectionSHA256 = OptionCandidatesImplicitProjectionRef, "generation/v4-option-candidates-implicit-v1.shared.schema.json", "3d768bd821700f7c8f12604107428ee78426ec5fdf2e454ebd6307aadc521223"
	case ContextOptionCandidatesGeneral:
		contract.ProjectionRef, contract.ProjectionSchema, contract.ProjectionSHA256 = OptionCandidatesFramedGeneralProjectionRef, "generation/v4-option-candidates-framed-general-v1.shared.schema.json", "f3e004aafff5f295e13e715f2ae6349109120c4a9f8bb473a2731d2ef893fe3e"
	case ContextOptionCandidatesAssigned:
		contract.ProjectionRef, contract.ProjectionSchema, contract.ProjectionSHA256 = OptionCandidatesFramedAssignedProjectionRef, "generation/v4-option-candidates-framed-assigned-v1.shared.schema.json", "eae3443c113540ef82ed29547796bd73ad4f4ab72f012d5b719264d89d52662d"
	default:
		return GenerationContract{}, errors.New("Option Candidates context has no generation projection")
	}
	projection, err := productschema.Read(contract.ProjectionSchema)
	if err != nil {
		return GenerationContract{}, err
	}
	if digestBytes(projection) != contract.ProjectionSHA256 {
		return GenerationContract{}, errors.New("embedded generation projection digest mismatch")
	}
	contract.ProjectionBytes = bytes.Clone(projection)
	return contract, nil
}

// SuccessorReviewGenerationContract names the sole active Review projection.
func SuccessorReviewGenerationContract() (GenerationContract, error) {
	return GenerationContractFor(ReviewArtifactType)
}

// ValidateGenerationContract binds supplied canonical bytes to the exact static
// mapping. Projection bytes are checked by GenerationContractFor itself.
func ValidateGenerationContract(contract GenerationContract, canonical []byte) error {
	if contract.ArtifactType == "" || digestBytes(canonical) != contract.CanonicalSHA256 {
		return errors.New("canonical response schema does not match the stage-owned generation binding")
	}
	return nil
}

// GenerationExecutorKind is the wiring kind of the resolved client. Fixture
// realizations carry no provider identity; client realizations carry a model.
func GenerationExecutorKind(target ResolvedTarget) (string, error) {
	switch target.WiringKind {
	case inference.WiringMCPStdio, inference.WiringPiExtension:
		if target.Model == "" {
			return "", errors.New("client realization requires a model identity")
		}
		return target.WiringKind, nil
	case inference.WiringInProcessFixture:
		if target.Provider != "" || target.API != "" {
			return "", errors.New("fixture realization cannot carry provider identity")
		}
		return target.WiringKind, nil
	default:
		return "", fmt.Errorf("wiring kind %q has no generation-contract policy", target.WiringKind)
	}
}

// GenerationEnforcementFor selects the single enforcement value: every wiring
// kind submits through the tool whose input schema is the generation schema,
// admitted by the single product validator.
func GenerationEnforcementFor(target ResolvedTarget, artifactType string) (string, error) {
	switch artifactType {
	case ReviewArtifactType, GroupingArtifactType, FramingBallotArtifactType, RawFindingBallotArtifactType, ProblemCounselArtifactType, SemanticQuestionsArtifactType, OptionCandidatesArtifactType, OptionEvaluationsArtifactType, FramedOptionCandidatesArtifactTypeV2, FramedOptionEvaluationsArtifactTypeV2:
	default:
		return "", fmt.Errorf("artifact type %q has no generation projection", artifactType)
	}
	if _, err := GenerationExecutorKind(target); err != nil {
		return "", err
	}
	return EnforcementSubmissionTool, nil
}

func digestBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
