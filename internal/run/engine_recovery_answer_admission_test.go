package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

func currentRecoveryIngressFixture(t *testing.T, family string) (string, string) {
	t.Helper()
	switch family {
	case "review":
		root := t.TempDir()
		selected := fallbackSelection(t, root, buildFixture(t), "schema-invalid", 0)
		fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selected)
		result, err := (Service{}).Sing(context.Background(), fixture.Input)
		if err != nil || result.Run == nil {
			t.Fatalf("current Review recovery: %+v %v", result, err)
		}
		// The genuine fixture provisions its bundle in a separate owned
		// t.TempDir; bind fault ownership to the known provisioned executable.
		return filepath.Dir(filepath.Dir(filepath.Dir(fixture.Input.ExecutablePath))), *result.Run
	case "framing_ballots":
		// This custody witness only needs a real pending failure. Do not use
		// the sibling legacy fixture that additionally requires retargeting.
		t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", "framing-ballot-000004,framing-ballot-000005")
		var root, path string
		exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "capture_pending_mixed", func(t *testing.T, r, _ string, p string, state State, _ semanticQuestionBriefV1) {
			if state.PendingInteraction == nil {
				t.Fatal("actual ballot recovery is not pending")
			}
			root, path = r, p
		})
		if path == "" {
			t.Fatal("actual ballot recovery observer did not run")
		}
		return root, path
	case "framing_questions":
		t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-question-generation-000003")
		root, path, state := questionMCPToGeneration051(t, "aria")
		if state.PendingInteraction == nil {
			t.Fatal("actual Questions recovery is not pending")
		}
		return root, path
	case "framing_counsel":
		// The one-invocation seed dispatches Counsel inside the answers cue,
		// so the two failed members are planted before the seed.
		t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", "framing-counsel-000008,framing-counsel-000009")
		var root, path string
		noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
		after := func(t *testing.T, r, installed, p string, _ State, _ semanticQuestionBriefV1) {
			root, path = r, p
		}
		exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "", noop, after)
		if path == "" {
			t.Fatal("actual Counsel recovery observer did not run")
		}
		return root, path
	case "options_generate", "options_evaluate":
		t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
		// The one-invocation seed dispatches Options generation (and cross-scored
		// evaluation) inside the Options-input cue, so the two failed members are
		// planted before the seed. Review, ballots, the question generator and the
		// three Counsel members consume assignments 1-10; each Options wave runs
		// six calls (three Problems, two members).
		prefix := strings.ReplaceAll(family, "_", "-") + "-"
		first := 11
		if family == "options_evaluate" {
			first = 17
		}
		t.Setenv("CHORUS_FIXTURE_SEMANTIC_BAD_TASKS", fmt.Sprintf("%s%06d,%s%06d", prefix, first, prefix, first+1))
		var root, path string
		testCompositionChorusOptionsInput(t, true, func(t *testing.T, r, installed, p string, _ store.ContentRef) {
			t.Setenv("CHORUS_FIXTURE_SEMANTIC_BAD_TASKS", "")
			if family == "options_evaluate" {
				state := readRunState(t, p)
				if step := stepByRef(&state, "options_generate"); step == nil || step.Status != "completed" {
					t.Fatal("evaluation lost selected generation barrier")
				}
			}
			root, path = r, p
		})
		if path == "" {
			t.Fatal("actual Options recovery observer did not run")
		}
		return root, path
	default:
		t.Fatalf("unknown actual recovery family %s", family)
	}
	return "", ""
}

// These are actual public current-generation pending owners and controlled
// local custody faults, not arbitrary-provider or natural-crash qualification.
func TestFreshRecoveryAllSixAcceptedRetryTailRefusesStaleIngress(t *testing.T) {
	for _, family := range []string{"review", "framing_ballots", "framing_questions", "framing_counsel", "options_generate", "options_evaluate"} {
		t.Run(family, func(t *testing.T) {
			root, path := currentRecoveryIngressFixture(t, family)
			before := readRunState(t, path)
			reader := mustReader(t, path)
			initial, err := ReadReducedRunLogV2(reader, path)
			if err != nil || initial.FirstUnreadable != nil || before.PendingInteraction == nil {
				t.Fatal(err)
			}
			id := before.PendingInteraction.InteractionRef
			pending := initial.State.Interactions[id]
			if pending.Recovery == nil || pending.Requested == nil || pending.Requested.Step != family {
				t.Fatal("named current recovery fixture is not pending")
			}
			brief, err := readJSON[genericBrief](reader, before.PendingInteraction.Brief)
			if err != nil {
				t.Fatal(err)
			}
			actions := []any{}
			for _, failure := range pending.Recovery.Failures {
				actions = append(actions, map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"})
			}
			answer := writeStructuredCue(t, root, "accepted-retry.yaml", id, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, pending), "action": "resolve_assignments", "assignment_actions": actions})
			body, err := os.ReadFile(answer)
			if err != nil {
				t.Fatal(err)
			}
			accepted, err := (Service{}).cueAnswer(context.Background(), path, body)
			if err != nil || !accepted.continueAfterCue {
				t.Fatalf("actual public admission-only retry prefix: %+v %v", accepted, err)
			}
			captured, err := ReadReducedRunLogV2(reader, path)
			if err != nil || captured.FirstUnreadable != nil || captured.State.Interactions[id].Capture == nil || captured.State.PendingInteraction != nil {
				t.Fatal("actual accepted one-line capture is missing", err)
			}
			missing, err := projectMissingRecoveryCommitEffects(reader, path, func(step string) bool { return step == family })
			if err != nil || len(missing) == 0 {
				t.Fatal("accepted prefix is not a real repairable publication cut", err)
			}
			snapshot := waveManagedSnapshot(t, path)
			if _, err := (Service{}).Cue(context.Background(), CueInput{RunPath: path, AnswerPath: answer}); err == nil || !reflect.DeepEqual(snapshot, waveManagedSnapshot(t, path)) {
				t.Fatal("stale fresh Cue repaired or otherwise changed accepted publication prefix", err)
			}
			for _, ref := range []store.ContentRef{before.PendingInteraction.Brief, brief.ResponseSchema} {
				name, err := reader.BlobPath(ref)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
			}
			if _, err := readOperatorResponseSchema(reader, brief.ResponseSchema); err == nil {
				t.Fatal("matched fresh selected-schema read ignored missing original body")
			}
			if _, err := (Service{}).Continue(context.Background(), path); err != nil {
				t.Fatalf("actual accepted %s tail reopened original admission/schema: %v", family, err)
			}
			final, err := ReadReducedRunLogV2(reader, path)
			if err != nil || final.FirstUnreadable != nil {
				t.Fatal(err)
			}
			initialCounts := map[store.ContentRef]int{}
			for _, attempt := range initial.State.Attempts {
				if attempt.Step == family {
					initialCounts[attempt.Assignment]++
				}
			}
			currentCounts := map[store.ContentRef]int{}
			for _, attempt := range final.State.Attempts {
				if attempt.Step == family {
					currentCounts[attempt.Assignment]++
				}
			}
			for ref, count := range initialCounts {
				if currentCounts[ref] != count {
					t.Fatal("accepted retry repeated an original started assignment")
				}
			}
			fresh := 0
			for ref, count := range currentCounts {
				if _, old := initialCounts[ref]; !old {
					if count != 1 {
						t.Fatal("accepted retry started a new assignment more than once")
					}
					fresh++
				}
			}
			if fresh != len(pending.Recovery.Failures) {
				t.Fatalf("actual named family fresh starts=%d want=%d", fresh, len(pending.Recovery.Failures))
			}
			missing, err = projectMissingRecoveryCommitEffects(reader, path, func(step string) bool { return step == family })
			if err != nil || len(missing) != 0 {
				t.Fatal("accepted retry left missing admitted publication addresses", err)
			}
		})
	}
}

func TestFreshRecoveryAllSixCapturedSchemaAndPreparedStop(t *testing.T) {
	for _, family := range []string{"review", "framing_ballots", "framing_questions", "framing_counsel", "options_generate", "options_evaluate"} {
		t.Run(family, func(t *testing.T) {
			root, path := currentRecoveryIngressFixture(t, family)
			state := readRunState(t, path)
			reader := mustReader(t, path)
			admitted, err := ReadReducedRunLogV2(reader, path)
			if err != nil || admitted.FirstUnreadable != nil || state.PendingInteraction == nil {
				t.Fatal("actual pending recovery missing", err)
			}
			interaction := admitted.State.Interactions[state.PendingInteraction.InteractionRef]
			if interaction.Recovery == nil || interaction.Requested == nil || interaction.Requested.Step != family {
				t.Fatal("genuine fixture did not reach named actual recovery owner")
			}
			brief, err := readJSON[genericBrief](reader, state.PendingInteraction.Brief)
			if err != nil {
				t.Fatal(err)
			}
			factsWire, err := json.Marshal(brief.Facts)
			if err != nil {
				t.Fatal(err)
			}
			factsContract, err := reader.ReadBlob(brief.FactsSchema)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := responsecontract.Validate(factsContract, factsWire); err != nil {
				t.Fatal("published recovery facts violate the captured schema", err)
			}
			contract := recoveryResponseContract(interaction.Recovery)
			var schemaMember string
			switch contract {
			case "chorus-review.assignment-recovery-response.v1":
				schemaMember = "assignment-recovery-response-v1.schema.json"
			case scopedAssignmentRecoveryResponse:
				schemaMember = "assignment-recovery-response-v2.schema.json"
			default:
				t.Fatalf("unexpected captured recovery response schema %q", contract)
			}
			answer := writeStructuredCue(t, root, "schema-custody-stop.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": contract, "action": "stop"})
			body, err := os.ReadFile(answer)
			if err != nil {
				t.Fatal(err)
			}
			header, err := decodeStrict[cueHeader](body)
			if err != nil {
				t.Fatal(err)
			}
			schemaPath, err := reader.BlobPath(brief.ResponseSchema)
			if err != nil {
				t.Fatal(err)
			}
			schema, err := os.ReadFile(schemaPath)
			if err != nil {
				t.Fatal(err)
			}
			briefPath, err := reader.BlobPath(state.PendingInteraction.Brief)
			if err != nil {
				t.Fatal(err)
			}
			briefBody, err := os.ReadFile(briefPath)
			if err != nil {
				t.Fatal(err)
			}
			binding, err := readJSON[BundleBindingV1](reader, state.Configuration.BundleBinding.Content)
			if err != nil || !strings.HasPrefix(binding.PhysicalRoot, root+string(filepath.Separator)) {
				t.Fatal("physical fault target is outside owned current fixture", err)
			}
			member := filepath.Join(binding.PhysicalRoot, "share/chorus-review/schemas", schemaMember)
			memberBody, err := os.ReadFile(member)
			if err != nil {
				t.Fatal(err)
			}
			memberInfo, err := os.Stat(member)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(memberBody, schema) {
				t.Fatal("captured direct schema differs from original actual bundle member")
			}
			starts := len(admitted.State.Attempts)
			for _, fault := range []string{"same-length-valid-schema", "missing-schema", "missing-brief-pointer", "wrong-direct-length", "physical-member-changed", "physical-root-relocated"} {
				t.Run(fault, func(t *testing.T) {
					restore := func() {}
					switch fault {
					case "same-length-valid-schema":
						changed := append([]byte(" "), bytes.TrimSuffix(schema, []byte{'\n'})...)
						if len(changed) != len(schema) {
							t.Fatal("counterexample is not a same-length equivalent schema")
						}
						if _, err := responsecontract.Validate(changed, []byte(fmt.Sprintf(`{"response_schema":%q,"action":"stop"}`, contract))); err != nil {
							t.Fatal("counterexample changed actual schema meaning", err)
						}
						if err := os.WriteFile(schemaPath, changed, 0600); err != nil {
							t.Fatal(err)
						}
						restore = func() {
							if err := os.WriteFile(schemaPath, schema, 0600); err != nil {
								t.Fatal(err)
							}
						}
					case "missing-schema":
						if err := os.Remove(schemaPath); err != nil {
							t.Fatal(err)
						}
						restore = func() {
							if err := os.WriteFile(schemaPath, schema, 0600); err != nil {
								t.Fatal(err)
							}
						}
					case "missing-brief-pointer":
						if err := os.Remove(briefPath); err != nil {
							t.Fatal(err)
						}
						restore = func() {
							if err := os.WriteFile(briefPath, briefBody, 0600); err != nil {
								t.Fatal(err)
							}
						}
					case "wrong-direct-length":
						wrong := brief
						wrong.ResponseSchema.ByteLength++
						wire, err := json.Marshal(wrong)
						if err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(briefPath, wire, 0600); err != nil {
							t.Fatal(err)
						}
						restore = func() {
							if err := os.WriteFile(briefPath, briefBody, 0600); err != nil {
								t.Fatal(err)
							}
						}
					case "physical-member-changed":
						if err := os.WriteFile(member, append(append([]byte(nil), memberBody...), '\n'), memberInfo.Mode().Perm()); err != nil {
							t.Fatal(err)
						}
						restore = func() {
							if err := os.WriteFile(member, memberBody, memberInfo.Mode().Perm()); err != nil {
								t.Fatal(err)
							}
						}
					case "physical-root-relocated":
						if err := os.Rename(binding.PhysicalRoot, binding.PhysicalRoot+".moved"); err != nil {
							t.Fatal(err)
						}
						restore = func() {
							if err := os.Rename(binding.PhysicalRoot+".moved", binding.PhysicalRoot); err != nil {
								t.Fatal(err)
							}
						}
					}
					defer restore()
					before := waveManagedSnapshot(t, path)
					_, refused := (Service{}).Cue(context.Background(), CueInput{RunPath: path, AnswerPath: answer})
					if refused == nil || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
						t.Fatal("fresh recovery custody fault changed managed operands", refused)
					}
					if fault == "missing-brief-pointer" && !os.IsNotExist(refused) {
						t.Fatal("missing selected pointer became invalid-content refusal", refused)
					}
					if fault != "missing-brief-pointer" && !strings.HasPrefix(fault, "physical-") && !strings.Contains(refused.Error(), "operator response schema custody:") {
						t.Fatal("direct schema custody fault became content/domain refusal", refused)
					}
				})
			}
			for _, invalid := range []map[string]any{{"response_schema": contract, "action": "stop", "foreign": "x"}, {"response_schema": contract, "action": "stop", "assignment_actions": []any{}}, {"response_schema": contract, "action": "resolve_assignments", "assignment_actions": []any{}}} {
				bad := writeStructuredCue(t, root, "invalid-recovery.yaml", state.PendingInteraction.InteractionRef, invalid)
				before := waveManagedSnapshot(t, path)
				if _, err := (Service{}).Cue(context.Background(), CueInput{RunPath: path, AnswerPath: bad}); err == nil || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
					t.Fatal("invalid complete recovery cue retained an effect", err)
				}
			}
			writer, locked, warnings, dir, err := openRunCustody(path)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			before := waveManagedSnapshot(t, path)
			prepared, err := (Service{}).prepareFreshRecoveryCue(locked, dir, header, body, time.Now().UTC())
			if err != nil || prepared == nil || !prepared.Prepared.Stop || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
				t.Fatal("actual whole private recovery Stop wrote or refused", err)
			}
			for _, field := range []string{"request-sequence", "configuration", "presentation", "revision", "operation", "member-decision", "prepared-interaction"} {
				t.Run("copied-"+field, func(t *testing.T) {
					foreign := *prepared
					switch field {
					case "request-sequence":
						foreign.RequestSequence++
					case "configuration":
						foreign.Configuration.ByteLength++
					case "presentation":
						foreign.Presentation.ByteLength++
					case "revision":
						foreign.Revision++
					case "operation":
						foreign.Description.ID = "foreign"
					case "member-decision":
						foreign.Members = append([]AssignmentState(nil), foreign.Members...)
						changed := *foreign.Members[0].DecisionRef
						changed.ByteLength++
						foreign.Members[0].DecisionRef = &changed
					case "prepared-interaction":
						foreign.Prepared.Answer.InteractionRef = "foreign"
					}
					before := waveManagedSnapshot(t, path)
					if _, err := (Service{}).publishPreparedFreshRecoveryCue(writer, locked, dir, warnings, foreign); err == nil || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
						t.Fatal("copied private recovery fields granted publication or stored bytes", err)
					}
				})
			}
			if err := os.Remove(schemaPath); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(briefPath); err != nil {
				t.Fatal(err)
			}
			if _, err := (Service{}).prepareFreshRecoveryCue(locked, dir, header, body, time.Now().UTC()); err == nil {
				t.Fatal("matched fresh recovery ignored removed selected schema/brief")
			}
			// Private preparation is not durable admission. Its consumed inputs
			// must still be available when the current writer adopts authority.
			beforeRemovalRefusal := waveManagedSnapshot(t, path)
			if _, _, _, _, _, err := repairLockedRun(writer, locked, warnings, dir); !errors.Is(err, os.ErrNotExist) || !reflect.DeepEqual(beforeRemovalRefusal, waveManagedSnapshot(t, path)) {
				t.Fatal("missing required inputs granted an effect or changed the prefix", err)
			}
			if err := os.WriteFile(schemaPath, schema, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(briefPath, briefBody, 0600); err != nil {
				t.Fatal(err)
			}
			writer, locked, warnings, dir, err = openRunCustody(path)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			prepared, err = (Service{}).prepareFreshRecoveryCue(locked, dir, header, body, time.Now().UTC())
			if err != nil || prepared == nil || !prepared.Prepared.Stop {
				t.Fatal("fresh locked writer did not prepare the same Stop", err)
			}
			if _, _, _, _, _, err := repairLockedRun(writer, locked, warnings, dir); err != nil {
				t.Fatal(err)
			}
			if _, err := (Service{}).publishPreparedFreshRecoveryCue(writer, locked, dir, warnings, *prepared); err != nil {
				t.Fatal("fresh synchronized writer could not admit its prepared recovery Stop", err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := (Service{}).Continue(context.Background(), path); err != nil {
				t.Fatal(err)
			}
			final := readRunState(t, path)
			actual, err := ReadReducedRunLogV2(reader, path)
			if err != nil || actual.FirstUnreadable != nil || final.Run.Status != "failed" || final.PendingInteraction != nil || len(actual.State.Attempts) != starts {
				t.Fatal("prepared recovery Stop replayed work or changed failed contract", err)
			}
		})
	}
}
