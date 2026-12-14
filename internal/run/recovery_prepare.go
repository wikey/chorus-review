package run

import (
	"errors"
	"sort"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

type preparedRecoverySupply struct {
	Failure assignmentRecoveryFailure
	Action  assignmentRecoveryActionV1
	Value   preparedStageSupply
}

type reviewRecoveryPlan struct {
	Failure assignmentRecoveryFailure
	Action  assignmentRecoveryActionV1
}

type preparedRecoveryAnswer struct {
	Stop        bool
	Calls       []stageCall
	ReviewCalls []reviewRecoveryPlan
	Supplies    []preparedRecoverySupply
	Rejected    bool
}

func recoveryReviewRoleInRoster(roles []catalog.PreparedRole, id string) bool {
	for _, role := range roles {
		if role.Role.RoleID == id {
			return true
		}
	}
	return false
}
func prepareRecoveryAnswerWithRoles(reader *store.Store, state State, prepared catalog.Prepared, roles []catalog.PreparedRole, capturedV8 *catalog.PreparedConfigurationV3, interactionID string, presentation *ComputedRecoveryInteraction, response assignmentRecoveryResponseV1, acceptedSupplies ...map[store.ContentRef]preparedStageSupply) (preparedRecoveryAnswer, error) {
	if presentation == nil || presentation.InteractionID != interactionID || (state.Run.Status == "awaiting_input" && presentation.Revision != int64(state.Run.Revision)) || len(presentation.Failures) == 0 || state.PendingInteraction == nil || state.PendingInteraction.InteractionRef != interactionID {
		return preparedRecoveryAnswer{}, errors.New("recovery answer lacks an unresolved recorded interaction")
	}
	if response.ResponseSchema != "chorus-review.assignment-recovery-response.v1" {
		return preparedRecoveryAnswer{}, errors.New("invalid recovery response schema")
	}
	if response.Action == "stop" {
		if len(response.AssignmentActions) != 0 {
			return preparedRecoveryAnswer{}, errors.New("stop cannot contain assignment actions")
		}
		return preparedRecoveryAnswer{Stop: true}, nil
	}
	if response.Action != "resolve_assignments" || len(response.AssignmentActions) != len(presentation.Failures) {
		return preparedRecoveryAnswer{}, errors.New("recovery must resolve every unresolved assignment")
	}
	failures := make(map[store.ContentRef]ComputedRecoveryFailure, len(presentation.Failures))
	order := make(map[store.ContentRef]int, len(presentation.Failures))
	for i, failure := range presentation.Failures {
		if _, duplicate := failures[failure.Assignment]; duplicate {
			return preparedRecoveryAnswer{}, errors.New("duplicate recorded recovery assignment")
		}
		failures[failure.Assignment], order[failure.Assignment] = failure, i
	}
	// Sort a copy: the caller's decoded answer remains unchanged when
	// preparation refuses an element midway through the submitted family.
	actions := append([]assignmentRecoveryActionV1(nil), response.AssignmentActions...)
	sort.SliceStable(actions, func(i, j int) bool { return order[actions[i].AssignmentRef] < order[actions[j].AssignmentRef] })
	result := preparedRecoveryAnswer{}
	seen := make(map[store.ContentRef]bool, len(actions))
	for _, action := range actions {
		failure, ok := failures[action.AssignmentRef]
		if !ok || seen[action.AssignmentRef] {
			return preparedRecoveryAnswer{}, errors.New("recovery action set differs from recorded assignments")
		}
		seen[action.AssignmentRef] = true
		if failure.AssignmentIndex < 0 || failure.AssignmentIndex >= len(state.AssignmentExecution.Assignments) {
			return preparedRecoveryAnswer{}, errors.New("recorded recovery assignment index is absent")
		}
		row := state.AssignmentExecution.Assignments[failure.AssignmentIndex]
		if row.AssignmentArtifactRef != failure.Assignment || row.Status != "unresolved" {
			return preparedRecoveryAnswer{}, errors.New("recovery assignment differs from the recorded unresolved row")
		}
		prior, err := readJSON[AssignmentV1](reader, failure.Assignment)
		if err != nil {
			return preparedRecoveryAnswer{}, err
		}
		original := assignmentRecoveryFailure{Assignment: prior, AssignmentContent: failure.Assignment, Reason: failure.Reason, AttemptRefs: append([]store.ContentRef(nil), row.AttemptRefs...), WaveRef: presentation.Wave, CurrentTarget: failure.Target}
		switch action.Action {
		case "retry_same_target":
			if action.TargetRef != "" || action.ResponsePath != "" || action.ResponseSHA256 != "" || action.Preparation != "" {
				return preparedRecoveryAnswer{}, errors.New("retry contains unrelated fields")
			}
			action.TargetRef = failure.Target
			if original.Assignment.StageRef == "review" {
				if !recoveryReviewRoleInRoster(roles, original.Assignment.RoleID) {
					return preparedRecoveryAnswer{}, errors.New("Review recovery role is outside captured roster")
				}
				result.ReviewCalls = append(result.ReviewCalls, reviewRecoveryPlan{original, action})
			} else {
				call, err := reconstructRecoveryCall(reader, state, prepared, original, action, interactionID)
				if err != nil {
					return preparedRecoveryAnswer{}, err
				}
				result.Calls = append(result.Calls, call)
			}
		case "dispatch_target":
			if action.TargetRef == failure.Target || !containsString(failure.Actions, "retry") || !containsString(failure.CompatibleTargets, action.TargetRef) || action.ResponsePath != "" || action.ResponseSHA256 != "" || action.Preparation != "" {
				return preparedRecoveryAnswer{}, errors.New("unadvertised recovery target")
			}
			if original.Assignment.StageRef == "review" {
				if !recoveryReviewRoleInRoster(roles, original.Assignment.RoleID) {
					return preparedRecoveryAnswer{}, errors.New("Review recovery role is outside captured roster")
				}
				result.ReviewCalls = append(result.ReviewCalls, reviewRecoveryPlan{original, action})
			} else {
				call, err := reconstructRecoveryCall(reader, state, prepared, original, action, interactionID)
				if err != nil {
					return preparedRecoveryAnswer{}, err
				}
				result.Calls = append(result.Calls, call)
			}
		case "operator_supply_response":
			if !containsString(failure.Actions, "supply") {
				return preparedRecoveryAnswer{}, errors.New("unadvertised operator response action")
			}
			var value preparedStageSupply
			if len(acceptedSupplies) > 0 {
				var ok bool
				value, ok = acceptedSupplies[0][failure.Assignment]
				if !ok || action.TargetRef != "" || !validPreparation(action.Preparation) || value.Rejected {
					return preparedRecoveryAnswer{}, errors.New("accepted operator supply lacks captured prepared value")
				}
			} else {
				if capturedV8 != nil {
					value, err = prepareStageSupplyV8(reader, state, *capturedV8, original, action)
				} else {
					value, err = prepareStageSupply(reader, state, prepared, original, action)
				}
				if err != nil {
					return preparedRecoveryAnswer{}, err
				}
			}
			result.Supplies = append(result.Supplies, preparedRecoverySupply{Failure: original, Action: action, Value: value})
			result.Rejected = result.Rejected || value.Rejected
		default:
			return preparedRecoveryAnswer{}, errors.New("unadvertised recovery action")
		}
	}
	return result, nil
}
