package run

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestSuccessorReviewCandidateAndFallbackAccounting(t *testing.T) {
	helper := buildFixture(t)
	t.Run("coherent candidate completes Review", func(t *testing.T) {
		root := t.TempDir()
		selection := contrastoSelection(t, root, helper, nil, "")
		selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
		result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
		if err != nil || result.Status == nil || *result.Status != "terminal" || result.PendingInteraction != nil {
			t.Fatalf("result=%#v err=%v", result, err)
		}
		state := readRunState(t, *result.Run)
		reader, _, _ := store.OpenReader(*result.Run)
		if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
			t.Fatal("coherent Review lacks its factual completion")
		}
		record, err := readJSON[ReviewCompletionRecordV1](reader, *state.ReviewControl.CompletedReviewRef)
		if err != nil {
			t.Fatal(err)
		}
		candidate, err := readJSON[reviewCandidateWire](reader, record.FinalCandidateRef)
		if err != nil {
			t.Fatal(err)
		}
		if len(state.AssignmentExecution.Assignments) != 6 || len(state.AssignmentExecution.Waves) != 1 || state.AssignmentExecution.Waves[0].Status != "authorized" || state.ReviewControl.RosterFrozen {
			t.Fatalf("assignment/review state=%#v / %#v", state.AssignmentExecution, state.ReviewControl)
		}
		if candidate.Composition.SelectedCount != 6 || candidate.Composition.UnresolvedCount != 0 || !candidate.Composition.ApprovalReady || len(candidate.RoleBranches) != 6 {
			t.Fatalf("candidate=%#v", candidate)
		}
		for _, ref := range state.Steps[0].Outputs {
			if ref.ArtifactType == "chorus-review.review-record.v2" {
				t.Fatal("factual completion manufactured an approved Review record")
			}
		}
	})
	t.Run("wiring failure advances automatically while content failures defer to triage", func(t *testing.T) {
		root := t.TempDir()
		selection := contrastoSelection(t, root, helper, map[string]string{"product_manager": "fallback", "documentation_writer": "malformed-fallback"}, "", true)
		selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
		result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
		if err != nil {
			t.Fatal(err)
		}
		state := readRunState(t, *result.Run)
		reader, _, _ := store.OpenReader(*result.Run)
		attempts := map[string]int{}
		assignments := map[string][]AssignmentV1{}
		for _, ref := range state.Steps[0].Inputs {
			if ref.ArtifactType != AssignmentArtifactV1 {
				continue
			}
			data, _ := reader.ReadBlob(ref.Content)
			var value AssignmentV1
			if err := json.Unmarshal(data, &value); err != nil {
				t.Fatal(err)
			}
			assignments[value.MemberID] = append(assignments[value.MemberID], value)
		}
		for _, ref := range state.Steps[0].Attempts {
			if ref.ArtifactType != ReviewAttemptArtifactV3 {
				continue
			}
			data, _ := reader.ReadBlob(ref.Content)
			var value reviewAttemptWire
			_ = json.Unmarshal(data, &value)
			attempts[value.Role]++
		}
		// The pre-inference trigger (spec 031 FR-001): /bin/false never
		// reaches the channel (wiring_failure) and advances automatically;
		// a schema-invalid submission is content-bearing and defers to triage.
		if attempts["product_manager"] != 2 || attempts["documentation_writer"] != 1 {
			t.Fatalf("attempts=%v", attempts)
		}
		chain := assignments["product_manager"]
		if len(chain) != 2 {
			t.Fatalf("product_manager assignments=%d", len(chain))
		}
		var first, second AssignmentV1
		for _, value := range chain {
			if value.AttemptNumber == 1 {
				first = value
			} else {
				second = value
			}
		}
		if first.FallbackToleranceLimit != 1 || first.FallbackUnitsConsumed != 0 || first.FallbackUnitsRemaining != 1 || second.FallbackUnitsConsumed != 1 || second.FallbackUnitsRemaining != 0 || second.PredecessorAssignmentRef == nil || *first.FallbackChainRef != *second.FallbackChainRef {
			t.Fatalf("chain accounting first=%#v second=%#v", first, second)
		}
		if len(assignments["documentation_writer"]) != 1 || assignments["documentation_writer"][0].FallbackUnitsConsumed != 0 {
			t.Fatalf("content failure consumed the chain: %#v", assignments["documentation_writer"])
		}
		admitted, err := ReadReducedRunLogV2(reader, *result.Run)
		if err != nil || state.PendingInteraction == nil || admitted.State.Interactions[state.PendingInteraction.InteractionRef].Recovery == nil || len(admitted.State.Interactions[state.PendingInteraction.InteractionRef].Recovery.Failures) != 1 {
			t.Fatalf("uncovered Review role lacks its shared recovery: %v %+v", err, state.PendingInteraction)
		}
		if state.ReviewControl.CurrentCandidateRef != nil {
			t.Fatal("Review candidate opened before required failed role was covered")
		}
	})
	t.Run("separate Review runs retain fresh attempt evidence", func(t *testing.T) {
		root := t.TempDir()
		selection, _ := fixtureSelection(t, root, helper, "review")
		storageRoot := filepath.Join(root, "storage")
		first, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, storageRoot, selection).Input)
		if err != nil {
			t.Fatal(err)
		}
		second, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, storageRoot, selection).Input)
		if err != nil {
			t.Fatal(err)
		}
		firstAttempt := readSingleReviewAttempt(t, *first.Run)
		secondAttempt := readSingleReviewAttempt(t, *second.Run)
		firstReader, _, err := store.OpenReader(*first.Run)
		if err != nil {
			t.Fatal(err)
		}
		secondReader, _, err := store.OpenReader(*second.Run)
		if err != nil {
			t.Fatal(err)
		}
		firstRequest, err := firstReader.ReadBlob(firstAttempt.RequestRef)
		if err != nil {
			t.Fatal(err)
		}
		secondRequest, err := secondReader.ReadBlob(secondAttempt.RequestRef)
		if err != nil || len(firstRequest) == 0 || len(secondRequest) == 0 {
			t.Fatalf("captured requests missing: %v", err)
		}
		for _, item := range []struct {
			reader  *store.Store
			attempt reviewAttemptWire
		}{{firstReader, firstAttempt}, {secondReader, secondAttempt}} {
			attempt := item.attempt
			if attempt.ExecutionSource != "fresh" || attempt.SemanticCacheKeyRef != nil || attempt.CacheRecordRef != nil || attempt.CachePublication != "" || attempt.ProcessObservationRef == nil || attempt.WrapperObservationRef == nil || attempt.ProviderContentRef == nil || attempt.AdmissionFactRef == nil {
				t.Fatalf("not an independent dispatch: %#v", attempt)
			}
			if _, err := item.reader.ReadBlob(*attempt.ProcessObservationRef); err != nil {
				t.Fatal(err)
			}
			if _, err := item.reader.ReadBlob(*attempt.WrapperObservationRef); err != nil {
				t.Fatal(err)
			}
			fact, err := readJSON[ModelCallAdmissionV1](item.reader, *attempt.AdmissionFactRef)
			if err != nil || fact.Outcome != "accepted" || fact.Authorship != "provider" {
				t.Fatalf("independent admission=%#v err=%v", fact, err)
			}
		}
	})
}

func readSingleReviewAttempt(t *testing.T, runPath string) reviewAttemptWire {
	t.Helper()
	state := readRunState(t, runPath)
	reader, _, err := store.OpenReader(runPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range state.Steps[0].Attempts {
		if ref.ArtifactType == ReviewAttemptArtifactV3 {
			data, err := reader.ReadBlob(ref.Content)
			if err != nil {
				t.Fatal(err)
			}
			var value reviewAttemptWire
			if err = json.Unmarshal(data, &value); err != nil {
				t.Fatal(err)
			}
			return value
		}
	}
	t.Fatal("Review attempt missing")
	return reviewAttemptWire{}
}

func readCandidate(t *testing.T, reader *store.Store, state State) reviewCandidateWire {
	t.Helper()
	if state.ReviewControl.CurrentCandidateRef == nil {
		t.Fatal("Review Candidate missing")
	}
	data, err := reader.ReadBlob(*state.ReviewControl.CurrentCandidateRef)
	if err != nil {
		t.Fatal(err)
	}
	var value reviewCandidateWire
	if err = json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}
