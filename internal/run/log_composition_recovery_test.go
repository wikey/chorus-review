package run

import (
	"bytes"
	"encoding/json"
	"github.com/wikey/chorus-review/internal/store"
	"testing"
	"time"
)

func TestCompositionGenerationRecoveryCueMatrix(t *testing.T) {
	t.Setenv("CHORUS_TEST_FULL_CALL_AUDIT", "1")
	t.Setenv("CHORUS_TEST_RECOVERY_CUE_FAMILY", "generation")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_GEN_FAIL", "1")
	testCompositionChorusOptionsInput(t, true)
}
func TestCompositionEvaluationRecoveryCueMatrix(t *testing.T) {
	t.Setenv("CHORUS_TEST_FULL_CALL_AUDIT", "1")
	t.Setenv("CHORUS_TEST_RECOVERY_CUE_FAMILY", "evaluation")
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_FAILURE", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_RETRY", "1")
	testCompositionChorusOptionsInput(t, true)
}
func TestCompositionBallotsRecoveryCueMatrix(t *testing.T) {
	t.Setenv("CHORUS_TEST_FULL_CALL_AUDIT", "1")
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-ballot-000004")
	t.Setenv("CHORUS_TEST_RECOVERY_CUE_FAMILY", "ballots")
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "invalid")
}
func TestCompositionCounselRecoveryCueMatrix(t *testing.T) {
	t.Setenv("CHORUS_TEST_FULL_CALL_AUDIT", "1")
	t.Setenv("CHORUS_TEST_RECOVERY_CUE_FAMILY", "counsel")
	TestCompositionCounselFailedMemberRetainsPeersAndAdvertisesRecovery(t)
}
func TestCompositionLargeFactsBriefHasOneBoundedLogRef(t *testing.T) {
	local, _, e := store.OpenWriter(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	facts := bytes.Repeat([]byte("F"), 70000)
	ref, e := local.PutBlob(facts)
	if e != nil {
		t.Fatal(e)
	}
	read, e := local.ReadBlob(ref)
	if e != nil || !bytes.Equal(facts, read) {
		t.Fatalf("large facts blob not stored: %v", e)
	}
	stage, step := "framing", "framing_input"
	entry, e := store.NewRunLogEntryV2(2, time.Unix(1, 0), "interaction_requested", &step, &stage, []store.ContentRef{ref}, json.RawMessage(`{"interaction_id":"interaction-000001","revision":1,"presentation":"framing_input"}`), "")
	if e != nil {
		t.Fatal(e)
	}
	wire, e := json.Marshal(entry)
	if e != nil || len(wire)+1 > store.MaxRunLogEntryBytes || len(entry.Refs) != 1 {
		t.Fatalf("large brief leaked into bounded log entry: bytes=%d refs=%d err=%v", len(wire)+1, len(entry.Refs), e)
	}
}
func TestCompositionPendingFramingCannotReplaceOrMultiplyInteraction(t *testing.T) {
	testFramingInputProcess(t, "use_presented", "pending_collision")
}
