package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/archive"
	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// Darwin cannot use the legacy recovery answer or its cleanup predicate.
// Exercise the same operator-visible closure and provenance on the actual
// catalog-owned native path, including a negative legacy-schema answer.
func TestDarwinScopedReviewStopAndSupply057(t *testing.T) {
	for _, action := range []string{"stop", "operator_supply_response"} {
		t.Run(action, func(t *testing.T) {
			root := t.TempDir()
			initialArgs := fixtureArgs(t, root, "malformed")
			binary, err := executablePath()
			if err != nil {
				t.Fatal(err)
			}
			call := func(argv ...string) ([]byte, error) {
				t.Helper()
				ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
				defer cancel()
				var diagnostic bytes.Buffer
				cmd := exec.CommandContext(ctx, binary, argv...)
				cmd.Stderr = &diagnostic
				out, err := cmd.Output()
				if err != nil {
					return out, fmt.Errorf("%s: %w: %s", argv[0], err, diagnostic.Bytes())
				}
				return out, nil
			}
			wire, err := call(append([]string{"sing"}, initialArgs...)...)
			if err != nil {
				t.Fatal(err)
			}
			var initial struct {
				Run string `json:"run"`
			}
			if err := json.Unmarshal(wire, &initial); err != nil || !filepath.IsAbs(initial.Run) {
				t.Fatal("native initial command lost its run", err)
			}
			reader, _, err := store.OpenReader(initial.Run)
			if err != nil {
				t.Fatal(err)
			}
			before, err := runpkg.ReadReducedRunLogV2(reader, initial.Run)
			if err != nil || before.FirstUnreadable != nil || before.State.PendingInteraction == nil || len(before.State.Attempts) != 1 {
				t.Fatal("native fixture lost pending single-attempt recovery", err)
			}
			id := before.State.PendingInteraction.InteractionRef
			request := before.State.Interactions[id].Recovery
			if request == nil || request.RecoverySchema != "chorus-review.assignment-recovery-interaction.v2" || len(request.Failures) != 1 {
				t.Fatal("not the scoped native recovery form")
			}
			log := filepath.Join(initial.Run, store.RunLogV2Name)
			original, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			answerPath := filepath.Join(root, "answer.json")
			writeAnswer := func(response map[string]any) {
				t.Helper()
				wire, err := json.Marshal(map[string]any{"cue_schema": "chorus-review.cue-response.v2", "interaction_ref": id, "response": response})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(answerPath, wire, 0600); err != nil {
					t.Fatal(err)
				}
			}
			writeAnswer(map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "stop"})
			if _, err := call("cue", initial.Run, "--answer", answerPath); err == nil {
				t.Fatal("legacy schema authorized native recovery")
			}
			if current, err := os.ReadFile(log); err != nil || !bytes.Equal(current, original) {
				t.Fatal("refused legacy answer changed authoritative log", err)
			}

			response := map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v2", "action": "stop"}
			wantStatus := "failed"
			var supplied []byte
			if action == "operator_supply_response" {
				wantStatus = "terminal"
				supplied = []byte(`{"findings":[{"finding_type":"defect","severity":"medium","title":"Repair","concern":"Concern.","rationale":"Rationale.","evidence":[{"source_ref":"plan","quote":"plan"}],"suggested_action":"Action."}]}`)
				supplyPath := filepath.Join(root, "operator-review.json")
				if err := os.WriteFile(supplyPath, supplied, 0600); err != nil {
					t.Fatal(err)
				}
				response["action"] = "resolve_assignments"
				response["assignment_actions"] = []any{map[string]any{"assignment_ref": request.Failures[0].Assignment, "action": action, "response_path": supplyPath, "response_sha256": fmt.Sprintf("%x", sha256.Sum256(supplied)), "preparation": "manual"}}
				if err := os.Remove(filepath.Join(root, "input", "plan.md")); err != nil {
					t.Fatal(err)
				}
			}
			writeAnswer(response)
			wire, err = call("cue", initial.Run, "--answer", answerPath)
			if err != nil {
				t.Fatal(err)
			}
			validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", wire)
			after, err := runpkg.ReadReducedRunLogV2(reader, initial.Run)
			if err != nil || after.FirstUnreadable != nil || after.State.PendingInteraction != nil || after.State.Status != wantStatus || !reflect.DeepEqual(before.State.Attempts, after.State.Attempts) {
				t.Fatal("scoped recovery did not close exactly or replayed an attempt", err)
			}
			answer := after.State.Interactions[id]
			if answer.Open || answer.Answer == nil {
				t.Fatal("scoped recovery answer not admitted")
			}
			if action == "stop" {
				if len(answer.Actions) != 1 || answer.Actions[0] != "stop" || after.State.Steps["review"].Result != nil {
					t.Fatal("Stop lost its effect or invented a Review")
				}
				return
			}

			stateBytes, err := testProjectedStateBytes(initial.Run)
			if err != nil {
				t.Fatal(err)
			}
			state, err := runpkg.DecodeState(stateBytes)
			if err != nil || state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
				t.Fatal("supplied Review did not complete factually", err)
			}
			var operator runpkg.OperatorStageResponseV1
			for _, row := range state.AssignmentExecution.Assignments {
				if row.OperatorResponseRef == nil {
					continue
				}
				data, err := reader.ReadBlob(*row.OperatorResponseRef)
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(data, &operator); err != nil {
					t.Fatal(err)
				}
			}
			if operator.AdmissionFactRef == nil || len(operator.SourceAttemptRefs) != 1 {
				t.Fatal("supplied Review lost operator provenance or original failure")
			}
			exact, err := reader.ReadBlob(operator.ExactResponseRef)
			if err != nil || !bytes.Equal(exact, supplied) {
				t.Fatal("supplied Review changed exact operator bytes", err)
			}
			live, _, err := runpkg.Listen(initial.Run, "json")
			if err != nil || !bytes.Contains(live, []byte(`"authority_source":"operator_cue"`)) || !bytes.Contains(live, []byte(`"operator_selected_count":1`)) {
				t.Fatal("live listen lost operator provenance", err)
			}
			report, err := os.ReadFile(filepath.Join(initial.Run, "report.md"))
			if err != nil || !bytes.Contains(report, []byte(operator.ExactResponseRef.BlobRef)) || !bytes.Contains(report, []byte(operator.SourceAttemptRefs[0].BlobRef)) {
				t.Fatal("report lost repair or failure evidence", err)
			}
			archivePath := filepath.Join(root, "native-repair.chorus")
			if _, err := call("archive", initial.Run, "--output", archivePath); err != nil {
				t.Fatal(err)
			}
			verified, err := archive.Open(archivePath)
			if err != nil || !reflect.DeepEqual(verified.AdmittedRunLog(), after.State) {
				t.Fatal("native repair archive lost admitted state", err)
			}
			for _, ref := range []store.ContentRef{operator.ExactResponseRef, operator.SourceAttemptRefs[0], *operator.AdmissionFactRef} {
				if _, err := verified.ReadBlob(ref); err != nil {
					t.Fatal("native archive omitted provenance", err)
				}
			}
			portable, _, err := listenArchive(archivePath, "json")
			if err != nil || !bytes.Contains(portable, []byte(`"authority_source":"operator_cue"`)) {
				t.Fatal("archive listen lost operator provenance", err)
			}
			validateCLIJSON(t, "../../schemas/listen-result-v2.schema.json", portable)
		})
	}
}
