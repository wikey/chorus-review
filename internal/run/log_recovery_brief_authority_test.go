package run

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

// The selected direct schema pointer is required at fresh ingress. These are
// AFTER-ADMISSION availability positives, not the old unconditional fresh-Cue
// availability assertion. The exact changed-span disposition is retained in
// Spec049 T011 lost-brief-schema-controller-disposition-055.md.
func TestDownstreamRecoveryPreparedStopSurvivesBriefAndSchemaLoss(t *testing.T) {
	root, run := currentRecoveryIngressFixture(t, "framing_ballots")
	exercisePreparedRecoveryStopBriefLoss(t, root, run)
}

func TestReviewRecoveryPreparedStopSurvivesBriefAndSchemaLoss(t *testing.T) {
	root := t.TempDir()
	selection := contrastoSelection(t, root, buildFixture(t), map[string]string{"documentation_writer": "malformed-fallback"}, "")
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	initial, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil || initial.Run == nil {
		t.Fatal("genuine six-role Review recovery", err)
	}
	exercisePreparedRecoveryStopBriefLoss(t, root, *initial.Run)
}

func exercisePreparedRecoveryStopBriefLoss(t *testing.T, root, run string) {
	t.Helper()
	reader := mustReader(t, run)
	before, err := ReadReducedRunLogV2(reader, run)
	if err != nil || before.FirstUnreadable != nil || before.State.PendingInteraction == nil {
		t.Fatal("actual pending recovery missing", err)
	}
	id := before.State.PendingInteraction.InteractionRef
	interaction := before.State.Interactions[id]
	if interaction.Recovery == nil || len(interaction.Recovery.Failures) == 0 {
		t.Fatal("actual recorded failure authority missing")
	}
	brief, err := readJSON[genericBrief](reader, before.State.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	answer := writeStructuredCue(t, root, "prepared-recovery-stop.yaml", id, map[string]any{"response_schema": recoveryResponseContract(interaction.Recovery), "action": "stop"})
	body, err := os.ReadFile(answer)
	if err != nil {
		t.Fatal(err)
	}
	header, err := decodeStrict[cueHeader](body)
	if err != nil {
		t.Fatal(err)
	}
	writer, locked, warnings, dir, err := openRunCustody(run)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	snapshot := waveManagedSnapshot(t, run)
	prepared, err := (Service{}).prepareFreshRecoveryCue(locked, dir, header, body, time.Now().UTC())
	if err != nil || prepared == nil || !prepared.Prepared.Stop || !reflect.DeepEqual(snapshot, waveManagedSnapshot(t, run)) {
		t.Fatal("whole private Stop admission failed or wrote", err)
	}
	var admissionPaths []string
	for _, ref := range []store.ContentRef{before.State.PendingInteraction.Brief, brief.ResponseSchema} {
		path, err := reader.BlobPath(ref)
		if err != nil {
			t.Fatal(err)
		}
		admissionPaths = append(admissionPaths, path)
	}
	restore := withholdTestFiles(t, admissionPaths...)
	snapshot = waveManagedSnapshot(t, run)
	if _, err := (Service{}).prepareFreshRecoveryCue(locked, dir, header, body, time.Now().UTC()); err == nil || !reflect.DeepEqual(snapshot, waveManagedSnapshot(t, run)) {
		t.Fatal("fresh selected-schema pointer loss did not fault privately", err)
	}
	restore()
	if _, _, _, _, _, err := repairLockedRun(writer, locked, warnings, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := (Service{}).publishPreparedFreshRecoveryCue(writer, locked, dir, warnings, *prepared); err != nil {
		t.Fatal("prepared Stop replayed original Brief/schema admission", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	withholdTestFiles(t, admissionPaths...)
	result, err := (Service{}).Continue(context.Background(), run)
	if err != nil || result.Status == nil || *result.Status != "failed" {
		t.Fatal("admitted Stop did not retain failed meaning", err)
	}
	after, err := ReadReducedRunLogV2(reader, run)
	if err != nil || after.FirstUnreadable != nil || after.State.Status != "failed" || after.State.PendingInteraction != nil || len(after.State.Attempts) != len(before.State.Attempts) || !reflect.DeepEqual(after.State.Interactions[id].Recovery.Failures, interaction.Recovery.Failures) {
		t.Fatal("admitted Stop changed recorded failure authority or launched a model", err)
	}
}
