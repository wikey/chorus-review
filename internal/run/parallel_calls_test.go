package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/managedfixture"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	productschemas "github.com/wikey/chorus-review/schemas"
	"go.yaml.in/yaml/v3"
)

func assertCapturedParallelAuthority(t *testing.T, runPath string) {
	t.Helper()
	state := readRunState(t, runPath)
	reader := mustReader(t, runPath)
	var validate func(StepState, ParallelCallPlanV1) error
	if state.Configuration.Resolution.ArtifactType == ConfigurationResolutionArtifactV8 {
		data, err := reader.ReadBlob(state.Configuration.Resolution.Content)
		if err != nil {
			t.Fatal(err)
		}
		resolution, err := DecodeConfigurationResolutionV8(data)
		if err != nil {
			t.Fatal(err)
		}
		validate = func(step StepState, plan ParallelCallPlanV1) error {
			limit := resolution.EffectiveProfile.ReviewMaxParallelCalls
			switch plan.StageRef {
			case "review":
			case "framing":
				if resolution.EffectiveProfile.FramingMaxParallelCalls == nil {
					return fmt.Errorf("captured Framing stage is disabled")
				}
				limit = *resolution.EffectiveProfile.FramingMaxParallelCalls
			case "options":
				if resolution.EffectiveProfile.OptionsMaxParallelCalls == nil {
					return fmt.Errorf("captured Options stage is disabled")
				}
				limit = *resolution.EffectiveProfile.OptionsMaxParallelCalls
			default:
				return fmt.Errorf("unknown captured stage %s", plan.StageRef)
			}
			return validateParallelPlanAuthorityWithLimit(reader, state, step, limit, plan)
		}
	} else {
		resolution, err := readJSON[ConfigurationResolutionV6](reader, state.Configuration.Resolution.Content)
		if err != nil {
			t.Fatal(err)
		}
		profile, err := readParallelProfile(reader, state, resolution)
		if err != nil {
			t.Fatal(err)
		}
		validate = func(step StepState, plan ParallelCallPlanV1) error {
			return validateParallelPlanAuthority(reader, state, step, profile, plan)
		}
	}
	for _, step := range state.Steps {
		for _, input := range step.Inputs {
			if input.ArtifactType != ParallelCallPlanArtifactV1 {
				continue
			}
			data, err := reader.ReadBlob(input.Content)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := DecodeParallelCallPlan(data)
			if err != nil {
				t.Fatal(err)
			}
			if err := validate(step, plan); err != nil {
				t.Fatalf("integrated %s/%s authority: %v", plan.StageRef, plan.Mode, err)
			}
		}
	}
}

func TestParallelPlanSchemaRegistered(t *testing.T) {
	const identity = "chorus-review.parallel-call-plan.v1"
	found := false
	for _, registration := range SuccessorArtifacts {
		if registration.ArtifactType == "chorus-review.stage-call-plan.v1" {
			t.Fatal("retired plan remains active")
		}
		if registration.ArtifactType == identity {
			found = true
		}
	}
	if !found {
		t.Error("strict parallel plan is absent from active inventory")
	}
	if _, err := productschemas.Read("parallel-call-plan-v1.schema.json"); err != nil {
		t.Error(err)
	}
}

func TestParallelCallsCapturedRestorationIgnoresIndependentDrift(t *testing.T) {
	for _, drift := range []string{"profile", "catalog"} {
		t.Run(drift, func(t *testing.T) {
			root, path, state := questionMCPUntil051(t, "contrasto", func(root string) { configureCurrentCapturedCapacities(t, root, 3, 4, 9) }, "review")
			config := runFixtureConfigRoot(filepath.Join(root, "config-home"))
			profilesPath, catalogPath := filepath.Join(config, "profiles.yaml"), filepath.Join(config, "target-catalog.yaml")
			reader := mustReader(t, path)
			before := managedBytes(t, filepath.Join(root, "storage"))
			changed, untouched := profilesPath, catalogPath
			if drift == "catalog" {
				changed, untouched = catalogPath, profilesPath
			}
			preserved, err := os.ReadFile(untouched)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(changed, []byte("deliberately invalid replacement configuration\n"), 0600); err != nil {
				t.Fatal(err)
			}
			restored, _, err := restorePreparedV8(reader, state, *reviewStep(&state))
			if err != nil {
				t.Fatal(err)
			}
			if restored.Profile.Framing == nil || restored.Profile.OptionsChorus == nil {
				t.Fatal("actual captured all-stage policy absent")
			}
			if got := []int{restored.Profile.ReviewChorus.MaxParallelCalls, restored.Profile.Framing.MaxParallelCalls, restored.Profile.OptionsChorus.MaxParallelCalls}; !reflect.DeepEqual(got, []int{3, 4, 9}) {
				t.Fatalf("restored capacities = %v", got)
			}
			if data, err := os.ReadFile(untouched); err != nil || string(data) != string(preserved) {
				t.Fatal("drift was not independent")
			}
			if !reflect.DeepEqual(before, managedBytes(t, filepath.Join(root, "storage"))) {
				t.Fatal("restoration mutated captured evidence")
			}
		})
	}
}

// Explicit current public policy input; this is not a captured-run conversion.
func configureCurrentCapturedCapacities(t *testing.T, root string, review, framing, options int) {
	t.Helper()
	path := filepath.Join(runFixtureConfigRoot(filepath.Join(root, "config-home")), "profiles.yaml")
	wire, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var catalog map[string]any
	if err := yaml.Unmarshal(wire, &catalog); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range catalog["profiles"].([]any) {
		profile := item.(map[string]any)
		if profile["profile_id"] != "contrasto" {
			continue
		}
		profile["review_chorus"].(map[string]any)["max_parallel_calls"] = review
		profile["framing"].(map[string]any)["max_parallel_calls"] = framing
		profile["options_chorus"].(map[string]any)["max_parallel_calls"] = options
		found = true
	}
	if !found {
		t.Fatal("current contrasto profile absent")
	}
	wire, err = yaml.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, wire, 0600); err != nil {
		t.Fatal(err)
	}
}

// Historical profile-version coordinates map explicitly to current catalog
// identity; public negatives are at required fresh construction, not admitted
// approval/no-op completion. See the original62 boundary disposition087/090.
func TestParallelCallsPreContractCaptureRefusesCueAndContinuation(t *testing.T) {
	for _, command := range []string{"cue", "continue"} {
		t.Run(command, func(t *testing.T) {
			if command == "continue" {
				requireLegacyAutomaticFallback(t)
			}
			if !t.Run("uncorrupted", func(t *testing.T) {
				root, path, before := capturedPolicyPublicFixture(t, command)
				if _, _, err := restorePreparedV8(mustReader(t, path), before, *reviewStep(&before)); err != nil {
					t.Fatal("matched native construction control", err)
				}
				if _, err := exerciseCapturedPolicyPublicCommand(t, root, path, before, command); err != nil {
					t.Fatal("matched public construction path unavailable", err)
				}
				after := readRunState(t, path)
				if command == "cue" {
					// The matched public adjustment completes the Review with
					// its adjusted candidate and hands off downstream.
					if after.PendingInteraction == nil || stepByRef(&after, "framing_input") == nil || after.ReviewControl.CompletedReviewRef == nil || after.ReviewControl.ApprovedReviewRecordRef != nil {
						t.Fatal("matched public adjustment did not hand off its completed Review")
					}
					record, err := readJSON[ReviewCompletionRecordV1](mustReader(t, path), *after.ReviewControl.CompletedReviewRef)
					if err != nil {
						t.Fatal(err)
					}
					candidate, err := readJSON[reviewCandidateWire](mustReader(t, path), record.FinalCandidateRef)
					if err != nil || candidate.PredecessorCandidateRef == nil || candidate.Cause != "adjusted_wave" {
						t.Fatalf("matched fresh adjustment did not execute: %#v %v", candidate, err)
					}
				}
				if command == "continue" && len(after.AssignmentExecution.Assignments) != len(before.AssignmentExecution.Assignments)+1 {
					t.Fatal("matched continuation did not construct one actual fallback")
				}
			}) {
				t.Fatal("native positive control failed before negative capture reuse")
			}
			root, path, state := capturedPolicyPublicFixture(t, command)
			baseline := waveManagedSnapshot(t, path)
			callsPath := filepath.Join(root, "calls")
			type callCounterState struct {
				exists bool
				mode   os.FileMode
				body   []byte
			}
			snapshotCalls := func(t *testing.T) callCounterState {
				t.Helper()
				info, err := os.Lstat(callsPath)
				if os.IsNotExist(err) {
					return callCounterState{}
				}
				if err != nil || !info.Mode().IsRegular() {
					t.Fatal("native capture launch counter", err)
				}
				body, err := os.ReadFile(callsPath)
				if err != nil {
					t.Fatal("read native capture launch counter", err)
				}
				return callCounterState{exists: true, mode: info.Mode(), body: body}
			}
			baselineCalls := snapshotCalls(t)
			for _, defect := range []string{"version-1", "version-2", "review_chorus-missing", "framing_chorus-missing", "options_chorus-missing", "review_chorus-null", "framing_chorus-negative", "options_chorus-float"} {
				if !t.Run(defect, func(t *testing.T) {
					reader := mustReader(t, path)
					installCapturedPolicyManagedFault(t, reader, state, defect)
					before := waveManagedSnapshot(t, path)
					callsBefore := snapshotCalls(t)
					if _, _, err := restorePreparedV8(reader, state, *reviewStep(&state)); !capturedPolicyNamedFault(err, defect) {
						t.Fatal("direct required reader did not reject exact selected fault", err)
					}
					if !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
						t.Fatal("direct restoration mutated captured evidence")
					}
					if _, _, err := Listen(path, "json"); err != nil {
						t.Fatal("readonly current inspection lost", err)
					}
					if !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
						t.Fatal("readonly inspection mutated captured evidence")
					}
					if _, err := exerciseCapturedPolicyPublicCommand(t, root, path, state, command); !capturedPolicyNamedFault(err, defect) {
						t.Fatal("public command masked/re-admitted required policy fault", err)
					}
					if !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) || !reflect.DeepEqual(callsBefore, snapshotCalls(t)) {
						t.Fatal("required captured policy refusal changed state/evidence or launched work")
					}
				}) {
					t.Fatal("native fault or restoration failed; capture reuse stopped", defect)
				}
				if !reflect.DeepEqual(baseline, waveManagedSnapshot(t, path)) || !reflect.DeepEqual(baselineCalls, snapshotCalls(t)) {
					t.Fatal("owned fault cleanup did not restore the exact native capture; reuse stopped", defect)
				}
			}
		})
	}
}

func TestPredecessorStateAndConfigurationRefuseContinuationHermetically(t *testing.T) {
	for _, tc := range []struct {
		name string
		old  string
		new  string
	}{
		{name: "state-v4", old: StateSchemaV5, new: "chorus-review.state.v4"},
		{name: "configuration-v5", old: ConfigurationResolutionArtifactV8, new: "chorus-review.configuration-resolution.v5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			selection := contrastoSelection(t, root, buildFixture(t), nil, "")
			selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
			initial, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
			if err != nil {
				t.Fatal(err)
			}
			statePath := filepath.Join(*initial.Run, "state.yaml")
			stateBytes, err := testProjectedStateBytes(*initial.Run)
			if err != nil {
				t.Fatal(err)
			}
			predecessor := bytes.Replace(stateBytes, []byte(tc.old), []byte(tc.new), 1)
			if bytes.Equal(predecessor, stateBytes) {
				t.Fatalf("fixture does not contain %q", tc.old)
			}
			if err = os.WriteFile(statePath, predecessor, 0o600); err != nil {
				t.Fatal(err)
			}
			beforeDigest := sha256.Sum256(predecessor)
			beforeTree := managedBytes(t, filepath.Join(root, "storage"))
			writer, _, recovered, _, _, err := openLockedRun(*initial.Run)
			if err != nil {
				t.Fatalf("v2 authority rejected due to stale legacy state: %v", err)
			}
			if err = writer.Close(); err != nil {
				t.Fatal(err)
			}
			if recovered.StateSchema != StateSchemaV5 || recovered.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 {
				t.Fatalf("legacy state overrode captured v2 facts: %+v", recovered)
			}
			after, readErr := os.ReadFile(statePath)
			if readErr != nil || sha256.Sum256(after) != beforeDigest || !reflect.DeepEqual(beforeTree, managedBytes(t, filepath.Join(root, "storage"))) {
				t.Fatalf("v2 opener altered legacy evidence: read=%v", readErr)
			}
		})
	}
}

func TestParallelPlanExactPartitionsAndBatchLocalPrefixes(t *testing.T) {
	cases := []struct {
		calls, limit int
		sizes        []int
	}{
		{6, 0, []int{6}}, {6, 1, []int{1, 1, 1, 1, 1, 1}}, {6, 3, []int{3, 3}}, {6, 4, []int{4, 2}},
		{9, 9, []int{9}}, {21, 9, []int{9, 9, 3}}, {32, 0, []int{32}}, {33, 32, []int{32, 1}},
		{3, 9, []int{3}}, {3, int(^uint(0) >> 1), []int{3}},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%d-at-%d", tc.calls, tc.limit), func(t *testing.T) {
			input, calls := parallelInputs(tc.calls, tc.limit)
			plan, err := buildParallelCallPlan(input, calls)
			if err != nil || plan == nil {
				t.Fatalf("plan=%#v err=%v", plan, err)
			}
			sizes, position := []int{}, 0
			for b, batch := range plan.Batches {
				sizes = append(sizes, len(batch.Calls))
				if batch.BatchIndex != b+1 {
					t.Fatal("noncontiguous batch index")
				}
				leaders := map[string]string{}
				for c, call := range batch.Calls {
					expected := calls[position]
					offset := expected.FollowerOffsetMS
					leader, found := leaders[expected.PrefixKey]
					if !found {
						leader, offset = expected.TaskRef, 0
						leaders[expected.PrefixKey] = leader
					}
					if call.CallPosition != position+1 || call.BatchPosition != c+1 || call.TaskRef != expected.TaskRef || call.AssignmentRef != expected.AssignmentRef || call.LeaderTaskRef != leader || call.FollowerOffsetMS != offset {
						t.Fatalf("unexpected call at %d: %#v", position, call)
					}
					position++
				}
			}
			if !reflect.DeepEqual(sizes, tc.sizes) || position != tc.calls {
				t.Fatalf("sizes=%v position=%d", sizes, position)
			}
			encoded, err := json.Marshal(plan)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := DecodeParallelCallPlan(encoded); err != nil {
				t.Fatalf("exact integer plan wire rejected: %v", err)
			}
			repeated, err := buildParallelCallPlan(input, calls)
			if err != nil || !reflect.DeepEqual(plan, repeated) {
				t.Fatal("plan construction is not deterministic")
			}
		})
	}
}

func TestCapturedSchedulerHoldsManagedResponderCallsConcurrently(t *testing.T) {
	requestBytes, err := os.ReadFile(productTestPath(t, "packaging/assets/managed-fixture-behavior-v1/review-nonempty.request.json"))
	if err != nil {
		t.Fatal(err)
	}
	value, err := request.DecodeExecutorRequestV7(requestBytes)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := os.ReadFile(productTestPath(t, "packaging/assets/managed-fixture-behavior-v1/review-nonempty.expected-output.json"))
	if err != nil {
		t.Fatal(err)
	}
	maximum := int(^uint(0) >> 1)
	for _, tc := range []struct {
		name         string
		calls, limit int
		sizes        []int
	}{
		{"21-at-9", 21, 9, []int{9, 9, 3}},
		{"32-uncapped", 32, 0, []int{32}},
		{"33-at-32", 33, 32, []int{32, 1}},
		{"6-serial", 6, 1, []int{1, 1, 1, 1, 1, 1}},
		{"3-at-9", 3, 9, []int{3}},
		{"3-at-maximum-int", 3, maximum, []int{3}},
		{"zero-calls", 0, 9, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input, planned := parallelInputs(tc.calls, tc.limit)
			plan, err := buildParallelCallPlan(input, planned)
			if tc.calls == 0 {
				if err != nil || plan != nil {
					t.Fatalf("empty plan=%#v err=%v", plan, err)
				}
				return
			}
			if err != nil || plan == nil {
				t.Fatalf("captured plan=%#v err=%v", plan, err)
			}
			batchByTask := make(map[string]int, tc.calls)
			for _, batch := range plan.Batches {
				for _, call := range batch.Calls {
					batchByTask[call.TaskRef] = batch.BatchIndex
				}
			}
			releases := make([]chan struct{}, len(tc.sizes))
			released := make([]bool, len(tc.sizes))
			for index := range releases {
				releases[index] = make(chan struct{})
			}
			defer func() {
				for index := range releases {
					if !released[index] {
						close(releases[index])
					}
				}
			}()

			ready := make(chan ParallelPlannedCallV1, tc.calls)
			batchStarts := make(chan int, len(tc.sizes))
			var active, peak, responses atomic.Int32
			var overlap atomic.Bool
			type execution struct {
				results []indexedParallelResult[[]byte]
				err     error
			}
			done := make(chan execution, 1)
			go func() {
				results, executeErr := executeParallelBatches(context.Background(), *plan, plan.Batches, func(batch ParallelCallBatchV1) error {
					if active.Load() != 0 {
						overlap.Store(true)
					}
					batchStarts <- batch.BatchIndex
					return nil
				}, func(_ context.Context, call ParallelPlannedCallV1) indexedParallelResult[[]byte] {
					current := active.Add(1)
					for observed := peak.Load(); current > observed && !peak.CompareAndSwap(observed, current); observed = peak.Load() {
					}
					ready <- call
					<-releases[batchByTask[call.TaskRef]-1]
					actual, respondErr := managedfixture.Respond(value, value.FixtureExecutionBinding)
					active.Add(-1)
					responses.Add(1)
					if respondErr == nil && !bytes.Equal(actual, expected) {
						respondErr = fmt.Errorf("managed fixture output differs: %s", actual)
					}
					return indexedParallelResult[[]byte]{Call: call, Launched: true, Value: actual, Err: respondErr, Cleanup: finiteTestCallbackCleanup(call)}
				}, func(indexedParallelResult[[]byte]) error { return nil })
				done <- execution{results, executeErr}
			}()

			seenPositions := make([]bool, tc.calls)
			for batchIndex, size := range tc.sizes {
				select {
				case started := <-batchStarts:
					if started != batchIndex+1 {
						t.Fatalf("started batch %d, want %d", started, batchIndex+1)
					}
				case <-time.After(5 * time.Second):
					t.Fatalf("batch %d did not start", batchIndex+1)
				}
				for entered := 0; entered < size; entered++ {
					select {
					case call := <-ready:
						if batchByTask[call.TaskRef] != batchIndex+1 || call.CallPosition < 1 || call.CallPosition > tc.calls || seenPositions[call.CallPosition-1] {
							t.Fatalf("unexpected planned call %#v", call)
						}
						seenPositions[call.CallPosition-1] = true
					case <-time.After(5 * time.Second):
						t.Fatalf("only %d/%d calls entered batch %d", entered, size, batchIndex+1)
					}
				}
				select {
				case call := <-ready:
					t.Fatalf("later batch refilled before release: %#v", call)
				default:
				}
				if active.Load() != int32(size) {
					t.Fatalf("batch %d active=%d want=%d", batchIndex+1, active.Load(), size)
				}
				close(releases[batchIndex])
				released[batchIndex] = true
			}
			executed := <-done
			for position, seen := range seenPositions {
				if !seen {
					t.Fatalf("plan position %d did not execute", position+1)
				}
			}
			wantPeak := tc.limit
			if wantPeak == 0 || wantPeak > tc.calls {
				wantPeak = tc.calls
			}
			if executed.err != nil || len(executed.results) != tc.calls || int(peak.Load()) != wantPeak || active.Load() != 0 || int(responses.Load()) != tc.calls || overlap.Load() {
				t.Fatalf("results=%d peak=%d active=%d responses=%d overlap=%t err=%v", len(executed.results), peak.Load(), active.Load(), responses.Load(), overlap.Load(), executed.err)
			}
		})
	}
}

func TestManagedResponderDependencyAndCancellationBoundaries(t *testing.T) {
	requestBytes, err := os.ReadFile(productTestPath(t, "packaging/assets/managed-fixture-behavior-v1/review-nonempty.request.json"))
	if err != nil {
		t.Fatal(err)
	}
	value, err := request.DecodeExecutorRequestV7(requestBytes)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := os.ReadFile(productTestPath(t, "packaging/assets/managed-fixture-behavior-v1/review-nonempty.expected-output.json"))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("dependent family waits for quiescence", func(t *testing.T) {
		firstInput, firstCalls := parallelInputs(2, 2)
		first, err := buildParallelCallPlan(firstInput, firstCalls)
		if err != nil {
			t.Fatal(err)
		}
		secondInput, secondCalls := parallelInputs(2, 2)
		secondInput.StageRef = "options"
		secondInput.CallFamilyRef = "options-generation-000001"
		second, err := buildParallelCallPlan(secondInput, secondCalls)
		if err != nil {
			t.Fatal(err)
		}

		firstRelease, secondRelease := make(chan struct{}), make(chan struct{})
		entered := make(chan string, 4)
		var active, responses atomic.Int32
		var overlap atomic.Bool
		execute := func(label string, plan *ParallelCallPlanV1, release <-chan struct{}) error {
			_, executeErr := executeParallelBatches(context.Background(), *plan, plan.Batches, func(ParallelCallBatchV1) error {
				if active.Load() != 0 {
					overlap.Store(true)
				}
				return nil
			}, func(_ context.Context, call ParallelPlannedCallV1) indexedParallelResult[[]byte] {
				active.Add(1)
				entered <- label
				<-release
				actual, respondErr := managedfixture.Respond(value, value.FixtureExecutionBinding)
				active.Add(-1)
				responses.Add(1)
				if respondErr == nil && !bytes.Equal(actual, expected) {
					respondErr = fmt.Errorf("managed fixture output differs")
				}
				return indexedParallelResult[[]byte]{Call: call, Launched: true, Value: actual, Err: respondErr, Cleanup: finiteTestCallbackCleanup(call)}
			}, func(indexedParallelResult[[]byte]) error { return nil })
			return executeErr
		}
		done := make(chan error, 1)
		go func() {
			if executeErr := execute("first", first, firstRelease); executeErr != nil {
				done <- executeErr
				return
			}
			done <- execute("second", second, secondRelease)
		}()
		for range 2 {
			if label := <-entered; label != "first" {
				t.Fatalf("dependent family entered early: %s", label)
			}
		}
		select {
		case label := <-entered:
			t.Fatalf("dependent family entered before prior quiescence: %s", label)
		case <-time.After(20 * time.Millisecond):
		}
		close(firstRelease)
		for range 2 {
			select {
			case label := <-entered:
				if label != "second" {
					t.Fatalf("unexpected family label: %s", label)
				}
			case <-time.After(time.Second):
				t.Fatal("dependent family did not enter after prior quiescence")
			}
		}
		close(secondRelease)
		if err := <-done; err != nil || overlap.Load() || active.Load() != 0 || responses.Load() != 4 {
			t.Fatalf("dependency boundary err=%v overlap=%t active=%d responses=%d", err, overlap.Load(), active.Load(), responses.Load())
		}
	})

	t.Run("cancellation drains active responders and stops later batch", func(t *testing.T) {
		input, calls := parallelInputs(3, 2)
		plan, err := buildParallelCallPlan(input, calls)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		release := make(chan struct{})
		entered := make(chan struct{}, 2)
		var active, responses atomic.Int32
		type outcome struct {
			results []indexedParallelResult[[]byte]
			err     error
		}
		done := make(chan outcome, 1)
		go func() {
			results, executeErr := executeParallelBatches(ctx, *plan, plan.Batches, nil, func(_ context.Context, call ParallelPlannedCallV1) indexedParallelResult[[]byte] {
				active.Add(1)
				entered <- struct{}{}
				<-release
				actual, respondErr := managedfixture.Respond(value, value.FixtureExecutionBinding)
				active.Add(-1)
				responses.Add(1)
				return indexedParallelResult[[]byte]{Call: call, Launched: true, Value: actual, Err: respondErr, Cleanup: finiteTestCallbackCleanup(call)}
			}, func(indexedParallelResult[[]byte]) error { return nil })
			done <- outcome{results, executeErr}
		}()
		for range 2 {
			select {
			case <-entered:
			case <-time.After(time.Second):
				t.Fatal("managed responder did not enter")
			}
		}
		cancel()
		close(release)
		select {
		case result := <-done:
			if result.err != nil || len(result.results) != 2 || active.Load() != 0 || responses.Load() != 2 {
				t.Fatalf("cancellation result=%#v active=%d responses=%d", result, active.Load(), responses.Load())
			}
		case <-time.After(time.Second):
			t.Fatal("canceled managed responders did not drain")
		}
	})
}

func TestParallelPlanEmptyFamilyAndInvalidInput(t *testing.T) {
	input, calls := parallelInputs(0, 0)
	input.AssignmentWaveRef = store.ContentRef{}
	if plan, err := buildParallelCallPlan(input, calls); err != nil || plan != nil {
		t.Fatalf("empty family produced plan/identity: %#v %v", plan, err)
	}
	for _, defect := range []string{"negative-limit", "unknown-stage", "unknown-mode", "missing-interaction", "unexpected-interaction", "invalid-wave", "blank-family"} {
		t.Run(defect, func(t *testing.T) {
			value := input
			switch defect {
			case "negative-limit":
				value.ConfiguredMaxParallelCalls = -1
			case "unknown-stage":
				value.StageRef = "future-unregistered"
			case "unknown-mode":
				value.Mode = "adaptive"
			case "missing-interaction":
				value.Mode = "recovery"
			case "unexpected-interaction":
				value.InteractionRef = stringPtr("interaction-1")
			case "invalid-wave":
				value.AssignmentWaveRef = store.ContentRef{BlobRef: "invalid"}
			case "blank-family":
				value.CallFamilyRef = ""
			}
			if _, err := buildParallelCallPlan(value, nil); err == nil {
				t.Fatal("no-work concealed invalid input")
			}
		})
	}
	for _, defect := range []string{"duplicate-task", "duplicate-assignment", "negative-offset", "invalid-assignment", "blank-prefix", "blank-task"} {
		t.Run(defect, func(t *testing.T) {
			input, calls := parallelInputs(2, 1)
			switch defect {
			case "duplicate-task":
				calls[1].TaskRef = calls[0].TaskRef
			case "duplicate-assignment":
				calls[1].AssignmentRef = calls[0].AssignmentRef
			case "negative-offset":
				calls[0].FollowerOffsetMS = -1
			case "invalid-assignment":
				calls[0].AssignmentRef = store.ContentRef{}
			case "blank-prefix":
				calls[0].PrefixKey = ""
			case "blank-task":
				calls[0].TaskRef = ""
			}
			if _, err := buildParallelCallPlan(input, calls); err == nil {
				t.Fatal("invalid family accepted")
			}
		})
	}
}

func TestParallelPlanStrictWireAndStructuralRejection(t *testing.T) {
	input, calls := parallelInputs(6, 4)
	valid, err := buildParallelCallPlan(input, calls)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(valid)
	if err != nil {
		t.Fatal(err)
	}
	if decoded, err := DecodeParallelCallPlan(encoded); err != nil || !reflect.DeepEqual(decoded, *valid) {
		t.Fatalf("valid roundtrip: %#v %v", decoded, err)
	}
	root := map[string]any{}
	if err := json.Unmarshal(encoded, &root); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"root", "batch", "call", "ref"} {
		target := parallelWireObject(root, scope)
		for field := range target {
			t.Run(scope+"/missing-"+field, func(t *testing.T) {
				object := map[string]any{}
				_ = json.Unmarshal(encoded, &object)
				delete(parallelWireObject(object, scope), field)
				data, _ := json.Marshal(object)
				if _, err := DecodeParallelCallPlan(data); err == nil {
					t.Fatal("missing required wire field accepted")
				}
			})
		}
		t.Run(scope+"/unknown", func(t *testing.T) {
			object := map[string]any{}
			_ = json.Unmarshal(encoded, &object)
			parallelWireObject(object, scope)["extra"] = true
			data, _ := json.Marshal(object)
			if _, err := DecodeParallelCallPlan(data); err == nil {
				t.Fatal("unknown wire field accepted")
			}
		})
	}
	for name, mutate := range map[string]func(*ParallelCallPlanV1){
		"duplicate-task":             func(p *ParallelCallPlanV1) { p.Batches[0].Calls[1].TaskRef = p.Batches[0].Calls[0].TaskRef },
		"duplicate-assignment":       func(p *ParallelCallPlanV1) { p.Batches[1].Calls[0].AssignmentRef = p.Batches[0].Calls[0].AssignmentRef },
		"duplicate-batch":            func(p *ParallelCallPlanV1) { p.Batches[1].BatchRef = p.Batches[0].BatchRef },
		"batch-index-gap":            func(p *ParallelCallPlanV1) { p.Batches[1].BatchIndex = 3 },
		"global-position-gap":        func(p *ParallelCallPlanV1) { p.Batches[1].Calls[0].CallPosition = 6 },
		"local-position-gap":         func(p *ParallelCallPlanV1) { p.Batches[0].Calls[0].BatchPosition = 2 },
		"short-nonfinal-batch":       func(p *ParallelCallPlanV1) { p.ConfiguredMaxParallelCalls = 5 },
		"oversized-batch":            func(p *ParallelCallPlanV1) { p.ConfiguredMaxParallelCalls = 3 },
		"multiple-unlimited-batches": func(p *ParallelCallPlanV1) { p.ConfiguredMaxParallelCalls = 0 },
		"cross-batch-leader":         func(p *ParallelCallPlanV1) { p.Batches[1].Calls[0].LeaderTaskRef = p.Batches[0].Calls[0].TaskRef },
		"forward-leader":             func(p *ParallelCallPlanV1) { p.Batches[0].Calls[0].LeaderTaskRef = p.Batches[0].Calls[1].TaskRef },
		"follower-as-leader":         func(p *ParallelCallPlanV1) { p.Batches[0].Calls[2].LeaderTaskRef = p.Batches[0].Calls[1].TaskRef },
		"leader-offset":              func(p *ParallelCallPlanV1) { p.Batches[0].Calls[0].FollowerOffsetMS = 1 },
		"negative-offset":            func(p *ParallelCallPlanV1) { p.Batches[0].Calls[1].FollowerOffsetMS = -1 },
		"missing-interaction":        func(p *ParallelCallPlanV1) { p.Mode = "recovery" },
		"unexpected-interaction":     func(p *ParallelCallPlanV1) { p.InteractionRef = stringPtr("unexpected") },
		"multi-successor-fallback":   func(p *ParallelCallPlanV1) { p.StageRef = "review"; p.Mode = "automatic_fallback" },
		"empty-batch":                func(p *ParallelCallPlanV1) { p.Batches[1].Calls = nil },
		"empty-plan":                 func(p *ParallelCallPlanV1) { p.Batches = nil },
	} {
		t.Run(name, func(t *testing.T) {
			var value ParallelCallPlanV1
			_ = json.Unmarshal(encoded, &value)
			mutate(&value)
			if err := ValidateParallelCallPlan(value); err == nil {
				t.Fatal("invalid plan structure accepted")
			}
			data, _ := json.Marshal(value)
			if _, err := DecodeParallelCallPlan(data); err == nil {
				t.Fatal("invalid plan wire accepted")
			}
		})
	}
	for name, data := range map[string][]byte{
		"duplicate-root":   []byte(strings.Replace(string(encoded), `"plan_ref":`, `"plan_ref":"duplicate","plan_ref":`, 1)),
		"duplicate-nested": []byte(strings.Replace(string(encoded), `"call_position":1`, `"call_position":1,"call_position":1`, 1)),
		"null-capacity":    []byte(strings.Replace(string(encoded), `"configured_max_parallel_calls":4`, `"configured_max_parallel_calls":null`, 1)),
		"string-capacity":  []byte(strings.Replace(string(encoded), `"configured_max_parallel_calls":4`, `"configured_max_parallel_calls":"4"`, 1)),
		"extra-document":   append(append([]byte{}, encoded...), []byte("\n{}")...),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeParallelCallPlan(data); err == nil {
				t.Fatal("invalid wire admitted")
			}
		})
	}
}

func parallelWireObject(root map[string]any, scope string) map[string]any {
	if scope == "root" {
		return root
	}
	if scope == "ref" {
		return root["assignment_wave_ref"].(map[string]any)
	}
	batch := root["batches"].([]any)[0].(map[string]any)
	if scope == "batch" {
		return batch
	}
	return batch["calls"].([]any)[0].(map[string]any)
}

func TestParallelPlanIndexedResultsAndOriginalBatchSelection(t *testing.T) {
	input, calls := parallelInputs(6, 4)
	plan, err := buildParallelCallPlan(input, calls)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(plan)
	flattened := append(append([]ParallelPlannedCallV1{}, plan.Batches[0].Calls...), plan.Batches[1].Calls...)
	for _, order := range [][]int{{0, 1, 2, 3, 4, 5}, {5, 4, 3, 2, 1, 0}, {2, 4, 0, 5, 1, 3}} {
		slots, err := newParallelResults[string](*plan)
		if err != nil {
			t.Fatal(err)
		}
		for _, index := range order {
			result := indexedParallelResult[string]{Call: flattened[index], Launched: true, Value: flattened[index].TaskRef}
			if err := slots.insert(result); err != nil {
				t.Fatal(err)
			}
			if slots.slots[index] == nil || slots.slots[index].Value != result.Value {
				t.Fatal("closed result not immediately available at captured position")
			}
		}
		for i, result := range slots.ordered() {
			if result.Value != calls[i].TaskRef {
				t.Fatal("completion order owns semantic order")
			}
		}
		if err := slots.insert(indexedParallelResult[string]{Call: flattened[0]}); err == nil {
			t.Fatal("duplicate result accepted")
		}
	}
	slots, _ := newParallelResults[string](*plan)
	foreign := flattened[0]
	foreign.TaskRef = "foreign"
	if err := slots.insert(indexedParallelResult[string]{Call: foreign}); err == nil {
		t.Fatal("foreign result accepted")
	}
	states := []AssignmentState{}
	for i, call := range flattened {
		decision := parallelFixtureRef(100 + i)
		states = append(states, AssignmentState{AssignmentRef: call.TaskRef, AssignmentArtifactRef: call.AssignmentRef, DecisionRef: &decision, Status: "authorized", AttemptRefs: []store.ContentRef{}})
	}
	// A closed predecessor and an interrupted peer do not get replayed. Holes
	// remain in the first batch; the later original batch remains separate.
	selectedValue := parallelFixtureRef(200)
	states[0].Status, states[0].SelectedValueRef, states[0].SelectedTargetRef = "selected", &selectedValue, "fixture"
	states[0].AttemptRefs = []store.ContentRef{parallelFixtureRef(201)}
	states[2].Status, states[2].AttemptRefs = "unresolved", []store.ContentRef{parallelFixtureRef(202)}
	selected, err := selectParallelBatches(*plan, states)
	if err != nil || len(selected) != 2 {
		t.Fatalf("selection=%#v err=%v", selected, err)
	}
	if got := []int{selected[0].Calls[0].CallPosition, selected[0].Calls[1].CallPosition, selected[1].Calls[0].CallPosition, selected[1].Calls[1].CallPosition}; !reflect.DeepEqual(got, []int{2, 4, 5, 6}) {
		t.Fatalf("repacked continuation: %v", got)
	}
	for i := range states {
		states[i].Status = "unresolved"
		states[i].AttemptRefs = []store.ContentRef{parallelFixtureRef(300 + i)}
	}
	originalStates, _ := json.Marshal(states)
	selected, err = selectParallelBatches(*plan, states)
	if err != nil || len(selected) != 0 {
		t.Fatalf("expected no remaining calls: %#v %v", selected, err)
	}
	after, _ := json.Marshal(plan)
	afterStates, _ := json.Marshal(states)
	if string(before) != string(after) || string(originalStates) != string(afterStates) {
		t.Fatal("no-work selection rewrote plan or recovery evidence")
	}
	if _, err := selectParallelBatches(*plan, states[:5]); err == nil {
		t.Fatal("no-work concealed missing assignment authority")
	}
}

func TestParallelPlanEmptyDispatchPreservesArtifactsAndPendingBoundary(t *testing.T) {
	root := t.TempDir()
	// A fully healthy Review-only run completes factually under the completion
	// graph, so the captured-plan/pending-boundary subject needs an unresolved
	// member parked at the shared recovery menu.
	p := contrastoSelection(t, root, buildFixture(t), map[string]string{"documentation_writer": "malformed-fallback"}, "")
	p.Profile.FramingChorus, p.Profile.OptionsChorus, p.Deliberation = nil, nil, nil
	initial, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), p).Input)
	if err != nil {
		t.Fatal(err)
	}
	writer, reader, state, _, _, err := openLockedRun(*initial.Run)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	// Exercise the shared primitive with an unresolved operator boundary still
	// present. An empty primitive must not manufacture work or dispose the boundary.
	state.NextStepRef = stringPtr("review")
	beforeState, _ := json.Marshal(state)
	before := managedBytes(t, filepath.Join(root, "storage"))
	var captured ParallelCallPlanV1
	for _, input := range reviewStep(&state).Inputs {
		if input.ArtifactType == ParallelCallPlanArtifactV1 {
			captured, err = readJSON[ParallelCallPlanV1](reader, input.Content)
			if err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if captured.PlanRef == "" || state.PendingInteraction == nil {
		t.Fatal("actual captured plan/pending boundary absent")
	}
	input := parallelPlanInput{StageRef: "review", CallFamilyRef: "empty-family", Mode: "profile_policy", ConfiguredMaxParallelCalls: captured.ConfiguredMaxParallelCalls, AssignmentWaveRef: captured.AssignmentWaveRef}
	absent, err := buildParallelCallPlan(input, nil)
	if err != nil || absent != nil {
		t.Fatal("empty common preparation manufactured a plan", err)
	}
	var effects atomic.Int32
	result, err := executeParallelBatches(context.Background(), captured, nil, func(ParallelCallBatchV1) error { effects.Add(1); return fmt.Errorf("empty batch entered") }, func(_ context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
		effects.Add(1)
		return indexedParallelResult[int]{Call: call}
	}, func(indexedParallelResult[int]) error { effects.Add(1); return nil })
	if err != nil || len(result) != 0 || effects.Load() != 0 {
		t.Fatalf("empty dispatch=%#v effects=%d %v", result, effects.Load(), err)
	}
	afterState, _ := json.Marshal(state)
	if string(beforeState) != string(afterState) || !reflect.DeepEqual(before, managedBytes(t, filepath.Join(root, "storage"))) {
		t.Fatal("empty family changed plan identity/ref, state, attempts or artifacts")
	}
	input.ConfiguredMaxParallelCalls = -1
	if _, err := buildParallelCallPlan(input, nil); err == nil {
		t.Fatal("empty dispatch concealed invalid capacity")
	}
}

func TestParallelPlanPublishedAuthorityAndMalformedContinuation(t *testing.T) {
	root, path, state := questionMCPUntil051(t, "contrasto", func(root string) { configureCurrentCapturedCapacities(t, root, 3, 3, 9) }, "framing_questions")
	reader := mustReader(t, path)
	if err := validateCapturedParallelism(reader, state); err != nil {
		t.Fatal(err)
	}
	var plan ParallelCallPlanV1
	var originalRef store.ContentRef
	stepIndex, inputIndex := -1, -1
	for si, step := range state.Steps {
		for ii, input := range step.Inputs {
			if input.ArtifactType == "chorus-review.stage-call-plan.v1" {
				t.Fatal("retired plan was published")
			}
			if input.ArtifactType != ParallelCallPlanArtifactV1 {
				continue
			}
			data, err := reader.ReadBlob(input.Content)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := DecodeParallelCallPlan(data)
			if err != nil {
				t.Fatal(err)
			}
			if len(decoded.Batches[0].Calls) > 1 {
				plan, originalRef, stepIndex, inputIndex = decoded, input.Content, si, ii
			}
		}
	}
	if stepIndex < 0 {
		t.Fatal("no multi-call plan published")
	}
	if plan.ConfiguredMaxParallelCalls != 3 {
		t.Fatal("published plan lost captured stage value")
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil || resolution.EffectiveProfile.FramingMaxParallelCalls == nil || plan.StageRef != "framing" {
		t.Fatal("actual captured Framing plan policy absent", err)
	}
	limit := *resolution.EffectiveProfile.FramingMaxParallelCalls
	if err := validateParallelPlanAuthorityWithLimit(reader, state, state.Steps[stepIndex], limit, plan); err != nil {
		t.Fatal(err)
	}
	for _, defect := range []string{"omitted-call", "reordered-call", "unbound-wave", "changed-capacity", "changed-offset"} {
		t.Run(defect, func(t *testing.T) {
			data, _ := json.Marshal(plan)
			var changed ParallelCallPlanV1
			_ = json.Unmarshal(data, &changed)
			switch defect {
			case "omitted-call":
				changed.Batches[0].Calls = changed.Batches[0].Calls[:len(changed.Batches[0].Calls)-1]
			case "reordered-call":
				a, b := &changed.Batches[0].Calls[1], &changed.Batches[0].Calls[2]
				a.AssignmentRef, b.AssignmentRef = b.AssignmentRef, a.AssignmentRef
				a.TaskRef, b.TaskRef = b.TaskRef, a.TaskRef
			case "unbound-wave":
				changed.AssignmentWaveRef = parallelFixtureRef(9999)
			case "changed-capacity":
				changed.ConfiguredMaxParallelCalls = 4
			case "changed-offset":
				changed.Batches[0].Calls[1].FollowerOffsetMS++
			}
			if err := validateParallelPlanAuthorityWithLimit(reader, state, state.Steps[stepIndex], limit, changed); err == nil {
				t.Fatal("changed plan retained execution authority")
			}
		})
	}
	// Current effect-based mapping: this complete plan is genuinely required
	// at its actual recorded pre-dispatch batch boundary. Already-published
	// result completion separately ignores historical plans/configuration.
	logged, err := ReadReducedRunLogV2(reader, path)
	if err != nil || logged.FirstUnreadable != nil {
		t.Fatal(err)
	}
	cut := -1
	for i, entry := range logged.Entries {
		if entry.Kind == "call_authorized" && entry.StepRef != nil && *entry.StepRef == state.Steps[stepIndex].StepRef {
			cut = i
			break
		}
	}
	if cut < 0 {
		t.Fatal("actual current pre-dispatch plan boundary absent")
	}
	logPath := filepath.Join(path, store.RunLogV2Name)
	logWire, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, bytes.Join(bytes.SplitAfter(logWire, []byte{'\n'})[:cut], nil), 0600); err != nil {
		t.Fatal(err)
	}
	malformed := map[string]any{}
	data, err := reader.ReadBlob(originalRef)
	if err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(data, &malformed)
	malformed["extra_authority"] = true
	invalidRef, err := putJSON(reader, malformed)
	if err != nil {
		t.Fatal(err)
	}
	state.Steps[stepIndex].Inputs[inputIndex].Content = invalidRef
	stateBytes, err := EncodeState(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "state.yaml"), stateBytes, 0600); err != nil {
		t.Fatal(err)
	}
	rewriteCapturedV2Ref(t, path, originalRef, invalidRef, false)
	before := managedBytes(t, filepath.Join(root, "storage"))
	if _, err := (Service{}).Continue(context.Background(), path); err == nil {
		t.Fatal("malformed captured plan allowed continuation")
	}
	if !reflect.DeepEqual(before, managedBytes(t, filepath.Join(root, "storage"))) {
		t.Fatal("malformed-plan refusal mutated evidence")
	}
}

func TestParallelKernelRejectsUnrepresentableOffsetBeforeBatchEntry(t *testing.T) {
	largest := int(^uint(0) >> 1)
	if int64(largest) <= int64(^uint64(0)>>1)/int64(time.Millisecond) {
		t.Skip("machine int cannot exceed timer representation")
	}
	input, calls := parallelInputs(3, 2)
	plan, err := buildParallelCallPlan(input, calls)
	if err != nil {
		t.Fatal(err)
	}
	plan.Batches[0].Calls[1].FollowerOffsetMS = largest
	var entered, executed, published atomic.Int32
	_, err = executeParallelBatches(context.Background(), *plan, plan.Batches, func(ParallelCallBatchV1) error { entered.Add(1); return nil }, func(_ context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
		executed.Add(1)
		return indexedParallelResult[int]{Call: call}
	}, func(indexedParallelResult[int]) error { published.Add(1); return nil })
	if err == nil || !strings.Contains(err.Error(), "duration representation") {
		t.Fatalf("malformed offset rejection=%v", err)
	}
	if entered.Load() != 0 || executed.Load() != 0 || published.Load() != 0 {
		t.Fatalf("invalid timing reached batch=%d execute=%d publish=%d callbacks", entered.Load(), executed.Load(), published.Load())
	}
}

func TestParallelKernelAll720CompletionOrders(t *testing.T) {
	input, calls := parallelInputs(6, 0)
	for i := range calls {
		calls[i].FollowerOffsetMS = 0
	}
	plan, err := buildParallelCallPlan(input, calls)
	if err != nil {
		t.Fatal(err)
	}
	captured, _ := json.Marshal(plan)
	count := 0
	witness := func(order []int) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		permits := make([]chan struct{}, 6)
		for i := range permits {
			permits[i] = make(chan struct{})
		}
		started, published := make(chan int, 6), make(chan int, 6)
		type outcome struct {
			results []indexedParallelResult[string]
			err     error
		}
		done := make(chan outcome, 1)
		consumed := false
		defer func() {
			cancel()
			if !consumed {
				select {
				case <-done:
				case <-time.After(time.Second):
					t.Error("permutation workers failed to drain")
				}
			}
		}()
		go func() {
			results, err := executeParallelBatches(ctx, *plan, plan.Batches, nil, func(ctx context.Context, call ParallelPlannedCallV1) indexedParallelResult[string] {
				i := call.CallPosition - 1
				started <- i
				select {
				case <-permits[i]:
				case <-ctx.Done():
				}
				return indexedParallelResult[string]{Call: call, Launched: true, Value: call.TaskRef, Cleanup: finiteTestCallbackCleanup(call)}
			}, func(result indexedParallelResult[string]) error {
				published <- result.Call.CallPosition - 1
				return nil
			})
			done <- outcome{results, err}
		}()
		receive := func(channel <-chan int) int {
			select {
			case value := <-channel:
				return value
			case <-time.After(time.Second):
				t.Fatalf("permutation %v stalled", order)
			}
			return -1
		}
		seen := map[int]bool{}
		for range calls {
			seen[receive(started)] = true
		}
		if len(seen) != 6 {
			t.Fatal("unlimited family did not start every member")
		}
		for _, i := range order {
			close(permits[i])
			if got := receive(published); got != i {
				t.Fatalf("publication %d wanted %d for %v", got, i, order)
			}
		}
		select {
		case result := <-done:
			consumed = true
			if result.err != nil || len(result.results) != 6 {
				t.Fatalf("permutation outcome=%#v", result)
			}
			for i, value := range result.results {
				if value.Call.CallPosition != i+1 || value.Value != calls[i].TaskRef {
					t.Fatal("completion order changed semantic presentation")
				}
			}
		case <-time.After(time.Second):
			t.Fatal("permutation failed to reach quiescence")
		}
		after, _ := json.Marshal(plan)
		if !bytes.Equal(captured, after) {
			t.Fatal("completion order changed captured membership")
		}
		count++
	}
	order := []int{0, 1, 2, 3, 4, 5}
	var enumerate func(int)
	enumerate = func(position int) {
		if position == len(order) {
			witness(append([]int{}, order...))
			return
		}
		for i := position; i < len(order); i++ {
			order[position], order[i] = order[i], order[position]
			enumerate(position + 1)
			order[position], order[i] = order[i], order[position]
		}
	}
	enumerate(0)
	if count != 720 {
		t.Fatalf("enumerated %d orders", count)
	}
}

func TestParallelKernelWaitsForCleanupAndPublishesClosedPeers(t *testing.T) {
	input, calls := parallelInputs(3, 2)
	for i := range calls {
		calls[i].FollowerOffsetMS = 0
	}
	plan, err := buildParallelCallPlan(input, calls)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started, exited, published := make(chan int, 3), make(chan int, 3), make(chan int, 3)
	process, cleanup := []chan struct{}{}, []chan struct{}{}
	for range calls {
		process = append(process, make(chan struct{}))
		cleanup = append(cleanup, make(chan struct{}))
	}
	type outcome struct {
		results []indexedParallelResult[int]
		err     error
	}
	done := make(chan outcome, 1)
	go func() {
		results, err := executeParallelBatches(ctx, *plan, plan.Batches, nil, func(ctx context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
			i := call.CallPosition - 1
			started <- i + 1
			select {
			case <-process[i]:
			case <-ctx.Done():
			}
			exited <- i + 1
			select {
			case <-cleanup[i]:
			case <-ctx.Done():
			}
			return indexedParallelResult[int]{Call: call, Launched: true, Value: i + 1, Cleanup: finiteTestCallbackCleanup(call)}
		}, func(result indexedParallelResult[int]) error { published <- result.Call.CallPosition; return nil })
		done <- outcome{results, err}
	}()
	consumed := false
	t.Cleanup(func() {
		cancel()
		if !consumed {
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Error("pure kernel failed to drain")
			}
		}
	})
	receive := func(channel <-chan int) int {
		t.Helper()
		select {
		case value := <-channel:
			return value
		case <-time.After(time.Second):
			t.Fatal("kernel progress deadline")
		}
		return 0
	}
	a, b := receive(started), receive(started)
	if a+b != 3 {
		t.Fatalf("initial batch started %d/%d", a, b)
	}
	close(process[0])
	close(process[1])
	receive(exited)
	receive(exited)
	select {
	case <-published:
		t.Fatal("process exit bypassed cleanup")
	case <-time.After(20 * time.Millisecond):
	}
	close(cleanup[1])
	if receive(published) != 2 {
		t.Fatal("closed peer was not published independently")
	}
	select {
	case <-started:
		t.Fatal("next batch started before prior cleanup")
	case <-time.After(20 * time.Millisecond):
	}
	close(cleanup[0])
	if receive(published) != 1 {
		t.Fatal("last prior cleanup result was lost")
	}
	if receive(started) != 3 {
		t.Fatal("next original batch did not start")
	}
	close(process[2])
	receive(exited)
	close(cleanup[2])
	receive(published)
	select {
	case outcome := <-done:
		consumed = true
		if outcome.err != nil || len(outcome.results) != 3 {
			t.Fatalf("kernel outcome=%#v", outcome)
		}
		for i, r := range outcome.results {
			if r.Value != i+1 {
				t.Fatal("completion order escaped indexed normalization")
			}
		}
	case <-time.After(time.Second):
		t.Fatal("kernel did not finish")
	}
}

func TestParallelKernelCancelsOffsetsAndDrainsActiveCall(t *testing.T) {
	input, calls := parallelInputs(6, 3)
	for i := range calls {
		calls[i].FollowerOffsetMS = 5000
	}
	plan, err := buildParallelCallPlan(input, calls)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var active atomic.Int32
	started := make(chan int, 6)
	type outcome struct {
		results []indexedParallelResult[int]
		err     error
	}
	done := make(chan outcome, 1)
	go func() {
		results, err := executeParallelBatches(ctx, *plan, plan.Batches, nil, func(ctx context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
			active.Add(1)
			defer active.Add(-1)
			started <- call.CallPosition
			<-ctx.Done()
			return indexedParallelResult[int]{Call: call, Launched: true, Value: call.CallPosition, Cleanup: finiteTestCallbackCleanup(call)}
		}, func(indexedParallelResult[int]) error { return nil })
		done <- outcome{results, err}
	}()
	consumed := false
	t.Cleanup(func() {
		cancel()
		if !consumed {
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Error("canceled kernel did not drain")
			}
		}
	})
	select {
	case position := <-started:
		if position != 1 {
			t.Fatalf("unexpected initial leader %d", position)
		}
	case <-time.After(time.Second):
		t.Fatal("leader did not start")
	}
	cancel()
	select {
	case outcome := <-done:
		consumed = true
		if outcome.err != nil || len(outcome.results) != 3 || active.Load() != 0 {
			t.Fatalf("cancellation=%#v active=%d", outcome, active.Load())
		}
		for i, r := range outcome.results {
			if i == 0 && !r.Launched || i > 0 && !r.Skipped {
				t.Fatalf("launch/offset accounting=%#v", outcome.results)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("offset wait or active worker failed to drain")
	}
	select {
	case position := <-started:
		t.Fatalf("cancellation dispatched position %d", position)
	default:
	}
}

func finiteTestCallbackCleanup(call ParallelPlannedCallV1) inference.CleanupObservation {
	return inference.CleanupObservation{State: inference.CleanupComplete, AttemptID: call.TaskRef, Reason: "finite_test_callback_joined"}
}

func parallelInputs(count, limit int) (parallelPlanInput, []parallelCallInput) {
	input := parallelPlanInput{StageRef: "framing", CallFamilyRef: "framing-ballots-000001", Mode: "profile_policy", ConfiguredMaxParallelCalls: limit, AssignmentWaveRef: parallelFixtureRef(1000)}
	calls := make([]parallelCallInput, count)
	for i := range calls {
		calls[i] = parallelCallInput{TaskRef: fmt.Sprintf("task-%06d", i+1), AssignmentRef: parallelFixtureRef(i + 1), PrefixKey: fmt.Sprintf("prefix-%d", i/5), FollowerOffsetMS: 7}
	}
	return input, calls
}

// Keep fixture refs deterministic and valid without manufacturing runtime evidence.
func parallelFixtureRef(n int) store.ContentRef {
	return store.ContentRef{BlobRef: fmt.Sprintf("sha256:%064x", n), ByteLength: int64(n)}
}
