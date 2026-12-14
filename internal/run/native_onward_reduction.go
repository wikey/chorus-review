package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

const nativeOnwardPresentation = "native_onward_overlap"

type nativeOnwardDisclosure struct {
	Scope nativeOnwardScope
	Risks []nativeRetryRisk
}

func computeNativeOnwardDisclosure(log ReducedRunLog, entry store.RunLogEntryV2) (*nativeOnwardDisclosure, error) {
	if len(entry.Facts) != 5 || entry.StepRef == nil || entry.StageRef == nil {
		return nil, errors.New("invalid onward interaction fields")
	}
	raw, err := fact(entry, "onward_scope")
	if err != nil {
		return nil, err
	}
	wire, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(wire))
	decoder.DisallowUnknownFields()
	var scope nativeOnwardScope
	if err := decoder.Decode(&scope); err != nil {
		return nil, err
	}
	if scope.Stage != *entry.StageRef || scope.Step != *entry.StepRef || scope.Wave != entry.Refs[1] || scope.Plan != entry.Refs[2] {
		return nil, errors.New("onward interaction scope differs from its exact owner, wave or plan")
	}
	risks, err := validateRecordedNativeOnwardScope(log, scope)
	if err != nil {
		return nil, err
	}
	return &nativeOnwardDisclosure{Scope: scope, Risks: risks}, nil
}

// The reducer only cross-checks serialized coordinates. The producer and Cue
// path must also prove exact graph eligibility from the captured plan bytes.
func validateRecordedNativeOnwardScope(log ReducedRunLog, scope nativeOnwardScope) ([]nativeRetryRisk, error) {
	owner := log.Steps[scope.Step]
	if !validContentRef(scope.Wave) || !validContentRef(scope.Plan) || scope.Cap < 0 || len(scope.Members) == 0 || scope.Stage == "" || owner.Stage != scope.Stage || !owner.Started || (owner.Status != "open" && owner.Status != "awaiting_input") || log.PendingAttemptArtifact != "" ||
		!slices.Contains(owner.Inputs, ArtifactRef{AssignmentWaveArtifactV1, scope.Wave}) || !slices.Contains(owner.Inputs, ArtifactRef{ParallelCallPlanArtifactV1, scope.Plan}) || !slices.ContainsFunc(log.AssignmentExecution.Waves, func(row AssignmentWaveState) bool {
		return row.ArtifactRef == scope.Wave && row.Status == "authorized"
	}) {
		return nil, errors.New("onward scope lacks its current recorded wave and owner")
	}
	for _, attempt := range log.Attempts {
		if attempt.Status == "running" {
			return nil, errors.New("onward scope retains a current running attempt")
		}
	}
	risks, digest, err := nativeRetryRiskSnapshot(log)
	if err != nil || len(risks) == 0 || digest != scope.RiskDigest {
		return nil, errors.Join(errors.New("onward scope lacks its current native risk"), err)
	}
	seen := map[store.ContentRef]bool{}
	for _, member := range scope.Members {
		if seen[member.Assignment] || !slices.Contains(owner.Inputs, ArtifactRef{AssignmentArtifactV1, member.Assignment}) || !slices.Contains(owner.Inputs, ArtifactRef{request.ExecutorRequestSchemaV8, member.Request}) {
			return nil, errors.New("onward scope has a duplicate or unrecorded member")
		}
		if err := validateUnenteredOnwardMember(log, scope, member); err != nil {
			return nil, err
		}
		seen[member.Assignment] = true
	}
	return risks, nil
}

func validateRecordedNativeOnwardAnswer(log ReducedRunLog, entry store.RunLogEntryV2, disclosure ReducedLogInteraction, actions []any, inputIndex int) error {
	owner := disclosure.Requested
	if owner == nil || entry.StepRef == nil || entry.StageRef == nil || owner.Step != *entry.StepRef || owner.Stage != *entry.StageRef || len(actions) != 1 || len(entry.Facts) != 5 {
		return errors.New("onward answer differs from its exact pending owner")
	}
	action, ok := actions[0].(string)
	if !ok || action != "proceed" && action != "stop" {
		return errors.New("onward answer has no supported action")
	}
	digest, err := factString(entry, "onward_scope_digest", false)
	index, indexErr := factNonnegativeInt(entry, "answer_input_index")
	if err != nil || indexErr != nil || index != inputIndex {
		return errors.New("onward answer lacks its scope digest or next input position")
	}
	scope := &disclosure.Onward.Scope
	response := nativeOnwardResponse{nativeOnwardResponseSchema, action, disclosure.Revision, digest}
	if err := validateNativeOnwardResponse(response, disclosure.Revision, scope, scope); err != nil {
		return err
	}
	if action == "stop" {
		return nil
	}
	_, err = validateRecordedNativeOnwardScope(log, *scope)
	return err
}
