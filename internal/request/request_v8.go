package request

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

const ExecutorRequestSchemaV8 = "chorus-review.executor-request.v8"

type ExecutorRequestV8 = ExecutorRequestV3
type ModelCallContextBindingV3 = ModelCallContextBinding

// ReviewConstructionInputV8 takes exact captured prompt IDs, bytes and origin
// refs; the predecessor's three pair identities are deliberately rejected.
// EffectiveReviewInstructionRef names a separate captured Review-only lens.
type ReviewConstructionInputV8 struct {
	ReviewConstructionInputV3
	Prompts                       []catalog.CompiledPromptV3
	TargetCatalogSource           catalog.TargetCatalogSource
	FixtureExecutionBinding       *catalog.FixtureExecutionBindingV1
	EffectiveReviewInstructionRef store.ContentRef
}

func BuildForRoleV8(input ReviewConstructionInputV8) (ExecutorRequestV8, []byte, error) {
	if input.PersonaPromptIdentity != "" || input.FocusPromptIdentity != "" || input.ReviewPromptIdentity != "" {
		return ExecutorRequestV8{}, nil, errors.New("v8 Review construction cannot carry predecessor prompt pairs")
	}
	if err := input.TargetCatalogSource.Validate(); err != nil {
		return ExecutorRequestV8{}, nil, err
	}
	if string(input.ResponseAuthority) != AuthorityInstruction || !contentRefMatches(input.EffectiveReviewInstructionRef, []byte(input.Role.EffectiveReviewInstruction())) {
		return ExecutorRequestV8{}, nil, errors.New("v8 Review authority or effective instruction differs from captured bytes")
	}
	fixtureTarget := input.Target.WiringKind == inference.WiringInProcessFixture
	if fixtureTarget != (input.TargetCatalogSource == catalog.TargetCatalogSourceVerifiedFixture) || fixtureTarget != (input.FixtureExecutionBinding != nil) {
		return ExecutorRequestV8{}, nil, errors.New("v8 Review target and captured fixture binding disagree")
	}
	selected := map[catalog.PromptKind]catalog.CompiledPromptV3{}
	for _, prompt := range input.Prompts {
		if prompt.PromptKind.Validate() != nil || prompt.PromptID == "" || prompt.OriginRef == "" || !validRequestContentRef(prompt.PromptCatalogRef) || !contentRefMatches(prompt.Content, prompt.Bytes) || len(prompt.Bytes) == 0 || selected[prompt.PromptKind].PromptID != "" {
			return ExecutorRequestV8{}, nil, errors.New("v8 selected prompt origin/ID/content mismatch")
		}
		selected[prompt.PromptKind] = prompt
	}
	ordered := []struct {
		kind  catalog.PromptKind
		bytes []byte
	}{
		{catalog.PromptKindPersona, input.PersonaPrompt}, {catalog.PromptKindFocus, input.FocusPrompt}, {catalog.PromptKindReview, input.ReviewPrompt},
	}
	first := selected[catalog.PromptKindPersona]
	for _, item := range ordered {
		prompt := selected[item.kind]
		if prompt.PromptID == "" || prompt.SourceClass != first.SourceClass || prompt.PromptCatalogRef != first.PromptCatalogRef || !bytes.Equal(prompt.Bytes, item.bytes) {
			return ExecutorRequestV8{}, nil, fmt.Errorf("v8 %s prompt is not the selected captured binding", item.kind)
		}
	}
	managedProfile := strings.HasSuffix(input.ProfileID, "-fixture")
	managedFocus := strings.HasSuffix(input.FocusID, "-fixture")
	if managedProfile != managedFocus || managedProfile != (first.SourceClass == catalog.SemanticSourceManagedFixture) || managedProfile && input.TargetCatalogSource != catalog.TargetCatalogSourceVerifiedFixture {
		return ExecutorRequestV8{}, nil, errors.New("v8 Review source/target class mismatch")
	}
	base := input.ReviewConstructionInputV3
	// Reuse only the pure length-delimited source/response rendering. This local
	// value does not mutate the shared downstream role or encode a prompt pair.
	base.Role.Instruction = input.Role.EffectiveReviewInstruction()
	envelope, _, err := BuildForRoleV3(base)
	if err != nil {
		return ExecutorRequestV8{}, nil, err
	}
	components := []PromptComponent{
		{Kind: "persona", Identity: selected[catalog.PromptKindPersona].PromptID, Content: input.PersonaPrompt},
		{Kind: "focus", Identity: selected[catalog.PromptKindFocus].PromptID, Content: input.FocusPrompt},
		{Kind: "role-instruction", Identity: contentIdentity("role-instruction:"+input.Role.RoleID, []byte(base.Role.Instruction)), Content: []byte(base.Role.Instruction)},
		{Kind: "profile-review", Identity: selected[catalog.PromptKindReview].PromptID, Content: input.ReviewPrompt},
		{Kind: "response-authority", Identity: "submit-chorus-result-authority.v1", Content: input.ResponseAuthority},
	}
	bindSemanticPartIdentities(&envelope, components)
	binding, err := buildModelCallBindingForSchema(catalog.ContextReview, envelope.ResponseContract, components, catalog.ModelCallContextBindingSchemaV3)
	if err != nil {
		return ExecutorRequestV8{}, nil, err
	}
	envelope.SchemaVersion, envelope.RequestSchema = 8, ExecutorRequestSchemaV8
	envelope.ResponseContract.ModelCallBinding = &binding
	ref := input.EffectiveReviewInstructionRef
	envelope.EffectiveReviewInstructionRef = &ref
	if input.FixtureExecutionBinding != nil {
		copy := *input.FixtureExecutionBinding
		envelope.FixtureExecutionBinding = &copy
	}
	if err = ValidateExecutorRequestV8(envelope); err != nil {
		return ExecutorRequestV8{}, nil, err
	}
	canonical, err := json.Marshal(envelope)
	return envelope, canonical, err
}

func ValidateExecutorRequestV8(value ExecutorRequestV8) error {
	if value.EffectiveReviewInstructionRef == nil || !validRequestContentRef(*value.EffectiveReviewInstructionRef) || value.ResponseContract.ModelCallBinding == nil {
		return errors.New("v8 request lacks its captured Review provenance or model-call context")
	}
	if err := validateExecutorRequestBound(value, 8, ExecutorRequestSchemaV8, true, catalog.ModelCallContextBindingSchemaV3, true); err != nil {
		return err
	}
	context := value.ResponseContract.ModelCallBinding.ContextRef
	if context != catalog.ContextOptionCandidatesFramedGeneralV2 && context != catalog.ContextOptionCandidatesFramedAssignedV2 && context != catalog.ContextOptionEvaluationsV2 && value.OptionsRoleInstructionRef != nil {
		return errors.New("v8 non-Options request carries an Options role instruction")
	}
	switch context {
	case catalog.ContextReview:
		if value.BallotRoleInstructionRef != nil || value.CounselRoleInstructionRef != nil {
			return errors.New("v8 Review request has Framing role authority")
		}
		if err := validateCurrentV7PartLayout(value); err != nil {
			return err
		}
		if !contentRefMatches(*value.EffectiveReviewInstructionRef, value.RequestSuffixParts[0].Content) {
			return errors.New("v8 effective Review instruction ref differs from request")
		}
	case catalog.ContextFramingRawBallot:
		if value.CounselRoleInstructionRef != nil || value.BallotRoleInstructionRef == nil || len(value.ReusablePrefixParts) != 2 || len(value.RequestSuffixParts) < 3 || value.ReusablePrefixParts[0].PartRef != "focus" || value.ReusablePrefixParts[0].Kind != PartKindFocus || value.ReusablePrefixParts[1].PartRef != "ballot-stage-prompt" || value.ReusablePrefixParts[1].Kind != PartKindReview || value.RequestSuffixParts[0].PartRef != "ballot-role-instruction" || value.RequestSuffixParts[0].Kind != PartKindRoleInstruction || value.RequestSuffixParts[1].Kind != PartKindSourceContent || !strings.HasPrefix(value.RequestSuffixParts[1].PartRef, "ballot-task:") || value.RequestSuffixParts[len(value.RequestSuffixParts)-1].PartRef != "response-authority" {
			return errors.New("v8 raw ballot part layout is invalid")
		}
		if !contentRefMatches(*value.BallotRoleInstructionRef, value.RequestSuffixParts[0].Content) || !json.Valid(bytes.TrimSpace(value.RequestSuffixParts[1].Content)) {
			return errors.New("v8 raw ballot role instruction or selected task differs from request")
		}
	case catalog.ContextSemanticQuestions:
		if value.BallotRoleInstructionRef != nil || value.CounselRoleInstructionRef != nil || len(value.ReusablePrefixParts) != 2 || len(value.RequestSuffixParts) < 2 || value.ReusablePrefixParts[0].Kind != PartKindFocus || value.ReusablePrefixParts[0].PartRef != "focus" || value.ReusablePrefixParts[1].Kind != PartKindReview || value.ReusablePrefixParts[1].PartRef != "question-generation-stage-prompt" || value.RequestSuffixParts[0].Kind != PartKindSourceContent || !strings.HasPrefix(value.RequestSuffixParts[0].PartRef, "question-generation-task:") || !json.Valid(bytes.TrimSpace(value.RequestSuffixParts[0].Content)) || value.RequestSuffixParts[len(value.RequestSuffixParts)-1].Kind != PartKindResponseAuthority || value.RequestSuffixParts[len(value.RequestSuffixParts)-1].PartRef != "response-authority" {
			return errors.New("v8 semantic question part layout is invalid")
		}
		for _, part := range value.RequestSuffixParts[1 : len(value.RequestSuffixParts)-1] {
			switch part.Kind {
			case PartKindSourceOpen, PartKindSourceContent, PartKindSourceClose:
			default:
				return errors.New("v8 semantic question evidence contains an instruction part")
			}
		}
	case catalog.ContextOptionCandidatesFramedGeneralV2, catalog.ContextOptionCandidatesFramedAssignedV2, catalog.ContextOptionEvaluationsV2:
		if value.BallotRoleInstructionRef != nil || value.CounselRoleInstructionRef != nil || value.OptionsRoleInstructionRef == nil || len(value.ReusablePrefixParts) != 1 || len(value.RequestSuffixParts) < 3 || value.ReusablePrefixParts[0].Kind != PartKindReview || value.ReusablePrefixParts[0].PartRef != "options-stage-prompt" || value.RequestSuffixParts[0].Kind != PartKindRoleInstruction || value.RequestSuffixParts[0].PartRef != "options-role-instruction" || value.RequestSuffixParts[1].Kind != PartKindSourceContent || !strings.HasPrefix(value.RequestSuffixParts[1].PartRef, "options-task:") || value.RequestSuffixParts[len(value.RequestSuffixParts)-1].Kind != PartKindResponseAuthority || value.RequestSuffixParts[len(value.RequestSuffixParts)-1].PartRef != "response-authority" {
			return errors.New("v8 framed Options request part layout is invalid")
		}
		if !contentRefMatches(*value.OptionsRoleInstructionRef, value.RequestSuffixParts[0].Content) || !json.Valid(bytes.TrimSpace(value.RequestSuffixParts[1].Content)) {
			return errors.New("v8 framed Options role or selected task differs from request")
		}
	case catalog.ContextProblemCounsel:
		if value.BallotRoleInstructionRef != nil || value.CounselRoleInstructionRef == nil || len(value.ReusablePrefixParts) != 3 || len(value.RequestSuffixParts) < 3 || value.ReusablePrefixParts[0].PartRef != "persona" || value.ReusablePrefixParts[1].PartRef != "focus" || value.ReusablePrefixParts[2].PartRef != "counsel-stage-prompt" || value.RequestSuffixParts[0].PartRef != "counsel-role-instruction" || value.RequestSuffixParts[1].Kind != PartKindSourceContent || !strings.HasPrefix(value.RequestSuffixParts[1].PartRef, "counsel-task:") || value.RequestSuffixParts[len(value.RequestSuffixParts)-1].PartRef != "response-authority" {
			return errors.New("v8 counsel part layout is invalid")
		}
		if !contentRefMatches(*value.CounselRoleInstructionRef, value.RequestSuffixParts[0].Content) || !json.Valid(bytes.TrimSpace(value.RequestSuffixParts[1].Content)) {
			return errors.New("v8 counsel instruction or selected task differs from request")
		}
	default:
		return errors.New("v8 request has no owned model-call context")
	}
	return nil
}

func DecodeExecutorRequestV8(data []byte) (ExecutorRequestV8, error) {
	var value ExecutorRequestV8
	if err := decodeStrictJSONValue(data, &value); err != nil {
		return ExecutorRequestV8{}, err
	}
	if err := ValidateExecutorRequestV8(value); err != nil {
		return ExecutorRequestV8{}, err
	}
	return value, nil
}

// DecodeCapturedExecutorRequestV8 reconstructs a stored request from admitted
// values. It reports decoding faults without repeating semantic admission.
func DecodeCapturedExecutorRequestV8(data []byte) (ExecutorRequestV8, error) {
	var value ExecutorRequestV8
	if err := decodeStrictJSONValue(data, &value); err != nil {
		return ExecutorRequestV8{}, err
	}
	return value, nil
}
