package request

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func Test051QuestionRequestContext(t *testing.T) {
	base := captured051FramingBase(t, catalog.SemanticQuestionsArtifactType, catalog.ContextSemanticQuestions, "semantic-framing-questions-v1.schema.json")
	components := []PromptComponent{{Kind: "focus", Identity: "focus-captured", Content: base.FocusPrompt}, {Kind: "stage-prompt", Identity: "questions-captured", Content: base.ReviewPrompt}, {Kind: "response-authority", Identity: "submit-chorus-result-authority.v1", Content: base.ResponseAuthority}}
	static, err := catalog.ModelCallContractForArtifact(catalog.ContextSemanticQuestions, catalog.SemanticQuestionsArtifactType)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := projectModelCallBinding(catalog.ContextSemanticQuestions, static, components, catalog.ModelCallContextBindingSchemaV3)
	if err != nil {
		t.Fatal(err)
	}
	contract := responseContract(catalog.SemanticQuestionsArtifactType, ProjectCapturedModelResponseContractV8(base.CanonicalSchema, base.GenerationProjection, base.ResponseAuthority))
	contract.ModelCallBinding = &binding
	provenance := contentRefForTest([]byte(base.Role.EffectiveReviewInstruction()))
	value := ExecutorRequestV8{SchemaVersion: 8, RequestSchema: ExecutorRequestSchemaV8, ProfileID: base.ProfileID, FocusID: base.FocusID, RoleID: base.Role.RoleID, AssignmentRef: base.AssignmentRef, AssignmentDecisionRef: base.AssignmentDecisionRef, ConstructionInputRefs: base.ConstructionInputRefs, Target: base.Target, ResolvedTargetRef: base.ResolvedTargetRef, ResponseContract: contract, ConfigurationResolutionRef: base.ConfigurationResolutionRef, CanonicalResponseContractRef: base.CanonicalResponseContractRef, GenerationProjectionRef: base.GenerationProjectionRef, ResponseAuthorityRef: base.ResponseAuthorityRef, EffectiveReviewInstructionRef: &provenance,
		ReusablePrefixParts: []PartV2{{Kind: PartKindFocus, PartRef: "focus", Content: base.FocusPrompt}, {Kind: PartKindReview, PartRef: "question-generation-stage-prompt", Content: base.ReviewPrompt}},
		RequestSuffixParts:  []PartV2{{Kind: PartKindSourceContent, PartRef: "question-generation-task:question-001", Content: []byte("{\"findings\":[],\"ballots\":[],\"support_aliases\":{}}\n")}, {Kind: PartKindResponseAuthority, PartRef: "response-authority", Content: base.ResponseAuthority}}, SourceAliases: []SourceAlias{}, Sources: []Source{}}
	bindSemanticPartIdentities(&value, components)
	for _, p := range value.ReusablePrefixParts {
		value.RenderedReusablePrefix = append(value.RenderedReusablePrefix, p.Content...)
	}
	value.RenderedRequest = append(value.RenderedRequest, value.RenderedReusablePrefix...)
	for _, p := range value.RequestSuffixParts {
		value.RenderedRequest = append(value.RenderedRequest, p.Content...)
	}
	wire, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeExecutorRequestV8(wire); err != nil {
		t.Fatalf("fresh persona-neutral question envelope: %v", err)
	}
	shape, err := productschema.Read("executor-request-v8.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := responsecontract.Validate(shape, wire); err != nil {
		t.Fatalf("source-empty envelope representation: %v", err)
	}
}

func Test051QuestionRequestCurrentCounselContract(t *testing.T) {
	value, wire, err := BuildFramingCounselV8(captured051CounselInput(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeExecutorRequestV8(wire); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"executor-request-v8.schema.json", "model-call-context-binding-v3.schema.json"} {
		t.Run(name, func(t *testing.T) {
			shape, err := productschema.Read(name)
			if err != nil {
				t.Fatal(err)
			}
			body := wire
			if strings.HasPrefix(name, "model-call") {
				body, err = json.Marshal(value.ResponseContract.ModelCallBinding)
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err := responsecontract.Validate(shape, body); err != nil {
				t.Fatalf("current Counsel wire: %v", err)
			}
		})
	}
}

func questionInput051(t *testing.T) SemanticQuestionsConstructionInputV8 {
	t.Helper()
	base := captured051FramingBase(t, catalog.SemanticQuestionsArtifactType, catalog.ContextSemanticQuestions, "semantic-framing-questions-v1.schema.json")
	base.PersonaPrompt = []byte("DONOR PERSONA MUST STAY INACTIVE")
	base.Role.Instruction = "DONOR DOWNSTREAM INSTRUCTION MUST STAY INACTIVE"
	base.Role.ReviewInstruction = "DONOR REVIEW INSTRUCTION MUST STAY INACTIVE"
	base.FocusPrompt = []byte("Captured selected focus.")
	base.ReviewPrompt = []byte("Captured consequential-question task instruction.")
	base.Sources = []PresentedSourceV2{}
	for i, role := range []string{"spec", "plan", "constitution", "operator-attachment-base64"} {
		base.Sources = append(base.Sources, PresentedSourceV2{DurableSourceRef: "durable-" + role, Alias: role, ArtifactRole: role, Content: []byte("Captured " + role + " Ω source " + string(rune('a'+i)) + ".\n")})
	}
	base.Sources[3].Content = []byte("base64:AP/OqQo=")
	findings := []deliberate.FramingFinding{captured051CounselFinding(), captured051CounselFinding()}
	findings[1].Finding.StableFindingRef = "second-finding"
	ballots := []SemanticQuestionsBallotInput{}
	for i, role := range []string{"systems_architect", "product_manager"} {
		ballots = append(ballots, SemanticQuestionsBallotInput{Alias: "ballot:" + role, RoleRef: role, BallotRef: contentRefForTest([]byte("original " + role)), Response: deliberate.RawFindingBallotResponse{Judgments: []deliberate.RawFindingJudgment{
			{FindingRef: "f-051", Disposition: "build", MajorEffort: i == 0, Rationale: role + " original reasoning and qualification", Amendments: []deliberate.FindingBoundaryAmendment{{Statement: role + " boundary", Rationale: "independent concern", FindingRefs: []string{"f-051", "second-finding"}}}},
			{FindingRef: "second-finding", Disposition: "defer", MajorEffort: false, Rationale: role + " uncertain supporting evidence", Amendments: []deliberate.FindingBoundaryAmendment{}},
		}}})
	}
	return SemanticQuestionsConstructionInputV8{ReviewConstructionInputV3: base, Prompts: captured051Prompts(t, []catalog.PromptKind{catalog.PromptKindFocus, catalog.PromptKindFramingQuestionGeneration}, []string{"focus-captured", "questions-captured"}, [][]byte{base.FocusPrompt, base.ReviewPrompt}), EffectiveReviewInstructionRef: contentRefForTest([]byte(base.Role.ReviewInstruction)), TaskRef: "question-001", TaskInput: SemanticQuestionsTaskInput{Findings: findings, Ballots: ballots, SupportAliases: map[string]deliberate.CounselSourceLocation{"source:spec": {ContentRef: contentRefForTest(base.Sources[0].Content)}, "finding:f-051": {ContentRef: contentRefForTest([]byte("selected input")), Pointer: "/findings/0"}}}}
}

func Test051QuestionRequestProjection(t *testing.T) {
	t.Run("complete packet and isolated instructions", func(t *testing.T) {
		input := questionInput051(t)
		before, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		value, wire, err := BuildSemanticQuestionsV8(input)
		if err != nil {
			t.Fatal(err)
		}
		after, err := json.Marshal(input)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("constructor mutated caller input")
		}
		captured051AssertContract(t, value, input.ReviewConstructionInputV3)
		if value.ResponseContract.ArtifactType != catalog.SemanticQuestionsArtifactType || value.ResponseContract.ModelCallBinding.ContextRef != catalog.ContextSemanticQuestions || value.EffectiveReviewInstructionRef == nil || *value.EffectiveReviewInstructionRef != input.EffectiveReviewInstructionRef || value.CounselRoleInstructionRef != nil || value.BallotRoleInstructionRef != nil || value.OptionsRoleInstructionRef != nil {
			t.Fatal("question identity or instruction provenance differs")
		}
		for _, b := range [][]byte{input.PersonaPrompt, []byte(input.Role.Instruction), []byte(input.Role.ReviewInstruction)} {
			if bytes.Contains(value.RenderedRequest, b) {
				t.Fatalf("donor instruction became active: %s", b)
			}
		}
		for _, b := range [][]byte{input.FocusPrompt, input.ReviewPrompt, input.ResponseAuthority} {
			if !bytes.Contains(value.RenderedRequest, b) {
				t.Fatalf("missing captured instruction: %s", b)
			}
		}
		parts := value.ResponseContract.ModelCallBinding.SemanticPromptParts
		if len(parts) != 3 || parts[0].Kind != "focus" || parts[0].PromptID != "focus-captured" || parts[1].Kind != "stage-prompt" || parts[1].PromptID != "questions-captured" || parts[2].Kind != "response-authority" {
			t.Fatalf("active semantic parts: %+v", parts)
		}
		raw, ok := captured051TaskPart(value, "question-generation-task:")
		want, err := json.Marshal(input.TaskInput)
		if err != nil || !ok || !bytes.Equal(raw, append(want, '\n')) {
			t.Fatal("complete findings/ballot order, reasoning, amendments or aliases changed")
		}
		var task map[string]json.RawMessage
		if err := json.Unmarshal(raw, &task); err != nil || len(task) != 3 || task["findings"] == nil || task["ballots"] == nil || task["support_aliases"] == nil {
			t.Fatal("question packet gained answers or a generation quota")
		}
		if len(value.Sources) != 4 || len(value.SourceAliases) != 4 {
			t.Fatal("source inventory changed")
		}
		for i, source := range input.Sources {
			if value.Sources[i].SourceRef != source.DurableSourceRef || value.SourceAliases[i].Alias != source.Alias || value.Sources[i].ArtifactRole != source.ArtifactRole || !bytes.Equal(value.Sources[i].Content, source.Content) || !bytes.Contains(value.RenderedRequest, source.Content) {
				t.Fatalf("source %d changed", i)
			}
		}
		bindings := input.TaskInput.BallotBindings()
		if len(bindings) != 2 {
			t.Fatal("ballot binding inventory changed")
		}
		for _, ballot := range input.TaskInput.Ballots {
			if bindings[ballot.Alias] != (deliberate.SemanticQuestionBallotBinding{RoleRef: ballot.RoleRef, ContentRef: ballot.BallotRef}) {
				t.Fatal("ballot alias owner/ref changed")
			}
		}
		delete(bindings, input.TaskInput.Ballots[0].Alias)
		if len(input.TaskInput.BallotBindings()) != 2 {
			t.Fatal("returned alias map mutates packet")
		}
		if _, err := DecodeExecutorRequestV8(wire); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"executor-request-v8.schema.json", "model-call-context-binding-v3.schema.json"} {
			shape, err := productschema.Read(name)
			if err != nil {
				t.Fatal(err)
			}
			body := wire
			if strings.HasPrefix(name, "model-call") {
				body, err = json.Marshal(value.ResponseContract.ModelCallBinding)
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err := responsecontract.Validate(shape, body); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
	})
	for name, mutate := range map[string]func(*SemanticQuestionsConstructionInputV8){
		"captured schema and projection": func(v *SemanticQuestionsConstructionInputV8) {
			v.CanonicalSchema = []byte(`{"captured":"different canonical bytes"}`)
			v.GenerationProjection.GenerationSchema = []byte(`{"captured":"different projection bytes"}`)
			v.GenerationProjection.ProjectionRef = "recorded-local-projection"
		},
		"captured prompt metadata": func(v *SemanticQuestionsConstructionInputV8) {
			for i := range v.Prompts {
				v.Prompts[i].OriginRef = ""
				v.Prompts[i].PromptCatalogRef = store.ContentRef{}
				v.Prompts[i].Content = store.ContentRef{}
				v.Prompts[i].Bytes = []byte("unused copied metadata")
			}
		},
		"captured target and fixture": func(v *SemanticQuestionsConstructionInputV8) {
			v.Target.Model = "recorded changed target"
			v.Target.SupportedProjectionRefs = nil
			v.FixtureExecutionBinding = &catalog.FixtureExecutionBindingV1{}
		},
		"captured task values": func(v *SemanticQuestionsConstructionInputV8) {
			v.TaskInput.Findings[0].Finding.StableFindingRef = "copied foreign finding"
			v.TaskInput.Ballots[0].Response.Judgments[0].Disposition = "copied disposition"
			v.TaskInput.Ballots[0].RoleRef = "copied role"
		},
		"freshness": func(v *SemanticQuestionsConstructionInputV8) {
			v.FreshInvocation = &FreshInvocation{FreshnessRef: "recorded-interaction:assignment", CacheRead: false}
		},
	} {
		t.Run(name, func(t *testing.T) {
			input := questionInput051(t)
			mutate(&input)
			value, wire, err := BuildSemanticQuestionsV8(input)
			if err != nil {
				t.Fatalf("captured operands re-admitted: %v", err)
			}
			captured051AssertContract(t, value, input.ReviewConstructionInputV3)
			if !reflect.DeepEqual(value.Target, input.Target) || !reflect.DeepEqual(value.FixtureExecutionBinding, input.FixtureExecutionBinding) || !reflect.DeepEqual(value.FreshInvocation, input.FreshInvocation) {
				t.Fatal("captured target/fixture/freshness changed")
			}
			want, err := json.Marshal(input.TaskInput)
			if err != nil {
				t.Fatal(err)
			}
			got, ok := captured051TaskPart(value, "question-generation-task:")
			if !ok || !bytes.Equal(got, append(want, '\n')) {
				t.Fatal("captured task changed")
			}
			read, err := DecodeCapturedExecutorRequestV8(wire)
			if err != nil || !bytes.Equal(read.RenderedRequest, value.RenderedRequest) {
				t.Fatalf("captured readback re-admitted operands: %v", err)
			}
		})
	}
	t.Run("genuine task JSON error", func(t *testing.T) {
		input := questionInput051(t)
		input.TaskInput.Findings[0].Finding.CanonicalizedFields["bad"] = func() {}
		if _, _, err := BuildSemanticQuestionsV8(input); err == nil {
			t.Fatal("unencodable task accepted")
		}
	})
	t.Run("unavailable source differs from empty", func(t *testing.T) {
		input := questionInput051(t)
		input.Sources[0].Content = nil
		if _, _, err := BuildSemanticQuestionsV8(input); err == nil {
			t.Fatal("unavailable source accepted")
		}
		input.Sources[0].Content = []byte{}
		if _, _, err := BuildSemanticQuestionsV8(input); err != nil {
			t.Fatalf("empty captured source refused: %v", err)
		}
	})
}

func Test051QuestionRequestFreshBoundary(t *testing.T) {
	for name, mutate := range map[string]func(*ExecutorRequestV8){
		"ballot role ref":  func(v *ExecutorRequestV8) { r := contentRefForTest([]byte("donor")); v.BallotRoleInstructionRef = &r },
		"counsel role ref": func(v *ExecutorRequestV8) { r := contentRefForTest([]byte("donor")); v.CounselRoleInstructionRef = &r },
		"options role ref": func(v *ExecutorRequestV8) { r := contentRefForTest([]byte("donor")); v.OptionsRoleInstructionRef = &r },
		"donor persona part": func(v *ExecutorRequestV8) {
			v.ReusablePrefixParts = append(v.ReusablePrefixParts, PartV2{Kind: PartKindPersona, PartRef: "persona", Content: []byte("donor")})
		},
		"donor role instruction part": func(v *ExecutorRequestV8) {
			v.RequestSuffixParts = append([]PartV2{v.RequestSuffixParts[0], {Kind: PartKindRoleInstruction, PartRef: "donor-role", Content: []byte("donor")}}, v.RequestSuffixParts[1:]...)
		},
		"donor Review prompt kind": func(v *ExecutorRequestV8) {
			v.ResponseContract.ModelCallBinding.SemanticPromptParts[1].Kind = "profile-review"
		},
		"wrong task slot":  func(v *ExecutorRequestV8) { v.RequestSuffixParts[0].PartRef = "counsel-task:wrong" },
		"broken task JSON": func(v *ExecutorRequestV8) { v.RequestSuffixParts[0].Content = []byte("{") },
	} {
		t.Run(name, func(t *testing.T) {
			value, wire, err := BuildSemanticQuestionsV8(questionInput051(t))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = DecodeExecutorRequestV8(wire); err != nil {
				t.Fatalf("positive seed: %v", err)
			}
			mutate(&value)
			value.RenderedReusablePrefix = nil
			for _, p := range value.ReusablePrefixParts {
				value.RenderedReusablePrefix = append(value.RenderedReusablePrefix, p.Content...)
			}
			value.RenderedRequest = append([]byte{}, value.RenderedReusablePrefix...)
			for _, p := range value.RequestSuffixParts {
				value.RenderedRequest = append(value.RenderedRequest, p.Content...)
			}
			wire, err = json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = DecodeExecutorRequestV8(wire); err == nil {
				t.Fatal("fresh external question wire admitted foreign/malformed layout")
			}
			if name != "broken task JSON" {
				shape, err := productschema.Read("executor-request-v8.schema.json")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := responsecontract.Validate(shape, wire); err == nil {
					t.Fatal("external schema admitted foreign instruction/layout")
				}
			}
			if name == "donor Review prompt kind" {
				shape, err := productschema.Read("model-call-context-binding-v3.schema.json")
				if err != nil {
					t.Fatal(err)
				}
				binding, err := json.Marshal(value.ResponseContract.ModelCallBinding)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := responsecontract.Validate(shape, binding); err == nil {
					t.Fatal("standalone binding schema admitted donor Review prompt kind")
				}
			}
			if _, err = DecodeCapturedExecutorRequestV8(wire); err != nil {
				t.Fatalf("captured reader became another admission engine: %v", err)
			}
		})
	}
}
