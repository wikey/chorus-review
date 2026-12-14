package request

import (
	"encoding/json"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"testing"
)

func successorBindingInput(t testing.TB) ReviewConstructionInputV3 {
	t.Helper()
	input := successorConstructionInput(t)
	input.PersonaPromptIdentity = "persona-instruction@1.1.0"
	input.FocusPromptIdentity = "focus-implementation-readiness@1.3.0"
	input.ReviewPromptIdentity = "plan-review-aria@1.1.0"
	input.GenerationProjection.Enforcement = catalog.EnforcementSubmissionTool
	return input
}

func successorV6BindingInput(t testing.TB) ReviewConstructionInputV3 {
	t.Helper()
	input := successorBindingInput(t)
	input.Target.Client.Environment = nil
	input.Target.Client.HermeticControls = nil
	controls := map[string]any{}
	input.Target.Client.ClientDeclaredControls = &controls
	digest, err := inference.ProfileDigest(input.Target.Client)
	if err != nil {
		t.Fatal(err)
	}
	input.Target.ClientProfileSHA256 = digest
	targetBytes, err := json.Marshal(input.Target)
	if err != nil {
		t.Fatal(err)
	}
	input.ResolvedTargetRef = contentRefForTest(targetBytes)
	return input
}

func successorV7Input(t testing.TB, fixture bool) ReviewConstructionInputV7 {
	t.Helper()
	base := successorV6BindingInput(t)
	base.PersonaPromptIdentity = catalog.EncodePromptPair(catalog.PromptRef{PromptID: "persona-custom", PromptVersion: "1"})
	base.FocusPromptIdentity = catalog.EncodePromptPair(catalog.PromptRef{PromptID: "focus-custom", PromptVersion: "1"})
	base.ReviewPromptIdentity = catalog.EncodePromptPair(catalog.PromptRef{PromptID: "review-custom", PromptVersion: "1"})
	input := ReviewConstructionInputV7{ReviewConstructionInputV3: base}
	promptCatalogRef := contentRefForTest([]byte("captured prompt catalog"))
	input.Prompts = []catalog.CompiledPrompt{
		{PromptKind: catalog.PromptKindPersona, PromptID: "persona-custom", PromptVersion: "1", SourceClass: catalog.SemanticSourceUser, PromptCatalogRef: promptCatalogRef, OriginRef: "configuration-origin-000006", Content: contentRefForTest(base.PersonaPrompt), Pair: base.PersonaPromptIdentity, Bytes: append([]byte{}, base.PersonaPrompt...)},
		{PromptKind: catalog.PromptKindFocus, PromptID: "focus-custom", PromptVersion: "1", SourceClass: catalog.SemanticSourceUser, PromptCatalogRef: promptCatalogRef, OriginRef: "configuration-origin-000007", Content: contentRefForTest(base.FocusPrompt), Pair: base.FocusPromptIdentity, Bytes: append([]byte{}, base.FocusPrompt...)},
		{PromptKind: catalog.PromptKindReview, PromptID: "review-custom", PromptVersion: "1", SourceClass: catalog.SemanticSourceUser, PromptCatalogRef: promptCatalogRef, OriginRef: "configuration-origin-000008", Content: contentRefForTest(base.ReviewPrompt), Pair: base.ReviewPromptIdentity, Bytes: append([]byte{}, base.ReviewPrompt...)},
	}
	if fixture {
		input.TargetCatalogSource = catalog.TargetCatalogSourceVerifiedFixture
		input.FixtureExecutionBinding = &catalog.FixtureExecutionBindingV1{
			TargetCatalogSource: catalog.TargetCatalogSourceVerifiedFixture,
			TargetCatalogRef:    contentRefForTest([]byte("fixture target catalog")),
			ManifestRef:         contentRefForTest([]byte("verified manifest")),
			BehaviorIdentity:    catalog.ManagedFixtureBehaviorIdentityV1,
		}
		return input
	}
	input.TargetCatalogSource = catalog.TargetCatalogSourceUser
	input.Target.WiringKind = inference.WiringMCPStdio
	input.Target.Client.WiringKind = inference.WiringMCPStdio
	input.Target.Client.ClientExecutablePath = "/bin/true"
	digest, err := inference.ProfileDigest(input.Target.Client)
	if err != nil {
		t.Fatal(err)
	}
	input.Target.ClientProfileSHA256 = digest
	targetBytes, err := json.Marshal(input.Target)
	if err != nil {
		t.Fatal(err)
	}
	input.ResolvedTargetRef = contentRefForTest(targetBytes)
	return input
}
