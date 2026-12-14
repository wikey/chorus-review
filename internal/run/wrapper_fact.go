package run

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/managedfixture"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func materializeWrapperFactV2(wrapped inference.WrapperObservationV2) wrapperFact {
	return wrapperFact{SchemaVersion: 2, WrapperSchemaVersion: wrapped.SchemaVersion, WrapperSchema: wrapped.WrapperSchema, ExecutorKind: wrapped.ExecutorKind, Parsed: true, Availability: wrapped.Availability, OperationOutcome: wrapped.OperationOutcome, Provider: wrapped.ConfiguredIdentity.Provider, Model: wrapped.Model, API: wrapped.ConfiguredIdentity.API, SchemaSHA256: wrapped.SchemaSHA256, CanonicalSchemaSHA256: wrapped.CanonicalSchemaSHA256, ProjectionRef: wrapped.ProjectionRef, GenerationSchemaSHA256: wrapped.GenerationSchemaSHA256, GenerationEnforcement: wrapped.GenerationEnforcement, GenerationTransformation: wrapped.GenerationTransformation, GenerationObservability: wrapped.GenerationObservability, DesignatedContentProvenance: wrapped.DesignatedContentProvenance, ErrorCode: wrapped.ErrorCode, PreInferenceFailure: wrapped.PreInferenceFailure}
}

const InferenceProcessArtifactV2 = "chorus-review.inference-process.v2"
const InferenceObservationArtifactV2 = "chorus-review.inference-observation.v2"

type inferenceProcessRecordV2 struct {
	Schema   string                      `json:"process_schema"`
	Nonce    string                      `json:"attempt_nonce"`
	Evidence inference.AttemptEvidenceV2 `json:"evidence"`
	Process  *inference.ProcessResultV2  `json:"process,omitempty"`
}

func seamTargetFor(target catalog.ResolvedTarget, contract request.ResponseContract) inference.SeamTarget {
	seam := inference.SeamTarget{
		TargetRef:             target.TargetRef,
		Provider:              target.Provider,
		Model:                 target.Model,
		API:                   target.API,
		ExecutorKind:          target.WiringKind,
		CanonicalSchemaSHA256: contract.SHA256,
		GenerationEnforcement: catalog.EnforcementSubmissionTool,
	}
	if contract.GenerationProjection != nil {
		seam.ProjectionRef = contract.GenerationProjection.ProjectionRef
		seam.GenerationSchemaSHA256 = contract.GenerationProjection.GenerationSchemaSHA256
	}
	return seam
}

type nativeDispatchPreparationKey struct{}

// One captured call supplies its owner mode and serialized execution-entry
// transaction. The result is transferred back from the same
// worker after it finishes, not through the owner or a registry.
type nativeDispatchPreparation struct {
	attempt, target, client string
	request                 store.ContentRef
	catalog                 bool
	recipe                  inference.NativeRecipe
	enter                   func(inference.Attempt, inference.LaunchAssessment) (inference.NativeOwnerBinding, error)
	binding                 inference.NativeOwnerBinding
	supervisionJoined       bool
	ordinaryCovered         bool
}

// dispatchInferenceAttemptV2 materializes the complete process-v2 path and
// supplies verified managed-fixture content through the ordinary attempt seam.
func dispatchInferenceAttemptV2(ctx context.Context, storage *store.Store, target catalog.ResolvedTarget, envelope request.ExecutorRequestV7, canonical []byte, bundleBinding BundleBindingV1, attemptBase string) (inference.AttemptResultV2, store.ContentRef, error) {
	notLaunched := inference.AttemptResultV2{Cleanup: inference.NoLaunchCleanup("")}
	if envelope.ResponseContract.GenerationProjection == nil {
		return notLaunched, store.ContentRef{}, errors.New("attempt requires a generation projection")
	}
	var fixtureBinding *catalog.FixtureExecutionBindingV1
	var err error
	if envelope.RequestSchema == request.ExecutorRequestSchemaV8 {
		// Native v8 builders already own fixture closure. Dispatch projects the
		// captured binding instead of re-admitting resolution/manifest/request.
		fixtureBinding = envelope.FixtureExecutionBinding
	} else {
		fixtureBinding, err = validateFixtureAttemptAuthority(storage, target, envelope, bundleBinding)
		if err != nil {
			return notLaunched, store.ContentRef{}, err
		}
	}
	serverBinary, forwarderShim := "", ""
	if target.WiringKind != inference.WiringInProcessFixture {
		serverBinary, err = os.Executable()
		if err != nil {
			return notLaunched, store.ContentRef{}, err
		}
		forwarderShim = filepath.Join(filepath.Dir(filepath.Dir(serverBinary)), filepath.FromSlash(nativeProductPiForwarderMember))
	}
	profileEvidence, err := inference.EvidenceForV2(target.Client, target.ClientProfileSHA256)
	if err != nil {
		return notLaunched, store.ContentRef{}, err
	}
	spec := inference.AttemptSpec{Profile: target.Client, ProfileEvidenceV2: profileEvidence, Target: seamTargetFor(target, envelope.ResponseContract), SchemaBytes: envelope.ResponseContract.GenerationProjection.GenerationSchema, RenderedPrompt: envelope.RenderedRequest, EnvelopeBytes: canonical, ServerBinary: serverBinary, ForwarderShim: forwarderShim, AttemptRoot: storage.AttemptRoot()}
	if target.WiringKind == inference.WiringInProcessFixture {
		spec.FixtureBuild = func() ([]byte, error) {
			if envelope.RequestSchema == request.ExecutorRequestSchemaV8 {
				return managedfixture.RespondCapturedV8(envelope)
			}
			return managedfixture.Respond(envelope, fixtureBinding)
		}
	}
	var attemptRun inference.AttemptResultV2
	var runErr error
	native, _ := ctx.Value(nativeDispatchPreparationKey{}).(*nativeDispatchPreparation)
	if native != nil {
		request := store.ContentRef{BlobRef: fmt.Sprintf("sha256:%x", sha256.Sum256(canonical)), ByteLength: int64(len(canonical))}
		if target.WiringKind == inference.WiringInProcessFixture || native.enter == nil || native.binding.Valid() || native.attempt != attemptBase || native.target != target.TargetRef || native.client != target.Client.ClientRef || native.request != request {
			return notLaunched, store.ContentRef{}, errors.New("prepared native dispatch differs from its captured call")
		}
		enter := func(attempt inference.Attempt, assessment inference.LaunchAssessment) (inference.NativeOwnerBinding, error) {
			binding, err := native.enter(attempt, assessment)
			if err == nil && (!binding.Valid() || binding.AttemptID != native.attempt) {
				return inference.NativeOwnerBinding{}, errors.New("native entry returned a different captured attempt")
			}
			if err == nil {
				native.binding = binding
			}
			return binding, err
		}
		if native.catalog {
			attemptRun, runErr = inference.RunCatalogNativeAttemptV2(ctx, spec, enter)
		} else {
			attemptRun, runErr = inference.RunPreparedNativeAttemptV2(ctx, spec, native.recipe, enter)
		}
		native.supervisionJoined = attemptRun.ScopedSupervisionJoined && attemptRun.Evidence.Cleanup.Clean
		if !native.binding.Valid() {
			if runErr == nil {
				runErr = errors.New("prepared native dispatch did not enter execution")
			}
			return attemptRun, store.ContentRef{}, runErr
		}
	} else {
		attemptRun, runErr = inference.RunAttemptV2(ctx, spec)
	}
	if runErr != nil && !attemptRun.Cleanup.Established() {
		return attemptRun, store.ContentRef{}, runErr
	}
	// Preserve established physical results on dispatch errors. The caller
	// still receives the error and publishes no semantic attempt capture.
	processBytes, err := json.Marshal(inferenceProcessRecordV2{Schema: InferenceProcessArtifactV2, Nonce: attemptRun.Attempt.Nonce, Evidence: attemptRun.Evidence, Process: attemptRun.Process})
	if err != nil {
		return attemptRun, store.ContentRef{}, errors.Join(runErr, err)
	}
	processRef, err := storage.PutBlob(processBytes)
	if err == nil && native == nil {
		if checkpointErr := publishAttemptResultCheckpoint(ctx, storage, attemptBase, target, canonical, attemptRun, processRef); checkpointErr != nil {
			err = fmt.Errorf("publish exact attempt result checkpoint: %w", checkpointErr)
		}
	}
	return attemptRun, processRef, errors.Join(runErr, err)
}

func validateFixtureAttemptAuthority(storage *store.Store, target catalog.ResolvedTarget, envelope request.ExecutorRequestV7, bundleBinding BundleBindingV1) (*catalog.FixtureExecutionBindingV1, error) {
	if target.WiringKind != inference.WiringInProcessFixture && envelope.FixtureExecutionBinding == nil {
		return nil, nil
	}
	if !reflect.DeepEqual(envelope.Target, target) {
		return nil, errors.New("managed fixture request target differs from dispatch target")
	}
	if envelope.RequestSchema == request.ExecutorRequestSchemaV8 {
		if err := request.ValidateExecutorRequestV8(envelope); err != nil {
			return nil, errors.New("managed fixture executor request is invalid")
		}
		data, err := storage.ReadBlob(envelope.ConfigurationResolutionRef)
		if err != nil {
			return nil, errors.New("managed fixture v8 resolution is missing")
		}
		resolution, err := DecodeConfigurationResolutionV8(data)
		if err != nil {
			return nil, errors.New("managed fixture v8 resolution is invalid")
		}
		stored, err := readJSON[BundleBindingV1](storage, resolution.BundleBindingRef)
		if err != nil || ValidateBundleBindingV1(stored) != nil || !reflect.DeepEqual(stored, bundleBinding) {
			return nil, errors.New("managed fixture v8 bundle binding is invalid")
		}
		manifestBytes, err := storage.ReadBlob(bundleBinding.ManifestRef)
		if err != nil || validateCapturedManifestV8(bundleBinding, resolution, manifestBytes) != nil {
			return nil, errors.New("managed fixture v8 manifest closure is invalid")
		}
		if err = ValidateFixtureExecutionClosureV8(resolution, bundleBinding, target, envelope.FixtureExecutionBinding); err != nil {
			return nil, err
		}
		return resolution.FixtureExecutionBinding, nil
	}
	if err := request.ValidateExecutorRequestV7(envelope); err != nil {
		return nil, errors.New("managed fixture executor request is invalid")
	}
	resolution, err := readJSON[ConfigurationResolutionV6](storage, envelope.ConfigurationResolutionRef)
	if err != nil || ValidateConfigurationResolutionV6(resolution) != nil {
		return nil, errors.New("managed fixture configuration resolution is invalid")
	}
	storedBinding, err := readJSON[BundleBindingV1](storage, resolution.BundleBindingRef)
	if err != nil || ValidateBundleBindingV1(storedBinding) != nil || !reflect.DeepEqual(storedBinding, bundleBinding) {
		return nil, errors.New("managed fixture bundle binding is invalid")
	}
	manifestBytes, err := storage.ReadBlob(bundleBinding.ManifestRef)
	if err != nil || validateCapturedManifestV2(bundleBinding, resolution, manifestBytes) != nil {
		return nil, errors.New("managed fixture manifest closure is invalid")
	}
	if err = ValidateFixtureExecutionClosure(resolution, bundleBinding, target, envelope.FixtureExecutionBinding); err != nil {
		return nil, err
	}
	return resolution.FixtureExecutionBinding, nil
}
