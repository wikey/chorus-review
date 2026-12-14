package run

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/managedfixture"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// capturedV8StepRequest reads one stored captured v8 request envelope of a step
// through the accepted captured decode seam, without repeating request
// admission. The returned wire bytes are the exact stored canonical bytes.
func capturedV8StepRequest(t *testing.T, reader *store.Store, state State, stepRef string) (request.ExecutorRequestV8, []byte, store.ContentRef) {
	t.Helper()
	step := stepByRef(&state, stepRef)
	if step == nil {
		t.Fatalf("no %s step in the captured run", stepRef)
	}
	for _, artifact := range step.Inputs {
		if artifact.ArtifactType != request.ExecutorRequestSchemaV8 {
			continue
		}
		wire, err := reader.ReadBlob(artifact.Content)
		if err != nil {
			t.Fatal(err)
		}
		envelope, err := request.DecodeCapturedExecutorRequestV8(wire)
		if err != nil {
			t.Fatalf("captured %s request decode: %v", stepRef, err)
		}
		if envelope.ResponseContract.GenerationProjection == nil {
			t.Fatalf("captured %s request lacks its generation projection", stepRef)
		}
		return envelope, wire, artifact.Content
	}
	t.Fatalf("no captured v8 %s request in the run", stepRef)
	return request.ExecutorRequestV8{}, nil, store.ContentRef{}
}

// capturedGenerationEvidence holds the generation-attempt evidence recorded by
// one dispatched captured request.
type capturedGenerationEvidence struct {
	executorKind   string
	projectionRef  string
	schemaSHA256   string
	enforcement    string
	contractRef    *store.ContentRef
	transformation *generationTransformationWire
}

// assertCapturedGenerationEvidence checks that the recorded attempt evidence
// projects the exact captured generation identity and executor kind instead of
// re-admitting the response contract against the current catalog.
func assertCapturedGenerationEvidence(t *testing.T, reader *store.Store, envelope request.ExecutorRequestV8, evidence capturedGenerationEvidence) {
	t.Helper()
	projection := envelope.ResponseContract.GenerationProjection
	if evidence.executorKind != envelope.Target.WiringKind {
		t.Fatalf("captured executor kind=%q want target wiring %q", evidence.executorKind, envelope.Target.WiringKind)
	}
	if evidence.projectionRef != projection.ProjectionRef || evidence.schemaSHA256 != projection.GenerationSchemaSHA256 || evidence.enforcement != projection.Enforcement {
		t.Fatalf("captured generation evidence differs from the captured projection: ref=%q sha=%q enforcement=%q", evidence.projectionRef, evidence.schemaSHA256, evidence.enforcement)
	}
	if evidence.contractRef == nil {
		t.Fatal("captured generation evidence lacks its stored contract ref")
	}
	stored, err := reader.ReadBlob(*evidence.contractRef)
	if err != nil || !bytes.Equal(stored, projection.GenerationSchema) {
		t.Fatalf("stored generation contract differs from captured bytes: %v", err)
	}
	if evidence.transformation == nil || evidence.transformation.Name != "none" || evidence.transformation.Observability != "submission_record" {
		t.Fatalf("captured generation transformation is not the submission record: %+v", evidence.transformation)
	}
}

// Test051DispatchUsesCapturedContract exercises finite managed Review and ballot
// executor operands after removing the resolution and manifest evidence bodies.
// Captured generation metadata projects literally and fresh responses still pass
// ordinary admission. These direct executor probes do not resume a workflow or
// establish permission to redispatch its selected assignments.
func Test051DispatchUsesCapturedContract(t *testing.T) {
	root := t.TempDir()
	input, _ := managedAuthoritySingInputFor(t, root, "aria", "design-review")
	service := Service{}
	initial, err := service.Sing(context.Background(), input)
	if err != nil || initial.Run == nil {
		t.Fatalf("native managed ingress: %+v %v", initial, err)
	}
	path := *initial.Run
	// The satisfied Review completes factually during Sing; the run parks at
	// its Framing input with no approval answer on the completion basis.
	state := readRunState(t, path)
	if state.PendingInteraction == nil || state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil || stepByRef(&state, "framing_input") == nil {
		t.Fatalf("native Review completion missing: %+v", state.Run)
	}
	facts, err := readJSON[framingInputBriefV1](mustReader(t, path), state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	selection := writeStructuredCue(t, root, "select-captured.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": framingInputResponseV2, "action": "use_presented", "presented_input_ref": facts.Facts.PresentedInputRef})
	if _, err = service.Cue(context.Background(), CueInput{RunPath: path, AnswerPath: selection}); err != nil {
		t.Fatal(err)
	}
	state = readRunState(t, path)
	reader := mustReader(t, path)
	binding, err := readJSON[BundleBindingV1](reader, state.Configuration.BundleBinding.Content)
	if err != nil {
		t.Fatal(err)
	}
	reviewEnvelope, reviewWire, reviewRef := capturedV8StepRequest(t, reader, state, "review")
	ballotEnvelope, ballotWire, ballotRef := capturedV8StepRequest(t, reader, state, "framing_ballots")

	// Copied projection metadata is fresh external input: the external
	// responder and fixture authority still compare it to the current catalog.
	const copiedProjectionRef = "chorus-review.review-response.v1.captured-copy"
	copiedEnvelope := reviewEnvelope
	copiedProjection := *copiedEnvelope.ResponseContract.GenerationProjection
	copiedProjection.ProjectionRef = copiedProjectionRef
	copiedEnvelope.ResponseContract.GenerationProjection = &copiedProjection
	copiedBinding := *copiedEnvelope.ResponseContract.ModelCallBinding
	copiedBinding.GenerationProjectionRef = copiedProjectionRef
	copiedEnvelope.ResponseContract.ModelCallBinding = &copiedBinding
	copiedWire, err := json.Marshal(copiedEnvelope)
	if err != nil {
		t.Fatal(err)
	}
	copiedRef, err := reader.PutBlob(copiedWire)
	if err != nil {
		t.Fatal(err)
	}
	if err := request.ValidateExecutorRequestV8(copiedEnvelope); err == nil || !strings.Contains(err.Error(), "projection identity mismatch") {
		t.Fatalf("copied projection metadata bypassed external catalog comparison: %v", err)
	}
	if _, err = validateFixtureAttemptAuthority(reader, copiedEnvelope.Target, copiedEnvelope, binding); err == nil {
		t.Fatal("external fixture authority admitted copied projection metadata")
	}
	if _, err = managedfixture.Respond(copiedEnvelope, copiedEnvelope.FixtureExecutionBinding); err == nil {
		t.Fatal("external responder admitted copied projection metadata")
	}

	// Make the captured resolution and manifest evidence unavailable.
	for _, ref := range []store.ContentRef{state.Configuration.Resolution.Content, binding.ManifestRef} {
		blobPath, err := reader.BlobPath(ref)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.Remove(blobPath); err != nil {
			t.Fatal(err)
		}
	}
	// The external fixture authority re-admission genuinely refuses without
	// that evidence; the captured dispatch below must not read it.
	for _, envelope := range []request.ExecutorRequestV8{reviewEnvelope, ballotEnvelope} {
		if _, err = validateFixtureAttemptAuthority(reader, envelope.Target, envelope, binding); err == nil {
			t.Fatal("external fixture authority re-admitted a request without resolution/manifest evidence")
		}
	}

	// Native v8 Review dispatch from the captured envelope.
	reviewResult := executeAttempt(context.Background(), reader, nil, preparedCall{
		Role: catalog.Role{RoleID: reviewEnvelope.RoleID}, Target: reviewEnvelope.Target, Envelope: reviewEnvelope,
		Canonical: reviewWire, RequestRef: reviewRef, AssignmentRef: reviewEnvelope.AssignmentRef,
		AssignmentDecisionRef: reviewEnvelope.AssignmentDecisionRef, RoutingSource: "approved_pin",
		AttemptNumber: 1, BundleBinding: binding,
	}, time.Now().UTC(), &sync.Map{})
	if reviewResult.Err != nil {
		t.Fatalf("captured v8 Review dispatch failed: %v", reviewResult.Err)
	}
	if reviewResult.AdmissionOutcome != "accepted" || reviewResult.Attempt.ProviderContentRef == nil || reviewResult.Parsed == nil || len(reviewResult.Parsed.Findings) != 1 {
		t.Fatalf("captured v8 Review admission=%q parsed=%v provider=%v", reviewResult.AdmissionOutcome, reviewResult.Parsed, reviewResult.Attempt.ProviderContentRef)
	}
	evidence := capturedGenerationEvidence{executorKind: reviewResult.Attempt.ExecutorKind, projectionRef: reviewResult.Attempt.ProjectionRef, schemaSHA256: reviewResult.Attempt.GenerationSchemaSHA256, enforcement: reviewResult.Attempt.GenerationEnforcement, contractRef: reviewResult.Attempt.GenerationContractRef, transformation: reviewResult.Attempt.GenerationTransformation}
	assertCapturedGenerationEvidence(t, reader, reviewEnvelope, evidence)

	var ballotRow AssignmentState
	for _, row := range state.AssignmentExecution.Assignments {
		if row.AssignmentArtifactRef == ballotEnvelope.AssignmentRef {
			ballotRow = row
		}
	}
	var ballotWaveRef store.ContentRef
	for _, row := range state.AssignmentExecution.Waves {
		wave, err := readJSON[AssignmentWaveV1](reader, row.ArtifactRef)
		if err != nil {
			t.Fatal(err)
		}
		if containsContentRef(wave.AssignmentRefs, ballotEnvelope.AssignmentRef) {
			ballotWaveRef = row.ArtifactRef
		}
	}
	if ballotRow.AssignmentArtifactRef.BlobRef == "" || ballotWaveRef.BlobRef == "" {
		t.Fatal("captured ballot request lacks its recorded row and wave")
	}
	ballotCall, err := hydrateCapturedBallotCallV8(reader, ballotRow, ballotEnvelope, state.Configuration.BundleBinding.Content, ballotWaveRef)
	if err != nil {
		t.Fatal(err)
	}
	stageResult := executeStage(context.Background(), reader, ballotCall, ballotEnvelope, ballotWire, ballotRef)
	if stageResult.Err != nil {
		t.Fatalf("captured v8 ballot dispatch failed: %v", stageResult.Err)
	}
	if stageResult.Admission.Outcome != "accepted" || stageResult.Attempt.ProviderContentRef == nil || stageResult.Value == nil {
		t.Fatalf("captured v8 ballot admission=%+v value=%v", stageResult.Admission, stageResult.Value)
	}
	evidence = capturedGenerationEvidence{executorKind: stageResult.Attempt.ExecutorKind, projectionRef: stageResult.Attempt.ProjectionRef, schemaSHA256: stageResult.Attempt.GenerationSchemaSHA256, enforcement: stageResult.Attempt.GenerationEnforcement, contractRef: stageResult.Attempt.GenerationContractRef, transformation: stageResult.Attempt.GenerationTransformation}
	assertCapturedGenerationEvidence(t, reader, ballotEnvelope, evidence)

	// The copied projection metadata is projected as captured evidence rather
	// than compared to the current catalog, while the response itself still
	// traverses ordinary admission.
	copiedResult := executeAttempt(context.Background(), reader, nil, preparedCall{
		Role: catalog.Role{RoleID: copiedEnvelope.RoleID}, Target: copiedEnvelope.Target, Envelope: copiedEnvelope,
		Canonical: copiedWire, RequestRef: copiedRef, AssignmentRef: copiedEnvelope.AssignmentRef,
		AssignmentDecisionRef: copiedEnvelope.AssignmentDecisionRef, RoutingSource: "approved_pin",
		AttemptNumber: 2, BundleBinding: binding,
	}, time.Now().UTC(), &sync.Map{})
	if copiedResult.Err != nil {
		t.Fatalf("captured dispatch re-admitted copied projection metadata: %v", copiedResult.Err)
	}
	if copiedResult.AdmissionOutcome != "accepted" || copiedResult.Parsed == nil || len(copiedResult.Parsed.Findings) != 1 {
		t.Fatalf("copied projection dispatch admission=%q parsed=%v", copiedResult.AdmissionOutcome, copiedResult.Parsed)
	}
	if copiedResult.Attempt.ProjectionRef != copiedProjectionRef {
		t.Fatalf("copied projection identity was not projected as evidence: %q", copiedResult.Attempt.ProjectionRef)
	}
}
