package run

import (
	"errors"
	"slices"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

const nativeOnwardResponseSchema = "chorus-review.onward-overlap-response.v1"

type nativeOnwardResponse struct {
	ResponseSchema string `json:"response_schema"`
	Action         string `json:"action"`
	Revision       int64  `json:"revision"`
	ScopeDigest    string `json:"scope_digest"`
}

// Match the closed captured response to its owning disclosure. A proceed
// never inherits a different current eligible set or material risk snapshot.
func validateNativeOnwardResponse(response nativeOnwardResponse, revision int64, offered, current *nativeOnwardScope) error {
	if offered == nil || revision < 1 || response.Revision != revision || response.ResponseSchema != nativeOnwardResponseSchema || (response.Action != "proceed" && response.Action != "stop") {
		return errors.New("onward response is not for its current interaction revision and action")
	}
	blob, err := prepareWaveJSON(offered)
	if err != nil || response.ScopeDigest != blob.Ref.BlobRef {
		return errors.New("onward response differs from its exact offered scope")
	}
	if response.Action == "stop" {
		return nil
	}
	if current == nil {
		return errors.New("onward dispatch is no longer eligible")
	}
	again, err := prepareWaveJSON(current)
	if err != nil || again.Ref != blob.Ref {
		return errors.New("onward eligibility or risk changed after disclosure")
	}
	return nil
}

// The onward scope refers to the captured ordinary plan, not a new plan or a
// recovery retry. Requests and assessments pin the effects in captured order.
// This value does not grant dispatch authority.
type nativeOnwardScope struct {
	Stage      string               `json:"stage"`
	Step       string               `json:"step"`
	Wave       store.ContentRef     `json:"wave"`
	Plan       store.ContentRef     `json:"plan"`
	Cap        int                  `json:"max_parallel_calls"`
	RiskDigest string               `json:"native_risk_digest"`
	Members    []nativeOnwardMember `json:"members"`
}

type nativeOnwardMember struct {
	Assignment store.ContentRef           `json:"assignment"`
	Request    store.ContentRef           `json:"request"`
	Target     string                     `json:"target"`
	Assessment inference.LaunchAssessment `json:"assessment"`
}

func onwardScopeContainsRemaining(offered, current nativeOnwardScope) bool {
	if offered.Stage != current.Stage || offered.Step != current.Step || offered.Wave != current.Wave || offered.Plan != current.Plan || offered.Cap != current.Cap || offered.RiskDigest != current.RiskDigest || len(current.Members) == 0 {
		return false
	}
	remaining := current.Members
	for _, member := range offered.Members {
		if len(remaining) != 0 && member == remaining[0] {
			remaining = remaining[1:]
		}
	}
	return len(remaining) == 0
}

// The graph selector supplies the exact eligible effects. Cross-check those
// against their reduced owner, rows and captured batch order without making a
// new target choice or interpreting a missing attempt as an unsuccessful one.
func deriveNativeOnwardScope(log ReducedRunLog, desc OperationDescription, position wavePosition, action waveAction, members map[store.ContentRef]nativeOnwardMember) (*nativeOnwardScope, error) {
	if action.Kind != waveDispatchCaptured || len(action.Members) == 0 || desc.Kind != StepKindWave || log.Status != "running" || log.PendingInteraction != nil || log.PendingAttemptArtifact != "" {
		return nil, errors.New("onward scope lacks an eligible open dispatch")
	}
	current, err := selectWaveAction(desc, position, nil)
	if err != nil || current.Kind != action.Kind || !slices.Equal(current.Members, action.Members) {
		return nil, errors.New("onward scope differs from current wave eligibility")
	}
	plan := position.Plan
	if position.WaveStatus != "authorized" || position.Wave == nil || plan == nil || plan.InteractionRef != nil || plan.Mode != "profile_policy" || plan.StageRef != desc.StageRef || plan.AssignmentWaveRef != position.WaveRef || plan.CallFamilyRef != position.Wave.WaveRef || !validContentRef(position.PlanRef) || len(position.Continuations) != 0 {
		return nil, errors.New("onward scope lacks its captured ordinary wave plan")
	}
	if err := ValidateParallelCallPlan(*plan); err != nil {
		return nil, err
	}
	owner := log.Steps[desc.StepRef]
	if owner.Stage != desc.StageRef || !owner.Started || owner.Status != "open" || !slices.Contains(owner.Inputs, ArtifactRef{ParallelCallPlanArtifactV1, position.PlanRef}) || !slices.Contains(owner.Inputs, ArtifactRef{AssignmentWaveArtifactV1, position.WaveRef}) || !slices.ContainsFunc(log.AssignmentExecution.Waves, func(row AssignmentWaveState) bool {
		return row.ArtifactRef == position.WaveRef && row.WaveRef == plan.CallFamilyRef && row.Status == "authorized"
	}) {
		return nil, errors.New("onward scope lost its exact recorded owner")
	}
	risks, digest, err := nativeRetryRiskSnapshot(log)
	if err != nil || len(risks) == 0 {
		return nil, err
	}
	for _, attempt := range log.Attempts {
		if attempt.Status == "running" {
			return nil, errors.New("onward disclosure waits for current attempt settlement")
		}
	}
	scope := &nativeOnwardScope{Stage: desc.StageRef, Step: desc.StepRef, Wave: position.WaveRef, Plan: position.PlanRef, Cap: plan.ConfiguredMaxParallelCalls, RiskDigest: digest, Members: []nativeOnwardMember{}}
	if len(members) != len(action.Members) {
		return nil, errors.New("onward assessments differ from the eligible effect set")
	}
	at := 0
	for _, batch := range plan.Batches {
		for _, planned := range batch.Calls {
			member, ready := members[planned.AssignmentRef]
			if !ready {
				continue
			}
			if at >= len(action.Members) || action.Members[at] != planned.AssignmentRef || member.Assignment != planned.AssignmentRef || !slices.Contains(position.Wave.AssignmentRefs, member.Assignment) || !slices.Contains(owner.Inputs, ArtifactRef{request.ExecutorRequestSchemaV8, member.Request}) {
				return nil, errors.New("onward effect differs from its captured order or request")
			}
			index := slices.IndexFunc(position.Members, func(p waveMemberPosition) bool { return p.Row.AssignmentArtifactRef == member.Assignment })
			if index < 0 {
				return nil, errors.New("onward member has no exact graph position")
			}
			captured := position.Members[index]
			if captured.Request != member.Request || captured.Owner.StageRef != desc.StageRef || captured.Owner.TaskRef != planned.TaskRef || captured.Owner.PredecessorAssignmentRef != nil || captured.Owner.TargetPolicySource == "recovery_pin" || len(captured.NonEntry) != 0 {
				return nil, errors.New("onward member differs from its ordinary graph position")
			}
			if err := validateUnenteredOnwardMember(log, *scope, member); err != nil {
				return nil, err
			}
			scope.Members = append(scope.Members, member)
			at++
		}
	}
	if at != len(action.Members) {
		return nil, errors.New("onward scope omits a selected position")
	}
	return scope, nil
}

func validateUnenteredOnwardMember(log ReducedRunLog, scope nativeOnwardScope, member nativeOnwardMember) error {
	catalog := member.Assessment == inference.NativeCatalogLaunchAssessment()
	if !validContentRef(member.Assignment) || !validContentRef(member.Request) || member.Target == "" || nativeEntryOwnerLabel(catalog, member.Assessment) == "" {
		return errors.New("onward member has no exact native request and owner mode")
	}
	if len(scope.Members) != 0 && (scope.Members[0].Assessment == inference.NativeCatalogLaunchAssessment()) != catalog {
		return errors.New("onward scope mixes catalog and recipe owner modes")
	}
	if !slices.ContainsFunc(log.AssignmentExecution.Assignments, func(row AssignmentState) bool {
		return row.AssignmentArtifactRef == member.Assignment && (row.Status == "authorized" || row.Status == "running") && row.DecisionRef != nil && row.SupersededBy == nil && row.SelectedValueRef == nil && row.OperatorResponseRef == nil && len(row.AttemptRefs) == 0
	}) {
		return errors.New("onward member is not a current unentered assignment")
	}
	if current := log.AssignmentWaves[member.Assignment]; current != (store.ContentRef{}) && current != scope.Wave {
		return errors.New("onward member belongs to a different wave")
	}
	for _, call := range log.Calls {
		if call.Assignment == member.Assignment && (call.Step != scope.Step || call.Wave != scope.Wave || call.Request != member.Request || call.Target != member.Target) {
			return errors.New("onward member contradicts its recorded call")
		}
	}
	for _, attempt := range log.Attempts {
		if attempt.Assignment == member.Assignment {
			return errors.New("onward member already entered")
		}
	}
	return nil
}
