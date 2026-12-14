package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"

	"github.com/wikey/chorus-review/internal/store"
)

// An accepted selection names only the new retry wave and its exact members.
// The originating menu already owns target, attempt and assessed recipe facts.
type acceptedScopedRetry struct {
	Wave    store.ContentRef    `json:"wave"`
	Members []scopedRetryMember `json:"members"`
}

type scopedRetryMember struct {
	AssignmentIndex int              `json:"assignment_index"`
	Replacement     store.ContentRef `json:"replacement"`
}

func decodeAcceptedScopedRetry(log *ReducedRunLog, entry store.RunLogEntryV2, interaction ReducedLogInteraction, resolve bool) (*acceptedScopedRetry, error) {
	raw, has := entry.Facts["scoped_retry"]
	if interaction.Recovery.RecoverySchema != scopedRecoveryInteractionSchema || !resolve {
		if has {
			return nil, errors.New("only a scoped resolve can carry retry selection")
		}
		return nil, nil
	}
	refresh := interaction.Recovery.RefreshOf != ""
	if !has || (!refresh && interaction.Capture == nil) || (refresh && (interaction.Capture != nil || len(interaction.Supplies) != 0)) {
		return nil, errors.New("scoped resolve lacks its admitted effect selection")
	}
	if err := checkScopedRecoveryRisk(*log, interaction.Recovery); err != nil {
		return nil, err
	}
	wire, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var input struct {
		Wave    *store.ContentRef `json:"wave"`
		Members []struct {
			AssignmentIndex *int             `json:"assignment_index"`
			Replacement     store.ContentRef `json:"replacement"`
		} `json:"members"`
	}
	decoder := json.NewDecoder(bytes.NewReader(wire))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return nil, err
	}
	if input.Wave == nil || input.Members == nil {
		return nil, errors.New("scoped resolve lacks its retry fields")
	}
	selected := acceptedScopedRetry{Wave: *input.Wave, Members: make([]scopedRetryMember, 0, len(input.Members))}
	for _, item := range input.Members {
		if item.AssignmentIndex == nil {
			return nil, errors.New("scoped retry lacks its exact assignment index")
		}
		selected.Members = append(selected.Members, scopedRetryMember{*item.AssignmentIndex, item.Replacement})
	}
	for _, supply := range interaction.Supplies {
		if !slices.ContainsFunc(interaction.Recovery.Failures, func(f ComputedRecoveryFailure) bool {
			return f.AssignmentIndex == supply.AssignmentIndex && containsString(f.Actions, "supply")
		}) {
			return nil, errors.New("scoped resolve includes unoffered supply")
		}
	}
	if refresh {
		return validateAcceptedScopedRefresh(log, interaction, selected)
	}
	if len(selected.Members)+len(interaction.Supplies) == 0 || len(selected.Members) > len(interaction.Recovery.Failures) || (len(selected.Members) == 0 && selected.Wave != (store.ContentRef{})) || (len(selected.Members) > 0 && (!validContentRef(selected.Wave) || selected.Wave == interaction.Recovery.Wave)) {
		return nil, errors.New("scoped resolve differs from its captured retry wave or supplies")
	}
	for _, old := range log.AssignmentExecution.Waves {
		if old.ArtifactRef == selected.Wave {
			return nil, errors.New("scoped retry reuses an existing wave")
		}
	}
	seen := make(map[store.ContentRef]bool, len(selected.Members))
	last := -1
	for _, member := range selected.Members {
		index := slices.IndexFunc(interaction.Recovery.Failures, func(f ComputedRecoveryFailure) bool { return f.AssignmentIndex == member.AssignmentIndex })
		if index <= last || !validContentRef(member.Replacement) || seen[member.Replacement] || slices.ContainsFunc(interaction.Supplies, func(s AcceptedRecoverySupply) bool { return s.AssignmentIndex == member.AssignmentIndex }) {
			return nil, errors.New("scoped retry repeats or changes its selected menu order")
		}
		failure := interaction.Recovery.Failures[index]
		if !containsString(failure.Actions, "retry") || !slices.Contains(failure.CompatibleTargets, failure.Target) || slices.ContainsFunc(log.AssignmentExecution.Assignments, func(a AssignmentState) bool { return a.AssignmentArtifactRef == member.Replacement }) {
			return nil, errors.New("scoped retry does not name a fresh replacement for an offered target")
		}
		seen[member.Replacement] = true
		last = index
	}
	return &selected, nil
}

func validateAcceptedScopedRefresh(log *ReducedRunLog, interaction ReducedLogInteraction, selected acceptedScopedRetry) (*acceptedScopedRetry, error) {
	view := interaction.Recovery
	if interaction.Requested == nil || selected.Wave != view.Wave || len(selected.Members) == 0 {
		return nil, errors.New("refresh selection has no current retry wave or position")
	}
	current, err := scopedRetryRefreshView(*log, view.RefreshOf, interaction.Requested.Stage, interaction.Requested.Step, view.InteractionID, view.Wave, view.Revision)
	if err != nil {
		return nil, err
	}
	root := log.Interactions[view.RefreshOf]
	last := -1
	for _, member := range selected.Members {
		i := slices.IndexFunc(view.Failures, func(f ComputedRecoveryFailure) bool { return f.AssignmentIndex == member.AssignmentIndex })
		if i <= last || !slices.Contains(root.ScopedRetry.Members, member) || !slices.ContainsFunc(current.Failures, func(f ComputedRecoveryFailure) bool {
			return f.AssignmentIndex == member.AssignmentIndex && f.Assignment == view.Failures[i].Assignment
		}) {
			return nil, errors.New("refresh selected a foreign, entered or repeated retry")
		}
		last = i
	}
	return &selected, nil
}

func scopedRetrySelects(accepted ReducedLogInteraction, wave store.ContentRef, failure ComputedRecoveryFailure, replacement store.ContentRef) bool {
	return accepted.ScopedRetry != nil && accepted.ScopedRetry.Wave == wave && slices.Contains(accepted.ScopedRetry.Members, scopedRetryMember{AssignmentIndex: failure.AssignmentIndex, Replacement: replacement})
}
