package request

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	productschema "github.com/wikey/chorus-review/schemas"
)

// Test055CounselRendererUsesAdmittedOperands witnesses the US1 renderer
// boundary (E-06): BuildFramingCounselV8 renders the admitted operands
// verbatim — the role-local own ballot, the actual question context with the
// operator's answer text, the priority limits and the support aliases — and
// invents nothing: no peer ballot bodies, no generated role positions. The
// renderer is deterministic over its inputs and never calls response
// admission: the response contract is projected from the supplied
// configuration, not judged.
func Test055CounselRendererUsesAdmittedOperands(t *testing.T) {
	base := successorV7Input(t, false).ReviewConstructionInputV3
	base.ProfileID, base.FocusID = "custom", "custom"
	base.Role.RoleID = "systems-architect"
	base.Role.Instruction, base.Role.ReviewInstruction = "Own counsel lens.", "Review-only lens."
	base.PersonaPromptIdentity, base.FocusPromptIdentity, base.ReviewPromptIdentity = "", "", ""
	base.ReviewPrompt = []byte("Captured counsel stage prompt.")
	base.Sources = []PresentedSourceV2{{DurableSourceRef: "captured-review-source-001", Alias: "specification", ArtifactRole: "specification", Content: []byte("Exact reviewed source evidence.\n")}}
	var err error
	base.CanonicalSchema, err = productschema.Read("problem-counsel-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	contract, err := catalog.GenerationContractForContext(catalog.ProblemCounselArtifactType, catalog.ContextProblemCounsel)
	if err != nil {
		t.Fatal(err)
	}
	base.Target.SupportedProjectionRefs = append(base.Target.SupportedProjectionRefs, contract.ProjectionRef)
	target, _ := json.Marshal(base.Target)
	base.ResolvedTargetRef = contentRefForTest(target)
	base.CanonicalResponseContractRef = contentRefForTest(base.CanonicalSchema)
	base.GenerationProjectionRef = contentRefForTest(contract.ProjectionBytes)
	base.GenerationProjection = GenerationProjection{ProjectionRef: contract.ProjectionRef, CanonicalSHA256: base.CanonicalResponseContractRef.BlobRef, GenerationSchemaSHA256: base.GenerationProjectionRef.BlobRef, GenerationSchema: contract.ProjectionBytes, Enforcement: catalog.EnforcementSubmissionTool}
	prompts := []catalog.CompiledPromptV3{}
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
		prompts = append(prompts, catalog.CompiledPromptV3{PromptKind: entry.kind, PromptID: entry.id, SourceClass: catalog.SemanticSourceUser, PromptCatalogRef: catalogRef, OriginRef: origin, Content: contentRefForTest(entry.content), Bytes: bytes.Clone(entry.content)})
	}
	// The role's own recorded ballot, with a deliberately unadmissible-looking
	// empty rationale: rendering must copy it verbatim rather than judge it.
	own := SemanticQuestionsBallotInput{Alias: "ballot:systems-architect", RoleRef: "systems-architect", BallotRef: contentRefForTest([]byte("own recorded ballot")), Response: deliberate.RawFindingBallotResponse{Judgments: []deliberate.RawFindingJudgment{{FindingRef: "f-051", Disposition: "blocker", Rationale: ""}}}}
	task := captured051CounselTask()
	task.OwnBallot = &own
	task.SupportAliases["ballot:systems-architect"] = deliberate.CounselSourceLocation{ContentRef: contentRefForTest([]byte("own recorded response")), Pointer: "/ballot"}
	// The operator's answer text with leading and trailing whitespace and
	// Unicode content must survive rendering verbatim.
	task.QuestionContext.Answers[0].Text = "  Correct the first premise rather than force a choice.\nΩ "
	input := FramingCounselConstructionInputV8{ReviewConstructionInputV3: base, Prompts: prompts, TargetCatalogSource: catalog.TargetCatalogSourceUser, EffectiveReviewInstructionRef: contentRefForTest([]byte(base.Role.ReviewInstruction)), CounselRoleInstructionRef: contentRefForTest([]byte(base.Role.Instruction)), TaskRef: "framing-counsel-000001", TaskInput: task}
	rendered, wire, err := BuildFramingCounselV8(input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DecodeExecutorRequestV8(wire); err != nil {
		t.Fatal(err)
	}
	// The rendered task part is the admitted task bytes verbatim.
	renderedTask, err := json.Marshal(task)
	if err != nil || !bytes.Equal(rendered.RequestSuffixParts[1].Content, append(renderedTask, '\n')) {
		t.Fatal("renderer changed the admitted task")
	}
	var decoded CounselTaskInput
	if err := json.Unmarshal(rendered.RequestSuffixParts[1].Content, &decoded); err != nil || !reflect.DeepEqual(decoded, task) {
		t.Fatalf("renderer changed the admitted task operands: %v %s", err, rendered.RequestSuffixParts[1].Content)
	}
	// Role locality: the envelope attribution and the own-ballot role agree,
	// and no peer body, peer key or generated role position was invented.
	if rendered.RoleID != "systems-architect" || task.OwnBallot.RoleRef != rendered.RoleID || rendered.RequestSuffixParts[1].PartRef != "counsel-task:framing-counsel-000001" {
		t.Fatal("renderer lost role-local attribution")
	}
	if !bytes.Contains(rendered.RequestSuffixParts[1].Content, []byte(`"own_ballot"`)) || bytes.Contains(rendered.RequestSuffixParts[1].Content, []byte(`"ballots"`)) || bytes.Contains(rendered.RequestSuffixParts[1].Content, []byte(`"role_positions"`)) {
		t.Fatal("renderer dropped own-ballot locality or invented peer bodies or generated positions")
	}
	answerRaw, err := json.Marshal(task.QuestionContext.Answers[0].Text)
	if err != nil || !bytes.Contains(rendered.RequestSuffixParts[1].Content, answerRaw) {
		t.Fatal("renderer did not carry the operator answer verbatim")
	}
	if !bytes.Contains(rendered.RequestSuffixParts[1].Content, []byte(`"rationale":""`)) {
		t.Fatal("renderer judged or rewrote the own ballot instead of copying it")
	}
	// The renderer never calls response admission: the contract is projected
	// from the supplied configuration bytes, unchanged.
	if !bytes.Equal(rendered.ResponseContract.CanonicalSchema, base.CanonicalSchema) {
		t.Fatal("renderer changed the supplied response contract")
	}
	// Determinism over identical inputs.
	again, wireAgain, err := BuildFramingCounselV8(input)
	if err != nil || !reflect.DeepEqual(again, rendered) || !bytes.Equal(wire, wireAgain) {
		t.Fatalf("renderer is not deterministic: %v", err)
	}
	// A peer ballot body supplied as a task operand is the caller's error to
	// make: the renderer copies it without inventing a peer key, so the
	// recorded task still exposes exactly what was admitted. Changing the own
	// ballot body changes only the own-ballot bytes.
	changed := task
	changed.OwnBallot = &SemanticQuestionsBallotInput{Alias: own.Alias, RoleRef: own.RoleRef, BallotRef: own.BallotRef, Response: deliberate.RawFindingBallotResponse{Judgments: []deliberate.RawFindingJudgment{{FindingRef: "f-051", Disposition: "blocker", Rationale: "changed recorded rationale"}}}}
	changedRendered, _, err := BuildFramingCounselV8(FramingCounselConstructionInputV8{ReviewConstructionInputV3: base, Prompts: prompts, TargetCatalogSource: catalog.TargetCatalogSourceUser, EffectiveReviewInstructionRef: contentRefForTest([]byte(base.Role.ReviewInstruction)), CounselRoleInstructionRef: contentRefForTest([]byte(base.Role.Instruction)), TaskRef: "framing-counsel-000001", TaskInput: changed})
	if err != nil {
		t.Fatal(err)
	}
	var changedTask CounselTaskInput
	if err := json.Unmarshal(changedRendered.RequestSuffixParts[1].Content, &changedTask); err != nil || changedTask.OwnBallot.Response.Judgments[0].Rationale != "changed recorded rationale" {
		t.Fatal("renderer did not render the changed own body")
	}
	if bytes.Equal(changedRendered.RequestSuffixParts[1].Content, rendered.RequestSuffixParts[1].Content) {
		t.Fatal("renderer ignored the own-ballot change")
	}
}
