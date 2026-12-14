package run

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

// Freshly admitted profile limits survive materialization and typed readback.
// These fixtures exercise the capture owner, not full initial preparation.
func Test051CounselCapturedPriorityLimits(t *testing.T) {
	const chorusProfileYAML = `catalog_version: 4
profiles:
  - profile_id: framed
    plan_support: {goal_contract: optional, project_guidance: optional}
    review_chorus:
      roles:
        - {role_id: reviewer, instruction: Downstream lens., review_instruction: Different Review lens., ordered_inference_targets: [primary]}
        - {role_id: peer, instruction: Peer lens., ordered_inference_targets: [primary]}
      required_roles: [reviewer]
      min_successful_roles: 2
      automatic_fallback_tolerance: 0
      max_parallel_calls: 0
    framing_strategy: component_preserving_chorus
    framing: {max_parallel_calls: 0}
    framing_chorus:
      question_review_role: reviewer
      size: 2
      required_roles: [reviewer]
      member_ballot_limits: {max_major_effort_selections: 1, max_boundary_amendments: 1}
      counsel_priority_limits: {high: %d, medium: %d, low: %d}
    question_policy: {max_immediate_questions: 0}
    prompt_refs:
      persona: {prompt_id: persona-edited}
      review: {prompt_id: review-edited}
      review_control_display: {prompt_id: control-edited}
      framing_input_display: {prompt_id: framing-input}
      framing_ballot: {prompt_id: framing-ballot}
      framing_counsel: {prompt_id: framing-counsel}
      remediation_portfolio_display: {prompt_id: remediation-portfolio}
`
	const reviewOnlyProfileYAML = `catalog_version: 4
profiles:
  - profile_id: edited
    plan_support: {goal_contract: optional, project_guidance: optional}
    review_chorus:
      roles:
        - {role_id: reviewer, instruction: Downstream lens., review_instruction: Different Review lens., ordered_inference_targets: [primary]}
      required_roles: [reviewer]
      min_successful_roles: 1
      automatic_fallback_tolerance: 0
      max_parallel_calls: 0
    prompt_refs:
      persona: {prompt_id: persona-edited}
      review: {prompt_id: review-edited}
      review_control_display: {prompt_id: control-edited}
`
	const focusCatalogYAML = `catalog_version: 2
focuses:
  - focus_id: edited
    version: 1
    review_prompt_ref: {prompt_id: focus-edited}
    required_artifact_roles: [plan]
    optional_artifact_roles: []
`
	chorusCells := []struct {
		kind catalog.PromptKind
		id   string
	}{
		{catalog.PromptKindFocus, "focus-edited"}, {catalog.PromptKindFramingBallot, "framing-ballot"}, {catalog.PromptKindFramingCounsel, "framing-counsel"},
		{catalog.PromptKindFramingInputDisplay, "framing-input"}, {catalog.PromptKindFramingQuestionGeneration, "framing-questions"}, {catalog.PromptKindPersona, "persona-edited"},
		{catalog.PromptKindRemediationPortfolioDisplay, "remediation-portfolio"}, {catalog.PromptKindReview, "review-edited"}, {catalog.PromptKindReviewControlDisplay, "control-edited"},
	}
	reviewOnlyCells := []struct {
		kind catalog.PromptKind
		id   string
	}{
		{catalog.PromptKindFocus, "focus-edited"}, {catalog.PromptKindPersona, "persona-edited"}, {catalog.PromptKindReview, "review-edited"}, {catalog.PromptKindReviewControlDisplay, "control-edited"},
	}
	materialize := func(t *testing.T, profileYAML string, cells []struct {
		kind catalog.PromptKind
		id   string
	}) (catalog.PreparedConfigurationV3, store.ContentRef, *store.Store, []byte) {
		t.Helper()
		profiles, err := catalog.DecodeProfileCatalogV4([]byte(profileYAML), catalog.SemanticSourceUser)
		if err != nil {
			t.Fatal(err)
		}
		focuses, err := catalog.DecodeFocusCatalogV2([]byte(focusCatalogYAML), catalog.SemanticSourceUser)
		if err != nil {
			t.Fatal(err)
		}
		storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "run"))
		if err != nil {
			t.Fatal(err)
		}
		put := func(data []byte) store.ContentRef {
			t.Helper()
			ref, err := storage.PutBlob(data)
			if err != nil {
				t.Fatal(err)
			}
			return ref
		}
		sourcePath := filepath.Join(t.TempDir(), "removed-catalog.yaml")
		if err := os.WriteFile(sourcePath, []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
		inputs := make([]catalog.CapturedConfigurationInput, 6+len(cells))
		kinds := []catalog.ConfigurationInputKind{catalog.ConfigurationInputRoot, catalog.ConfigurationInputProfileCatalog, catalog.ConfigurationInputFocusCatalog, catalog.ConfigurationInputPromptCatalog, catalog.ConfigurationInputTargetCatalog}
		for range cells {
			kinds = append(kinds, catalog.ConfigurationInputPrompt)
		}
		kinds = append(kinds, catalog.ConfigurationInputReviewBundle)
		for i, kind := range kinds {
			data := []byte("selected-source-" + string(rune('a'+i)))
			id, _ := catalog.ConfigurationOriginID(i + 1)
			class := catalog.OriginClassUser
			if i == len(kinds)-1 {
				class = catalog.OriginClassPresented
			}
			inputs[i] = catalog.CapturedConfigurationInput{Origin: catalog.ConfigurationOriginV1{OriginID: id, InputKind: kind, OriginClass: class, AbsolutePath: sourcePath, ContentRef: contentRefForCapturedBytes(data)}, Bytes: data}
		}
		prompts := make([]catalog.CompiledPromptV3, 0, len(cells))
		for i, cell := range cells {
			prompts = append(prompts, catalog.CompiledPromptV3{PromptKind: cell.kind, PromptID: cell.id, SourceClass: catalog.SemanticSourceUser, PromptCatalogRef: inputs[3].Origin.ContentRef, OriginRef: inputs[5+i].Origin.OriginID, Content: inputs[5+i].Origin.ContentRef, Bytes: inputs[5+i].Bytes})
		}
		profileShape, err := productschema.Read("profile-catalog-v4.schema.json")
		if err != nil {
			t.Fatal(err)
		}
		focusShape, err := productschema.Read("focus-catalog-v2.schema.json")
		if err != nil {
			t.Fatal(err)
		}
		promptShape, err := productschema.Read("prompt-catalog-v2.schema.json")
		if err != nil {
			t.Fatal(err)
		}
		target := catalog.ResolvedTarget{TargetRef: "target", ClientRef: "client", WiringKind: "mcp_stdio", ClientProfileSHA256: put([]byte("client-profile")).BlobRef, SupportedProjectionRefs: []string{catalog.SuccessorReviewProjectionRef}}
		// This direct capture fixture represents a target admitted for every
		// selected role, including its active downstream capabilities.
		for _, role := range profiles.Profiles[0].ReviewChorus.Roles {
			for _, projection := range catalog.RequiredMemberProjectionRefsV3(profiles.Profiles[0], role.RoleID) {
				if !containsString(target.SupportedProjectionRefs, projection) {
					target.SupportedProjectionRefs = append(target.SupportedProjectionRefs, projection)
				}
			}
		}
		p := catalog.PreparedConfigurationV3{Profile: profiles.Profiles[0], Focus: focuses.Focuses[0], SemanticSourceClass: catalog.SemanticSourceUser, TargetCatalogSource: catalog.TargetCatalogSourceUser, CapturedInputs: inputs, Prompts: prompts, TargetCatalogRef: inputs[4].Origin.ContentRef, ReviewBundleRef: inputs[len(inputs)-1].Origin.ContentRef,
			ProfileCatalogSchemaRef: put(profileShape), FocusCatalogSchemaRef: put(focusShape), PromptCatalogSchemaRef: put(promptShape), CapturedTargets: []catalog.ResolvedTarget{target}, TargetAliases: map[string]string{"primary": "target"}}
		for _, role := range profiles.Profiles[0].ReviewChorus.Roles {
			p.Roles = append(p.Roles, catalog.PreparedRole{Role: role, Targets: []catalog.ResolvedTarget{target}})
		}
		if err := os.Remove(sourcePath); err != nil {
			t.Fatal(err)
		}
		ref, err := materializeConfigurationResolutionV8(storage, p, put([]byte("bundle-binding")), put([]byte("review-schema")), put([]byte("review-control-facts")), put([]byte("review-control-response")), put([]byte("support")), planSupportWire{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		content, err := storage.ReadBlob(ref)
		if err != nil {
			t.Fatal(err)
		}
		return p, ref, storage, content
	}
	questionRole := func(content []byte) string {
		t.Helper()
		var record struct {
			Profile struct {
				Role string `json:"question_review_role"`
			} `json:"effective_profile"`
		}
		if err := json.Unmarshal(content, &record); err != nil {
			t.Fatal(err)
		}
		return record.Profile.Role
	}
	for _, variant := range []struct {
		name   string
		high   int
		medium int
		low    int
	}{
		{"custom caps", 7, 3, 11},
		{"default caps", 2, 4, 100},
		{"all zero caps", 0, 0, 0},
	} {
		t.Run(variant.name, func(t *testing.T) {
			want := map[string]int{"high": variant.high, "medium": variant.medium, "low": variant.low}
			p, ref, storage, content := materialize(t, fmt.Sprintf(chorusProfileYAML, variant.high, variant.medium, variant.low), chorusCells)
			var value ConfigurationResolutionV8
			if err := json.Unmarshal(content, &value); err != nil {
				t.Fatal(err)
			}
			if len(value.PromptBindings) != len(chorusCells) || len(value.Origins) != 6+len(chorusCells) {
				t.Fatalf("materialized v8 lost captured selection: %d bindings, %d origins", len(value.PromptBindings), len(value.Origins))
			}
			if !reflect.DeepEqual(value.EffectiveProfile.CounselPriorityLimits, want) {
				t.Fatalf("captured Counsel caps differ from admitted catalog map: %+v, want %+v", value.EffectiveProfile.CounselPriorityLimits, want)
			}
			if !strings.Contains(string(content), `"counsel_priority_limits"`) {
				t.Fatal("captured resolution omits the admitted counsel_priority_limits projection")
			}
			if got := questionRole(content); got != "reviewer" {
				t.Fatalf("captured question role = %q", got)
			}
			var questionPrompt catalog.CompiledPromptV3
			for _, prompt := range value.PromptBindings {
				if prompt.PromptKind == catalog.PromptKindFramingQuestionGeneration {
					questionPrompt = prompt
				}
			}
			if questionPrompt.PromptID != "framing-questions" || questionPrompt.Content.BlobRef == "" {
				t.Fatal("question prompt selection was not captured")
			}
			// Mutating the prepared profile cannot rewrite published bytes.
			p.Profile.FramingChorus.QuestionReviewRole = "changed-role"
			for i := range p.Prompts {
				if p.Prompts[i].PromptKind == catalog.PromptKindFramingQuestionGeneration {
					p.Prompts[i].PromptID = "changed-prompt"
				}
			}
			p.Profile.FramingChorus.CounselPriorityLimits["high"] = 999
			p.Profile.FramingChorus.CounselPriorityLimits["medium"] = 999
			p.Profile.FramingChorus.CounselPriorityLimits["low"] = 999
			fresh, err := storage.ReadBlob(ref)
			if err != nil {
				t.Fatal(err)
			}
			var reread ConfigurationResolutionV8
			if err := json.Unmarshal(fresh, &reread); err != nil {
				t.Fatal(err)
			}
			if got := questionRole(fresh); got != "reviewer" || !reflect.DeepEqual(reread.PromptBindings, value.PromptBindings) {
				t.Fatalf("published question selection changed: role=%q", got)
			}
			if !reflect.DeepEqual(reread.EffectiveProfile.CounselPriorityLimits, want) {
				t.Fatalf("captured Counsel caps pooled with mutated profile: %+v, want %+v", reread.EffectiveProfile.CounselPriorityLimits, want)
			}
			value.EffectiveProfile.CounselPriorityLimits["high"] = 888
			var again ConfigurationResolutionV8
			if err := json.Unmarshal(fresh, &again); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(again.EffectiveProfile.CounselPriorityLimits, want) {
				t.Fatalf("typed Counsel readback pooled the stored map: %+v, want %+v", again.EffectiveProfile.CounselPriorityLimits, want)
			}
		})
	}
	t.Run("review-only omits inactive counsel caps", func(t *testing.T) {
		_, _, _, content := materialize(t, reviewOnlyProfileYAML, reviewOnlyCells)
		var value ConfigurationResolutionV8
		if err := json.Unmarshal(content, &value); err != nil {
			t.Fatal(err)
		}
		if value.EffectiveProfile.CounselPriorityLimits != nil {
			t.Fatalf("Review-only capture gained inactive Counsel caps: %+v", value.EffectiveProfile.CounselPriorityLimits)
		}
		if strings.Contains(string(content), "counsel_priority_limits") || strings.Contains(string(content), "question_review_role") {
			t.Fatal("Review-only capture projects an inactive Counsel or question field")
		}
	})
}
