package run

import (
	"fmt"
	"strings"

	"github.com/wikey/chorus-review/internal/store"
)

// NativeRecoveryView is readback of admitted facts. The brief reference makes
// the exact pending effects available to every consumer, including archives.
// No part of this projection grants execution authority.
type NativeRecoveryView struct {
	Outstanding []nativeRetryRisk         `json:"outstanding"`
	Disclosure  *nativeRecoveryDisclosure `json:"pending_disclosure,omitempty"`
}

type nativeRecoveryDisclosure struct {
	Kind          string           `json:"kind"`
	Interaction   string           `json:"interaction_ref"`
	Revision      int64            `json:"revision"`
	Brief         store.ContentRef `json:"brief"`
	DisclosedRisk string           `json:"risk_digest"`
	RiskMatches   bool             `json:"disclosed_risk_matches"`
	MayOverlap    bool             `json:"may_overlap_earlier_local_or_provider_work"`
	MayIncurCost  bool             `json:"may_incur_additional_provider_cost"`
}

func projectNativeRecovery(log ReducedRunLog) (*NativeRecoveryView, error) {
	risks, digest, err := nativeRetryRiskSnapshot(log)
	if err != nil {
		return nil, err
	}
	var disclosure *nativeRecoveryDisclosure
	if log.PendingInteraction != nil {
		pending := log.PendingInteraction
		interaction := log.Interactions[pending.InteractionRef]
		if risk := disclosedNativeRisk(interaction); interaction.Open && risk != "" {
			kind := "assignment_recovery"
			if interaction.Onward != nil {
				kind = nativeOnwardPresentation
			}
			disclosure = &nativeRecoveryDisclosure{kind, pending.InteractionRef, interaction.Revision, pending.Brief, risk, risk == digest, true, true}
		}
	}
	if len(risks) == 0 && disclosure == nil {
		return nil, nil
	}
	return &NativeRecoveryView{risks, disclosure}, nil
}

// ReadNativeRecoveryView reads the same fully admitted facts as Listen. It does
// not acquire a writer, examine raw receipts or reprobe any launch recipe.
func ReadNativeRecoveryView(runDir string) (*NativeRecoveryView, error) {
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		return nil, err
	}
	admitted, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil {
		return nil, err
	}
	if admitted.FirstUnreadable != nil {
		return nil, admitted.FirstUnreadable
	}
	return projectNativeRecovery(admitted.State)
}

func (view *NativeRecoveryView) WriteHuman(b *strings.Builder) {
	if view == nil {
		return
	}
	for _, risk := range view.Outstanding {
		condition := "work may remain active"
		if risk.Observation == "standing_scope_limit" {
			condition = "bounded supervision joined, scope outside the observed group remains unknown"
		} else if risk.Observation == "owned_group_sample_supervision_unestablished" {
			condition = "owned group was sampled, supervision remains unestablished"
		}
		fmt.Fprintf(b, "native uncertainty: stage=%s step=%s wave=%s assignment=%s attempt=%s target=%s outcome=%s support=%s: %s\n", risk.Stage, risk.Step, risk.Wave.BlobRef, risk.Assignment.BlobRef, risk.Attempt, risk.Target, risk.Outcome, risk.Assessment.Support, condition)
	}
	if choice := view.Disclosure; choice != nil {
		fmt.Fprintf(b, "native choice: %s %s revision=%d brief=%s\n", choice.Interaction, choice.Kind, choice.Revision, choice.Brief.BlobRef)
		if !choice.RiskMatches {
			b.WriteString("The recorded disclosure is stale. It does not authorize new work.\n")
		}
		b.WriteString("New work may overlap earlier local or provider activity and may incur additional provider cost. See the captured brief for the exact offered effects.\n")
	}
}
