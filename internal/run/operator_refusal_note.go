package run

import (
	"errors"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

// recordDuplicateOperatorRefusal appends the one existing interaction-rejection
// fact for a currently bound duplicate supply refusal. It records only the
// interaction, revision and fixed reason: no rejected bytes, digest, path, key
// or value, and no new authority. The pending cue revision and request are
// unchanged, so the corrected answer reopens against the same interaction.
func recordDuplicateOperatorRefusal(writer *store.RunWriter, reader *store.Store, runDir string, admitted AdmittedRunLogV2, interactionRef string, at time.Time) error {
	if writer == nil || admitted.FirstUnreadable != nil || admitted.State.PendingInteraction == nil || admitted.State.PendingInteraction.InteractionRef != interactionRef {
		return errors.New("duplicate operator refusal lacks its current pending interaction")
	}
	interaction, exists := admitted.State.Interactions[interactionRef]
	if !exists || !interaction.Open || interaction.Answer != nil || interaction.Requested == nil {
		return errors.New("duplicate operator refusal lacks its current open request")
	}
	stage, step := interaction.Requested.Stage, interaction.Requested.Step
	return appendAdmittedRunLogV2(writer, reader, runDir, at, "interaction_rejected", &stage, &step, []store.ContentRef{}, map[string]any{
		"interaction_id": interactionRef,
		"revision":       interaction.Revision,
		"reason":         "operator_response_rejected",
	})
}
