package request

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/normalize"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func TestFramingCounselV8CapturedRoleAndActualHandoff(t *testing.T) {
	base := successorV7Input(t, false).ReviewConstructionInputV3
	base.ProfileID, base.FocusID = "custom", "custom"
	base.Role.Instruction, base.Role.ReviewInstruction = "Downstream counsel lens.", "Review-only lens."
	base.PersonaPromptIdentity, base.FocusPromptIdentity, base.ReviewPromptIdentity = "", "", ""
	base.ReviewPrompt = []byte("Captured counsel stage prompt.")
	base.Sources = []PresentedSourceV2{{DurableSourceRef: "captured-review-source-001", Alias: "specification", ArtifactRole: "specification", Content: []byte("Exact reviewed source evidence.\n")}}
	base.CanonicalSchema, _ = productschema.Read("problem-counsel-v2.schema.json")
	contract, e := catalog.GenerationContractForContext(catalog.ProblemCounselArtifactType, catalog.ContextProblemCounsel)
	if e != nil {
		t.Fatal(e)
	}
	base.Target.SupportedProjectionRefs = append(base.Target.SupportedProjectionRefs, contract.ProjectionRef)
	target, _ := json.Marshal(base.Target)
	base.ResolvedTargetRef = contentRefForTest(target)
	base.CanonicalResponseContractRef = contentRefForTest(base.CanonicalSchema)
	base.GenerationProjectionRef = contentRefForTest(contract.ProjectionBytes)
	base.GenerationProjection = GenerationProjection{ProjectionRef: contract.ProjectionRef, CanonicalSHA256: base.CanonicalResponseContractRef.BlobRef, GenerationSchemaSHA256: base.GenerationProjectionRef.BlobRef, GenerationSchema: contract.ProjectionBytes, Enforcement: catalog.EnforcementSubmissionTool}
	refs := []catalog.CompiledPromptV3{}
	catalogRef := contentRefForTest([]byte("captured counsel prompt catalog"))
	for i, entry := range []struct {
		kind    catalog.PromptKind
		id      string
		content []byte
	}{{catalog.PromptKindPersona, "persona-captured", base.PersonaPrompt}, {catalog.PromptKindFocus, "focus-captured", base.FocusPrompt}, {catalog.PromptKindFramingCounsel, "counsel-captured", base.ReviewPrompt}} {
		origin, e := catalog.ConfigurationOriginID(i + 6)
		if e != nil {
			t.Fatal(e)
		}
		refs = append(refs, catalog.CompiledPromptV3{PromptKind: entry.kind, PromptID: entry.id, SourceClass: catalog.SemanticSourceUser, PromptCatalogRef: catalogRef, OriginRef: origin, Content: contentRefForTest(entry.content), Bytes: bytes.Clone(entry.content)})
	}
	input := FramingCounselConstructionInputV8{ReviewConstructionInputV3: base, Prompts: refs, TargetCatalogSource: catalog.TargetCatalogSourceUser, EffectiveReviewInstructionRef: contentRefForTest([]byte(base.Role.ReviewInstruction)), CounselRoleInstructionRef: contentRefForTest([]byte(base.Role.Instruction)), TaskRef: "counsel-001", TaskInput: CounselTaskInput{Findings: []deliberate.FramingFinding{{Finding: normalize.Finding{StableFindingRef: "f1", Lane: "blocking", CanonicalizedFields: map[string]any{}, SourcePositions: []normalize.Position{}, DuplicatePositions: []normalize.Position{}, Grounding: []normalize.Grounding{}}, EvidenceRefs: []store.ContentRef{contentRefForTest([]byte("evidence"))}, SourceRefs: []store.ContentRef{}}}}}
	input.TaskInput.PriorityLimits = map[string]int{"high": 2, "medium": 4, "low": 100}
	input.TaskInput.SupportAliases = map[string]deliberate.CounselSourceLocation{"source:specification": {ContentRef: contentRefForTest(base.Sources[0].Content)}}
	value, wire, e := BuildFramingCounselV8(input)
	if e != nil {
		t.Fatal(e)
	}
	if value.ResponseContract.ModelCallBinding.ContextRef != catalog.ContextProblemCounsel || value.ResponseContract.ArtifactType != catalog.ProblemCounselArtifactType || value.CounselRoleInstructionRef == nil || !bytes.Contains(value.RenderedRequest, []byte("Downstream counsel lens.")) || bytes.Contains(value.RenderedRequest, []byte("Review-only lens.")) {
		t.Fatal("counsel request lost captured downstream identity")
	}
	parts := value.ResponseContract.ModelCallBinding.SemanticPromptParts
	wantKinds := []string{"persona", "focus", "role-instruction", "stage-prompt", "response-authority"}
	if len(parts) != len(wantKinds) {
		t.Fatal("changed semantic prompt component count")
	}
	for i, kind := range wantKinds {
		if parts[i].Kind != kind {
			t.Fatalf("component %d is %s, want %s", i, parts[i].Kind, kind)
		}
	}
	var capturedTask CounselTaskInput
	if e := json.Unmarshal(value.RequestSuffixParts[1].Content, &capturedTask); e != nil {
		t.Fatal(e)
	}
	if capturedTask.PriorityLimits["high"] != 2 || capturedTask.PriorityLimits["medium"] != 4 || capturedTask.PriorityLimits["low"] != 100 || capturedTask.SupportAliases["source:specification"] != input.TaskInput.SupportAliases["source:specification"] {
		t.Fatal("request lost captured caps or support table")
	}
	if _, e = DecodeExecutorRequestV8(wire); e != nil {
		t.Fatal(e)
	}
	input.TaskInput.QuestionContext = captured051CounselContext("q1", "f1")
	if e = captured051AdmitCounselAnswers(t, input.TaskInput.QuestionContext); e != nil {
		t.Fatalf("ordinary semantic answer is not admissible: %v", e)
	}
	answered, answeredWire, e := BuildFramingCounselV8(input)
	if e != nil || answered.CounselRoleInstructionRef == nil {
		t.Fatalf("actual answered variant rejected: %v", e)
	}
	if _, e = DecodeExecutorRequestV8(answeredWire); e != nil {
		t.Fatal(e)
	}
	input.TaskInput.QuestionContext.Answers[0].QuestionRef = "unpresented"
	if e = captured051AdmitCounselAnswers(t, input.TaskInput.QuestionContext); e == nil || !strings.Contains(e.Error(), "include unasked question") {
		t.Fatalf("fresh answer did not reach the unasked-question refusal: %v", e)
	}
	projected, _, e := BuildFramingCounselV8(input)
	if e != nil {
		t.Fatalf("constructor readmitted the copied task: %v", e)
	}
	task, e := json.Marshal(input.TaskInput)
	if e != nil || !bytes.Equal(projected.RequestSuffixParts[1].Content, append(task, '\n')) {
		t.Fatal("constructor changed the recorded task")
	}
}
