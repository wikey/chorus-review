package catalog

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func Test051QuestionActiveAssets(t *testing.T) {
	read := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(productPath(t, path))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	targetBytes := read("packaging/assets/fixture-target-catalog.yaml")
	targets, err := DecodeTargetCatalogV4ForSource(targetBytes, TargetCatalogSourceVerifiedFixture)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []struct {
		name, root, suffix string
		class              SemanticSourceClass
	}{
		{"canonical", "config/review-semantics-source", "", SemanticSourceUser},
		{"seed", "packaging/assets/user-config-seed", "", SemanticSourceUser},
		{"managed", "packaging/assets/managed-fixture", "-fixture", SemanticSourceManagedFixture},
	} {
		t.Run(source.name, func(t *testing.T) {
			profileBytes := read(source.root + "/profiles.yaml")
			profiles, err := DecodeProfileCatalogV4(profileBytes, source.class)
			if err != nil {
				t.Fatal(err)
			}
			if len(profiles.Profiles) != 3 {
				t.Fatal("packaged profile set differs")
			}
			for _, p := range profiles.Profiles {
				t.Run(p.ProfileID, func(t *testing.T) {
					id := strings.TrimSuffix(p.ProfileID, source.suffix)
					role := map[string]string{"aria": "generalist", "contrasto": "systems_architect", "ode": "systems_architect"}[id]
					size := map[string]int{"aria": 1, "contrasto": 3, "ode": 5}[id]
					mode := map[string]string{"aria": "generated_only", "contrasto": "cross_scored", "ode": "cross_scored"}[id]
					context := map[string]string{"aria": "framed_general", "contrasto": "framed_general", "ode": "framed_assigned"}[id]
					if role == "" || p.FramingStrategy != "component_preserving_chorus" || p.FramingChorus == nil || p.FramingChorus.Size != size || p.FramingChorus.QuestionReviewRole != role || !slices.Contains(p.FramingChorus.RequiredRoles, role) || !slices.Contains(p.ReviewChorus.RequiredRoles, role) {
						t.Fatalf("common Questions profile differs: %+v", p)
					}
					if p.QuestionPolicy == nil || p.QuestionPolicy.MaxImmediateQuestions != 100 || !reflect.DeepEqual(p.FramingChorus.CounselPriorityLimits, map[string]int{"high": 2, "medium": 4, "low": 100}) || p.Posture.OptionMode != mode || p.OptionsChorus.GenerationContext != context {
						t.Fatal("question cap/Counsel map/Options posture differs")
					}
					if p.PromptRefs.FramingQuestionGeneration == nil || p.PromptRefs.FramingQuestionGeneration.PromptID != "framing-question-generation-v1"+source.suffix || p.PromptRefs.FramingQuestionsDisplay == nil || p.PromptRefs.FramingQuestionsDisplay.PromptID != "framing-semantic-questions-display-v1"+source.suffix || p.PromptRefs.FramingCounsel == nil || p.PromptRefs.FramingCounsel.PromptID != "framing-problem-counsel-v1"+source.suffix {
						t.Fatal("profile does not select the semantic question/text-answer/Counsel prompts")
					}
					for _, absent := range []string{"compiler_review_role:", "framing_unit_factor:", "framing_single_proposal:"} {
						if strings.Contains(string(profileBytes), absent) {
							t.Fatal("packaged profile retains compiler or proposal selectors")
						}
					}
					for _, member := range p.ReviewChorus.Roles {
						refs := RequiredMemberProjectionRefsV3(p, member.RoleID)
						if slices.Contains(refs, SemanticQuestionsProjectionRef) != (member.RoleID == role) || !slices.Contains(refs, ProblemCounselProjectionRef) || slices.Contains(refs, "unit-factor-payload-v1-shared") || slices.Contains(refs, "single-framing-proposal-response-v1-shared") {
							t.Fatalf("member %s projections = %v", member.RoleID, refs)
						}
					}
					if _, _, _, _, err := resolvePreparedTargetSetV3(p, targets); err != nil {
						t.Fatal(err)
					}
					missing := strings.ReplaceAll(string(targetBytes), "        - semantic-framing-questions-v1-shared\n", "")
					oldTargets, err := DecodeTargetCatalogV4ForSource([]byte(missing), TargetCatalogSourceVerifiedFixture)
					if err != nil {
						t.Fatal(err)
					}
					if _, _, _, _, err := resolvePreparedTargetSetV3(p, oldTargets); err == nil || !strings.Contains(err.Error(), SemanticQuestionsProjectionRef) {
						t.Fatalf("target lacking question projection: %v", err)
					}
				})
			}
		})
	}
}
