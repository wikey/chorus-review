package request

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/responsecontract"
	productschema "github.com/wikey/chorus-review/schemas"
)

func TestRawFindingBallotV8CapturedRoleAndSelectedEvidence(t *testing.T) {
	base := successorV7Input(t, false).ReviewConstructionInputV3
	base.ProfileID, base.FocusID = "custom", "custom"
	base.Role.Instruction, base.Role.ReviewInstruction = "Independent ballot lens.", "Different Review-only lens."
	base.PersonaPromptIdentity, base.FocusPromptIdentity, base.ReviewPromptIdentity = "", "", ""
	base.PersonaPrompt = nil
	base.FocusPrompt = []byte("Selected focus criteria.")
	base.ReviewPrompt = []byte("Select an independent finding ballot.")
	base.Sources = []PresentedSourceV2{{DurableSourceRef: "captured-source-1", Alias: "specification", ArtifactRole: "specification", Content: []byte("Exact selected plan source.\n")}}
	base.CanonicalSchema, _ = productschema.Read("raw-finding-ballot-response-v2.schema.json")
	base.Target.SupportedProjectionRefs = append(base.Target.SupportedProjectionRefs, "raw-finding-ballot-response-v2-shared")
	targetBytes, _ := json.Marshal(base.Target)
	base.ResolvedTargetRef = contentRefForTest(targetBytes)
	base.CanonicalResponseContractRef = contentRefForTest(base.CanonicalSchema)
	projection, _ := productschema.Read("generation/raw-finding-ballot-response-v2.shared.schema.json")
	base.GenerationProjectionRef = contentRefForTest(projection)
	base.GenerationProjection = GenerationProjection{ProjectionRef: catalog.RawFindingBallotProjectionRef, CanonicalSHA256: base.CanonicalResponseContractRef.BlobRef, GenerationSchemaSHA256: base.GenerationProjectionRef.BlobRef, GenerationSchema: projection, Enforcement: catalog.EnforcementSubmissionTool}
	catalogRef := contentRefForTest([]byte("captured ballot prompt catalog"))
	prompts := []catalog.CompiledPromptV3{}
	for i, item := range []struct {
		kind    catalog.PromptKind
		id      string
		content []byte
	}{{catalog.PromptKindFocus, "focus-captured", base.FocusPrompt}, {catalog.PromptKindFramingBallot, "ballot-captured", base.ReviewPrompt}} {
		origin, e := catalog.ConfigurationOriginID(i + 6)
		if e != nil {
			t.Fatal(e)
		}
		prompts = append(prompts, catalog.CompiledPromptV3{PromptKind: item.kind, PromptID: item.id, SourceClass: catalog.SemanticSourceUser, PromptCatalogRef: catalogRef, OriginRef: origin, Content: contentRefForTest(item.content), Bytes: append([]byte{}, item.content...)})
	}
	input := FramingBallotConstructionInputV8{ReviewConstructionInputV3: base, Prompts: prompts, TargetCatalogSource: catalog.TargetCatalogSourceUser, EffectiveReviewInstructionRef: contentRefForTest([]byte(base.Role.ReviewInstruction)), BallotRoleInstructionRef: contentRefForTest([]byte(base.Role.Instruction)), TaskRef: "framing-ballot-000004", TaskInput: map[string]any{"finding_refs": []string{"F-001"}}, BallotLimits: catalog.BallotLimits{MaxMajorEffortSelections: 2, MaxBoundaryAmendments: 1}}
	value, wire, e := BuildFramingBallotV8(input)
	if e != nil {
		t.Fatal(e)
	}
	if value.SchemaVersion != 8 || value.ResponseContract.ModelCallBinding.ContextRef != "framing_ballot.v2" || !bytes.Contains(value.RenderedRequest, base.Sources[0].Content) || !bytes.Contains(value.RenderedRequest, base.FocusPrompt) || !bytes.Contains(value.RenderedRequest, base.ReviewPrompt) || !bytes.Contains(value.RenderedRequest, []byte(base.Role.Instruction)) || bytes.Contains(value.RenderedRequest, []byte(base.Role.ReviewInstruction)) {
		t.Fatal("ballot request lost selected exact bytes or reused Review authority")
	}
	if _, e = DecodeExecutorRequestV8(wire); e != nil {
		t.Fatalf("ballot request reader: %v", e)
	}
	for _, schema := range []string{"model-call-context-binding-v3.schema.json", "executor-request-v8.schema.json"} {
		shape, err := productschema.Read(schema)
		if err != nil {
			t.Fatal(err)
		}
		encoded := wire
		if schema == "model-call-context-binding-v3.schema.json" {
			encoded, _ = json.Marshal(value.ResponseContract.ModelCallBinding)
		}
		if _, err = responsecontract.Validate(shape, encoded); err != nil {
			t.Fatalf("%s: %v", schema, err)
		}
	}
	for _, limits := range []catalog.BallotLimits{{}, {MaxBoundaryAmendments: 1}, {MaxMajorEffortSelections: 2, MaxBoundaryAmendments: 1}, {MaxMajorEffortSelections: 7, MaxBoundaryAmendments: 1}} {
		bounded := input
		bounded.BallotLimits = limits
		captured, encoded, err := BuildFramingBallotV8(bounded)
		if err != nil {
			t.Fatal(err)
		}
		var task struct {
			Limits *catalog.BallotLimits `json:"member_ballot_limits"`
			Scope  string                `json:"ballot_limit_scope"`
		}
		part := captured.RequestSuffixParts[1]
		if err = json.Unmarshal(part.Content, &task); err != nil || task.Limits == nil || *task.Limits != limits || task.Scope != "whole_ballot" || !bytes.Contains(captured.RenderedRequest, part.Content) {
			t.Fatalf("captured task/rendering differs from limits %+v: %s %v", limits, part.Content, err)
		}
		if _, err = DecodeExecutorRequestV8(encoded); err != nil {
			t.Fatal(err)
		}
	}
	previous := value
	previous.RequestSuffixParts = append([]PartV2{}, value.RequestSuffixParts...)
	var priorTask map[string]json.RawMessage
	if err := json.Unmarshal(previous.RequestSuffixParts[1].Content, &priorTask); err != nil {
		t.Fatal(err)
	}
	delete(priorTask, "member_ballot_limits")
	delete(priorTask, "ballot_limit_scope")
	priorBytes, _ := json.Marshal(priorTask)
	previous.RequestSuffixParts[1].Content = append(priorBytes, '\n')
	previous.RenderedRequest = append([]byte{}, previous.RenderedReusablePrefix...)
	for _, part := range previous.RequestSuffixParts {
		previous.RenderedRequest = append(previous.RenderedRequest, part.Content...)
	}
	priorWire, _ := json.Marshal(previous)
	decoded, err := DecodeExecutorRequestV8(priorWire)
	if err != nil || !bytes.Equal(decoded.RenderedRequest, previous.RenderedRequest) || bytes.Contains(decoded.RequestSuffixParts[1].Content, []byte("member_ballot_limits")) {
		t.Fatalf("reader rewrote or refused a previously captured task: %v", err)
	}
	for _, key := range []string{"member_ballot_limits", "ballot_limit_scope"} {
		overridden := input
		overridden.TaskInput = map[string]any{key: "caller override"}
		projected, _, err := BuildFramingBallotV8(overridden)
		if err != nil {
			t.Fatal(err)
		}
		var task struct {
			Limits catalog.BallotLimits `json:"member_ballot_limits"`
			Scope  string               `json:"ballot_limit_scope"`
		}
		if err = json.Unmarshal(projected.RequestSuffixParts[1].Content, &task); err != nil || task.Limits != input.BallotLimits || task.Scope != "whole_ballot" {
			t.Fatalf("recorded limits/scope lost to copied %s: %+v %v", key, task, err)
		}
	}
	wrong := input
	wrong.BallotRoleInstructionRef = contentRefForTest([]byte(base.Role.ReviewInstruction))
	_, wrongWire, e := BuildFramingBallotV8(wrong)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = DecodeExecutorRequestV8(wrongWire); e == nil {
		t.Fatal("fresh external envelope admitted the wrong role binding")
	}
	wrong = input
	wrong.Prompts = append([]catalog.CompiledPromptV3{}, input.Prompts...)
	wrong.Prompts[1].Bytes = []byte("unused copied ballot prompt")
	_, copiedWire, e := BuildFramingBallotV8(wrong)
	if e != nil || !bytes.Equal(copiedWire, wire) {
		t.Fatalf("copied prompt metadata changed captured rendering: %v", e)
	}
}

func TestReviewV8RawIDAndContextBinding(t *testing.T) {
	predecessor := successorV7Input(t, false)
	base := predecessor.ReviewConstructionInputV3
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
		{catalog.PromptKindFocus, "focus-edited", base.FocusPrompt},
		{catalog.PromptKindPersona, "persona-edited", base.PersonaPrompt},
		{catalog.PromptKindReview, "review-edited", base.ReviewPrompt},
	} {
		originID, err := catalog.ConfigurationOriginID(i + 6)
		if err != nil {
			t.Fatal(err)
		}
		prompts = append(prompts, catalog.CompiledPromptV3{PromptKind: cell.kind, PromptID: cell.id, SourceClass: catalog.SemanticSourceUser, PromptCatalogRef: catalogRef, OriginRef: originID, Content: contentRefForTest(cell.data), Bytes: append([]byte{}, cell.data...)})
	}
	input := ReviewConstructionInputV8{ReviewConstructionInputV3: base, Prompts: prompts, TargetCatalogSource: catalog.TargetCatalogSourceUser, EffectiveReviewInstructionRef: ref}
	value, canonical, err := BuildForRoleV8(input)
	if err != nil {
		t.Fatal(err)
	}
	if value.RequestSchema != ExecutorRequestSchemaV8 || value.SchemaVersion != 8 || value.ResponseContract.ModelCallBinding == nil || value.ResponseContract.ModelCallBinding.BindingSchema != catalog.ModelCallContextBindingSchemaV3 {
		t.Fatalf("v8/v3 identity absent: %+v", value)
	}
	binding := value.ResponseContract.ModelCallBinding
	if binding.SemanticPromptParts[0].PromptID != "persona-edited" || binding.SemanticPromptParts[0].Identity != "" || binding.SemanticPromptParts[2].PromptID != "" || !bytes.Contains(value.RenderedRequest, []byte(base.Role.ReviewInstruction)) || bytes.Contains(value.RenderedRequest, []byte(base.Role.Instruction)) {
		t.Fatalf("raw ID or effective Review override lost: %+v", binding)
	}
	decoded, err := DecodeExecutorRequestV8(canonical)
	if err != nil || decoded.ResponseContract.ModelCallBinding.SemanticPromptRef != binding.SemanticPromptRef {
		t.Fatalf("typed request round-trip: %v", err)
	}
	shape, err := productschema.Read("executor-request-v8.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := responsecontract.Validate(shape, canonical); err != nil {
		t.Fatalf("request v8 schema: %v", err)
	}
	bindingBytes, err := json.Marshal(binding)
	if err != nil {
		t.Fatal(err)
	}
	bindingShape, err := productschema.Read("model-call-context-binding-v3.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := responsecontract.Validate(bindingShape, bindingBytes); err != nil {
		t.Fatalf("binding v3 schema: %v", err)
	}

	clientChanged := input
	clientChanged.Target.Client.Limits.TimeoutMS++
	clientChanged.Target.ClientProfileSHA256, err = inference.ProfileDigest(clientChanged.Target.Client)
	if err != nil {
		t.Fatal(err)
	}
	changedTargetBytes, err := json.Marshal(clientChanged.Target)
	if err != nil {
		t.Fatal(err)
	}
	clientChanged.ResolvedTargetRef = contentRefForTest(changedTargetBytes)
	if _, changed, err := BuildForRoleV8(clientChanged); err != nil || bytes.Equal(changed, canonical) {
		t.Fatalf("current V8 request lost client-profile identity: %v", err)
	}
	// A non-executed structural sentinel detects policy re-admission in the
	// builder and validating captured reader. It is not a catalog admission.
	sentinel := input
	sentinel.Target.Client.Limits.TimeoutMS = 3600001
	sentinel.Target.Client.Limits.TermGraceMS = 0
	sentinel.Target.ClientProfileSHA256, err = inference.ProfileDigest(sentinel.Target.Client)
	if err != nil {
		t.Fatal(err)
	}
	sentinelTarget, err := json.Marshal(sentinel.Target)
	if err != nil {
		t.Fatal(err)
	}
	sentinel.ResolvedTargetRef = contentRefForTest(sentinelTarget)
	built, sentinelWire, err := BuildForRoleV8(sentinel)
	if err != nil {
		t.Fatalf("builder re-admitted captured limits: %v", err)
	}
	readBack, err := DecodeExecutorRequestV8(sentinelWire)
	if err != nil || readBack.Target.Client.Limits != sentinel.Target.Client.Limits || built.Target.Client.Limits != sentinel.Target.Client.Limits {
		t.Fatalf("validating reader changed captured limits: %v", err)
	}
	other := input
	other.Prompts = append([]catalog.CompiledPromptV3{}, input.Prompts...)
	other.Prompts[2].PromptID = "review-other-id"
	changed, changedBytes, err := BuildForRoleV8(other)
	if err != nil || bytes.Equal(changedBytes, canonical) || changed.ResponseContract.ModelCallBinding.SemanticPromptRef == binding.SemanticPromptRef || !bytes.Equal(changed.RenderedRequest, value.RenderedRequest) {
		t.Fatalf("equal-byte raw IDs collapsed: %v", err)
	}
	for name, mutate := range map[string]func(*ReviewConstructionInputV8){
		"detached bytes": func(v *ReviewConstructionInputV8) {
			v.Prompts = append([]catalog.CompiledPromptV3{}, v.Prompts...)
			v.Prompts[2].Bytes = []byte("different")
		},
		"wrong kind": func(v *ReviewConstructionInputV8) {
			v.Prompts = append([]catalog.CompiledPromptV3{}, v.Prompts...)
			v.Prompts[2].PromptKind = catalog.PromptKindFramingBallot
		},
		"obsolete pair input": func(v *ReviewConstructionInputV8) { v.PersonaPromptIdentity = "persona-edited@1" },
		"wrong Review override": func(v *ReviewConstructionInputV8) {
			v.EffectiveReviewInstructionRef = contentRefForTest([]byte("downstream lens"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			changed := input
			mutate(&changed)
			if _, _, err := BuildForRoleV8(changed); err == nil {
				t.Fatal("unselected v8 construction admitted")
			}
		})
	}
	pairShape := strings.Replace(string(canonical), `"prompt_id":"review-edited"`, `"identity":"review-edited@1"`, 1)
	if pairShape == string(canonical) {
		t.Fatal("fixture did not contain raw ID carrier")
	}
	if _, err := DecodeExecutorRequestV8([]byte(pairShape)); err == nil {
		t.Fatal("obsolete pair carrier admitted as v3 raw ID")
	}
	wrongVersion := strings.Replace(string(canonical), `"request_schema":"chorus-review.executor-request.v8"`, `"request_schema":"chorus-review.executor-request.v7"`, 1)
	if _, err := DecodeExecutorRequestV8([]byte(wrongVersion)); err == nil {
		t.Fatal("v7 identity admitted by v8 reader")
	}
}
