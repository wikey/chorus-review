package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// Real offline CLI supply supplies the ordinary records. Later copies and blob
// removals are synthetic direct-reader probes, not naturally interrupted runs.
func Test051FramingOperatorResultProjection(t *testing.T) {
	for _, family := range []string{"ballot", "counsel"} {
		t.Run(family, func(t *testing.T) {
			counter := filepath.Join(t.TempDir(), "processes")
			t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
			mode, questionCap, consensus := "", 0, true
			if family == "ballot" {
				t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-ballot-000004")
				mode, questionCap, consensus = "supply", 4, false
			}
			if family == "counsel" {
				// The one-invocation seed completes healthy Counsel inside the
				// same cue, so the actual failed member is planted before the
				// seed dispatches Counsel.
				t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-counsel-000007")
			}
			probed := false
			exerciseCompositionLegacyCutoverWithAction(t, questionCap, consensus, false, mode, func(t *testing.T, root, installed, path string, state State, _ semanticQuestionBriefV1) {
				probed = true
				reader := mustReader(t, path)
				if family == "counsel" {
					state = readRunState(t, path)
					if state.PendingInteraction == nil {
						t.Fatal("Counsel did not present recovery")
					}
					log, err := ReadReducedRunLogV2(reader, path)
					if err != nil || log.FirstUnreadable != nil {
						t.Fatal("unreadable actual Counsel prefix", err)
					}
					recovery := log.State.Interactions[state.PendingInteraction.InteractionRef].Recovery
					if recovery == nil || len(recovery.Failures) != 1 {
						t.Fatal("expected one actual failed Counsel member")
					}
					var supplied []byte
					for _, row := range state.AssignmentExecution.Assignments {
						owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
						if err != nil {
							t.Fatal(err)
						}
						if owner.StepRef == "framing_counsel" && row.Status == "selected" && row.SelectedValueRef != nil {
							if len(row.AttemptRefs) == 0 {
								t.Fatal("selected Counsel peer lacks original attempt")
							}
							attempt, err := readJSON[inferenceAttemptWire](reader, row.AttemptRefs[len(row.AttemptRefs)-1])
							if err != nil || attempt.AdmissionFactRef == nil {
								t.Fatal("selected peer lacks admission", err)
							}
							admission, err := readJSON[ModelCallAdmissionV1](reader, *attempt.AdmissionFactRef)
							if err != nil || admission.DesignatedContentRef == nil {
								t.Fatal("selected peer lacks original wire bytes", err)
							}
							supplied, err = reader.ReadBlob(*admission.DesignatedContentRef)
							if err != nil {
								t.Fatal(err)
							}
							break
						}
					}
					if len(supplied) == 0 {
						t.Fatal("no selected peer's whole Counsel result")
					}
					file := filepath.Join(root, "operator-projection-counsel.json")
					if err := os.WriteFile(file, supplied, 0600); err != nil {
						t.Fatal(err)
					}
					digest := sha256.Sum256(supplied)
					t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
					cue := writeStructuredCue(t, root, "operator-projection-counsel.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "operator_supply_response", "response_path": file, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual"}}})
					out, err := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue)
					if err != nil {
						t.Fatalf("whole Counsel supply: %s %v", out, err)
					}
					state = readRunState(t, path)
				}
				t.Run("fresh_recovery", func(t *testing.T) {
					assert051FreshFramingRecovery(t, reader, root, path, counter, family)
				})
				resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
				if err != nil {
					t.Fatal(err)
				}
				p, _, err := restorePreparedV8(reader, state, *reviewStep(&state))
				if err != nil {
					t.Fatal(err)
				}
				roles, err := readBallotRoleAuthoritiesV8(reader, state, p, resolution)
				if err != nil {
					t.Fatal(err)
				}
				selected, err := readSelectedBallotInputV8(reader, state)
				if err != nil {
					t.Fatal(err)
				}
				t.Run("publication", func(t *testing.T) {
					assert051FramingPublications(t, reader, path, counter, family)
				})
				t.Run("collection", func(t *testing.T) {
					assert051FramingCollection(t, reader, path, counter, state, resolution, roles, selected, family)
				})
				if family == "counsel" {
					t.Run("portfolio_views", func(t *testing.T) {
						assert051ProblemViews(t, path, counter, "framing_portfolio")
					})
				}
				stepName := "framing_ballots"
				if family == "counsel" {
					stepName = "framing_counsel"
				}
				step := *stepByRef(&state, stepName)
				var original, chosen AssignmentState
				var role ballotRoleAuthorityV8
				for _, row := range state.AssignmentExecution.Assignments {
					owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
					if err != nil {
						t.Fatal(err)
					}
					if owner.StepRef == stepName && row.Status == "selected" && row.OperatorResponseRef != nil {
						chosen = row
						for _, member := range roles {
							if member.Role.RoleID == owner.RoleID {
								role = member
							}
						}
						break
					}
				}
				for _, row := range state.AssignmentExecution.Assignments {
					if row.SupersededBy != nil && *row.SupersededBy == chosen.AssignmentRef {
						original = row
						break
					}
				}
				if chosen.OperatorResponseRef == nil || original.AssignmentRef == "" || role.Role.RoleID == "" {
					t.Fatal("actual selected operator lineage is missing")
				}
				wire, err := readJSON[OperatorStageResponseV1](reader, *chosen.OperatorResponseRef)
				if err != nil || wire.AdmissionFactRef == nil || len(wire.SourceAttemptRefs) == 0 {
					t.Fatal("actual operator evidence is incomplete", err)
				}
				attemptRef := wire.SourceAttemptRefs[len(wire.SourceAttemptRefs)-1]
				source, err := readJSON[inferenceAttemptWire](reader, attemptRef)
				if err != nil {
					t.Fatal(err)
				}
				expected := counselRoleResultV8{role.Role.RoleID, chosen.AssignmentArtifactRef, source.RequestRef, attemptRef, *wire.AdmissionFactRef, *chosen.SelectedValueRef}
				project := func(prior, current AssignmentState) (counselRoleResultV8, error) {
					if family == "counsel" {
						return admittedOperatorCounselV8(reader, step, prior, current, role)
					}
					value, err := admittedOperatorRawBallotV8(reader, step, prior, current, role, *reviewAuthorityPinV8(state), selected)
					if err == nil && (value.SelectedInputRef != selected.InputRef || value.SelectionRef != selected.OutcomeRef || value.ApprovedRosterRef != *reviewAuthorityPinV8(state)) {
						t.Fatal("ballot projection changed its recorded input or roster refs")
					}
					return counselRoleResultV8{value.RoleID, value.AssignmentRef, value.RequestRef, value.AttemptRef, value.AdmissionRef, value.ResponseRef}, err
				}
				readFile := func(t *testing.T, name string) []byte {
					t.Helper()
					data, err := os.ReadFile(name)
					if err != nil {
						t.Fatal(err)
					}
					return data
				}
				logPath := filepath.Join(path, store.RunLogV2Name)
				beforeLog, beforeCalls := readFile(t, logPath), readFile(t, counter)
				t.Cleanup(func() {
					if !bytes.Equal(beforeLog, readFile(t, logPath)) || !bytes.Equal(beforeCalls, readFile(t, counter)) {
						t.Error("projection mutated the run log or launched a process")
					}
				})
				remove := func(t *testing.T, ref store.ContentRef) {
					t.Helper()
					data, err := reader.ReadBlob(ref)
					if err != nil {
						t.Fatal(err)
					}
					file, err := reader.BlobPath(ref)
					if err != nil {
						t.Fatal(err)
					}
					if err = os.Remove(file); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() {
						got, err := reader.PutBlob(data)
						if err != nil || got != ref {
							t.Fatal("restore test-owned blob", err)
						}
					})
				}
				put := func(t *testing.T, v any) store.ContentRef {
					t.Helper()
					ref, err := putJSON(reader, v)
					if err != nil {
						t.Fatal(err)
					}
					return ref
				}
				missing := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("f", 64), ByteLength: 1}
				t.Run("captured_request_supply", func(t *testing.T) {
					assert051FramingSupplyCapturedRequest(t, reader, state, p, original, wire, family)
				})
				t.Run("ordinary admitted result", func(t *testing.T) {
					got, err := project(original, chosen)
					if err != nil || got != expected {
						t.Fatalf("ordinary operator projection: %+v %v", got, err)
					}
				})
				for _, name := range []string{"request proof body", "admission proof body", "selected payload proof body", "copied operator metadata", "copied source metadata", "unselected row", "unsuperseded predecessor", "different current successor", "missing selected value", "missing assignment identity", "missing operator ref", "unreadable operator", "malformed operator", "missing source attempt", "unreadable source attempt", "malformed source attempt", "missing request identity", "missing admission identity"} {
					t.Run(name, func(t *testing.T) {
						prior, current, op, attempt, want := original, chosen, wire, source, expected
						wantError, rewriteOp := false, false
						switch name {
						case "request proof body":
							remove(t, source.RequestRef)
						case "admission proof body":
							remove(t, *wire.AdmissionFactRef)
						case "selected payload proof body":
							remove(t, *chosen.SelectedValueRef)
						case "copied operator metadata":
							op.OperatorResponseSchema, op.StageSummary.State = "synthetic-admitted-marker", "synthetic-admitted-state"
							op.AssignmentRef, op.AnswerRef, op.ExactResponseRef, op.StructuredValueRef = missing, missing, missing, &missing
							rewriteOp = true
						case "copied source metadata", "missing request identity":
							attempt.Role, attempt.AssignmentRef = "synthetic-admitted-role", missing
							if name == "missing request identity" {
								attempt.RequestRef = store.ContentRef{}
								wantError = true
							}
							ref := put(t, attempt)
							op.SourceAttemptRefs, prior.AttemptRefs, want.AttemptRef = []store.ContentRef{ref}, []store.ContentRef{ref}, ref
							rewriteOp = true
						case "unselected row":
							current.Status = "unresolved"
							wantError = true
						case "unsuperseded predecessor":
							prior.Status = "unresolved"
							wantError = true
						case "different current successor":
							other := "different-successor"
							prior.SupersededBy = &other
							wantError = true
						case "missing selected value":
							current.SelectedValueRef = nil
							wantError = true
						case "missing assignment identity":
							current.AssignmentArtifactRef = store.ContentRef{}
							wantError = true
						case "missing operator ref":
							current.OperatorResponseRef = nil
							wantError = true
						case "unreadable operator":
							current.OperatorResponseRef = &missing
							wantError = true
						case "malformed operator":
							ref := mustBlob(t, reader, "not JSON")
							current.OperatorResponseRef = &ref
							wantError = true
						case "missing source attempt":
							op.SourceAttemptRefs = nil
							rewriteOp, wantError = true, true
						case "unreadable source attempt":
							remove(t, attemptRef)
							wantError = true
						case "malformed source attempt":
							op.SourceAttemptRefs = []store.ContentRef{mustBlob(t, reader, "not JSON")}
							rewriteOp, wantError = true, true
						case "missing admission identity":
							op.AdmissionFactRef = nil
							rewriteOp, wantError = true, true
						}
						if rewriteOp {
							ref := put(t, op)
							current.OperatorResponseRef = &ref
						}
						got, err := project(prior, current)
						if wantError {
							if err == nil {
								t.Fatal("projection invented selected lineage or required attribution data")
							}
							return
						}
						if err != nil || got != want {
							t.Fatalf("selected operator data was re-proved instead of projected: %+v %v", got, err)
						}
					})
				}
			})
			if !probed {
				t.Fatal("actual operator fixture skipped the projection probes")
			}
		})
	}
}
