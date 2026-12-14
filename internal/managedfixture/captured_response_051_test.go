package managedfixture

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func capturedContentRef(data []byte) store.ContentRef {
	sum := sha256.Sum256(data)
	return store.ContentRef{BlobRef: "sha256:" + hex.EncodeToString(sum[:]), ByteLength: int64(len(data))}
}

// capturedSeedReviewRequestV8 builds one native captured v8 Review fixture
// request from the exact seed domain through the real v8 request builder, so
// the responder entry is exercised against a genuinely admitted value.
func capturedSeedReviewRequestV8(t *testing.T) request.ExecutorRequestV8 {
	t.Helper()
	contract, err := catalog.GenerationContractFor(catalog.ReviewArtifactType)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := productschema.Read(contract.CanonicalSchema)
	if err != nil {
		t.Fatal(err)
	}
	client := inference.LaunchProfile{
		ClientRef: "seed-fixture-client", WiringKind: inference.WiringInProcessFixture,
		ClientDeclaredControls: &map[string]any{"fixture": "in_process"},
		SubmissionWiring:       map[string]any{},
		Limits:                 inference.Limits{TimeoutMS: 60000, TermGraceMS: 1000, MaxStdoutBytes: 1048576, MaxStderrBytes: 1048576},
		ClientOptions:          map[string]string{},
	}
	profileDigest, err := inference.ProfileDigest(client)
	if err != nil {
		t.Fatal(err)
	}
	target := catalog.ResolvedTarget{
		TargetRef: "seed-fixture-primary", ClientRef: client.ClientRef, WiringKind: inference.WiringInProcessFixture,
		Client: client, ClientProfileSHA256: profileDigest, Model: "fixture-v2",
		SupportedProjectionRefs: []string{contract.ProjectionRef},
	}
	targetBytes, err := json.Marshal(target)
	if err != nil {
		t.Fatal(err)
	}
	role := catalog.Role{RoleID: "systems_architect", Instruction: "Inspect the captured fixture.", ReviewInstruction: "Independent Review-only lens."}
	effective := []byte(role.EffectiveReviewInstruction())
	promptCatalogRef := capturedContentRef([]byte("captured seed prompt catalog"))
	prompts := []catalog.CompiledPromptV3{}
	for i, cell := range []struct {
		kind catalog.PromptKind
		id   string
		data []byte
	}{
		{catalog.PromptKindPersona, "seed-persona", []byte("Captured seed persona.")},
		{catalog.PromptKindFocus, "seed-focus", []byte("Captured seed focus.")},
		{catalog.PromptKindReview, "seed-review", []byte("Captured seed review prompt.")},
	} {
		origin, originErr := catalog.ConfigurationOriginID(i + 6)
		if originErr != nil {
			t.Fatal(originErr)
		}
		prompts = append(prompts, catalog.CompiledPromptV3{PromptKind: cell.kind, PromptID: cell.id, SourceClass: catalog.SemanticSourceManagedFixture, PromptCatalogRef: promptCatalogRef, OriginRef: origin, Content: capturedContentRef(cell.data), Bytes: append([]byte{}, cell.data...)})
	}
	base := request.ReviewConstructionInputV3{
		ProfileID: "aria-fixture", FocusID: "design-review-fixture", Role: role,
		AssignmentRef: capturedContentRef([]byte("captured assignment")), AssignmentDecisionRef: capturedContentRef([]byte("captured assignment decision")),
		ConstructionInputRefs:        []request.ArtifactRef{{ArtifactType: "chorus-review.review-instruction.v1", Content: capturedContentRef(effective)}},
		Target:                       target,
		ResolvedTargetRef:            capturedContentRef(targetBytes),
		ConfigurationResolutionRef:   capturedContentRef([]byte("captured configuration resolution")),
		CanonicalSchema:              canonical,
		CanonicalResponseContractRef: capturedContentRef(canonical),
		GenerationProjection: request.GenerationProjection{
			ProjectionRef: contract.ProjectionRef, CanonicalSHA256: "sha256:" + contract.CanonicalSHA256,
			GenerationSchemaSHA256: "sha256:" + contract.ProjectionSHA256, GenerationSchema: append([]byte{}, contract.ProjectionBytes...),
			Enforcement: catalog.EnforcementSubmissionTool,
		},
		GenerationProjectionRef:       capturedContentRef(contract.ProjectionBytes),
		ResponseAuthority:             []byte(request.AuthorityInstruction),
		ResponseAuthorityRef:          capturedContentRef([]byte(request.AuthorityInstruction)),
		SourcePresentationContract:    []byte(request.SourcePresentationContractV1),
		SourcePresentationContractRef: capturedContentRef([]byte(request.SourcePresentationContractV1)),
		PersonaPrompt:                 prompts[0].Bytes, FocusPrompt: prompts[1].Bytes, ReviewPrompt: prompts[2].Bytes,
		Sources: []request.PresentedSourceV2{
			{DurableSourceRef: "spec", Alias: "S1", ArtifactRole: "spec", Content: []byte(fixtureSeedSpec)},
			{DurableSourceRef: "plan", Alias: "S2", ArtifactRole: "plan", Content: []byte(fixtureSeedPlan)},
			{DurableSourceRef: "constitution", Alias: "S3", ArtifactRole: "constitution", Content: []byte(fixtureSeedConstitution)},
		},
	}
	envelope, _, err := request.BuildForRoleV8(request.ReviewConstructionInputV8{
		ReviewConstructionInputV3: base, Prompts: prompts,
		TargetCatalogSource:           catalog.TargetCatalogSourceVerifiedFixture,
		FixtureExecutionBinding:       &catalog.FixtureExecutionBindingV1{TargetCatalogSource: catalog.TargetCatalogSourceVerifiedFixture, TargetCatalogRef: capturedContentRef([]byte("verified fixture target catalog")), ManifestRef: capturedContentRef([]byte("verified fixture manifest")), BehaviorIdentity: catalog.ManagedFixtureBehaviorIdentityV1},
		EffectiveReviewInstructionRef: capturedContentRef(effective),
	})
	if err != nil {
		t.Fatal(err)
	}
	return envelope
}

// Test051CapturedFixtureResponse proves the captured responder entry shares
// the deterministic rendering body with the external responder while it does
// not repeat external admission: request validation, fixture-binding equality,
// the captured vector marker digest and the current-catalog projection
// comparison are not reproved for an admitted captured request, and the
// external responder still refuses each of those fresh bad inputs.
func Test051CapturedFixtureResponse(t *testing.T) {
	envelope := capturedSeedReviewRequestV8(t)
	external, err := Respond(envelope, envelope.FixtureExecutionBinding)
	if err != nil {
		t.Fatalf("external responder rejected the admitted captured request: %v", err)
	}
	expected, err := fixtureReviewResponse(envelope)
	if err != nil {
		t.Fatal(err)
	}
	expectedBytes, err := encode(expected, false)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(external, expectedBytes) {
		t.Fatalf("external rendering differs from the seed response:\nwant: %s\n got: %s", expectedBytes, external)
	}
	captured, err := RespondCapturedV8(envelope)
	if err != nil {
		t.Fatalf("captured rendering failed: %v", err)
	}
	if !bytes.Equal(captured, external) {
		t.Fatalf("captured rendering is not the shared body:\nwant: %s\n got: %s", external, captured)
	}

	// Copied projection metadata is projected by the captured entry rather
	// than compared to the current catalog; the external responder refuses it.
	const copiedProjectionRef = "chorus-review.review-response.v1.captured-copy"
	copied := envelope
	copiedProjection := *copied.ResponseContract.GenerationProjection
	copiedProjection.ProjectionRef = copiedProjectionRef
	copied.ResponseContract.GenerationProjection = &copiedProjection
	copiedBinding := *copied.ResponseContract.ModelCallBinding
	copiedBinding.GenerationProjectionRef = copiedProjectionRef
	copied.ResponseContract.ModelCallBinding = &copiedBinding
	if _, err = Respond(copied, copied.FixtureExecutionBinding); err == nil {
		t.Fatal("external responder admitted copied projection metadata")
	}
	capturedCopied, err := RespondCapturedV8(copied)
	if err != nil || !bytes.Equal(capturedCopied, external) {
		t.Fatalf("captured rendering re-admitted copied projection metadata: %s %v", capturedCopied, err)
	}

	// Captured fixture-binding equality is not reproved by the captured entry.
	unbound := envelope
	unbound.FixtureExecutionBinding = nil
	if _, err = Respond(unbound, unbound.FixtureExecutionBinding); err == nil {
		t.Fatal("external responder admitted an absent fixture binding")
	}
	capturedUnbound, err := RespondCapturedV8(unbound)
	if err != nil || !bytes.Equal(capturedUnbound, external) {
		t.Fatalf("captured rendering reproved the fixture binding: %s %v", capturedUnbound, err)
	}

	// The captured vector marker digest is not reproved by the captured entry,
	// while the external responder still refuses the detached marker and both
	// entries render the admitted vector identically.
	vector, vectorExpected := behaviorVector(t, "review-no-findings")
	detached := cloneRequest(t, vector)
	for index := range detached.ConstructionInputRefs {
		if detached.ConstructionInputRefs[index].ArtifactType == vectorInputArtifact {
			detached.ConstructionInputRefs[index].Content.ByteLength++
		}
	}
	if _, err = Respond(detached, detached.FixtureExecutionBinding); err == nil {
		t.Fatal("external responder admitted a detached vector marker")
	}
	admittedVector, err := Respond(vector, vector.FixtureExecutionBinding)
	if err != nil || !bytes.Equal(admittedVector, vectorExpected) {
		t.Fatalf("admitted vector rendering=%s err=%v", admittedVector, err)
	}
	capturedVector, err := RespondCapturedV8(vector)
	if err != nil || !bytes.Equal(capturedVector, vectorExpected) {
		t.Fatalf("captured vector rendering=%s err=%v", capturedVector, err)
	}
	capturedDetached, err := RespondCapturedV8(detached)
	if err != nil || !bytes.Equal(capturedDetached, vectorExpected) {
		t.Fatalf("captured rendering reproved the vector marker digest: %s %v", capturedDetached, err)
	}

	// These sentinels would be refused at external admission. After admission,
	// extraction uses the selected location rather than proving its shape again.
	downstream, downstreamExpected := behaviorVector(t, "framing-ballot-nonempty")
	for _, tc := range []struct {
		name     string
		base     request.ExecutorRequestV8
		expected []byte
		mutate   func(*request.ExecutorRequestV8)
	}{
		{"unused-wiring", vector, vectorExpected, func(v *request.ExecutorRequestV8) { v.Target.WiringKind = "pi_extension" }},
		{"unused-generation-projection", vector, vectorExpected, func(v *request.ExecutorRequestV8) { v.ResponseContract.GenerationProjection = nil }},
		{"duplicate-vector-location", vector, vectorExpected, func(v *request.ExecutorRequestV8) {
			for _, input := range v.ConstructionInputRefs {
				if input.ArtifactType == vectorInputArtifact {
					v.ConstructionInputRefs = append(v.ConstructionInputRefs, input)
					break
				}
			}
		}},
		{"duplicate-review-source", vector, vectorExpected, func(v *request.ExecutorRequestV8) { v.Sources = append(v.Sources, v.Sources[0]) }},
		{"unused-downstream-sources", downstream, downstreamExpected, func(v *request.ExecutorRequestV8) { v.Sources = append(v.Sources, vector.Sources[0]) }},
		{"duplicate-downstream-marker", downstream, downstreamExpected, func(v *request.ExecutorRequestV8) {
			for _, part := range v.RequestSuffixParts {
				if part.Kind == request.PartKindSourceContent && strings.HasPrefix(part.PartRef, "stage-input:") {
					v.RequestSuffixParts = append(v.RequestSuffixParts, part)
					break
				}
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := cloneRequest(t, tc.base)
			tc.mutate(&value)
			if _, err := Respond(value, value.FixtureExecutionBinding); err == nil {
				t.Fatal("external responder admitted a new invalid request")
			}
			actual, err := RespondCapturedV8(value)
			if err != nil || !bytes.Equal(actual, tc.expected) {
				t.Fatalf("captured projection repeated inherited shape proof: %s %v", actual, err)
			}
		})
	}
	missingContext := cloneRequest(t, vector)
	missingContext.ResponseContract.ModelCallBinding = nil
	if _, err := RespondCapturedV8(missingContext); err == nil {
		t.Fatal("unavailable renderer context did not report a read fault")
	}
	malformedMarker := cloneRequest(t, vector)
	malformedMarker.Sources[0].Content = []byte("{")
	if _, err := RespondCapturedV8(malformedMarker); err == nil {
		t.Fatal("malformed captured marker did not report a decode fault")
	}
}
