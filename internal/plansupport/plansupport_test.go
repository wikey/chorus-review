package plansupport

import (
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
)

func TestEvaluatePoliciesV3MatchesExistingSupportOutcomes(t *testing.T) {
	for _, cell := range []struct {
		goal, guidance string
		bound          bool
	}{
		{"required", "optional", false}, {"optional", "required", true}, {"optional", "optional", true},
	} {
		profile := catalog.Profile{PlanSupport: catalog.PlanSupportPolicy{GoalContract: cell.goal, ProjectGuidance: cell.guidance}}
		var goal *catalog.SupportBinding
		if cell.bound {
			goal = &catalog.SupportBinding{Type: "speckit", SourceRef: "spec"}
		}
		sources := []catalog.MaterializedSource{{SourceRef: "spec", Content: []byte("# Feature\n\n## User Scenarios & Testing\n\n### User Story 1 - Review captured evidence (Priority: P1)\n\nText.\n")}}
		prior := Evaluate(profile, goal, nil, sources, nil)
		selected := EvaluatePolicies(cell.goal, cell.guidance, goal, nil, sources, nil)
		if !reflect.DeepEqual(prior, selected) || prior.BlocksDispatch() != selected.BlocksDispatch() {
			t.Fatalf("v3 policy changed support outcome: previous=%+v selected=%+v", prior, selected)
		}
	}
}

func TestSpecKitProjectionKeepsIntentRequirementsCriteriaAndAnchorsSeparate(t *testing.T) {
	profile := catalog.Profile{PlanSupport: catalog.PlanSupportPolicy{GoalContract: "required", ProjectGuidance: "optional"}}
	goal := &catalog.SupportBinding{Type: "speckit", SourceRef: "feature-spec"}
	guidance := &catalog.SupportBinding{Type: "speckit", SourceRef: "constitution"}
	content := []byte("# Feature\n\n## User Scenarios & Testing\n\n### User Story 1 - Prepare captured bytes (Priority: P1)\n\nText.\n\n## Requirements\n\n- **FR-001**: Chorus MUST preserve bytes.\n- **FR-002**: Chorus MUST NOT discover files.\n\n## Success Criteria\n\n- **SC-001**: Bytes remain stable.\n\n## Non-Goals\n\n- Repair malformed content.\n")
	got := Evaluate(profile, goal, guidance, []catalog.MaterializedSource{{SourceRef: "feature-spec", Content: content}, {SourceRef: "constitution", UnavailableError: "missing"}}, nil)
	if got.GoalContract.State != "present" || got.GoalContract.Contract == nil || len(got.GoalContract.Contract.Goals) != 1 || got.GoalContract.Contract.Goals[0].Priority != "1" {
		t.Fatalf("goal result: %#v", got.GoalContract)
	}
	contract := got.GoalContract.Contract
	if contract.Goals[0].SourceAnchors[0].LineStart != 5 || len(contract.Requirements) != 2 || contract.Requirements[1].Polarity != "forbid" || len(contract.SuccessCriteria) != 1 || len(contract.NonGoals) != 1 {
		t.Fatalf("contract: %#v", contract)
	}
	if got.ProjectGuidance.State != "absent" || len(got.ProjectGuidance.Diagnostics) != 1 || got.ProjectGuidance.Diagnostics[0].Code != "source_unavailable" || got.BlocksDispatch() {
		t.Fatalf("optional guidance: %#v", got.ProjectGuidance)
	}
}

func TestRequiredAbsentOrEmptyBlocksAndOptionalOmissionDoesNot(t *testing.T) {
	profile := catalog.Profile{PlanSupport: catalog.PlanSupportPolicy{GoalContract: "required", ProjectGuidance: "optional"}}
	missing := Evaluate(profile, nil, nil, nil, nil)
	if missing.GoalContract.State != "absent" || !missing.BlocksDispatch() || missing.ProjectGuidance.State != "unrequested" {
		t.Fatalf("missing: %#v", missing)
	}
	binding := &catalog.SupportBinding{Type: "speckit", SourceRef: "spec"}
	empty := Evaluate(profile, binding, nil, []catalog.MaterializedSource{{SourceRef: "spec", Content: []byte("- **FR-001**: Constraint only.\n")}}, nil)
	if empty.GoalContract.State != "empty" || !empty.BlocksDispatch() || empty.GoalContract.Contract == nil || len(empty.GoalContract.Contract.Requirements) != 1 {
		t.Fatalf("empty: %#v", empty.GoalContract)
	}
}

func TestSpecKitGuidanceAcceptsLeadingHTMLComments(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
	}{
		{
			name:    "multiline sync impact report",
			content: "<!--\nSync Impact Report\nVersion change: 1.0.0 -> 2.0.0\n-->\n\n# Project Constitution\n\n## Principles\n\nKeep one explicit state.\n",
		},
		{
			name:    "multiple comment blocks",
			content: "  <!-- generated metadata -->  \n\n<!-- second block\ncontinues here\n-->\n# Project Constitution\n\n## Principles\n\nKeep one explicit state.\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			document, empty, err := parseSpecKitGuidance("constitution", []byte(tc.content))
			if err != nil || empty {
				t.Fatalf("empty=%v err=%v", empty, err)
			}
			if document.Scope != "Project Constitution" || len(document.UnclassifiedSections) != 1 {
				t.Fatalf("document=%#v", document)
			}
		})
	}
}

func TestSpecKitGuidanceRejectsInvalidLeadingContent(t *testing.T) {
	for _, tc := range []struct {
		name        string
		content     string
		wantMessage string
	}{
		{"unterminated comment", "<!-- sync report\n# Project Constitution\n", "unterminated leading HTML comment"},
		{"visible preamble", "Sync Impact Report\n# Project Constitution\n", "must begin with one level-one heading"},
		{"content after comment close", "<!-- sync report --> visible\n# Project Constitution\n", "content after leading HTML comment"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := parseSpecKitGuidance("constitution", []byte(tc.content))
			if err == nil || !strings.Contains(err.Error(), tc.wantMessage) {
				t.Fatalf("err=%v, want message containing %q", err, tc.wantMessage)
			}
		})
	}
}

func TestProjectGuidanceStateMatrixAndBoundedDiagnostics(t *testing.T) {
	constitution := []byte("# Project Constitution\n\n## Principles\n\nKeep one explicit state.\n")
	binding := &catalog.SupportBinding{Type: "speckit", SourceRef: "constitution"}
	source := []catalog.MaterializedSource{{SourceRef: "constitution", Content: constitution}}
	for _, tc := range []struct {
		name        string
		requirement string
		binding     *catalog.SupportBinding
		sources     []catalog.MaterializedSource
		state       string
		blocked     bool
		code        string
	}{
		{"required present", "required", binding, source, "present", false, ""},
		{"required unrequested", "required", nil, nil, "absent", true, "guidance_required"},
		{"required unavailable", "required", binding, []catalog.MaterializedSource{{SourceRef: "constitution", UnavailableError: "missing"}}, "absent", true, "guidance_required"},
		{"optional present", "optional", binding, source, "present", false, ""},
		{"optional unrequested", "optional", nil, nil, "unrequested", false, ""},
		{"malformed decode", "optional", binding, []catalog.MaterializedSource{{SourceRef: "constitution", Content: []byte{0xff}}}, "malformed", true, "decode_failed"},
		{"malformed source", "optional", binding, []catalog.MaterializedSource{{SourceRef: "constitution", Content: []byte("not a constitution")}}, "malformed", true, "source_parse_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := catalog.Profile{PlanSupport: catalog.PlanSupportPolicy{GoalContract: "optional", ProjectGuidance: tc.requirement}}
			got := Evaluate(profile, nil, tc.binding, tc.sources, nil)
			if got.ProjectGuidance.State != tc.state || got.BlocksDispatch() != tc.blocked {
				t.Fatalf("guidance=%#v blocked=%v", got.ProjectGuidance, got.BlocksDispatch())
			}
			if tc.code != "" && (len(got.ProjectGuidance.Diagnostics) != 1 || got.ProjectGuidance.Diagnostics[0].Code != tc.code || len(got.ProjectGuidance.Diagnostics[0].Message) > 160) {
				t.Fatalf("diagnostics=%#v", got.ProjectGuidance.Diagnostics)
			}
			if tc.state == "present" && (got.ProjectGuidance.Document == nil || len(got.ProjectGuidance.Document.UnclassifiedSections) == 0) {
				t.Fatalf("document=%#v", got.ProjectGuidance.Document)
			}
		})
	}
}
