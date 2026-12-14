package request

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
)

// Test051CapturedRequestUse covers only the two pure captured-request seams:
// strict stored-envelope decoding without semantic re-admission, and captured
// response-contract projection without catalog/target/schema revalidation.
// The validating external decoders are unchanged and still own new-envelope
// admission. No runtime consumer is claimed to use these seams yet; callers
// switch in later contributions with their own tests.
func Test051CapturedRequestUse(t *testing.T) {
	value, wire, base := capturedV8Fixture(t)

	t.Run("stored decode preserves admitted values", func(t *testing.T) {
		captured, err := DecodeCapturedExecutorRequestV8(wire)
		if err != nil {
			t.Fatalf("captured stored decode: %v", err)
		}
		if captured.RequestSchema != ExecutorRequestSchemaV8 || captured.SchemaVersion != 8 || captured.RoleID != value.RoleID || captured.ProfileID != value.ProfileID || captured.Target.Model != value.Target.Model || !bytes.Equal(captured.RenderedRequest, value.RenderedRequest) || !bytes.Equal(captured.RenderedReusablePrefix, value.RenderedReusablePrefix) || !bytes.Equal(captured.ResponseContract.CanonicalSchema, value.ResponseContract.CanonicalSchema) || !bytes.Equal(captured.ResponseContract.GenerationProjection.GenerationSchema, value.ResponseContract.GenerationProjection.GenerationSchema) || captured.ResponseContract.GenerationProjection.Enforcement != value.ResponseContract.GenerationProjection.Enforcement {
			t.Fatal("stored decoding lost captured envelope values")
		}
		// Preservation witness only: the stored bytes are still externally
		// admissible because upstream construction admitted them, not because
		// this reader re-admitted them.
		if err := ValidateExecutorRequestV8(captured); err != nil {
			t.Fatalf("preserved stored envelope no longer matches its admission: %v", err)
		}
	})

	t.Run("stored decode does not reproof semantics", func(t *testing.T) {
		stored := value
		stored.RenderedRequest = append(append([]byte{}, value.RenderedReusablePrefix...), []byte("captured rendering kept exactly as stored")...)
		storedWire, err := json.Marshal(stored)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := DecodeExecutorRequestV8(storedWire); err == nil {
			t.Fatal("existing external v8 decoder admitted a semantically invalid stored envelope")
		}
		captured, err := DecodeCapturedExecutorRequestV8(storedWire)
		if err != nil {
			t.Fatalf("captured reader reproofed stored bytes: %v", err)
		}
		if !bytes.Equal(captured.RenderedRequest, stored.RenderedRequest) {
			t.Fatal("captured reader rewrote the stored rendering")
		}
		if err := ValidateExecutorRequestV8(captured); err == nil {
			t.Fatal("witness mutation was silently valid; the reproof witness is vacuous")
		}
		// The old active external decoder still refuses new envelopes entirely.
		if _, err := DecodeExecutorRequest(wire); err == nil {
			t.Fatal("v7 external decoder admitted a v8 envelope")
		}
	})

	t.Run("strict malformed JSON still fails", func(t *testing.T) {
		for name, bad := range map[string][]byte{
			"truncated":      wire[:len(wire)/2],
			"trailing value": append(append([]byte{}, wire...), wire...),
			"unknown field":  []byte(strings.Replace(string(wire), `{"schema_version":8`, `{"unknown_captured_field":1,"schema_version":8`, 1)),
			"duplicate key":  []byte(strings.Replace(string(wire), `{"schema_version":8`, `{"schema_version":8,"schema_version":8`, 1)),
			"not JSON":       []byte("captured but not JSON"),
		} {
			t.Run(name, func(t *testing.T) {
				if _, err := DecodeCapturedExecutorRequestV8(bad); err == nil {
					t.Fatal("captured reader admitted malformed JSON")
				}
			})
		}
	})

	t.Run("projection clones captured bytes without revalidation", func(t *testing.T) {
		projected := ProjectCapturedModelResponseContractV8(base.CanonicalSchema, base.GenerationProjection, base.ResponseAuthority)
		if projected.ToolName != value.ResponseContract.ToolName || projected.AuthorityInstruction != string(base.ResponseAuthority) || !bytes.Equal(projected.CanonicalSchema, value.ResponseContract.CanonicalSchema) || projected.GenerationProjection.ProjectionRef != value.ResponseContract.GenerationProjection.ProjectionRef || projected.GenerationProjection.CanonicalSHA256 != value.ResponseContract.GenerationProjection.CanonicalSHA256 || projected.GenerationProjection.GenerationSchemaSHA256 != value.ResponseContract.GenerationProjection.GenerationSchemaSHA256 || !bytes.Equal(projected.GenerationProjection.GenerationSchema, value.ResponseContract.GenerationProjection.GenerationSchema) || projected.GenerationProjection.Enforcement != value.ResponseContract.GenerationProjection.Enforcement {
			t.Fatal("projected contract differs from the admitted captured contract")
		}
	})

	t.Run("projection deep-clones and uses given identity", func(t *testing.T) {
		canonical := []byte("captured canonical bytes")
		authority := []byte("captured authority bytes")
		projectionSchema := []byte("captured projection bytes, not re-proofed")
		projection := GenerationProjection{ProjectionRef: "uncataloged-captured-projection", CanonicalSHA256: "sha256:" + strings.Repeat("b", 64), GenerationSchemaSHA256: "sha256:" + strings.Repeat("c", 64), GenerationSchema: projectionSchema, Enforcement: "uncataloged-captured-enforcement"}
		contract := ProjectCapturedModelResponseContractV8(canonical, projection, authority)
		// Uncataloged identity/enforcement and non-JSON schema bytes returned
		// exactly as given witness that no catalog/target/schema revalidation ran.
		if contract.ToolName != SubmitToolName || contract.AuthorityInstruction != string(authority) || !bytes.Equal(contract.CanonicalSchema, canonical) || contract.GenerationProjection.ProjectionRef != projection.ProjectionRef || contract.GenerationProjection.CanonicalSHA256 != projection.CanonicalSHA256 || contract.GenerationProjection.GenerationSchemaSHA256 != projection.GenerationSchemaSHA256 || !bytes.Equal(contract.GenerationProjection.GenerationSchema, projectionSchema) || contract.GenerationProjection.Enforcement != projection.Enforcement {
			t.Fatal("captured projection or authority was not used exactly as given")
		}
		canonical[0] = 'x'
		authority[0] = 'x'
		projectionSchema[0] = 'x'
		projection.ProjectionRef, projection.Enforcement = "mutated", "mutated"
		projection.CanonicalSHA256, projection.GenerationSchemaSHA256 = "mutated", "mutated"
		projection.GenerationSchema = []byte("mutated")
		if !bytes.Equal(contract.CanonicalSchema, []byte("captured canonical bytes")) || contract.AuthorityInstruction != "captured authority bytes" || contract.GenerationProjection.ProjectionRef != "uncataloged-captured-projection" || contract.GenerationProjection.Enforcement != "uncataloged-captured-enforcement" || contract.GenerationProjection.CanonicalSHA256 != "sha256:"+strings.Repeat("b", 64) || contract.GenerationProjection.GenerationSchemaSHA256 != "sha256:"+strings.Repeat("c", 64) || !bytes.Equal(contract.GenerationProjection.GenerationSchema, []byte("captured projection bytes, not re-proofed")) {
			t.Fatal("projected contract aliases captured caller bytes instead of deep-cloning")
		}
		contract.CanonicalSchema[0] = 'y'
		contract.GenerationProjection.GenerationSchema[0] = 'y'
		if !bytes.Equal(canonical, []byte("xaptured canonical bytes")) || !bytes.Equal(projectionSchema, []byte("xaptured projection bytes, not re-proofed")) {
			t.Fatal("mutating the projected contract reached captured caller bytes")
		}
	})
}

func capturedV8Fixture(t *testing.T) (ExecutorRequestV8, []byte, ReviewConstructionInputV3) {
	t.Helper()
	base := successorV7Input(t, false).ReviewConstructionInputV3
	base.ProfileID, base.FocusID = "custom", "custom"
	base.PersonaPromptIdentity, base.FocusPromptIdentity, base.ReviewPromptIdentity = "", "", ""
	base.Role.Instruction, base.Role.ReviewInstruction = "Downstream role lens.", "Distinct effective Review instruction."
	ref := contentRefForTest([]byte(base.Role.EffectiveReviewInstruction()))
	catalogRef := contentRefForTest([]byte("captured ID-only prompt catalog"))
	prompts := []catalog.CompiledPromptV3{}
	for i, cell := range []struct {
		kind catalog.PromptKind
		id   string
		data []byte
	}{
		{catalog.PromptKindPersona, "persona-captured", base.PersonaPrompt},
		{catalog.PromptKindFocus, "focus-captured", base.FocusPrompt},
		{catalog.PromptKindReview, "review-captured", base.ReviewPrompt},
	} {
		originID, err := catalog.ConfigurationOriginID(i + 6)
		if err != nil {
			t.Fatal(err)
		}
		prompts = append(prompts, catalog.CompiledPromptV3{PromptKind: cell.kind, PromptID: cell.id, SourceClass: catalog.SemanticSourceUser, PromptCatalogRef: catalogRef, OriginRef: originID, Content: contentRefForTest(cell.data), Bytes: append([]byte{}, cell.data...)})
	}
	input := ReviewConstructionInputV8{ReviewConstructionInputV3: base, Prompts: prompts, TargetCatalogSource: catalog.TargetCatalogSourceUser, EffectiveReviewInstructionRef: ref}
	value, wire, err := BuildForRoleV8(input)
	if err != nil {
		t.Fatal(err)
	}
	return value, wire, base
}
