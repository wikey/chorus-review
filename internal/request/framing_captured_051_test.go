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

// Test051FramingCapturedConstruction covers the X34/X37 caller obligation for
// the retained raw-ballot and Counsel constructors. Both builders receive
// values already admitted at their first boundaries, so they project the
// recorded canonical schema, generation projection, target, prompts, role,
// source and task values without repeating task/target/prompt/source/schema/
// projection/envelope proof. The ordinary captures below must remain
// externally admissible, and the external owners keep refusing fresh invalid
// input. The copied-value probes deliberately mutate admitted copies; they are
// not acceptable new operator or provider input and not natural CLI journeys.
// Several projections are intended to fail until the builders consume the
// captured seams; the ordinary captures are not.
func Test051FramingCapturedConstruction(t *testing.T) {
	t.Run("ballot renders the ordinary captured request", func(t *testing.T) {
		input := captured051BallotInput(t)
		value, wire, err := BuildFramingBallotV8(input)
		if err != nil {
			t.Fatalf("ordinary captured ballot construction: %v", err)
		}
		if value.SchemaVersion != 8 || value.RequestSchema != ExecutorRequestSchemaV8 || value.ResponseContract.ArtifactType != catalog.RawFindingBallotArtifactType || value.ResponseContract.ModelCallBinding == nil || value.ResponseContract.ModelCallBinding.ContextRef != catalog.ContextFramingRawBallot {
			t.Fatal("ballot envelope lost its schema, artifact or model-call context")
		}
		if len(value.ReusablePrefixParts) != 2 || value.ReusablePrefixParts[0].Kind != PartKindFocus || value.ReusablePrefixParts[1].Kind != PartKindReview {
			t.Fatal("ballot reusable prefix lost its captured focus/stage partition")
		}
		if !bytes.Contains(value.RenderedRequest, input.FocusPrompt) || !bytes.Contains(value.RenderedRequest, input.ReviewPrompt) || !bytes.Contains(value.RenderedRequest, []byte(input.Role.Instruction)) || !bytes.Contains(value.RenderedRequest, input.ResponseAuthority) || !bytes.Contains(value.RenderedRequest, input.Sources[0].Content) {
			t.Fatal("ballot rendering lost exact captured focus, stage, role, authority or source bytes")
		}
		if bytes.Contains(value.RenderedRequest, []byte(input.Role.EffectiveReviewInstruction())) {
			t.Fatal("ballot rendering delivered the Review-only lens")
		}
		taskPart, ok := captured051TaskPart(value, "ballot-task:")
		if !ok {
			t.Fatal("ballot request lost its selected task part")
		}
		var task struct {
			FindingRefs []string             `json:"finding_refs"`
			Limits      catalog.BallotLimits `json:"member_ballot_limits"`
			Scope       string               `json:"ballot_limit_scope"`
		}
		if err := json.Unmarshal(taskPart, &task); err != nil || len(task.FindingRefs) != 1 || task.FindingRefs[0] != "F-001" || task.Limits != input.BallotLimits || task.Scope != "whole_ballot" || !bytes.Contains(value.RenderedRequest, taskPart) {
			t.Fatalf("captured task limits or scope differ from the recorded selection: %s %v", taskPart, err)
		}
		if len(value.Sources) != 1 || len(value.SourceAliases) != 1 || value.SourceAliases[0].Alias != input.Sources[0].Alias || value.SourceAliases[0].SourceRef != input.Sources[0].DurableSourceRef || value.Sources[0].ArtifactRole != input.Sources[0].ArtifactRole || !bytes.Equal(value.Sources[0].Content, input.Sources[0].Content) {
			t.Fatal("ballot source alias, role or bytes differ from the captured presentation")
		}
		captured051AssertContract(t, value, input.ReviewConstructionInputV3)
		if value.BallotRoleInstructionRef == nil || *value.BallotRoleInstructionRef != input.BallotRoleInstructionRef || value.EffectiveReviewInstructionRef == nil || *value.EffectiveReviewInstructionRef != input.EffectiveReviewInstructionRef {
			t.Fatal("ballot role or effective Review refs differ from the captured selection")
		}
		ids := map[string]string{}
		for _, part := range value.ResponseContract.ModelCallBinding.SemanticPromptParts {
			ids[part.Kind] = part.PromptID
		}
		if ids["focus"] != "focus-captured" || ids["stage-prompt"] != "ballot-captured" {
			t.Fatalf("binding prompt IDs differ from the captured selection: %v", ids)
		}
		if _, err := DecodeExecutorRequestV8(wire); err != nil {
			t.Fatalf("ordinary captured ballot is no longer externally admissible: %v", err)
		}
	})

	t.Run("counsel renders the ordinary captured request", func(t *testing.T) {
		input := captured051CounselInput(t)
		value, wire, err := BuildFramingCounselV8(input)
		if err != nil {
			t.Fatalf("ordinary captured counsel construction: %v", err)
		}
		if value.SchemaVersion != 8 || value.RequestSchema != ExecutorRequestSchemaV8 || value.ResponseContract.ArtifactType != catalog.ProblemCounselArtifactType || value.ResponseContract.ModelCallBinding == nil || value.ResponseContract.ModelCallBinding.ContextRef != catalog.ContextProblemCounsel {
			t.Fatal("counsel envelope lost its schema, artifact or model-call context")
		}
		if !bytes.Contains(value.RenderedRequest, input.PersonaPrompt) || !bytes.Contains(value.RenderedRequest, input.FocusPrompt) || !bytes.Contains(value.RenderedRequest, input.ReviewPrompt) || !bytes.Contains(value.RenderedRequest, []byte(input.Role.Instruction)) || !bytes.Contains(value.RenderedRequest, input.ResponseAuthority) || !bytes.Contains(value.RenderedRequest, input.Sources[0].Content) {
			t.Fatal("counsel rendering lost exact captured persona, focus, stage, role, authority or source bytes")
		}
		if bytes.Contains(value.RenderedRequest, []byte(input.Role.EffectiveReviewInstruction())) {
			t.Fatal("counsel rendering delivered the Review-only lens")
		}
		taskPart, ok := captured051TaskPart(value, "counsel-task:")
		if !ok {
			t.Fatal("counsel request lost its selected task part")
		}
		rendered, err := json.Marshal(input.TaskInput)
		if err != nil || !bytes.Equal(taskPart, append(rendered, '\n')) || !bytes.Contains(value.RenderedRequest, taskPart) {
			t.Fatal("counsel task, findings, questions and text answers were not rendered exactly as captured")
		}
		if len(value.Sources) != 1 || len(value.SourceAliases) != 1 || value.SourceAliases[0].Alias != input.Sources[0].Alias || value.SourceAliases[0].SourceRef != input.Sources[0].DurableSourceRef || value.Sources[0].ArtifactRole != input.Sources[0].ArtifactRole || !bytes.Equal(value.Sources[0].Content, input.Sources[0].Content) {
			t.Fatal("counsel source alias, role or bytes differ from the captured presentation")
		}
		captured051AssertContract(t, value, input.ReviewConstructionInputV3)
		if value.CounselRoleInstructionRef == nil || *value.CounselRoleInstructionRef != input.CounselRoleInstructionRef || value.EffectiveReviewInstructionRef == nil || *value.EffectiveReviewInstructionRef != input.EffectiveReviewInstructionRef {
			t.Fatal("counsel role or effective Review refs differ from the captured selection")
		}
		ids := map[string]string{}
		for _, part := range value.ResponseContract.ModelCallBinding.SemanticPromptParts {
			ids[part.Kind] = part.PromptID
		}
		if ids["persona"] != "persona-captured" || ids["focus"] != "focus-captured" || ids["stage-prompt"] != "counsel-captured" {
			t.Fatalf("binding prompt IDs differ from the captured selection: %v", ids)
		}
		if _, err := DecodeExecutorRequestV8(wire); err != nil {
			t.Fatalf("ordinary captured counsel is no longer externally admissible: %v", err)
		}
	})

	t.Run("ballot injects the recorded limits over copied task keys", func(t *testing.T) {
		input := clone051BallotInput(t, captured051BallotInput(t))
		input.TaskInput = map[string]any{"finding_refs": []string{"F-001"}, "member_ballot_limits": "copied caller limits", "ballot_limit_scope": "copied_scope"}
		value, _, err := BuildFramingBallotV8(input)
		if err != nil {
			t.Fatalf("copied task keys were re-proofed instead of receiving the recorded limits: %v", err)
		}
		taskPart, ok := captured051TaskPart(value, "ballot-task:")
		if !ok {
			t.Fatal("ballot request lost its selected task part")
		}
		var task struct {
			Limits catalog.BallotLimits `json:"member_ballot_limits"`
			Scope  string               `json:"ballot_limit_scope"`
		}
		if err := json.Unmarshal(taskPart, &task); err != nil || task.Limits != input.BallotLimits || task.Scope != "whole_ballot" || bytes.Contains(taskPart, []byte("copied")) {
			t.Fatalf("recorded limits/scope were not injected over the copied keys: %s %v", taskPart, err)
		}
	})

	t.Run("ballot projects the recorded contract without static reproof", func(t *testing.T) {
		input := clone051BallotInput(t, captured051BallotInput(t))
		recordedProjection := []byte(`{"recorded":"captured generation schema, not the static catalog copy"}`)
		input.GenerationProjection.GenerationSchema = recordedProjection
		input.GenerationProjection.ProjectionRef = "captured-uncataloged-projection"
		input.GenerationProjection.CanonicalSHA256 = "sha256:" + strings.Repeat("a", 64)
		input.GenerationProjection.GenerationSchemaSHA256 = "sha256:" + strings.Repeat("b", 64)
		input.GenerationProjectionRef = contentRefForTest(recordedProjection)
		input.CanonicalSchema = []byte(`{"recorded":"captured canonical schema, not the static catalog copy"}`)
		input.CanonicalResponseContractRef = contentRefForTest(input.CanonicalSchema)
		value, _, err := BuildFramingBallotV8(input)
		if err != nil {
			t.Fatalf("recorded contract was re-proofed against the static catalog: %v", err)
		}
		projection := value.ResponseContract.GenerationProjection
		if !bytes.Equal(projection.GenerationSchema, recordedProjection) || projection.ProjectionRef != "captured-uncataloged-projection" || !bytes.Equal(value.ResponseContract.CanonicalSchema, input.CanonicalSchema) || value.GenerationProjectionRef != input.GenerationProjectionRef || value.CanonicalResponseContractRef != input.CanonicalResponseContractRef {
			t.Fatal("builder fabricated contract values instead of recording admitted bytes")
		}
	})

	t.Run("ballot projects copied prompt metadata without re-proof", func(t *testing.T) {
		input := clone051BallotInput(t, captured051BallotInput(t))
		for i := range input.Prompts {
			input.Prompts[i].OriginRef = ""
			input.Prompts[i].Content = contentRefForTest([]byte("copied prompt metadata ref"))
			input.Prompts[i].PromptCatalogRef = store.ContentRef{}
		}
		value, _, err := BuildFramingBallotV8(input)
		if err != nil {
			t.Fatalf("copied prompt metadata was re-proofed: %v", err)
		}
		if !bytes.Contains(value.RenderedRequest, input.FocusPrompt) || !bytes.Contains(value.RenderedRequest, input.ReviewPrompt) {
			t.Fatal("captured prompt bytes were not rendered from the admitted copy")
		}
		ids := map[string]string{}
		for _, part := range value.ResponseContract.ModelCallBinding.SemanticPromptParts {
			ids[part.Kind] = part.PromptID
		}
		if ids["focus"] != "focus-captured" || ids["stage-prompt"] != "ballot-captured" {
			t.Fatalf("binding prompt IDs differ from the captured selection: %v", ids)
		}
	})

	t.Run("ballot projects a copied target and fixture closure without re-proof", func(t *testing.T) {
		input := clone051BallotInput(t, captured051BallotInput(t))
		input.Target.Model = "copied-target-model"
		input.TargetCatalogSource = catalog.TargetCatalogSourceVerifiedFixture
		input.FixtureExecutionBinding = nil
		value, _, err := BuildFramingBallotV8(input)
		if err != nil {
			t.Fatalf("copied target value or fixture closure was re-proofed: %v", err)
		}
		if value.Target.Model != "copied-target-model" || value.Target.TargetRef != input.Target.TargetRef || value.ResolvedTargetRef != input.ResolvedTargetRef {
			t.Fatal("recorded target value or ref was not projected as captured")
		}
	})

	t.Run("ballot projects copied role and authority refs without re-proof", func(t *testing.T) {
		input := clone051BallotInput(t, captured051BallotInput(t))
		input.BallotRoleInstructionRef = store.ContentRef{}
		input.EffectiveReviewInstructionRef = contentRefForTest([]byte("copied effective instruction ref"))
		input.ResponseAuthority = []byte("Copied admitted response authority text.")
		input.ResponseAuthorityRef = contentRefForTest(input.ResponseAuthority)
		input.SourcePresentationContract = []byte("copied source presentation contract")
		input.SourcePresentationContractRef = contentRefForTest(input.SourcePresentationContract)
		value, _, err := BuildFramingBallotV8(input)
		if err != nil {
			t.Fatalf("copied role, authority or presentation metadata was re-proofed: %v", err)
		}
		var authorityPart []byte
		for _, part := range value.RequestSuffixParts {
			if part.Kind == PartKindResponseAuthority {
				authorityPart = part.Content
			}
		}
		if !bytes.Equal(authorityPart, input.ResponseAuthority) {
			t.Fatal("recorded response authority was not rendered exactly as captured")
		}
		if value.BallotRoleInstructionRef == nil || *value.BallotRoleInstructionRef != (store.ContentRef{}) || value.EffectiveReviewInstructionRef == nil || *value.EffectiveReviewInstructionRef != input.EffectiveReviewInstructionRef || value.ResponseAuthorityRef != input.ResponseAuthorityRef {
			t.Fatal("recorded role, effective or authority refs were not carried as captured")
		}
	})

	t.Run("counsel projects the recorded contract without static reproof", func(t *testing.T) {
		input := clone051CounselInput(t, captured051CounselInput(t))
		recordedProjection := []byte(`{"recorded":"captured counsel generation schema, not the static catalog copy"}`)
		input.GenerationProjection.GenerationSchema = recordedProjection
		input.GenerationProjection.ProjectionRef = "captured-uncataloged-counsel-projection"
		input.GenerationProjection.CanonicalSHA256 = "sha256:" + strings.Repeat("c", 64)
		input.GenerationProjection.GenerationSchemaSHA256 = "sha256:" + strings.Repeat("d", 64)
		input.GenerationProjectionRef = contentRefForTest(recordedProjection)
		input.CanonicalSchema = []byte(`{"recorded":"captured counsel canonical schema, not the static catalog copy"}`)
		input.CanonicalResponseContractRef = contentRefForTest(input.CanonicalSchema)
		value, _, err := BuildFramingCounselV8(input)
		if err != nil {
			t.Fatalf("recorded counsel contract was re-proofed against the static catalog: %v", err)
		}
		projection := value.ResponseContract.GenerationProjection
		if !bytes.Equal(projection.GenerationSchema, recordedProjection) || projection.ProjectionRef != "captured-uncataloged-counsel-projection" || !bytes.Equal(value.ResponseContract.CanonicalSchema, input.CanonicalSchema) || value.GenerationProjectionRef != input.GenerationProjectionRef || value.CanonicalResponseContractRef != input.CanonicalResponseContractRef {
			t.Fatal("builder fabricated counsel contract values instead of recording admitted bytes")
		}
	})

	t.Run("counsel projects copied prompt and role metadata without re-proof", func(t *testing.T) {
		input := clone051CounselInput(t, captured051CounselInput(t))
		for i := range input.Prompts {
			input.Prompts[i].OriginRef = ""
			input.Prompts[i].Content = contentRefForTest([]byte("copied prompt metadata ref"))
			input.Prompts[i].PromptCatalogRef = store.ContentRef{}
		}
		input.CounselRoleInstructionRef = store.ContentRef{}
		value, _, err := BuildFramingCounselV8(input)
		if err != nil {
			t.Fatalf("copied counsel prompt/role metadata was re-proofed: %v", err)
		}
		if !bytes.Contains(value.RenderedRequest, input.PersonaPrompt) || !bytes.Contains(value.RenderedRequest, input.ReviewPrompt) {
			t.Fatal("captured counsel prompts were not rendered from the admitted copy")
		}
		if value.CounselRoleInstructionRef == nil || *value.CounselRoleInstructionRef != (store.ContentRef{}) {
			t.Fatal("recorded counsel role ref was not carried as captured")
		}
	})

	t.Run("counsel projects a copied semantic answer without re-proof", func(t *testing.T) {
		input := clone051CounselInput(t, captured051CounselInput(t))
		if err := captured051AdmitCounselAnswers(t, input.TaskInput.QuestionContext); err != nil {
			t.Fatalf("ordinary semantic answer is not admissible: %v", err)
		}
		input.TaskInput.QuestionContext.Answers[0].QuestionRef = "unpresented"
		// The copy is not fresh operator input. Its first-ingress owner still
		// refuses it, which keeps this probe an admitted-copy projection case.
		if err := captured051AdmitCounselAnswers(t, input.TaskInput.QuestionContext); err == nil || !strings.Contains(err.Error(), "include unasked question") {
			t.Fatalf("fresh answer did not reach the unasked-question refusal: %v", err)
		}
		value, _, err := BuildFramingCounselV8(input)
		if err != nil {
			t.Fatalf("copied counsel answer was re-proofed: %v", err)
		}
		taskPart, ok := captured051TaskPart(value, "counsel-task:")
		rendered, marshalErr := json.Marshal(input.TaskInput)
		if !ok || marshalErr != nil || !bytes.Equal(taskPart, append(rendered, '\n')) {
			t.Fatal("recorded counsel findings/questions/answers were not rendered verbatim")
		}
	})

	t.Run("builders keep honest preparation faults", func(t *testing.T) {
		ballot := captured051BallotInput(t)
		for name, task := range map[string]any{"unencodable task": func() {}, "non-object task": []string{"F-001"}, "missing task": nil} {
			t.Run(name, func(t *testing.T) {
				input := clone051BallotInput(t, ballot)
				input.TaskInput = task
				if _, _, err := BuildFramingBallotV8(input); err == nil {
					t.Fatal("ballot accepted a task that cannot acquire the recorded limits")
				}
			})
		}
		counsel := captured051CounselInput(t)
		for name, project := range map[string]func() error{
			"unavailable ballot source": func() error {
				input := clone051BallotInput(t, ballot)
				input.Sources[0].Content = nil
				_, _, err := BuildFramingBallotV8(input)
				return err
			},
			"unavailable counsel source": func() error {
				input := clone051CounselInput(t, counsel)
				input.Sources[0].Content = nil
				_, _, err := BuildFramingCounselV8(input)
				return err
			},
		} {
			if err := project(); err == nil {
				t.Fatalf("%s: builder accepted an unavailable source as empty", name)
			}
		}
	})

	t.Run("fresh external admission still refuses invalid post-admit envelopes", func(t *testing.T) {
		ballotValue, _, err := BuildFramingBallotV8(captured051BallotInput(t))
		if err != nil {
			t.Fatal(err)
		}
		counselValue, _, err := BuildFramingCounselV8(captured051CounselInput(t))
		if err != nil {
			t.Fatal(err)
		}
		for name, value := range map[string]ExecutorRequestV8{"ballot": ballotValue, "counsel": counselValue} {
			t.Run(name, func(t *testing.T) {
				mutated := value
				mutated.Target.Model = "post-admit target disagreement"
				wire, err := json.Marshal(mutated)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := DecodeExecutorRequestV8(wire); err == nil {
					t.Fatal("external v8 decoder admitted an envelope whose copied target binding is invalid")
				}
				if err := ValidateExecutorRequestV8(mutated); err == nil {
					t.Fatal("external v8 validation admitted invalid copied bindings")
				}
			})
		}
	})
}

// captured051FramingBase builds one family-correct captured base: the actual
// canonical and generation schemas, the real projection identity/digests and
// the selected enforcement, an ordinary recorded target, and one admitted
// framing source. Unlike the older framing request tests it records the actual
// base.GenerationProjection, which native call sites already supply.
func captured051FramingBase(t *testing.T, artifactType, context, schemaName string) ReviewConstructionInputV3 {
	t.Helper()
	base := successorV7Input(t, false).ReviewConstructionInputV3
	mapping, err := catalog.GenerationContractForContext(artifactType, context)
	if err != nil {
		t.Fatal(err)
	}
	enforcement, err := catalog.GenerationEnforcementFor(base.Target, artifactType)
	if err != nil {
		t.Fatal(err)
	}
	base.ProfileID, base.FocusID = "custom", "custom"
	base.Role.Instruction, base.Role.ReviewInstruction = "Downstream framing role lens.", "Review-only lens never delivered to framing."
	base.PersonaPromptIdentity, base.FocusPromptIdentity, base.ReviewPromptIdentity = "", "", ""
	base.Sources = []PresentedSourceV2{{DurableSourceRef: "captured-framing-source-1", Alias: "specification", ArtifactRole: "specification", Content: []byte("Exact admitted framing source.\n")}}
	base.CanonicalSchema, err = productschema.Read(schemaName)
	if err != nil {
		t.Fatal(err)
	}
	base.GenerationProjection = GenerationProjection{ProjectionRef: mapping.ProjectionRef, CanonicalSHA256: "sha256:" + mapping.CanonicalSHA256, GenerationSchemaSHA256: "sha256:" + mapping.ProjectionSHA256, GenerationSchema: clone(mapping.ProjectionBytes), Enforcement: enforcement}
	base.Target.SupportedProjectionRefs = append(base.Target.SupportedProjectionRefs, mapping.ProjectionRef)
	targetBytes, err := json.Marshal(base.Target)
	if err != nil {
		t.Fatal(err)
	}
	base.ResolvedTargetRef = contentRefForTest(targetBytes)
	base.CanonicalResponseContractRef = contentRefForTest(base.CanonicalSchema)
	base.GenerationProjectionRef = contentRefForTest(mapping.ProjectionBytes)
	return base
}

func captured051Prompts(t *testing.T, kinds []catalog.PromptKind, ids []string, contents [][]byte) []catalog.CompiledPromptV3 {
	t.Helper()
	catalogRef := contentRefForTest([]byte("captured 051 prompt catalog"))
	prompts := make([]catalog.CompiledPromptV3, len(kinds))
	for i, kind := range kinds {
		origin, err := catalog.ConfigurationOriginID(i + 6)
		if err != nil {
			t.Fatal(err)
		}
		prompts[i] = catalog.CompiledPromptV3{PromptKind: kind, PromptID: ids[i], SourceClass: catalog.SemanticSourceUser, PromptCatalogRef: catalogRef, OriginRef: origin, Content: contentRefForTest(contents[i]), Bytes: clone(contents[i])}
	}
	return prompts
}

func captured051BallotInput(t *testing.T) FramingBallotConstructionInputV8 {
	t.Helper()
	base := captured051FramingBase(t, catalog.RawFindingBallotArtifactType, catalog.ContextFramingRawBallot, "raw-finding-ballot-response-v2.schema.json")
	base.PersonaPrompt = nil
	base.FocusPrompt = []byte("Selected focus criteria for the ballot.")
	base.ReviewPrompt = []byte("Select the exact captured finding ballot.")
	return FramingBallotConstructionInputV8{ReviewConstructionInputV3: base, Prompts: captured051Prompts(t, []catalog.PromptKind{catalog.PromptKindFocus, catalog.PromptKindFramingBallot}, []string{"focus-captured", "ballot-captured"}, [][]byte{base.FocusPrompt, base.ReviewPrompt}), TargetCatalogSource: catalog.TargetCatalogSourceUser, EffectiveReviewInstructionRef: contentRefForTest([]byte(base.Role.ReviewInstruction)), BallotRoleInstructionRef: contentRefForTest([]byte(base.Role.Instruction)), TaskRef: "framing-ballot-000004", TaskInput: map[string]any{"finding_refs": []string{"F-001"}}, BallotLimits: catalog.BallotLimits{MaxMajorEffortSelections: 3, MaxBoundaryAmendments: 1}}
}

func captured051CounselFinding() deliberate.FramingFinding {
	return deliberate.FramingFinding{Finding: normalize.Finding{StableFindingRef: "f-051", Lane: "blocking", CanonicalizedFields: map[string]any{}, SourcePositions: []normalize.Position{}, DuplicatePositions: []normalize.Position{}, Grounding: []normalize.Grounding{}}, EvidenceRefs: []store.ContentRef{contentRefForTest([]byte("captured finding evidence"))}, SourceRefs: []store.ContentRef{}}
}

func captured051CounselTask() CounselTaskInput {
	return CounselTaskInput{Findings: []deliberate.FramingFinding{captured051CounselFinding()}, QuestionContext: captured051CounselContext("q-051", "f-051"), PriorityLimits: map[string]int{"high": 2, "medium": 4, "low": 100}, SupportAliases: map[string]deliberate.CounselSourceLocation{}}
}

func captured051CounselContext(question, finding string) *CounselSemanticContext {
	return &CounselSemanticContext{
		Questions: []CounselSemanticQuestion{{QuestionRef: question, Text: "When should the selected verification work proceed?", Premise: "Expected evidence remains unresolved.", AskingNowReason: "The answer changes the scope Counsel should advise on.", FindingRefs: []string{finding}, SupportRefs: []deliberate.CounselSourceLocation{}, OfferedOutcomes: []deliberate.SemanticQuestionOutcome{}, Dependencies: []deliberate.SemanticQuestionDependency{}}},
		Answers:   []deliberate.SemanticTextAnswer{{QuestionRef: question, Text: "  Defer until an independent expected result is fixed.\nKeep uncertainty explicit.  "}},
	}
}

func captured051AdmitCounselAnswers(t *testing.T, context *CounselSemanticContext) error {
	t.Helper()
	schema, err := productschema.Read("framing-text-answers-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	questionnaire := contentRefForTest([]byte("captured questionnaire"))
	presented := make([]string, len(context.Questions))
	for i, question := range context.Questions {
		presented[i] = question.QuestionRef
	}
	wire, err := json.Marshal(deliberate.SemanticAnswersResponseV1{ResponseSchema: deliberate.FramingTextAnswersV1Schema, Action: "continue", QuestionnaireRef: questionnaire, Answers: context.Answers})
	if err != nil {
		t.Fatal(err)
	}
	_, err = deliberate.DecodeSemanticAnswers(wire, schema, questionnaire, presented)
	return err
}

func captured051CounselInput(t *testing.T) FramingCounselConstructionInputV8 {
	t.Helper()
	base := captured051FramingBase(t, catalog.ProblemCounselArtifactType, catalog.ContextProblemCounsel, "problem-counsel-v2.schema.json")
	base.PersonaPrompt = []byte("Captured counsel persona prompt.")
	base.FocusPrompt = []byte("Captured counsel focus prompt.")
	base.ReviewPrompt = []byte("Captured counsel stage prompt.")
	return FramingCounselConstructionInputV8{ReviewConstructionInputV3: base, Prompts: captured051Prompts(t, []catalog.PromptKind{catalog.PromptKindPersona, catalog.PromptKindFocus, catalog.PromptKindFramingCounsel}, []string{"persona-captured", "focus-captured", "counsel-captured"}, [][]byte{base.PersonaPrompt, base.FocusPrompt, base.ReviewPrompt}), TargetCatalogSource: catalog.TargetCatalogSourceUser, EffectiveReviewInstructionRef: contentRefForTest([]byte(base.Role.ReviewInstruction)), CounselRoleInstructionRef: contentRefForTest([]byte(base.Role.Instruction)), TaskRef: "counsel-000001", TaskInput: captured051CounselTask()}
}

// captured051AssertContract reports that the envelope carries exactly the
// recorded canonical schema, generation projection, enforcement, authority and
// frame identity from the captured construction input.
func captured051AssertContract(t *testing.T, value ExecutorRequestV8, base ReviewConstructionInputV3) {
	t.Helper()
	if value.ProfileID != base.ProfileID || value.FocusID != base.FocusID || value.RoleID != base.Role.RoleID || value.Target.TargetRef != base.Target.TargetRef || value.Target.Model != base.Target.Model || value.ResolvedTargetRef != base.ResolvedTargetRef {
		t.Fatal("envelope frame identity or target differs from the captured selection")
	}
	if value.ResponseContract.ToolName != SubmitToolName || !bytes.Equal(value.ResponseContract.CanonicalSchema, base.CanonicalSchema) {
		t.Fatal("response contract differs from the recorded canonical schema and authority")
	}
	projection := value.ResponseContract.GenerationProjection
	if projection.ProjectionRef != base.GenerationProjection.ProjectionRef || projection.CanonicalSHA256 != base.GenerationProjection.CanonicalSHA256 || projection.GenerationSchemaSHA256 != base.GenerationProjection.GenerationSchemaSHA256 || projection.Enforcement != base.GenerationProjection.Enforcement || !bytes.Equal(projection.GenerationSchema, base.GenerationProjection.GenerationSchema) {
		t.Fatal("generation projection or enforcement differs from the recorded capture")
	}
	if value.CanonicalResponseContractRef != base.CanonicalResponseContractRef || value.GenerationProjectionRef != base.GenerationProjectionRef || value.ResponseAuthorityRef != base.ResponseAuthorityRef {
		t.Fatal("recorded contract refs were not carried on the envelope")
	}
}

func captured051TaskPart(value ExecutorRequestV8, prefix string) ([]byte, bool) {
	for _, part := range value.RequestSuffixParts {
		if part.Kind == PartKindSourceContent && strings.HasPrefix(part.PartRef, prefix) {
			return part.Content, true
		}
	}
	return nil, false
}

func clone051Target(t *testing.T, target catalog.ResolvedTarget) catalog.ResolvedTarget {
	t.Helper()
	data, err := json.Marshal(target)
	if err != nil {
		t.Fatal(err)
	}
	var out catalog.ResolvedTarget
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// clone051Base deep-copies the captured construction base so each probe owns
// its copy of admitted values before intentionally changing copied metadata.
func clone051Base(t *testing.T, base ReviewConstructionInputV3) ReviewConstructionInputV3 {
	t.Helper()
	out := base
	out.PersonaPrompt, out.FocusPrompt, out.ReviewPrompt = clone(base.PersonaPrompt), clone(base.FocusPrompt), clone(base.ReviewPrompt)
	out.CanonicalSchema = clone(base.CanonicalSchema)
	out.GenerationProjection = base.GenerationProjection
	out.GenerationProjection.GenerationSchema = clone(base.GenerationProjection.GenerationSchema)
	out.ResponseAuthority = clone(base.ResponseAuthority)
	out.SourcePresentationContract = clone(base.SourcePresentationContract)
	out.Sources = make([]PresentedSourceV2, len(base.Sources))
	for i, source := range base.Sources {
		out.Sources[i] = source
		out.Sources[i].Content = clone(source.Content)
	}
	out.ConstructionInputRefs = append([]ArtifactRef{}, base.ConstructionInputRefs...)
	out.ManagedMemberRefs = append([]store.ContentRef{}, base.ManagedMemberRefs...)
	out.Target = clone051Target(t, base.Target)
	return out
}

func clone051Prompts(prompts []catalog.CompiledPromptV3) []catalog.CompiledPromptV3 {
	out := make([]catalog.CompiledPromptV3, len(prompts))
	for i, prompt := range prompts {
		prompt.Bytes = clone(prompt.Bytes)
		out[i] = prompt
	}
	return out
}

func clone051CounselTask(task CounselTaskInput) CounselTaskInput {
	out := task
	out.Findings = append([]deliberate.FramingFinding{}, task.Findings...)
	if task.QuestionContext != nil {
		context := *task.QuestionContext
		context.Questions = append([]CounselSemanticQuestion{}, task.QuestionContext.Questions...)
		context.Answers = append([]deliberate.SemanticTextAnswer{}, task.QuestionContext.Answers...)
		out.QuestionContext = &context
	}
	return out
}

func clone051BallotInput(t *testing.T, in FramingBallotConstructionInputV8) FramingBallotConstructionInputV8 {
	t.Helper()
	out := in
	out.ReviewConstructionInputV3 = clone051Base(t, in.ReviewConstructionInputV3)
	out.Prompts = clone051Prompts(in.Prompts)
	return out
}

func clone051CounselInput(t *testing.T, in FramingCounselConstructionInputV8) FramingCounselConstructionInputV8 {
	t.Helper()
	out := in
	out.ReviewConstructionInputV3 = clone051Base(t, in.ReviewConstructionInputV3)
	out.Prompts = clone051Prompts(in.Prompts)
	out.TaskInput = clone051CounselTask(in.TaskInput)
	return out
}
