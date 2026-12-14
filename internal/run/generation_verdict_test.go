package run

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// Test callers get the observation through the real controlled writer and
// receipt path. A synthetic slice or a manually set accepted flag is not a
// substitute for the writer's generation decision.
func generationFixtureObservation(t *testing.T, storage *store.Store, contract request.ResponseContract, body []byte) (inference.WrapperObservationV2, *store.ContentRef) {
	t.Helper()
	if body == nil {
		return inference.WrapperObservationV2{}, nil
	}
	profile := inference.LaunchProfile{
		ClientRef: "generation-verdict-test", WiringKind: inference.WiringInProcessFixture,
		Limits: inference.Limits{TimeoutMS: 5000, TermGraceMS: 100, MaxStdoutBytes: 65536, MaxStderrBytes: 65536},
	}
	target := inference.SeamTarget{ExecutorKind: inference.WiringInProcessFixture}
	result, err := inference.RunAttemptV2(t.Context(), inference.AttemptSpec{
		Profile: profile, Target: target, SchemaBytes: contract.GenerationProjection.GenerationSchema,
		AttemptRoot: t.TempDir(), FixtureContent: body,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(result.Admitted.Content, body) {
		t.Fatal("writer receipt did not retain exact submission bytes")
	}
	observation := inference.ObservationV2(target, result.Admitted, result.Evidence)
	if observation.Availability != "provider_content" {
		if observation.ErrorCode != inference.OutcomeSchemaInvalid || observation.ProviderContent != nil || result.Admitted.AdmissionResult != inference.AdmissionSchemaInvalid {
			t.Fatalf("expected sealed invalid submission without designated content: %+v", observation)
		}
		return observation, nil
	}
	if !bytes.Equal(observation.ProviderContent, body) || result.Admitted.AdmissionResult != inference.AdmissionAccepted {
		t.Fatal("accepted observation did not carry the exact admitted body")
	}
	ref, err := storage.PutBlob(observation.ProviderContent)
	if err != nil {
		t.Fatal(err)
	}
	return observation, &ref
}

func TestFreshProviderGenerationVerdictHandoff(t *testing.T) {
	t.Run("managed_consumer", testFreshManagedGenerationVerdict)
	t.Run("pi_forwarder", testFreshPiGenerationVerdict)
}

func testFreshPiGenerationVerdict(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("local Pi forwarder fixture uses the Linux launcher; Darwin owner tests are separate")
	}
	root := t.TempDir()
	selection := fallbackSelection(t, root, buildFixture(t), "launch-refused", 0)
	target := piShimTarget(t, "primary", false)
	body := `{"findings":[]}`
	argv := target.Client.SubmissionWiring["argv"].([]any)
	argv[len(argv)-1] = body
	digest, err := inference.ProfileDigest(target.Client)
	if err != nil {
		t.Fatal(err)
	}
	target.ClientProfileSHA256 = digest
	selection.Roles[0].Targets[0], selection.Target = target, target
	result, err := (Service{}).Sing(t.Context(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil || result.Run == nil {
		t.Fatalf("Pi fixture did not complete Review: %+v %v", result, err)
	}
	attempts := roleAttempts(t, *result.Run)
	if len(attempts) != 1 || attempts[0].AdmissionFactRef == nil || attempts[0].ProviderContentRef == nil || attempts[0].ProcessObservationRef == nil {
		t.Fatalf("Pi writer did not produce one accepted provider attempt: %+v", attempts)
	}
	attempt := attempts[0]
	reader := mustReader(t, *result.Run)
	raw, err := reader.ReadBlob(*attempt.ProviderContentRef)
	if err != nil || string(raw) != body {
		t.Fatalf("Pi forwarding changed the submitted body: %q %v", raw, err)
	}
	fact, err := readJSON[ModelCallAdmissionV1](reader, *attempt.AdmissionFactRef)
	if err != nil || fact.AttemptID != attempt.AttemptRef || fact.Authorship != "provider" || fact.GenerationStatus != "accepted" || fact.CanonicalStatus != "accepted" || fact.Outcome != "accepted" || fact.DesignatedContentRef == nil || *fact.DesignatedContentRef != *attempt.ProviderContentRef {
		t.Fatalf("Pi writer verdict not consumed in the fresh Review: %+v %v", fact, err)
	}
	process, err := readJSON[inferenceProcessRecordV2](reader, *attempt.ProcessObservationRef)
	if err != nil || process.Evidence.Submission.AdmissionResult != inference.AdmissionAccepted || process.Evidence.Submission.SubmissionSHA256 != attempt.ProviderContentRef.BlobRef {
		t.Fatalf("Pi Review body differs from the writer's sealed receipt: %+v %v", process.Evidence.Submission, err)
	}
}

func testFreshManagedGenerationVerdict(t *testing.T) {
	storage, _, err := store.OpenWriter(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	requestRef, err := storage.PutBlob([]byte("captured request fixture"))
	if err != nil {
		t.Fatal(err)
	}
	contract := admissionContract()
	body := []byte(" {\"answer\": 1}\n")
	observation, ref := generationFixtureObservation(t, storage, contract, body)
	if ref == nil {
		t.Fatal("writer did not admit the control")
	}
	// A downstream-only poison: if this consumer reads the generation schema
	// again, it will fail the control even though the writer admitted the body.
	contract.GenerationProjection = &request.GenerationProjection{GenerationSchema: []byte(`false`)}
	calls := 0
	out, err := admitModelCall(storage, "attempt", requestRef, contract, observation, ref, func(raw []byte) (any, error) {
		calls++
		if !bytes.Equal(raw, body) || &raw[0] != &observation.ProviderContent[0] {
			t.Fatal("canonical parser did not receive the exact observation buffer")
		}
		return map[string]int{"answer": 1}, nil
	}, nil)
	if err != nil || calls != 1 || out.Fact.Outcome != "accepted" || out.Fact.GenerationStatus != "accepted" || out.Fact.DesignatedContentRef == nil || *out.Fact.DesignatedContentRef != *ref {
		t.Fatalf("fresh writer handoff: fact=%+v calls=%d err=%v", out.Fact, calls, err)
	}
}

func TestProviderGenerationVerdictFailureParity(t *testing.T) {
	for _, tc := range []struct {
		name, writerError string
		body              []byte
	}{
		{"genuine_absence", "", nil},
		{"generation_invalid", inference.OutcomeSchemaInvalid, []byte(`[]`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storage, _, err := store.OpenWriter(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			requestRef, err := storage.PutBlob([]byte("captured request"))
			if err != nil {
				t.Fatal(err)
			}
			contract := admissionContract()
			obs, ref := generationFixtureObservation(t, storage, contract, tc.body)
			if ref != nil || obs.ErrorCode != tc.writerError {
				t.Fatalf("unexpected designated content or attempt cause: %+v, %v", obs, ref)
			}
			out, err := admitModelCall(storage, "attempt", requestRef, contract, obs, nil, func([]byte) (any, error) {
				t.Fatal("unadmitted input reached the canonical parser")
				return nil, nil
			}, nil)
			if err != nil || out.Fact.Outcome != "absent" || out.Fact.GenerationStatus != "not_observed" || out.Fact.DesignatedContentRef != nil || out.Value != nil || legacyParseStatus(out.Fact.Outcome) != "absent" {
				t.Fatalf("changed unadmitted outcome: %+v, %v", out, err)
			}
		})
	}
}

func TestRecordedGenerationVerdictReadback(t *testing.T) {
	storage, _, err := store.OpenWriter(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	requestRef, err := storage.PutBlob([]byte("historical request that is not a fresh response contract"))
	if err != nil {
		t.Fatal(err)
	}
	exactRef, err := storage.PutBlob([]byte("historical exact provider content"))
	if err != nil {
		t.Fatal(err)
	}
	generationCode := "generation_schema_rejected"
	original := ModelCallAdmissionV1{
		AdmissionSchema: ModelCallAdmissionArtifactV1, AttemptID: "historical", RequestRef: requestRef,
		DesignatedContentRef: &exactRef, BindingRef: "bound", ContextRef: "context", SemanticPolicyRef: "policy",
		Authorship: "provider", GenerationStatus: "rejected", CanonicalStatus: "not_evaluated",
		SemanticStatus: "not_evaluated", Outcome: "projection_invalid", GenerationCode: &generationCode,
	}
	ref, err := publishModelCallAdmission(storage, original)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := readJSON[ModelCallAdmissionV1](storage, ref)
	if err != nil || validateModelCallAdmission(restored) != nil {
		t.Fatalf("historical fact no longer readable: %+v, %v", restored, err)
	}
	before, _ := json.Marshal(original)
	after, _ := json.Marshal(restored)
	if !bytes.Equal(before, after) || legacyParseStatus(restored.Outcome) != "malformed" {
		t.Fatalf("historical projection changed: %s → %s", before, after)
	}
}
