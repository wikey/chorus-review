package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func assert051FreshFramingRecovery(t *testing.T, reader *store.Store, root, path, counter, family string) {
	t.Helper()
	stepRef := "framing_ballots"
	if family == "counsel" {
		stepRef = "framing_counsel"
	}
	logPath := filepath.Join(path, store.RunLogV2Name)
	original, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	full, err := ReadReducedRunLogV2(reader, path)
	if err != nil || full.FirstUnreadable != nil {
		t.Fatal("unreadable physical supply prefix", err)
	}
	cut := -1
	for i, entry := range full.Entries {
		if entry.Kind == "interaction_answered" && entry.StepRef != nil && *entry.StepRef == stepRef {
			cut = i
			break
		}
	}
	if cut < 0 {
		t.Fatal("physical prefix lacks native recovery answer")
	}
	prefix := bytes.Join(bytes.SplitAfter(original, []byte{'\n'})[:cut], nil)
	if err := os.WriteFile(logPath, prefix, 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.WriteFile(logPath, original, 0600); err != nil {
			t.Fatal(err)
		}
	})
	admitted, err := ReadReducedRunLogV2(reader, path)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal("unreadable deliberate pre-answer cut", err)
	}
	state := stateFromReducedRunLogV2(admitted.State)
	if state.PendingInteraction == nil {
		t.Fatal("pre-answer cut lacks pending recovery")
	}
	recorded := admitted.State.Interactions[state.PendingInteraction.InteractionRef].Recovery
	if recorded == nil || len(recorded.Failures) != 1 {
		t.Fatal("pre-answer cut lacks one actual unresolved member")
	}
	failure := recorded.Failures[0]
	step := stepByRef(&state, stepRef)
	if step == nil || step.Status != "awaiting_input" {
		t.Fatal("pre-answer cut lacks its pending native step")
	}
	baseline, _, requestRef, err := readCapturedFramingRequestV8(reader, failure.Assignment, step.Inputs)
	if err != nil {
		t.Fatal(err)
	}
	prior, err := readJSON[AssignmentV1](reader, failure.Assignment)
	if err != nil {
		t.Fatal(err)
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	count, err := os.ReadFile(counter)
	if err != nil {
		t.Fatal(err)
	}
	if len(baseline.RequestSuffixParts) < 2 || len(resolution.ResolvedRoles) == 0 || len(state.SourcePackage.SourceRecords) == 0 || state.SourcePackage.SourceRecords[0].Materialization.Content == nil {
		t.Fatal("physical fixture lacks ordinary captured operands")
	}
	t.Logf("physical offline launches=%d; following log cuts and cancelled fresh-recovery probes are synthetic", bytes.Count(count, []byte{'\n'}))
	cases := []string{"ordinary", "captured request metadata", "old prepared roster absent", "old approved body absent", "old profile body absent", "old focus body absent", "old instruction body absent", "old source body absent", "old target body absent", "old response schema body absent", "stale revision", "foreign interaction", "duplicate action", "unadvertised remap", "unadvertised retry", "captured target differs from fresh choice", "retry with supply fields", "selected row", "superseded row", "missing current decision", "closed step", "missing request", "malformed request", "missing task", "malformed task", "missing response schema", "missing bundle", "cue entry", "cue old profile absent", "cue old focus absent", "cue old instruction absent", "cue old source absent"}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(logPath, prefix, 0600); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.WriteFile(logPath, prefix, 0600); err != nil {
					t.Fatal(err)
				}
			})
			local, presentation := state, *recorded
			presentation.Failures = append([]ComputedRecoveryFailure{}, recorded.Failures...)
			local.Steps = append([]StepState{}, state.Steps...)
			local.AssignmentExecution = captureExecutionBeforeMutation(state.AssignmentExecution)
			owner := stepByRef(&local, stepRef)
			owner.Inputs = append([]ArtifactRef{}, step.Inputs...)
			wire, err := reader.ReadBlob(requestRef)
			if err != nil {
				t.Fatal(err)
			}
			envelope, err := request.DecodeCapturedExecutorRequestV8(wire)
			if err != nil {
				t.Fatal(err)
			}
			response := assignmentRecoveryResponseV1{ResponseSchema: "chorus-review.assignment-recovery-response.v1", Action: "resolve_assignments", AssignmentActions: []assignmentRecoveryActionV1{{AssignmentRef: failure.Assignment, Action: "retry_same_target"}}}
			id, refusal, rewrite, entry := recorded.InteractionID, false, false, false
			remove := func(ref store.ContentRef) {
				data, err := reader.ReadBlob(ref)
				if err != nil {
					t.Fatal(err)
				}
				file, err := reader.BlobPath(ref)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					got, err := reader.PutBlob(data)
					if err != nil || got != ref {
						t.Fatal("restore exact test-owned bytes", err)
					}
				})
			}
			switch name {
			case "captured request metadata":
				envelope.SchemaVersion, rewrite = -1, true
			// The completion basis carries its downstream authority in the
			// factual completion record; both absences stay inert to the fresh
			// recovery preparation.
			case "old prepared roster absent":
				remove(*local.ReviewControl.CompletedReviewRef)
			case "old approved body absent":
				remove(*local.ReviewControl.CompletedReviewRef)
			case "old profile body absent", "cue old profile absent":
				remove(resolution.EffectiveProfile.ResolvedProfileRef)
			case "old focus body absent", "cue old focus absent":
				remove(resolution.EffectiveFocus.ResolvedFocusRef)
			case "old instruction body absent", "cue old instruction absent":
				remove(resolution.ResolvedRoles[0].RoleInstructionRef)
			case "old source body absent", "cue old source absent":
				remove(*state.SourcePackage.SourceRecords[0].Materialization.Content)
			case "old target body absent":
				remove(baseline.ResolvedTargetRef)
			case "old response schema body absent":
				remove(prior.CanonicalResponseContractRef)
			case "unadvertised retry":
				presentation.Failures[0].Actions, refusal = nil, true
			case "captured target differs from fresh choice":
				envelope.Target.TargetRef, rewrite, refusal = "unadvertised", true, true
			case "stale revision":
				local.Run.Revision++
				refusal = true
			case "foreign interaction":
				id, refusal = "foreign", true
			case "duplicate action":
				response.AssignmentActions = append(response.AssignmentActions, response.AssignmentActions[0])
				refusal = true
			case "unadvertised remap":
				response.AssignmentActions[0].Action, response.AssignmentActions[0].TargetRef, refusal = "dispatch_target", "unadvertised", true
			case "retry with supply fields":
				response.AssignmentActions[0].ResponsePath, refusal = filepath.Join(root, "unopened"), true
			case "selected row", "superseded row":
				local.AssignmentExecution.Assignments[failure.AssignmentIndex].Status, refusal = "selected", true
				if name == "superseded row" {
					local.AssignmentExecution.Assignments[failure.AssignmentIndex].Status = "superseded"
				}
			case "missing current decision":
				local.AssignmentExecution.Assignments[failure.AssignmentIndex].DecisionRef, refusal = nil, true
			case "closed step":
				owner.Status, refusal = "completed", true
			case "missing request":
				remove(requestRef)
				refusal = true
			case "malformed request":
				for i := range owner.Inputs {
					if owner.Inputs[i].Content == requestRef {
						owner.Inputs[i].Content = mustBlob(t, reader, "not JSON")
					}
				}
				refusal = true
			case "missing task":
				envelope.RequestSuffixParts, rewrite, refusal = nil, true, true
			case "malformed task":
				envelope.RequestSuffixParts[1].Content, rewrite, refusal = []byte("not JSON"), true, true
			case "missing response schema":
				envelope.ResponseContract.CanonicalSchema, rewrite, refusal = nil, true, true
			case "missing bundle":
				remove(resolution.BundleBindingRef)
				refusal = true
			}
			entry = name == "cue entry" || name == "cue old profile absent" || name == "cue old focus absent" || name == "cue old instruction absent" || name == "cue old source absent"
			if rewrite {
				ref, err := putJSON(reader, envelope)
				if err != nil {
					t.Fatal(err)
				}
				for i := range owner.Inputs {
					if owner.Inputs[i].Content == requestRef {
						owner.Inputs[i].Content = ref
					}
				}
			}
			cue := writeStructuredCue(t, root, "fresh-recovery-probe.yaml", id, response)
			answer, err := os.ReadFile(cue)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			var result SingResult
			if entry {
				result, err = (Service{}).Cue(ctx, CueInput{RunPath: path, AnswerPath: cue})
			} else {
				writer, openErr := store.OpenRunWriter(path)
				if openErr != nil {
					t.Fatal(openErr)
				}
				defer writer.Close()
				description := rawBallotOperationDescription()
				if family == "counsel" {
					description = counselOperationDescription()
				}
				result, err = prepareCommonRecoveryProbe(t, ctx, writer, reader, path, local, id, answer, response, presentation, admitted.State, description)
			}
			after, logErr := os.ReadFile(logPath)
			calls, countErr := os.ReadFile(counter)
			if logErr != nil || countErr != nil || !bytes.Equal(calls, count) {
				t.Fatal("cancelled recovery launched a process or lost evidence", logErr, countErr)
			}
			if refusal {
				if err == nil || !bytes.Equal(after, prefix) {
					t.Fatalf("invalid recovery changed committed state or concealed needed data: %v", err)
				}
				return
			}
			if err != nil || result.Status == nil || *result.Status != "running" {
				t.Fatalf("captured retry recipe was rebuilt or re-admitted: %v %#v", err, result.Status)
			}
			accepted, err := ReadReducedRunLogV2(reader, path)
			if err != nil || accepted.FirstUnreadable != nil {
				t.Fatal("accepted retry log unreadable", err)
			}
			next := stateFromReducedRunLogV2(accepted.State)
			rows := next.AssignmentExecution.Assignments
			if len(rows) != len(state.AssignmentExecution.Assignments)+1 || next.PendingInteraction != nil {
				t.Fatal("retry lacks exactly one authorized successor")
			}
			successor := rows[len(rows)-1]
			old := rows[failure.AssignmentIndex]
			if old.Status != "superseded" || old.SupersededBy == nil || *old.SupersededBy != successor.AssignmentRef || successor.Status != "authorized" {
				t.Fatal("retry lost predecessor/successor selection")
			}
			got, _, _, err := readCapturedFramingRequestV8(reader, successor.AssignmentArtifactRef, stepByRef(&next, stepRef).Inputs)
			if err != nil {
				t.Fatal(err)
			}
			assignment, err := readJSON[AssignmentV1](reader, successor.AssignmentArtifactRef)
			if err != nil || assignment.PredecessorAssignmentRef == nil || *assignment.PredecessorAssignmentRef != prior.AssignmentRef || assignment.AttemptNumber != prior.AttemptNumber+1 || assignment.TaskRef == prior.TaskRef || got.FreshInvocation == nil || got.FreshInvocation.CacheRead || successor.DecisionRef == nil || got.AssignmentDecisionRef != *successor.DecisionRef {
				t.Fatal("retry lost fresh identity or current decision", err)
			}
			got.AssignmentRef, got.AssignmentDecisionRef, got.FreshInvocation = envelope.AssignmentRef, envelope.AssignmentDecisionRef, envelope.FreshInvocation
			got.RequestSuffixParts[1].PartRef = envelope.RequestSuffixParts[1].PartRef
			if !reflect.DeepEqual(got, envelope) {
				t.Fatal("retry changed captured task, prompts, source, schema, target or metadata")
			}
		})
	}
}
