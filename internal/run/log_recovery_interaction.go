package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"

	"github.com/wikey/chorus-review/internal/store"
)

const sharedRecoveryInteractionSchemaV1 = "chorus-review.recovery-interaction.v1"

// recoveryFailureLinkV1 names only previously admitted identities. In
// particular, neither a role name nor a potentially long diagnostic is copied
// into the presentation line.
type recoveryFailureLinkV1 struct {
	AssignmentIndex int    `json:"assignment_index"`
	AttemptSequence int    `json:"attempt_sequence"`
	Reason          string `json:"reason"`
}

type ComputedRecoveryFailure struct {
	Step, AttemptID, Role, Target, Outcome, Diagnostic, Reason string
	Assignment                                                 store.ContentRef
	AssignmentIndex, AttemptSequence                           int
	CompatibleTargets                                          []string
	Actions                                                    []string
}

type ComputedRecoveryInteraction struct {
	RecoverySchema   string
	InteractionID    string
	Revision         int64
	Wave             store.ContentRef
	Failures         []ComputedRecoveryFailure
	NativeRiskDigest string
	NativeRisks      []nativeRetryRisk
	RefreshOf        string
	OriginWave       store.ContentRef
}

func admittedRecoveryReason(reason string) bool {
	switch reason {
	case "missing", "empty", "malformed", "invalid", "refused", "interrupted", "fallback_exhausted":
		return true
	}
	return false
}

// computeRecoveryFromPresentation reduces one *complete* durable presentation
// line. Its compact links are checked against preceding call, attempt,
// assignment and wave facts, never against referenced content or state.yaml.
func computeRecoveryFromPresentation(state *ReducedRunLog, entry store.RunLogEntryV2, step, id string, revision int64) (*ComputedRecoveryInteraction, error) {
	if _, refresh := entry.Facts["refresh_of"]; refresh {
		root, err := factString(entry, "refresh_of", false)
		digest, digestErr := factString(entry, "native_risk_digest", false)
		_, failureLinks := entry.Facts["failures"]
		if err != nil || digestErr != nil || failureLinks || entry.Facts["recovery_schema"] != scopedRecoveryInteractionSchema || entry.StageRef == nil {
			return nil, errors.New("invalid scoped retry refresh disclosure")
		}
		view, err := newlyScopedRetryRefreshView(*state, root, *entry.StageRef, step, id, entry.Refs[1], revision)
		if err != nil {
			return nil, err
		}
		if view == nil || view.NativeRiskDigest != digest {
			return nil, errors.New("retry refresh lacks changed exact risk and pending members")
		}
		return view, nil
	}
	value, err := fact(entry, "failures")
	if err != nil {
		return nil, err
	}
	wire, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(wire))
	decoder.DisallowUnknownFields()
	var links []recoveryFailureLinkV1
	if err := decoder.Decode(&links); err != nil {
		return nil, fmt.Errorf("invalid recovery failure links: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF || len(links) == 0 || len(links) > 64 {
		return nil, errors.New("recovery requires one complete bounded failure set")
	}
	wave := entry.Refs[1]
	var settled bool
	for _, row := range state.AssignmentExecution.Waves {
		if row.ArtifactRef == wave && row.Status == "complete" && state.Waves[row.WaveRef].Step == step && state.Waves[row.WaveRef].Status == "complete" {
			settled = true
		}
	}
	if !settled || state.PendingAttemptArtifact != "" {
		return nil, errors.New("recovery has an unsettled wave or unfinished attempt capture")
	}
	for _, attempt := range state.Attempts {
		if attempt.Wave == wave && attempt.Step == step && attempt.Status == "running" {
			return nil, errors.New("recovery wave still has a running call")
		}
	}
	schema, err := factString(entry, "recovery_schema", false)
	if err != nil {
		return nil, err
	}
	view := &ComputedRecoveryInteraction{RecoverySchema: schema, InteractionID: id, Revision: revision, Wave: wave, Failures: make([]ComputedRecoveryFailure, 0, len(links))}
	if schema == scopedRecoveryInteractionSchema {
		riskDigest, e := factString(entry, "native_risk_digest", false)
		if e != nil {
			return nil, e
		}
		risks, digest, e := nativeRetryRiskForWave(*state, step, wave)
		if e != nil {
			return nil, e
		}
		if len(risks) == 0 || riskDigest != digest {
			return nil, errors.New("scoped recovery presentation lacks the exact native risk snapshot")
		}
		view.NativeRiskDigest, view.NativeRisks = riskDigest, risks
	} else if _, has := entry.Facts["native_risk_digest"]; has {
		return nil, errors.New("legacy recovery cannot disclose a scoped retry snapshot")
	}
	seen := make(map[int]bool, len(links))
	for _, link := range links {
		if link.AssignmentIndex < 0 || link.AssignmentIndex >= len(state.AssignmentExecution.Assignments) || link.AttemptSequence < 1 || !admittedRecoveryReason(link.Reason) || seen[link.AssignmentIndex] {
			return nil, errors.New("recovery has an invalid or repeated failure link")
		}
		seen[link.AssignmentIndex] = true
		assignment := state.AssignmentExecution.Assignments[link.AssignmentIndex]
		if assignment.Status != "unresolved" || state.AssignmentWaves[assignment.AssignmentArtifactRef] != wave {
			return nil, errors.New("recovery failure has no unresolved assignment in its wave")
		}
		attemptID := ""
		var attempt ReducedLogAttempt
		for key, candidate := range state.Attempts {
			if candidate.ClosedSequence == link.AttemptSequence && candidate.Assignment == assignment.AssignmentArtifactRef && candidate.Wave == wave && candidate.Step == step {
				if attemptID != "" {
					return nil, errors.New("recovery attempt closure identity is ambiguous")
				}
				attemptID, attempt = key, candidate
			}
		}
		if attemptID == "" || attempt.Status != "complete" || attempt.Outcome == "" || attempt.Request == nil || step == "review" && link.Reason == "interrupted" && attempt.Outcome != "interrupted" {
			return nil, errors.New("recovery failure lacks a closed matching attempt")
		}
		var authorized *ReducedLogCall
		for index := range state.Calls {
			call := &state.Calls[index]
			if call.Step == step && call.Assignment == assignment.AssignmentArtifactRef && call.Wave == wave && call.Target == attempt.Target && call.Request == *attempt.Request {
				if authorized != nil && (authorized.Role != call.Role || !reflect.DeepEqual(authorized.CompatibleTargets, call.CompatibleTargets)) {
					return nil, errors.New("recovery failure has ambiguous authorized roles")
				}
				authorized = call
			}
		}
		if authorized == nil || !containsString(authorized.CompatibleTargets, attempt.Target) {
			return nil, errors.New("recovery failure has no compatible authorized call")
		}
		actions := []string{"retry", "supply", "stop"}
		if (step == "review" || step == "framing_ballots" || step == "framing_counsel" || step == "framing_questions" || step == "options_generate" || step == "options_evaluate") && len(assignment.AttemptRefs) == 0 {
			actions = []string{"retry", "stop"}
		}
		compatible := append([]string{}, authorized.CompatibleTargets...)
		if schema == scopedRecoveryInteractionSchema {
			compatible = []string{attempt.Target}
			if !nativeRetryEligible(attempt) {
				actions = slices.DeleteFunc(actions, func(a string) bool { return a == "retry" })
			}
		}
		view.Failures = append(view.Failures, ComputedRecoveryFailure{Step: step, AttemptID: attemptID, Role: authorized.Role, Target: attempt.Target, Outcome: attempt.Outcome, Diagnostic: attempt.Diagnostic, Reason: link.Reason, Assignment: assignment.AssignmentArtifactRef, AssignmentIndex: link.AssignmentIndex, AttemptSequence: link.AttemptSequence, CompatibleTargets: compatible, Actions: actions})
	}
	unresolved := 0
	for _, assignment := range state.AssignmentExecution.Assignments {
		if assignment.Status == "unresolved" && state.AssignmentWaves[assignment.AssignmentArtifactRef] == wave {
			unresolved++
		}
	}
	if unresolved != len(view.Failures) {
		return nil, fmt.Errorf("recovery omitted %d unresolved wave assignments", unresolved-len(view.Failures))
	}
	return view, nil
}
