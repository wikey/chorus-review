package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/review"
	"github.com/wikey/chorus-review/internal/store"
)

func TestReviewRecoveryPrivateRecipePreservesMixedOrderAndCallsOnlyFamily(t *testing.T) {
	for _, scenario := range []string{"supply-first", "supply-last", "supply-first-shuffled", "supply-last-shuffled", "all-supply"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			helper := buildFixture(t)
			selected, _ := fixtureSelection(t, root, helper, "review")
			base := selected.Roles[0].Role
			bad := fixtureTargetV3(t, "bad-review", "bad-review-client", helper, []string{"CHORUS_FIXTURE_MALFORM_TASK=review"}, 15000)
			healthy := fixtureTargetV3(t, "healthy-review", "healthy-review-client", helper, nil, 15000)
			healthy.Dispatch.SamePrefixFollowerOffsetMS = 7
			selected.Roles = nil
			selected.CapturedTargets = []catalog.ResolvedTarget{bad, healthy}
			selected.Profile.ReviewChorus.Roles = nil
			selected.Profile.ReviewChorus.RequiredRoles = nil
			selected.Profile.ReviewChorus.MinSuccessfulRoles = 5
			selected.Profile.ReviewChorus.MaxParallelCalls = 2
			selected.Profile.ReviewChorus.AutomaticFallbackTolerance = 0
			for i := 0; i < 5; i++ {
				role := base
				role.RoleID = fmt.Sprintf("recipe-role-%d", i+1)
				targets := []catalog.ResolvedTarget{bad, healthy}
				if i == 4 {
					targets = []catalog.ResolvedTarget{healthy}
				}
				role.OrderedTargetAliases = nil
				for _, target := range targets {
					role.OrderedTargetAliases = append(role.OrderedTargetAliases, target.TargetRef)
				}
				// Declare both routes in the actual member menu. Tolerance zero
				// still makes the original failed first target require Recovery.
				selected.Roles = append(selected.Roles, catalog.PreparedRole{Role: role, Targets: targets})
				selected.Profile.ReviewChorus.Roles = append(selected.Profile.ReviewChorus.Roles, role)
				selected.Profile.ReviewChorus.RequiredRoles = append(selected.Profile.ReviewChorus.RequiredRoles, role.RoleID)
			}
			fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selected)
			initial, err := (Service{}).Sing(context.Background(), fixture.Input)
			if err != nil || initial.Run == nil {
				t.Fatalf("genuine current Review mixed recovery: %+v %v", initial, err)
			}
			path := *initial.Run
			state := readRunState(t, path)
			reader := mustReader(t, path)
			admitted, err := ReadReducedRunLogV2(reader, path)
			if err != nil || admitted.FirstUnreadable != nil || state.PendingInteraction == nil {
				t.Fatal(err)
			}
			id := state.PendingInteraction.InteractionRef
			pending := admitted.State.Interactions[id]
			if pending.Recovery == nil || len(pending.Recovery.Failures) != 4 {
				t.Fatal("mixed recipe lacks four actual failed recorded members")
			}
			var exact []byte
			healthyRef := ""
			for _, row := range state.AssignmentExecution.Assignments {
				if row.Status == "selected" && len(row.AttemptRefs) != 0 {
					attempt, err := readJSON[reviewAttemptWire](reader, row.AttemptRefs[len(row.AttemptRefs)-1])
					if err != nil || attempt.ProviderContentRef == nil {
						t.Fatal(err)
					}
					exact, err = reader.ReadBlob(*attempt.ProviderContentRef)
					if err != nil {
						t.Fatal(err)
					}
					healthyRef = row.SelectedTargetRef
					break
				}
			}
			if len(exact) == 0 || healthyRef == "" {
				t.Fatal("mixed recipe lacks actual healthy peer response and captured route")
			}
			t.Logf("actual healthy route=%q first failed target=%q menu=%q", healthyRef, pending.Recovery.Failures[0].Target, pending.Recovery.Failures[0].CompatibleTargets)
			parse, parsed := review.Decode(exact)
			if !parse.Parsed || parsed == nil || len(parsed.Findings) == 0 {
				t.Fatal("actual peer response is not a selected Review supply")
			}
			file := filepath.Join(root, "review-supply.json")
			if err := os.WriteFile(file, exact, 0600); err != nil {
				t.Fatal(err)
			}
			digest := fmt.Sprintf("%x", sha256.Sum256(exact))
			supply := func(ref store.ContentRef) map[string]any {
				return map[string]any{"assignment_ref": ref, "action": "operator_supply_response", "response_path": file, "response_sha256": digest, "preparation": "manual"}
			}
			supplyIndex := 0
			if strings.HasPrefix(scenario, "supply-last") {
				supplyIndex = 3
			}
			all := scenario == "all-supply"
			actions := []any{}
			for i, failure := range pending.Recovery.Failures {
				if all || i == supplyIndex {
					actions = append(actions, supply(failure.Assignment))
				} else {
					actions = append(actions, map[string]any{"assignment_ref": failure.Assignment, "action": "dispatch_target", "target_ref": healthyRef})
				}
			}
			if strings.HasSuffix(scenario, "shuffled") {
				for i, j := 0, len(actions)-1; i < j; i, j = i+1, j-1 {
					actions[i], actions[j] = actions[j], actions[i]
				}
			}
			response := func(actions []any) map[string]any {
				return map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": actions}
			}
			for _, index := range []int{0, 2, 3} {
				badActions := []any{}
				for i, failure := range pending.Recovery.Failures {
					item := supply(failure.Assignment)
					if i == index {
						item["response_sha256"] = strings.Repeat("0", 64)
					}
					badActions = append(badActions, item)
				}
				answer := writeStructuredCue(t, root, fmt.Sprintf("bad-whole-%d.yaml", index), id, response(badActions))
				before := waveManagedSnapshot(t, path)
				if _, err := (Service{}).Cue(context.Background(), CueInput{RunPath: path, AnswerPath: answer}); err == nil || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
					t.Fatal("first/middle/last invalid Review member retained a valid peer or other effect", err)
				}
			}
			answer := writeStructuredCue(t, root, "mixed-private.yaml", id, response(actions))
			body, err := os.ReadFile(answer)
			if err != nil {
				t.Fatal(err)
			}
			header, err := decodeStrict[cueHeader](body)
			if err != nil {
				t.Fatal(err)
			}
			resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
			if err != nil {
				t.Fatal(err)
			}
			persona, err := reader.BlobPath(resolution.ReviewConstructionBinding.PersonaPromptRef)
			if err != nil {
				t.Fatal(err)
			}
			if !all {
				if err := os.Rename(persona, persona+".held"); err != nil {
					t.Fatal(err)
				}
				before := waveManagedSnapshot(t, path)
				if _, err := (Service{}).Cue(context.Background(), CueInput{RunPath: path, AnswerPath: answer}); err == nil || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
					t.Fatal("whole private Review retry preparation bypassed missing required builder or retained a supply", err)
				}
				if err := os.Rename(persona+".held", persona); err != nil {
					t.Fatal(err)
				}
			}
			if all {
				if err := os.Remove(persona); err != nil {
					t.Fatal(err)
				}
			}
			writer, locked, warnings, dir, err := openRunCustody(path)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			before := waveManagedSnapshot(t, path)
			prepared, err := (Service{}).prepareFreshRecoveryCue(locked, dir, header, body, time.Now().UTC())
			if err != nil || prepared == nil || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
				t.Fatal("whole private Review recipe wrote or refused", err)
			}
			first := state.AssignmentExecution.NextAssignmentNumber
			rows := prepared.Prepared.State.AssignmentExecution.Assignments[len(state.AssignmentExecution.Assignments):]
			wantSupplies := 1
			if all {
				wantSupplies = 4
			}
			if len(rows) != 4 || len(prepared.Prepared.Answer.Supplies) != wantSupplies {
				t.Fatal("private recipe lost complete action set")
			}
			wantRoles := []string{}
			for _, supplied := range []bool{true, false} {
				for i, failure := range pending.Recovery.Failures {
					if (all || i == supplyIndex) != supplied {
						continue
					}
					owner, err := readJSON[AssignmentV1](reader, failure.Assignment)
					if err != nil {
						t.Fatal(err)
					}
					wantRoles = append(wantRoles, owner.RoleID)
				}
			}
			for i, row := range rows {
				owner, err := privateWaveJSON[AssignmentV1](prepared.Prepared.Blobs, row.AssignmentArtifactRef)
				if err != nil {
					t.Fatal(err)
				}
				if owner.RoleID != wantRoles[i] {
					t.Fatal("shuffled actions changed stable recorded-failure order within supply/retry allocation groups")
				}
			}
			for i, row := range rows {
				if row.AssignmentRef != fmt.Sprintf("assignment-%06d", first+i) {
					t.Fatal("private recipe changed contiguous allocation")
				}
				if i < wantSupplies {
					if row.Status != "selected" || row.OperatorResponseRef == nil || row.SelectedTargetRef != pending.Recovery.Failures[0].Target {
						t.Fatal("private recipe lost stable supply-first target/allocation")
					}
					wire, err := privateWaveJSON[OperatorStageResponseV1](prepared.Prepared.Blobs, *row.OperatorResponseRef)
					if err != nil || wire.SelectedTargetRef != row.SelectedTargetRef || wire.StageSummary.ItemCount != len(parsed.Findings) || wire.AnswerRef != prepared.Prepared.Answer.AnswerRef || wire.AdmissionFactRef == nil {
						t.Fatal("private Review carrier changed selected target/count/raw answer/admission", err)
					}
					fact, err := privateWaveJSON[ModelCallAdmissionV1](prepared.Prepared.Blobs, *wire.AdmissionFactRef)
					if err != nil || fact.Authorship != "operator" || fact.GenerationStatus != "not_observed" || fact.RequestRef.BlobRef == "" {
						t.Fatal("private supply acquired provider attribution", err)
					}
					owner, err := privateWaveJSON[AssignmentV1](prepared.Prepared.Blobs, row.AssignmentArtifactRef)
					if err != nil || owner.ApprovedDownstreamPinRef == nil || *owner.ApprovedDownstreamPinRef != wire.AnswerRef {
						t.Fatal("private Review supply lost raw-answer pin", err)
					}
					prior, err := readJSON[AssignmentV1](reader, pending.Recovery.Failures[prepared.Prepared.Answer.Supplies[i].AssignmentIndex].Assignment)
					if err != nil || owner.TaskRef != prior.TaskRef {
						t.Fatal("private Review supply replaced recorded task identity", err)
					}
				} else if row.Status != "authorized" || row.OperatorResponseRef != nil {
					t.Fatal("private retry was not a captured unstarted call")
				}
			}
			wantCalls := 4 - wantSupplies
			if len(prepared.Prepared.State.AssignmentExecution.Waves) != len(state.AssignmentExecution.Waves)+min(1, wantCalls) {
				t.Fatal("private supplies invented an inference Wave")
			}
			if wantCalls != 0 {
				var plan ParallelCallPlanV1
				for _, input := range reviewStep(&prepared.Prepared.State).Inputs {
					if input.ArtifactType == ParallelCallPlanArtifactV1 {
						value, err := privateWaveJSON[ParallelCallPlanV1](prepared.Prepared.Blobs, input.Content)
						if err == nil && value.InteractionRef != nil && *value.InteractionRef == id {
							plan = value
						}
					}
				}
				if plan.Mode != "review_control" || plan.ConfiguredMaxParallelCalls != 2 || len(plan.Batches) != 2 || len(plan.Batches[0].Calls) != 2 || len(plan.Batches[1].Calls) != 1 {
					t.Fatal("Review private family changed captured capacity/partition/mode")
				}
				if plan.Batches[0].Calls[1].LeaderTaskRef != plan.Batches[0].Calls[0].TaskRef || plan.Batches[0].Calls[1].FollowerOffsetMS != 7 || plan.Batches[1].Calls[0].FollowerOffsetMS != 0 {
					t.Fatal("Review private family lost same-prefix grouping or fixed-partition offsets")
				}
			}
			brief, err := readJSON[genericBrief](locked, state.PendingInteraction.Brief)
			if err != nil {
				t.Fatal(err)
			}
			admissionRefs := []store.ContentRef{state.PendingInteraction.Brief, brief.ResponseSchema}
			// The all-supply case already removed the persona before the first
			// preparation. Keep that negative control in force throughout.
			if !all {
				admissionRefs = append(admissionRefs, resolution.ReviewConstructionBinding.PersonaPromptRef)
			}
			var admittedInputNames []string
			for _, ref := range admissionRefs {
				name, err := locked.BlobPath(ref)
				if err != nil {
					t.Fatal(err)
				}
				admittedInputNames = append(admittedInputNames, name)
			}
			restore := withholdTestFiles(t, admittedInputNames...)
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if _, err := (Service{}).prepareFreshRecoveryCue(locked, dir, header, body, time.Now().UTC()); err == nil {
				t.Fatal("matched fresh preparation ignored original schema/brief/operator file loss")
			}
			restore()
			if _, _, _, _, _, err := repairLockedRun(writer, locked, warnings, dir); err != nil {
				t.Fatal(err)
			}
			if _, err := (Service{}).publishPreparedFreshRecoveryCue(writer, locked, dir, warnings, *prepared); err != nil {
				t.Fatal("prepared recipe reopened original builder or operator response", err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			withholdTestFiles(t, admittedInputNames...)
			if _, err := os.Stat(persona); !os.IsNotExist(err) {
				t.Fatalf("continuation control requires the original persona to be absent: %v", err)
			}
			if _, err := (Service{}).Continue(context.Background(), path); err != nil {
				t.Fatal("accepted Review recipe re-admitted sources or lost captured calls", err)
			}
			final := readRunState(t, path)
			log, err := ReadReducedRunLogV2(reader, path)
			// The recipe satisfies the Review-only run, so it completes
			// factually and reaches its terminal output instead of parking a
			// candidate for approval.
			if err != nil || log.FirstUnreadable != nil || final.Terminal == nil || final.ReviewControl.CompletedReviewRef == nil || final.ReviewControl.ApprovedReviewRecordRef != nil {
				t.Fatal("Review recipe did not complete its Review factually", err)
			}
			record, err := readJSON[ReviewCompletionRecordV1](reader, *final.ReviewControl.CompletedReviewRef)
			if err != nil || record.ProcessingOutcome != "completed" {
				t.Fatal("Review recipe lost its completed record", err)
			}
			candidate, err := readJSON[reviewCandidateWire](reader, record.FinalCandidateRef)
			if err != nil || !candidate.Composition.ApprovalReady || candidate.OperatorSelectedCount != wantSupplies || candidate.ProviderSelectedCount != 5-wantSupplies {
				t.Fatal("actual Review recipe lost roster/selection attribution", err)
			}
			if len(log.State.Attempts) != 5+wantCalls || len(final.AssignmentExecution.Waves) != len(state.AssignmentExecution.Waves)+min(1, wantCalls) {
				t.Fatal("actual Review recipe duplicated calls or created per-supply inference")
			}
			for _, row := range final.AssignmentExecution.Assignments {
				if len(row.AttemptRefs) > 1 {
					t.Fatal("actual Review recipe replayed an assignment")
				}
			}
			operatorRows := 0
			for _, row := range final.AssignmentExecution.Assignments {
				if row.OperatorResponseRef == nil || row.Status != "selected" {
					continue
				}
				operatorRows++
				carrier, err := readJSON[OperatorStageResponseV1](reader, *row.OperatorResponseRef)
				if err != nil || carrier.StructuredValueRef == nil {
					t.Fatal("selected operator carrier missing", err)
				}
				actual, err := reader.ReadBlob(carrier.ExactResponseRef)
				if err != nil || !bytes.Equal(actual, exact) {
					t.Fatal("selected operator response lost exact original bytes", err)
				}
				value, err := readJSON[review.Response](reader, *carrier.StructuredValueRef)
				if err != nil || len(value.Findings) != len(parsed.Findings) {
					t.Fatal("selected supply lost its admitted typed value", err)
				}
				owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
				if err != nil {
					t.Fatal(err)
				}
				matched := false
				for _, branch := range candidate.RoleBranches {
					if branch.RoleID == owner.RoleID && branch.Source == "operator_response" && branch.SelectedValueRef != nil && *branch.SelectedValueRef == *carrier.StructuredValueRef {
						matched = true
					}
				}
				if !matched {
					t.Fatal("actual candidate lost selected supply carrier/value join")
				}
			}
			if operatorRows != wantSupplies {
				t.Fatal("actual operator rows differ from admitted complete supply set")
			}
		})
	}
}
