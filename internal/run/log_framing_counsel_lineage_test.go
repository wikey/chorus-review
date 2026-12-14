package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func TestCompositionCounselSupplyAfterRecoveryLineage(t *testing.T) {
	for _, tc := range []struct {
		name  string
		hops  int
		remap bool
		cut   bool
	}{
		{"one_retry", 1, false, false},
		{"two_retries", 2, false, false},
		{"three_retries", 3, false, false},
		{"two_hops_with_remap", 2, true, false},
		{"two_retries_supply_cut", 2, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			counter := filepath.Join(t.TempDir(), "calls")
			t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
			noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
			// One-invocation seed: the answers cue dispatches Counsel itself, so
			// the original failure and every retry-hop failure are planted before
			// the seed. The Counsel wave consumes assignments 8-10 and retries
			// continue from 11.
			start := 8
			invalid := []string{fmt.Sprintf("framing-counsel-%06d", start)}
			for hop := 0; hop < tc.hops; hop++ {
				invalid = append(invalid, fmt.Sprintf("framing-counsel-%06d", start+3+hop))
			}
			t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", strings.Join(invalid, ","))
			after := func(t *testing.T, root, installed, path string, prior State, _ semanticQuestionBriefV1) {
				var out []byte
				var err error
				pending, recovery := counselLineageRecovery(t, path)
				originalFailure := recovery.Failures[0].Assignment
				var supply []byte
				peers := map[string]store.ContentRef{}
				for _, row := range pending.AssignmentExecution.Assignments {
					owner, err := readJSON[AssignmentV1](mustReader(t, path), row.AssignmentArtifactRef)
					if err != nil {
						t.Fatal(err)
					}
					if owner.StepRef == "framing_counsel" && row.Status == "selected" && row.SelectedValueRef != nil {
						peers[row.AssignmentRef] = *row.SelectedValueRef
						if len(row.AttemptRefs) != 1 {
							t.Fatal("selected peer lacks its original attempt")
						}
						attempt, err := readJSON[inferenceAttemptWire](mustReader(t, path), row.AttemptRefs[0])
						if err != nil || attempt.AdmissionFactRef == nil {
							t.Fatal("selected peer lacks admission", err)
						}
						admission, err := readJSON[ModelCallAdmissionV1](mustReader(t, path), *attempt.AdmissionFactRef)
						if err != nil || admission.Outcome != "accepted" || admission.DesignatedContentRef == nil {
							t.Fatal("selected peer lacks its designated wire response", err)
						}
						supply, err = mustReader(t, path).ReadBlob(*admission.DesignatedContentRef)
						if err != nil {
							t.Fatal(err)
						}
					}
				}
				if len(peers) != 2 || len(supply) == 0 {
					t.Fatal("expected two independently admitted peers")
				}
				for hop := 0; hop < tc.hops; hop++ {
					id := pending.PendingInteraction.InteractionRef
					schema := fixtureRecoveryResponseSchema(t, fixturePendingRecovery(t, path, id))
					action := map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "retry_same_target"}
					if tc.remap && hop == 0 {
						targets := recovery.Failures[0].CompatibleTargets
						if schema == scopedAssignmentRecoveryResponse {
							owner, err := readJSON[AssignmentV1](mustReader(t, path), recovery.Failures[0].Assignment)
							if err != nil {
								t.Fatal(err)
							}
							targets = owner.CompatibleRegistryTargetRefs
						}
						for _, target := range targets {
							if target != recovery.Failures[0].Target {
								action["action"], action["target_ref"] = "dispatch_target", target
								break
							}
						}
						if action["action"] != "dispatch_target" {
							t.Fatal("fixture lacks compatible remap")
						}
						if schema == scopedAssignmentRecoveryResponse {
							before := managedBytes(t, path)
							starts, err := os.ReadFile(counter)
							if err != nil || len(starts) == 0 {
								t.Fatal("missing fixture start evidence", err)
							}
							cue := writeStructuredCue(t, root, "rejected-counsel-remap.yaml", id, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{action}})
							out, rejected := parallelFixtureCLI(t.Context(), installed, "cue", path, "--answer", cue)
							after, err := os.ReadFile(counter)
							if err != nil || rejected == nil || !bytes.Equal(after, starts) || !equalBytes(before, managedBytes(t, path)) {
								t.Fatalf("scoped Counsel remap did not refuse without effects: %s %v %v", out, rejected, err)
							}
							action["action"] = "retry_same_target"
							delete(action, "target_ref")
						}
					}
					answer := writeStructuredCue(t, root, fmt.Sprintf("retry-counsel-%d.yaml", hop), id, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{action}})
					out, err = parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer)
					if err != nil {
						t.Fatalf("recovery hop %d: %s %v", hop+1, out, err)
					}
					pending, recovery = counselLineageRecovery(t, path)
				}
				attempts := len(stepByRef(&pending, "framing_counsel").Attempts)
				file := filepath.Join(root, "operator-counsel.json")
				if err := os.WriteFile(file, supply, 0600); err != nil {
					t.Fatal(err)
				}
				digest := sha256.Sum256(supply)
				action := map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "operator_supply_response", "response_path": file, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "local_agent_assisted"}
				if tc.name == "two_retries" {
					checkCounselLineageSupplyRefusals(t, root, installed, path, pending, recovery, originalFailure, action, supply)
				}
				id := pending.PendingInteraction.InteractionRef
				schema := fixtureRecoveryResponseSchema(t, fixturePendingRecovery(t, path, id))
				answer := writeStructuredCue(t, root, "supply-counsel-after-retry.yaml", id, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{action}})
				out, err = parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer)
				if err != nil {
					t.Fatalf("operator supply after %d recovery hops: %s %v", tc.hops, out, err)
				}
				selected := readRunState(t, path)
				if selected.PendingInteraction == nil || stepByRef(&selected, "framing_portfolio") == nil || len(stepByRef(&selected, "framing_counsel").Attempts) != attempts {
					t.Fatal("supply failed real portfolio handoff or launched a provider")
				}
				for _, row := range selected.AssignmentExecution.Assignments {
					if ref, ok := peers[row.AssignmentRef]; ok && (row.Status != "selected" || row.SelectedValueRef == nil || *row.SelectedValueRef != ref) {
						t.Fatal("supply changed an admitted peer")
					}
				}
				var supplied *AssignmentState
				for i := range selected.AssignmentExecution.Assignments {
					row := &selected.AssignmentExecution.Assignments[i]
					if row.OperatorResponseRef != nil {
						supplied = row
					}
				}
				if supplied == nil {
					t.Fatal("operator-authored response not recorded")
				}
				wire, err := readJSON[OperatorStageResponseV1](mustReader(t, path), *supplied.OperatorResponseRef)
				if err != nil || wire.AdmissionFactRef == nil || wire.Preparation != "local_agent_assisted" || wire.ExactResponseRef.BlobRef != "sha256:"+hex.EncodeToString(digest[:]) {
					t.Fatal("operator response lacks exact bytes, preparation or admission")
				}
				fact, err := readJSON[ModelCallAdmissionV1](mustReader(t, path), *wire.AdmissionFactRef)
				if err != nil || fact.Authorship != "operator" || fact.Outcome != "accepted" {
					t.Fatalf("supply changed authorship: %+v %v", fact, err)
				}
				attempt, err := readJSON[inferenceAttemptWire](mustReader(t, path), wire.SourceAttemptRefs[len(wire.SourceAttemptRefs)-1])
				if err != nil || attempt.AssignmentRef != recovery.Failures[0].Assignment || fact.RequestRef != attempt.RequestRef {
					t.Fatal("operator result changed the current failed request")
				}
				if !tc.cut {
					return
				}
				complete, err := ReadReducedRunLogV2(mustReader(t, path), path)
				if err != nil || complete.FirstUnreadable != nil {
					t.Fatal(err)
				}
				cut := 0
				for i, entry := range complete.Entries {
					if entry.Kind == "assignment_recorded" && slices.Contains(entry.Refs, supplied.AssignmentArtifactRef) {
						cut = i + 1
						break
					}
				}
				if cut == 0 {
					t.Fatal("no selected supply-row cut")
				}
				logPath := filepath.Join(path, store.RunLogV2Name)
				raw, err := os.ReadFile(logPath)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(logPath, bytes.Join(bytes.SplitAfter(raw, []byte{'\n'})[:cut], nil), 0600); err != nil {
					t.Fatal(err)
				}
				if err = os.Remove(file); err != nil {
					t.Fatal(err)
				}
				out, err = parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
				if err != nil {
					t.Fatalf("multi-hop accepted supply cut: %s %v", out, err)
				}
				restored := readRunState(t, path)
				if restored.PendingInteraction == nil || stepByRef(&restored, "framing_portfolio") == nil || len(stepByRef(&restored, "framing_counsel").Attempts) != attempts {
					t.Fatal("supply cut lost portfolio or replayed Counsel")
				}
			}
			exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "", noop, after)
		})
	}
}

func counselLineageRecovery(t *testing.T, path string) (State, *ComputedRecoveryInteraction) {
	t.Helper()
	state := readRunState(t, path)
	log, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || log.FirstUnreadable != nil || state.PendingInteraction == nil {
		t.Fatalf("expected admitted pending Counsel recovery: %v", err)
	}
	recovery := log.State.Interactions[state.PendingInteraction.InteractionRef].Recovery
	if recovery == nil || len(recovery.Failures) != 1 || recovery.Failures[0].Step != "framing_counsel" {
		t.Fatalf("expected exactly one unresolved counselor: %+v", recovery)
	}
	return state, recovery
}

func checkCounselLineageSupplyRefusals(t *testing.T, root, installed, path string, pending State, recovery *ComputedRecoveryInteraction, original store.ContentRef, action map[string]any, valid []byte) {
	t.Helper()
	id := pending.PendingInteraction.InteractionRef
	schema := fixtureRecoveryResponseSchema(t, fixturePendingRecovery(t, path, id))
	for _, name := range []string{"wrong_digest", "stale_assignment"} {
		bad := make(map[string]any, len(action))
		for key, value := range action {
			bad[key] = value
		}
		if name == "wrong_digest" {
			bad["response_sha256"] = strings.Repeat("0", 64)
		} else {
			bad["assignment_ref"] = original
		}
		answer := writeStructuredCue(t, root, name+".yaml", id, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{bad}})
		out, err := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer)
		if err == nil {
			t.Fatalf("%s supply accepted: %s", name, out)
		}
		after := readRunState(t, path)
		if after.Run.Revision != pending.Run.Revision || after.PendingInteraction == nil || after.PendingInteraction.InteractionRef != pending.PendingInteraction.InteractionRef || len(stepByRef(&after, "framing_counsel").Attempts) != len(stepByRef(&pending, "framing_counsel").Attempts) {
			t.Fatalf("%s advanced the pending run", name)
		}
	}
	reader := mustReader(t, path)
	prepared, _, err := restorePreparedV8(reader, pending, *reviewStep(&pending))
	if err != nil {
		t.Fatal(err)
	}
	ref := recovery.Failures[0].Assignment
	owner, err := readJSON[AssignmentV1](reader, ref)
	if err != nil {
		t.Fatal(err)
	}
	failure := assignmentRecoveryFailure{Assignment: owner, AssignmentContent: ref, CurrentTarget: recovery.Failures[0].Target}
	for _, row := range pending.AssignmentExecution.Assignments {
		if row.AssignmentArtifactRef == ref {
			failure.AttemptRefs = row.AttemptRefs
		}
	}
	var semantic map[string]any
	if err = json.Unmarshal(valid, &semantic); err != nil {
		t.Fatal(err)
	}
	items, ok := semantic["items"].([]any)
	if !ok || len(items) == 0 {
		t.Fatal("valid supply lacks current assessed items")
	}
	items[0].(map[string]any)["finding_refs"] = []string{"foreign-finding"}
	semanticBytes, err := json.Marshal(semantic)
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := readJSON[inferenceAttemptWire](reader, failure.AttemptRefs[len(failure.AttemptRefs)-1])
	if err != nil {
		t.Fatal(err)
	}
	wire, err := reader.ReadBlob(attempt.RequestRef)
	if err != nil {
		t.Fatal(err)
	}
	call, err := request.DecodeCapturedExecutorRequestV8(wire)
	if err != nil || len(call.RequestSuffixParts) < 2 {
		t.Fatal("failed call lacks captured task", err)
	}
	var task request.CounselTaskInput
	if err = json.Unmarshal(call.RequestSuffixParts[1].Content, &task); err != nil {
		t.Fatal(err)
	}
	parse, validate := counselAdmissionCallbacksV8(task, call.ResponseContract.CanonicalSchema)
	value, err := parse(semanticBytes)
	if err != nil {
		t.Fatalf("semantic refusal fixture must remain canonical: %v", err)
	}
	if err = validate(value); err == nil {
		t.Fatal("foreign finding fixture missed its semantic refusal")
	}
	for name, bytes := range map[string][]byte{"canonical": []byte("{}"), "semantic": semanticBytes} {
		file := filepath.Join(root, "invalid-"+name+"-counsel.json")
		if err = os.WriteFile(file, bytes, 0600); err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(bytes)
		result, err := prepareCounselSupplyV8(reader, pending, prepared, failure, assignmentRecoveryActionV1{AssignmentRef: ref, Action: "operator_supply_response", ResponsePath: file, ResponseSHA256: hex.EncodeToString(digest[:]), Preparation: "local_agent_assisted"})
		if err != nil || !result.Rejected {
			t.Fatalf("%s response bypassed validation: %+v %v", name, result, err)
		}
	}
}
