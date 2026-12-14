package run

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func framingWaveStatusV8(state State, ref store.ContentRef) string {
	for _, row := range state.AssignmentExecution.Waves {
		if row.ArtifactRef == ref {
			return row.Status
		}
	}
	return ""
}

// Decoded requests supply call data. Resume and executor code checks current
// permission to use that data.
type ballotCallV8 = waveCallV8

func readCapturedFramingRequestV8(reader *store.Store, assignment store.ContentRef, inputs []ArtifactRef) (request.ExecutorRequestV8, []byte, store.ContentRef, error) {
	var envelope request.ExecutorRequestV8
	var wire []byte
	var requestRef store.ContentRef
	for _, input := range inputs {
		if input.ArtifactType != request.ExecutorRequestSchemaV8 {
			continue
		}
		data, err := reader.ReadBlob(input.Content)
		if err != nil {
			return request.ExecutorRequestV8{}, nil, store.ContentRef{}, err
		}
		candidate, err := request.DecodeCapturedExecutorRequestV8(data)
		if err != nil {
			return request.ExecutorRequestV8{}, nil, store.ContentRef{}, err
		}
		if candidate.AssignmentRef != assignment {
			continue
		}
		if requestRef.BlobRef != "" {
			return request.ExecutorRequestV8{}, nil, store.ContentRef{}, errors.New("captured framing call has duplicate recorded request")
		}
		envelope, wire, requestRef = candidate, data, input.Content
	}
	if requestRef.BlobRef == "" {
		return request.ExecutorRequestV8{}, nil, store.ContentRef{}, errors.New("captured framing call lacks its recorded request")
	}
	return envelope, wire, requestRef, nil
}

// New ballot results use the finding inventory and whole-ballot limits from
// the recorded task.
type capturedBallotTaskV8 struct {
	FindingRefs []string              `json:"finding_refs"`
	Limits      *catalog.BallotLimits `json:"member_ballot_limits"`
}

func readCapturedBallotCallV8(reader *store.Store, row AssignmentState, inputs []ArtifactRef, bundleRef, waveRef store.ContentRef) (ballotCallV8, error) {
	envelope, wire, requestRef, err := readCapturedFramingRequestV8(reader, row.AssignmentArtifactRef, inputs)
	if err != nil {
		return ballotCallV8{}, err
	}
	call, err := hydrateCapturedBallotCallV8(reader, row, envelope, bundleRef, waveRef)
	if err != nil {
		return ballotCallV8{}, err
	}
	return ballotCallV8{call: call, envelope: envelope, wire: wire, requestRef: requestRef}, nil
}

// Hydration prepares a call from recorded assignment and request data. It
// reads executable bundle data but grants no permission to dispatch.
func hydrateCapturedBallotCallV8(reader *store.Store, row AssignmentState, envelope request.ExecutorRequestV8, bundleRef, waveRef store.ContentRef) (stageCall, error) {
	fail := func(err error) (stageCall, error) { return stageCall{}, err }
	if row.DecisionRef == nil {
		return fail(errors.New("captured ballot call lacks its recorded decision"))
	}
	owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
	if err != nil {
		return fail(err)
	}
	return hydrateBallotCallFromOwnerV8(reader, row, owner, envelope, bundleRef, waveRef)
}

func hydrateBallotCallFromOwnerV8(reader *store.Store, row AssignmentState, owner AssignmentV1, envelope request.ExecutorRequestV8, bundleRef, waveRef store.ContentRef) (stageCall, error) {
	fail := func(err error) (stageCall, error) { return stageCall{}, err }
	if row.DecisionRef == nil {
		return fail(errors.New("captured ballot call lacks its recorded decision"))
	}
	if owner.StepRef != "framing_ballots" {
		return fail(errors.New("captured ballot call belongs to another recorded step"))
	}
	if len(envelope.RequestSuffixParts) < 2 || len(envelope.ResponseContract.CanonicalSchema) == 0 || envelope.ResponseContract.ModelCallBinding == nil || envelope.ResponseContract.ModelCallBinding.ContextRef == "" {
		return fail(errors.New("captured ballot call lacks its task, schema or execution context"))
	}
	var task capturedBallotTaskV8
	if err := json.Unmarshal(envelope.RequestSuffixParts[1].Content, &task); err != nil {
		return fail(err)
	}
	if task.FindingRefs == nil || task.Limits == nil {
		return fail(errors.New("captured ballot call lacks recorded findings or whole-ballot limits"))
	}
	bundle, err := readJSON[BundleBindingV1](reader, bundleRef)
	if err != nil {
		return fail(err)
	}
	raw, admitted := ballotResponseParsersV8(task.FindingRefs, *task.Limits)
	parse := framingProviderParserV8(envelope.Target.WiringKind, raw, admitted)
	return stageCall{TaskRef: owner.TaskRef, StageRef: "framing", Role: owner.RoleID, Target: envelope.Target, ContractType: envelope.ResponseContract.ArtifactType, ContextRef: envelope.ResponseContract.ModelCallBinding.ContextRef, Contract: envelope.ResponseContract.CanonicalSchema, AssignmentID: owner.AssignmentRef, AssignmentRef: row.AssignmentArtifactRef, DecisionRef: *row.DecisionRef, WaveRef: waveRef, CompatibleTargetRefs: slices.Clone(owner.CompatibleRegistryTargetRefs), ResolvedTargetRef: envelope.ResolvedTargetRef, BundleBinding: bundle, Parse: parse, Semantic: func(value any) error {
		if _, ok := value.(deliberate.RawFindingBallotResponse); !ok {
			return errors.New("captured ballot call has an invalid typed result")
		}
		return nil
	}}, nil
}

func readCapturedCounselCallV8(reader *store.Store, row AssignmentState, inputs []ArtifactRef, bundleRef, waveRef store.ContentRef, recovery *stageRecoveryAuthority) (counselCallV8, error) {
	envelope, wire, requestRef, err := readCapturedFramingRequestV8(reader, row.AssignmentArtifactRef, inputs)
	if err != nil {
		return counselCallV8{}, err
	}
	call, err := hydrateCapturedCounselCallV8(reader, row, envelope, bundleRef, waveRef, recovery)
	if err != nil {
		return counselCallV8{}, err
	}
	return counselCallV8{call: call, envelope: envelope, wire: wire, requestRef: requestRef}, nil
}

// New Counsel results use the recorded task's findings and answered questions.
// Hydration preserves those operands and leaves current permission to callers.
func hydrateCapturedCounselCallV8(reader *store.Store, row AssignmentState, envelope request.ExecutorRequestV8, bundleRef, waveRef store.ContentRef, recovery *stageRecoveryAuthority) (stageCall, error) {
	fail := func(err error) (stageCall, error) { return stageCall{}, err }
	if row.DecisionRef == nil {
		return fail(errors.New("captured counsel call lacks its recorded decision"))
	}
	owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
	if err != nil {
		return fail(err)
	}
	return hydrateCounselCallFromOwnerV8(reader, row, owner, envelope, bundleRef, waveRef, recovery)
}

func hydrateCounselCallFromOwnerV8(reader *store.Store, row AssignmentState, owner AssignmentV1, envelope request.ExecutorRequestV8, bundleRef, waveRef store.ContentRef, recovery *stageRecoveryAuthority) (stageCall, error) {
	fail := func(err error) (stageCall, error) { return stageCall{}, err }
	if row.DecisionRef == nil {
		return fail(errors.New("captured counsel call lacks its recorded decision"))
	}
	if owner.StepRef != "framing_counsel" {
		return fail(errors.New("captured counsel call belongs to another recorded step"))
	}
	if len(envelope.RequestSuffixParts) < 2 || len(envelope.ResponseContract.CanonicalSchema) == 0 || envelope.ResponseContract.ModelCallBinding == nil || envelope.ResponseContract.ModelCallBinding.ContextRef == "" {
		return fail(errors.New("captured counsel call lacks its task, schema or execution context"))
	}
	var task request.CounselTaskInput
	if err := json.Unmarshal(envelope.RequestSuffixParts[1].Content, &task); err != nil {
		return fail(err)
	}
	if task.Findings == nil {
		return fail(errors.New("captured counsel call lacks its recorded finding inventory"))
	}
	if task.OwnBallot == nil {
		return fail(errors.New("captured counsel call lacks its recorded role-local ballot task"))
	}
	raw, admitted, semantic := counselResponseParsersV8(task, envelope.ResponseContract.CanonicalSchema)
	parse := framingProviderParserV8(envelope.Target.WiringKind, raw, admitted)
	bundle, err := readJSON[BundleBindingV1](reader, bundleRef)
	if err != nil {
		return fail(err)
	}
	return stageCall{TaskRef: owner.TaskRef, StageRef: "framing", Role: owner.RoleID, Target: envelope.Target, ContractType: envelope.ResponseContract.ArtifactType, ContextRef: envelope.ResponseContract.ModelCallBinding.ContextRef, Contract: envelope.ResponseContract.CanonicalSchema, AssignmentID: owner.AssignmentRef, AssignmentRef: row.AssignmentArtifactRef, DecisionRef: *row.DecisionRef, WaveRef: waveRef, CompatibleTargetRefs: slices.Clone(owner.CompatibleRegistryTargetRefs), ResolvedTargetRef: envelope.ResolvedTargetRef, BundleBinding: bundle, Parse: parse, Semantic: semantic, Recovery: recovery}, nil
}
