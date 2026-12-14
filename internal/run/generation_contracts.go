package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

type generationAttemptEvidence struct {
	ExecutorKind     string
	ProjectionRef    string
	GenerationSHA256 string
	GenerationRef    store.ContentRef
	Enforcement      string
	Transformation   generationTransformationWire
}

func materializeGenerationAttempt(storage *store.Store, contract request.ResponseContract, target catalog.ResolvedTarget) (generationAttemptEvidence, error) {
	validate := request.ValidateResponseContractV2
	if contract.ModelCallBinding != nil && contract.ModelCallBinding.BindingSchema == catalog.ModelCallContextBindingSchemaV3 {
		validate = request.ValidateResponseContractV3
	}
	if err := validate(contract, target); err != nil {
		return generationAttemptEvidence{}, err
	}
	projection := contract.GenerationProjection
	if projection == nil {
		return generationAttemptEvidence{}, errors.New("generation projection is absent")
	}
	kind, err := catalog.GenerationExecutorKind(target)
	if err != nil {
		return generationAttemptEvidence{}, err
	}
	ref, err := storage.PutBlob(projection.GenerationSchema)
	if err != nil {
		return generationAttemptEvidence{}, err
	}
	transformation, err := requestTransformation(kind, projection.Enforcement)
	if err != nil {
		return generationAttemptEvidence{}, err
	}
	return generationAttemptEvidence{
		ExecutorKind: kind, ProjectionRef: projection.ProjectionRef,
		GenerationSHA256: projection.GenerationSchemaSHA256, GenerationRef: ref,
		Enforcement: projection.Enforcement, Transformation: transformation,
	}, nil
}

// materializeCapturedGenerationAttemptV8 projects an already-admitted captured
// v8 generation projection into attempt evidence. The captured generation
// bytes/ref, projection identity/enforcement and the target executor kind are
// recorded as evidence directly; the response contract, catalog mapping and
// reconstructed equality are not re-admitted here. Storage faults remain
// errors.
func materializeCapturedGenerationAttemptV8(storage *store.Store, contract request.ResponseContract, target catalog.ResolvedTarget) (generationAttemptEvidence, error) {
	projection := contract.GenerationProjection
	if projection == nil {
		return generationAttemptEvidence{}, errors.New("captured generation projection is absent")
	}
	ref, err := storage.PutBlob(projection.GenerationSchema)
	if err != nil {
		return generationAttemptEvidence{}, err
	}
	transformation, err := capturedGenerationTransformation(target.WiringKind)
	if err != nil {
		return generationAttemptEvidence{}, err
	}
	return generationAttemptEvidence{
		ExecutorKind: target.WiringKind, ProjectionRef: projection.ProjectionRef,
		GenerationSHA256: projection.GenerationSchemaSHA256, GenerationRef: ref,
		Enforcement: projection.Enforcement, Transformation: transformation,
	}, nil
}

// capturedGenerationTransformation projects the executor kind's submission
// transformation. The captured enforcement is evidence and is not re-proved
// against the catalog constant here.
func capturedGenerationTransformation(kind string) (generationTransformationWire, error) {
	switch kind {
	case "mcp_stdio", "pi_extension", "in_process_fixture":
		return generationTransformationWire{Name: "none", Observability: "submission_record"}, nil
	}
	return generationTransformationWire{}, errors.New("captured executor kind has no generation transformation")
}

func requestTransformation(kind, enforcement string) (generationTransformationWire, error) {
	if enforcement != catalog.EnforcementSubmissionTool {
		return generationTransformationWire{}, errors.New("illegal generation enforcement")
	}
	switch kind {
	case "mcp_stdio", "pi_extension", "in_process_fixture":
		return generationTransformationWire{Name: "none", Observability: "submission_record"}, nil
	}
	return generationTransformationWire{}, errors.New("illegal generation transformation/enforcement pair")
}

func nextUnavailableTarget(terminal bool, position, targetCount, tolerance int) (int, bool) {
	next := position + 1
	return next, terminal && next < min(targetCount, tolerance+1)
}

// transitionFault injects failures at the advance-transition persistence
// points (data-model §5: a failure before dispatch spends no call). Tests
// override it; production always passes through.
var transitionFault = func(point string) error { return nil }

// isFallbackTrigger names the exact outcome set that may auto-advance on
// initial Review dispatch (spec 031 FR-001/FR-002). The action-matrix test
// checks this predicate against the full authoritative outcome catalog.
func isFallbackTrigger(outcome string) bool {
	return outcome == inference.OutcomeLaunchRefused || outcome == inference.OutcomeWiringFailure
}

func applyGenerationEvidenceReview(attempt *reviewAttemptWire, evidence generationAttemptEvidence) {
	attempt.ExecutorKind = evidence.ExecutorKind
	attempt.ProjectionRef = evidence.ProjectionRef
	attempt.GenerationSchemaSHA256 = evidence.GenerationSHA256
	attempt.GenerationContractRef = &evidence.GenerationRef
	attempt.GenerationEnforcement = evidence.Enforcement
	transformation := evidence.Transformation
	attempt.GenerationTransformation = &transformation
}

func applyGenerationEvidenceInference(attempt *inferenceAttemptWire, evidence generationAttemptEvidence) {
	attempt.ExecutorKind = evidence.ExecutorKind
	attempt.ProjectionRef = evidence.ProjectionRef
	attempt.GenerationSchemaSHA256 = evidence.GenerationSHA256
	attempt.GenerationContractRef = &evidence.GenerationRef
	attempt.GenerationEnforcement = evidence.Enforcement
	transformation := evidence.Transformation
	attempt.GenerationTransformation = &transformation
}
