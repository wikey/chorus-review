package run

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/plansupport"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// Test054MappedResultUse owns the run-side storage of mapped goal results
// (T007): materializePlanSupport stores Result.ContractBytes unchanged for a
// mapped result, and the built-in lane keeps its ordinary whole-contract
// marshal. The synthetic source contains HTML characters whose canonical
// bytes carry ordinary escaping, so any re-admission or differently escaped
// remarshal would produce observably different stored bytes.
func Test054MappedResultUse(t *testing.T) {
	storage, _, err := store.OpenWriter(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	definition := []byte("goal_mapping_version: 1\nadapter_id: run-use\ngoals:\n  select: field\n  match: '^[ \\t]*\\*\\*Goal:\\*\\*[ \\t]*(?P<statement>.*)$'\n")
	mapping, err := catalog.DecodeGoalMappingV1(definition)
	if err != nil {
		t.Fatal(err)
	}
	source := []byte("Intro\n\n**Goal:** Ship <b>&amp;</b> fast\n\nOutro\n")
	binding := &catalog.SupportBinding{Type: "run-use", SourceRef: "spec"}
	evaluation := plansupport.EvaluatePolicies("required", "optional", binding, nil,
		[]catalog.MaterializedSource{{SourceRef: "spec", Content: source}}, &mapping)
	result := evaluation.GoalContract
	if result.State != "present" || result.Contract == nil || result.ContractBytes == nil {
		t.Fatalf("state=%s contract=%v bytes=%v", result.State, result.Contract, result.ContractBytes)
	}
	wire, err := materializePlanSupport(storage, evaluation)
	if err != nil || wire.GoalContract.ContractRef == nil {
		t.Fatalf("wire=%#v err=%v", wire, err)
	}
	stored, err := storage.ReadBlob(*wire.GoalContract.ContractRef)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, result.ContractBytes) {
		t.Fatalf("stored bytes differ from the admitted canonical bytes: %d vs %d bytes", len(stored), len(result.ContractBytes))
	}
	if !strings.Contains(string(stored), "\\u003cb\\u003e") {
		t.Fatalf("stored bytes lost ordinary HTML escaping: %s", stored)
	}
	if !bytes.Equal(stored, mustMarshal054(t, result.Contract)) {
		t.Fatal("stored bytes differ from the ordinary marshal of the admitted contract")
	}

	// The built-in lane marshals the typed contract as before: a result
	// without mapped bytes keeps its existing wire behavior.
	builtIn := plansupport.Result{Requirement: "required", State: "present",
		Contract: &plansupport.Contract{ContractSchema: "chorus-review.goal-contract.v1",
			Goals:        []plansupport.Goal{{Ref: "US1", Statement: "Ship it", SourceAnchors: []plansupport.Anchor{{SourceRef: "spec", LineStart: 3, LineEnd: 3}}}},
			Requirements: []plansupport.Requirement{}, SuccessCriteria: []plansupport.Item{}, NonGoals: []plansupport.Item{}, PresentedContext: []plansupport.Item{}}}
	builtInWire, err := materializePlanSupport(storage, plansupport.Evaluation{GoalContract: builtIn, ProjectGuidance: plansupport.Result{Requirement: "optional", State: "unrequested"}})
	if err != nil || builtInWire.GoalContract.ContractRef == nil {
		t.Fatalf("wire=%#v err=%v", builtInWire, err)
	}
	builtInStored, err := storage.ReadBlob(*builtInWire.GoalContract.ContractRef)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(builtInStored, mustMarshal054(t, builtIn.Contract)) {
		t.Fatalf("built-in stored bytes changed: %s", builtInStored)
	}

	t.Run("captured bytes outrank a contradictory typed value", func(t *testing.T) {
		var captured plansupport.Contract
		if err := json.Unmarshal(result.ContractBytes, &captured); err != nil {
			t.Fatal(err)
		}
		captured.Goals[0].Statement = "Use the supplied captured bytes, not the typed value"
		synthetic := result
		synthetic.ContractBytes = mustMarshal054(t, captured)
		if bytes.Equal(synthetic.ContractBytes, mustMarshal054(t, synthetic.Contract)) {
			t.Fatal("synthetic result does not expose reserialization")
		}
		storedWire, err := materializePlanSupport(storage, plansupport.Evaluation{GoalContract: synthetic})
		if err != nil || storedWire.GoalContract.ContractRef == nil {
			t.Fatalf("synthetic materialization: %+v %v", storedWire, err)
		}
		storedBytes, err := storage.ReadBlob(*storedWire.GoalContract.ContractRef)
		if err != nil || !bytes.Equal(storedBytes, synthetic.ContractBytes) {
			t.Fatalf("captured bytes were reserialized or reconciled: %s %v", storedBytes, err)
		}
	})
}

func mustMarshal054(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Test054CapturedMappingEvidence owns the run-side definition capture (T008):
// the exact admitted definition bytes are one ordinary
// chorus-review.goal-mapping-definition.v1 Review input captured before root
// publication and dispatch, with the mapping identity/version, the selected
// source and mapped contract, and the existing bundle/build attribution
// retained. Wire generations and CapturedInputs are unchanged.
func Test054CapturedMappingEvidence(t *testing.T) {
	helper := buildFixture(t)
	root := t.TempDir()
	prepared, planPath := fixtureSelection(t, root, helper, "review")
	definition := []byte("goal_mapping_version: 1\nadapter_id: evidence-map\ngoals:\n  select: field\n  match: '^[ \\t]*\\*\\*Goal:\\*\\*[ \\t]*(?P<statement>.*)$'\n")
	mapping, err := catalog.DecodeGoalMappingV1(definition)
	if err != nil {
		t.Fatal(err)
	}
	source := []byte("Intro\n\n**Goal:** Ship captured evidence\n\nOutro\n")
	if err := os.WriteFile(planPath, source, 0o600); err != nil {
		t.Fatal(err)
	}
	prepared.GoalContract = &catalog.SupportBinding{Type: "evidence-map", SourceRef: "plan"}
	prepared.RootConfiguration.GoalAdapters = []catalog.GoalAdapterRegistrationV1{{AdapterID: "evidence-map", File: "goal-mappings/evidence-map.yaml"}}
	fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), prepared)
	// The registered definition file must exist in the staged user
	// configuration directory before public preparation reads it.
	var configRoot string
	for _, path := range fixture.InputPaths {
		if filepath.Base(path) == "config.yaml" {
			configRoot = filepath.Dir(path)
		}
	}
	if configRoot == "" {
		t.Fatal("staged configuration root not found")
	}
	definitionPath := filepath.Join(configRoot, "goal-mappings", "evidence-map.yaml")
	if err := os.MkdirAll(filepath.Dir(definitionPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(definitionPath, definition, 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := (Service{}).Sing(context.Background(), fixture.Input)
	if err != nil {
		t.Fatal(err)
	}
	state := readRunState(t, *result.Run)
	storage := mustReader(t, *result.Run)

	// Exactly one definition input, byte-identical to the admitted
	// definition and content-addressed exactly as at admission.
	definitionRefs := []store.ContentRef{}
	var supportRef, sourceContentRef store.ContentRef
	for _, input := range state.Steps[0].Inputs {
		switch input.ArtifactType {
		case GoalMappingDefinitionArtifactV1:
			definitionRefs = append(definitionRefs, input.Content)
		case "chorus-review.plan-support.v1":
			supportRef = input.Content
		case "chorus-review.source-content.v1":
			if sourceContentRef.BlobRef == "" {
				sourceContentRef = input.Content
			}
		}
	}
	if len(definitionRefs) != 1 {
		t.Fatalf("definition inputs=%d want 1", len(definitionRefs))
	}
	if definitionRefs[0] != mapping.DefinitionRef {
		t.Fatalf("definition ref=%+v want admission identity %+v", definitionRefs[0], mapping.DefinitionRef)
	}
	storedDefinition, err := storage.ReadBlob(definitionRefs[0])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(storedDefinition, definition) {
		t.Fatalf("stored definition differs from the exact admitted bytes: %q", storedDefinition)
	}

	// Identity/version: the plan-support wire records the mapping identity
	// with definition-format adapter_version 1 and the mapped contract.
	wire, err := readJSON[planSupportWire](storage, supportRef)
	if err != nil {
		t.Fatal(err)
	}
	goal := wire.GoalContract
	if goal.State != "present" || goal.Selection == nil {
		t.Fatalf("goal wire=%+v", goal)
	}
	if goal.Selection.Type != "evidence-map" || goal.Selection.SourceRef != "plan" || goal.Selection.AdapterVersion != 1 {
		t.Fatalf("selection=%+v", goal.Selection)
	}
	if goal.ContractRef == nil {
		t.Fatal("mapped present result must reference its contract")
	}
	storedContract, err := storage.ReadBlob(*goal.ContractRef)
	if err != nil {
		t.Fatal(err)
	}
	var contract plansupport.Contract
	if err := json.Unmarshal(storedContract, &contract); err != nil {
		t.Fatal(err)
	}
	if len(contract.Goals) != 1 || contract.Goals[0].Statement != "Ship captured evidence" || contract.Goals[0].Ref != "GOAL-1" {
		t.Fatalf("contract=%+v", contract.Goals)
	}

	// Selected source: the captured source-content input holds the exact
	// mapped source bytes.
	storedSource, err := storage.ReadBlob(sourceContentRef)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(storedSource, source) {
		t.Fatalf("stored source differs: %q", storedSource)
	}

	// The ordinary Review request consumes that same source and goal, not a
	// different result inferred from the original path during dispatch.
	data, err := storage.ReadBlob(inputRef(state.Steps[0], request.ExecutorRequestSchemaV8))
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := request.DecodeCapturedExecutorRequestV8(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(envelope.Sources) != 1 || envelope.Sources[0].SourceRef != "plan" || !bytes.Equal(envelope.Sources[0].Content, storedSource) {
		t.Fatal("mapped source bytes did not reach the Review request")
	}
	var sourceOperand, goalOperand store.ContentRef
	for _, operand := range envelope.ConstructionInputRefs {
		switch operand.ArtifactType {
		case "chorus-review.source-content.v1":
			sourceOperand = operand.Content
		case "chorus-review.goal-contract.v1":
			goalOperand = operand.Content
		}
	}
	if sourceOperand != sourceContentRef || goalOperand != *goal.ContractRef {
		t.Fatalf("mapped request operands source=%v goal=%v", sourceOperand, goalOperand)
	}
	goalsInRequest := 0
	for _, part := range envelope.RequestSuffixParts {
		if part.Kind == request.PartKindGoalContract {
			goalsInRequest++
			if !bytes.Equal(part.Content, storedContract) {
				t.Fatal("mapped goal bytes differ in request")
			}
		}
	}
	if goalsInRequest != 1 {
		t.Fatalf("mapped goal parts=%d", goalsInRequest)
	}

	// Captured bundle/build attribution is retained: the bundle binding
	// still carries its release identity, and the review bundle content
	// reference is unchanged.
	binding, err := readJSON[BundleBindingV1](storage, state.Configuration.BundleBinding.Content)
	if err != nil {
		t.Fatal(err)
	}
	if err := binding.Release.ValidateRelease(); err != nil {
		t.Fatalf("release identity: %v", err)
	}
	if state.SourcePackage.ReviewBundleContent.BlobRef == "" {
		t.Fatal("review bundle content reference lost")
	}

	// The definition input adds no capture receipt: the root configuration
	// capture kinds are untouched and the definition appears only as the
	// ordinary step input captured above.
	if len(prepared.CapturedInputs) != 0 {
		t.Fatalf("captured inputs=%+v", prepared.CapturedInputs)
	}
}

// Test054CapturedResultReuse owns captured-result reuse (T009): after the
// initial Review completes, a continuation consumes the captured state and
// blobs only. Deleting the live definition file and replacing the live source
// with valid new bytes that would produce a different contract if rerun does
// not trigger recompilation, reinterpretation, a new preparation, or any new
// inference call; the stored mapped contract is unchanged.
func Test054CapturedResultReuse(t *testing.T) {
	helper := buildFixture(t)
	root := t.TempDir()
	prepared, planPath := fixtureSelection(t, root, helper, "review")
	definition := []byte("goal_mapping_version: 1\nadapter_id: reuse-map\ngoals:\n  select: field\n  match: '^[ \\t]*\\*\\*Goal:\\*\\*[ \\t]*(?P<statement>.*)$'\n")
	if _, err := catalog.DecodeGoalMappingV1(definition); err != nil {
		t.Fatal(err)
	}
	source := []byte("Intro\n\n**Goal:** Ship once and reuse the captured result\n\nOutro\n")
	if err := os.WriteFile(planPath, source, 0o600); err != nil {
		t.Fatal(err)
	}
	prepared.GoalContract = &catalog.SupportBinding{Type: "reuse-map", SourceRef: "plan"}
	prepared.RootConfiguration.GoalAdapters = []catalog.GoalAdapterRegistrationV1{{AdapterID: "reuse-map", File: "goal-mappings/reuse-map.yaml"}}
	fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), prepared)
	var configRoot string
	for _, path := range fixture.InputPaths {
		if filepath.Base(path) == "config.yaml" {
			configRoot = filepath.Dir(path)
		}
	}
	if configRoot == "" {
		t.Fatal("staged configuration root not found")
	}
	definitionPath := filepath.Join(configRoot, "goal-mappings", "reuse-map.yaml")
	if err := os.MkdirAll(filepath.Dir(definitionPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(definitionPath, definition, 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := (Service{}).Sing(context.Background(), fixture.Input)
	if err != nil {
		t.Fatal(err)
	}
	storage := mustReader(t, *result.Run)
	state := readRunState(t, *result.Run)
	if state.Run.Status == "failed" {
		t.Fatal("mapped run failed")
	}
	var contractRef store.ContentRef
	for _, input := range state.Steps[0].Inputs {
		if input.ArtifactType == "chorus-review.plan-support.v1" {
			wire, err := readJSON[planSupportWire](storage, input.Content)
			if err != nil {
				t.Fatal(err)
			}
			if wire.GoalContract.ContractRef == nil {
				t.Fatal("mapped run lost its contract")
			}
			contractRef = *wire.GoalContract.ContractRef
		}
	}
	if contractRef.BlobRef == "" {
		t.Fatal("plan-support input not found")
	}
	capturedContract, err := storage.ReadBlob(contractRef)
	if err != nil {
		t.Fatal(err)
	}
	attemptsBefore := len(state.Steps[0].Attempts)

	// Live inputs change to valid new bytes that would produce a
	// different contract if the mapping were rerun, and the definition
	// file disappears entirely. Continuation must not notice.
	if err := os.Remove(definitionPath); err != nil {
		t.Fatal(err)
	}
	replacement := []byte("Intro\n\n**Goal:** Different goal that was never captured\n\n**Goal:** Another one\n")
	if err := os.WriteFile(planPath, replacement, 0o600); err != nil {
		t.Fatal(err)
	}

	continued, err := (Service{}).Continue(context.Background(), *result.Run)
	if err != nil {
		t.Fatal(err)
	}
	afterState := readRunState(t, *continued.Run)
	if len(afterState.Steps[0].Attempts) != attemptsBefore {
		t.Fatalf("continuation added inference calls: %d -> %d", attemptsBefore, len(afterState.Steps[0].Attempts))
	}
	var afterContractRef store.ContentRef
	for _, input := range afterState.Steps[0].Inputs {
		if input.ArtifactType == "chorus-review.plan-support.v1" {
			wire, err := readJSON[planSupportWire](storage, input.Content)
			if err != nil {
				t.Fatal(err)
			}
			if wire.GoalContract.ContractRef == nil {
				t.Fatal("continuation lost the captured contract")
			}
			afterContractRef = *wire.GoalContract.ContractRef
		}
	}
	if afterContractRef != contractRef {
		t.Fatalf("continuation changed the contract ref: %+v -> %+v", contractRef, afterContractRef)
	}
	afterBytes, err := storage.ReadBlob(afterContractRef)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(afterBytes, capturedContract) {
		t.Fatal("continuation changed the captured mapped contract bytes")
	}
	var contract plansupport.Contract
	if err := json.Unmarshal(afterBytes, &contract); err != nil {
		t.Fatal(err)
	}
	if len(contract.Goals) != 1 || contract.Goals[0].Statement != "Ship once and reuse the captured result" {
		t.Fatalf("captured contract was reinterpreted: %+v", contract.Goals)
	}

	t.Run("later request uses captured result with contradictory captured inputs", func(t *testing.T) {
		before := waveManagedSnapshot(t, *result.Run)
		synthetic, _, err := store.OpenWriter(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		// Copy immutable content into an independent synthetic store. No live
		// blob, digest, log fact, or projected state is rewritten.
		err = filepath.WalkDir(filepath.Join(*result.Run, "blobs"), func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil || entry.IsDir() {
				return walkErr
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			_, putErr := synthetic.PutBlob(data)
			return putErr
		})
		if err != nil {
			t.Fatal(err)
		}
		newDefinition := bytes.Replace(definition, []byte("Goal:"), []byte("Outcome:"), 1)
		mapping, err := catalog.DecodeGoalMappingV1(newDefinition)
		if err != nil {
			t.Fatal(err)
		}
		newSource := []byte("**Outcome:** This captured source implies a different goal\n")
		binding := &catalog.SupportBinding{Type: mapping.AdapterID, SourceRef: "plan"}
		reinterpreted := plansupport.EvaluatePolicies("required", "optional", binding, nil,
			[]catalog.MaterializedSource{{SourceRef: "plan", Content: newSource}}, &mapping).GoalContract
		if reinterpreted.State != "present" || bytes.Equal(reinterpreted.ContractBytes, capturedContract) {
			t.Fatal("synthetic definition/source must be valid and imply a different contract")
		}
		definitionRef, err := synthetic.PutBlob(newDefinition)
		if err != nil {
			t.Fatal(err)
		}
		sourceRef, err := synthetic.PutBlob(newSource)
		if err != nil {
			t.Fatal(err)
		}
		var syntheticState State
		if err := json.Unmarshal(mustMarshal054(t, afterState), &syntheticState); err != nil {
			t.Fatal(err)
		}
		definitionChanged, sourceChanged := false, false
		for i := range syntheticState.Steps[0].Inputs {
			input := &syntheticState.Steps[0].Inputs[i]
			switch input.ArtifactType {
			case GoalMappingDefinitionArtifactV1:
				definitionChanged = input.Content != definitionRef
				input.Content = definitionRef
			case "chorus-review.source-content.v1":
				sourceChanged = input.Content != sourceRef
				input.Content = sourceRef
			}
		}
		for i := range syntheticState.SourcePackage.SourceRecords {
			if syntheticState.SourcePackage.SourceRecords[i].SourceRef == "plan" {
				syntheticState.SourcePackage.SourceRecords[i].Materialization.Content = &sourceRef
			}
		}
		if !definitionChanged || !sourceChanged {
			t.Fatal("synthetic evidence must use NEW definition and source refs")
		}
		prepared, sources, err := restorePreparedV8(synthetic, syntheticState, *reviewStep(&syntheticState))
		if err != nil {
			t.Fatal(err)
		}
		prepared.GoalAdapter, prepared.ReviewBundle.GoalContract = &mapping, binding
		role := prepared.Roles[0]
		call, _, err := prepareReviewCallBytesV8(synthetic, prepared, sources, syntheticState.Configuration.Resolution.Content,
			0, 0, syntheticState.AssignmentExecution.NextAssignmentNumber, 2, role.Role, role.Targets[0], "", "", nil, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		goals := 0
		for _, part := range call.Envelope.RequestSuffixParts {
			if part.Kind == request.PartKindGoalContract {
				goals++
				if !bytes.Equal(part.Content, capturedContract) {
					t.Fatalf("later request reinterpreted the synthetic definition/source: %s", part.Content)
				}
			}
		}
		if goals != 1 || len(call.Envelope.Sources) != 1 || !bytes.Equal(call.Envelope.Sources[0].Content, newSource) {
			t.Fatal("later request omitted the captured result or contradictory source")
		}
		after := waveManagedSnapshot(t, *result.Run)
		if !reflect.DeepEqual(before, after) {
			t.Fatal("synthetic construction mutated the original run evidence")
		}
	})
}
