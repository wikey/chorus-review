package managedfixture

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	productschema "github.com/wikey/chorus-review/schemas"
)

// Test055ManagedCounselContexts drives the finite managed Counsel fixture
// contexts — one role, three roles, a disabled Questions stage, and corrected
// or whitespace/unicode-qualified operator answers — through the same E-08
// response boundary the product uses. Every admitted fixture response decodes
// as a v2 decision-space value: the no-question script classifies its item
// options-candidate, a recorded answer settles it answer-directed, the repeat
// answer keeps a bounded note, and each role's response stays role-local.
func Test055ManagedCounselContexts(t *testing.T) {
	schema, err := productschema.Read("problem-counsel-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	admit := func(t *testing.T, raw []byte, task request.CounselTaskInput) deliberate.ProblemCounselV2 {
		t.Helper()
		value, err := deliberate.DecodeProblemCounselV2(raw, schema, task.SupportAliases)
		if err != nil {
			t.Fatalf("fixture response failed the v2 boundary: %v", err)
		}
		ref := task.Findings[0].Finding.StableFindingRef
		if err = deliberate.ValidateAdmittedProblemCounselV2(value, []string{ref}, task.PriorityLimits); err != nil {
			t.Fatalf("fixture response failed semantic admission: %v", err)
		}
		return value
	}
	respond := func(t *testing.T, answer, role string) (deliberate.ProblemCounselV2, request.CounselTaskInput) {
		t.Helper()
		req, task := fixtureSemanticCounselRequest051(t, answer, role)
		raw, err := RespondCapturedV8(req)
		if err != nil {
			t.Fatalf("role %s fixture context refused: %v", role, err)
		}
		return admit(t, raw, task), task
	}

	t.Run("no_question_one_role", func(t *testing.T) {
		value, _ := respond(t, "", "generalist")
		if len(value.Items) != 1 {
			t.Fatalf("items=%d", len(value.Items))
		}
		if value.Items[0].ResolutionBasis != "options_candidate" {
			t.Fatalf("a disabled Questions stage must leave the classification options-candidate, got %s", value.Items[0].ResolutionBasis)
		}
		if value.Items[0].Note != "" || len(value.Bundles) != 0 {
			t.Fatal("no-question fixture invented a note or a bundle")
		}
	})

	t.Run("three_roles", func(t *testing.T) {
		for _, role := range []string{"systems_architect", "product_manager", "documentation_reviewer"} {
			value, task := respond(t, "", role)
			if len(value.Items) != 1 || value.Items[0].ResolutionBasis != "options_candidate" {
				t.Fatalf("role %s lost the decision-space classification: %+v", role, value.Items)
			}
			// Role locality: each response's support locations bind through
			// this role's own packet aliases, never a peer's ballot.
			ref := task.Findings[0].Finding.StableFindingRef
			want := task.SupportAliases["finding:"+ref]
			if len(value.Items[0].SupportRefs) == 0 || value.Items[0].SupportRefs[0] != want {
				t.Fatalf("role %s response lost its captured finding location", role)
			}
		}
	})

	correctedQualified := []struct {
		name   string
		answer string
		note   bool
	}{
		{"plain", fixtureCounselBoth051, false},
		{"qualified_whitespace", "  Require repeatability and a separately fixed correctness oracle for this correction.\nKeep uncertainty explicit.  ", false},
		{"corrected_premise", "  Correct the first premise rather than force a choice.\n\u03a9 ", false},
		{"repeat_bounded", fixtureCounselRepeat051, true},
	}
	for _, variant := range correctedQualified {
		t.Run(variant.name, func(t *testing.T) {
			value, task := respond(t, variant.answer, "generalist")
			if len(value.Items) != 1 {
				t.Fatalf("items=%d", len(value.Items))
			}
			if value.Items[0].ResolutionBasis != "answer_directed" {
				t.Fatalf("a recorded answer must settle the classification answer-directed, got %s", value.Items[0].ResolutionBasis)
			}
			if (value.Items[0].Note != "") != variant.note {
				t.Fatalf("note presence changed: %q", value.Items[0].Note)
			}
			for _, advice := range value.Items[0].Advice {
				if !strings.Contains(advice.Rationale, "The recorded operator answer is: "+variant.answer) {
					t.Fatalf("recorded answer not carried verbatim: %q", advice.Rationale)
				}
				if len(advice.Qualifications) == 0 {
					t.Fatal("fixture advice lost its qualifications")
				}
				q := task.QuestionContext.Questions[0].QuestionRef
				found := false
				for _, support := range advice.SupportRefs {
					found = found || support.ContentRef == task.SupportAliases["answer:"+q].ContentRef
				}
				if !found {
					t.Fatal("recorded answer support lost")
				}
			}
			// The finite responder still refuses to classify unlisted prose.
			req, _ := fixtureSemanticCounselRequest051(t, "Something the fixture never scripted.", "generalist")
			if _, err := RespondCapturedV8(req); err == nil {
				t.Fatal("unlisted operator answer was simulated")
			}
		})
	}

	// The admitted fixture values are ordinary typed decision-space
	// contributions: they serialize through the stored-value path.
	plain, _ := respond(t, "", "generalist")
	raw, err := json.Marshal(plain)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if json.Unmarshal(raw, &wire) != nil {
		t.Fatal("admitted fixture value did not serialize")
	}
	if _, ok := wire["bundles"]; !ok {
		t.Fatal("admitted fixture value lost the bundles collection key")
	}
}
