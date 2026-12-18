package run

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func readCapturedOptionsCallV8(reader *store.Store, row AssignmentState, inputs []ArtifactRef, bundleRef store.ContentRef) (stageCall, store.ContentRef, error) {
	envelope, _, ref, err := readCapturedOptionsRequestV8(reader, row.AssignmentArtifactRef, inputs)
	if err != nil {
		return stageCall{}, store.ContentRef{}, err
	}
	call, err := hydrateCapturedOptionsCallV8(reader, row, envelope, bundleRef)
	return call, ref, err
}

func readCapturedOptionsRequestV8(reader *store.Store, assignment store.ContentRef, inputs []ArtifactRef) (request.ExecutorRequestV8, []byte, store.ContentRef, error) {
	for _, input := range inputs {
		if input.ArtifactType != request.ExecutorRequestSchemaV8 {
			continue
		}
		wire, err := reader.ReadBlob(input.Content)
		if err != nil {
			return request.ExecutorRequestV8{}, nil, store.ContentRef{}, err
		}
		envelope, err := request.DecodeCapturedExecutorRequestV8(wire)
		if err != nil {
			return request.ExecutorRequestV8{}, nil, store.ContentRef{}, err
		}
		if envelope.AssignmentRef != assignment {
			continue
		}
		return envelope, wire, input.Content, nil
	}
	return request.ExecutorRequestV8{}, nil, store.ContentRef{}, errors.New("Options unstarted call lacks its captured request")
}

func hydrateCapturedOptionsCallV8(reader *store.Store, row AssignmentState, envelope request.ExecutorRequestV8, bundleRef store.ContentRef) (stageCall, error) {
	fail := func(err error) (stageCall, error) { return stageCall{}, err }
	if row.DecisionRef == nil {
		return fail(errors.New("Options captured call lacks its recorded decision"))
	}
	owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
	if err != nil {
		return fail(err)
	}
	return hydrateOptionsCallFromOwnerV8(reader, row, owner, envelope, bundleRef)
}

func hydrateOptionsCallFromOwnerV8(reader *store.Store, row AssignmentState, owner AssignmentV1, envelope request.ExecutorRequestV8, bundleRef store.ContentRef) (stageCall, error) {
	fail := func(err error) (stageCall, error) { return stageCall{}, err }
	if row.DecisionRef == nil {
		return fail(errors.New("Options captured call lacks its recorded decision"))
	}
	if len(envelope.RequestSuffixParts) < 2 || len(envelope.ResponseContract.CanonicalSchema) == 0 || envelope.ResponseContract.ModelCallBinding == nil || envelope.ResponseContract.ModelCallBinding.ContextRef == "" {
		return fail(errors.New("Options captured call lacks its task, schema or execution context"))
	}
	bundle, err := readJSON[BundleBindingV1](reader, bundleRef)
	if err != nil {
		return fail(err)
	}
	call := stageCall{TaskRef: owner.TaskRef, StageRef: owner.StageRef, Role: owner.RoleID, Target: envelope.Target, ContractType: envelope.ResponseContract.ArtifactType, ContextRef: envelope.ResponseContract.ModelCallBinding.ContextRef, Contract: envelope.ResponseContract.CanonicalSchema, AssignmentID: owner.AssignmentRef, AssignmentRef: row.AssignmentArtifactRef, DecisionRef: *row.DecisionRef, CompatibleTargetRefs: slices.Clone(owner.CompatibleRegistryTargetRefs), ResolvedTargetRef: envelope.ResolvedTargetRef, BundleBinding: bundle}
	switch owner.StepRef {
	case "options_generate":
		var task request.OptionsGenerationInputV8
		if err = json.Unmarshal(envelope.RequestSuffixParts[1].Content, &task); err != nil {
			return fail(err)
		}
		call.progressProblem = task.UnitRef
		call.Parse, call.Semantic = optionsGenerationParsersV8(call.Contract, call.ContextRef, task)
	case "options_evaluate":
		var task request.OptionsEvaluationInputV8
		if err = json.Unmarshal(envelope.RequestSuffixParts[1].Content, &task); err != nil {
			return fail(err)
		}
		call.progressProblem = task.UnitRef
		call.Parse, call.Semantic = optionsEvaluationParsersV8(call.Contract, task)
	default:
		return fail(errors.New("Options captured call has an unknown recorded stage"))
	}
	return call, nil
}
