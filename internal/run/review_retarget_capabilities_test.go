package run

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"go.yaml.in/yaml/v3"
)

func TestReviewRetargetAutomaticSuccessorPublishesCompleteMenu(t *testing.T) {
	f := newReviewRetargetFixture(t, reviewRetargetFixtureOption{originals: 7, selection: func(p *catalog.Prepared) {
		p.Profile.ReviewChorus.AutomaticFallbackTolerance = 1
		for i := range p.Roles {
			role := &p.Roles[i]
			if role.Role.RoleID != "documentation_writer" {
				continue
			}
			fallback := role.Targets[0]
			fallback.TargetRef = "r2-docs-automatic-fallback"
			role.Targets = append(role.Targets, fallback)
			role.Role.OrderedTargetAliases = append(role.Role.OrderedTargetAliases, fallback.TargetRef)
			p.CapturedTargets = append(p.CapturedTargets, fallback)
			for j := range p.Profile.ReviewChorus.Roles {
				if p.Profile.ReviewChorus.Roles[j].RoleID == role.Role.RoleID {
					p.Profile.ReviewChorus.Roles[j] = role.Role
				}
			}
		}
	}})
	if f.failure.Target != "r2-docs-automatic-fallback" || !containsString(f.failure.CompatibleTargets, f.alternate) {
		t.Fatalf("automatic successor retained an automatic-only explicit menu: %+v", f.failure)
	}
	owner, err := readJSON[AssignmentV1](f.reader, f.failure.Assignment)
	if err != nil || len(owner.AutomaticTargetRefs) != 2 || containsString(owner.AutomaticTargetRefs, f.alternate) {
		t.Fatal("complete menu changed automatic progression policy", err)
	}
	log, err := ReadReducedRunLogV2(f.reader, f.path)
	if err != nil || log.FirstUnreadable != nil {
		t.Fatal(err)
	}
	brief, err := readJSON[genericBrief](f.reader, f.state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	wire, _ := json.Marshal(brief.Facts)
	var facts assignmentRecoveryFactsV1
	if err := json.Unmarshal(wire, &facts); err != nil || len(facts.Unresolved) != 1 || !slices.Equal(facts.Unresolved[0].CompatibleTargetRefs, f.failure.CompatibleTargets) {
		t.Fatal("advertised and admitted successor menus disagree", err)
	}
	answer := writeStructuredCue(t, f.root, "fallback-retarget.json", f.state.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": f.failure.Assignment, "action": "dispatch_target", "target_ref": f.alternate}}})
	if _, err := (Service{}).Cue(context.Background(), CueInput{RunPath: f.path, AnswerPath: answer}); err != nil || len(roleAttempts(t, f.path)) != 8 {
		t.Fatal("automatic successor could not be explicitly retargeted once", err)
	}
}

func enableReviewRetargetFraming(t *testing.T, fixture currentReviewFixture) {
	t.Helper()
	profiles, prompts := "", ""
	for _, path := range fixture.InputPaths {
		switch filepath.Base(path) {
		case "profiles.yaml":
			profiles = path
		case "prompts.yaml":
			prompts = path
		}
	}
	read := func(path string) map[string]any {
		t.Helper()
		wire, err := os.ReadFile(path)
		var value map[string]any
		if err != nil || yaml.Unmarshal(wire, &value) != nil {
			t.Fatal("cannot read current fixture input", path, err)
		}
		return value
	}
	write := func(path string, value any) {
		t.Helper()
		wire, err := yaml.Marshal(value)
		if err != nil || os.WriteFile(path, wire, 0600) != nil {
			t.Fatal("cannot write fixture input", path, err)
		}
	}
	profileCatalog := read(profiles)
	profile := profileCatalog["profiles"].([]any)[0].(map[string]any)
	profile["review_chorus"].(map[string]any)["required_roles"] = []string{"systems_architect", "product_manager", "documentation_writer", "radical_pragmatist"}
	profile["framing_strategy"] = "component_preserving_chorus"
	profile["framing"] = map[string]any{"max_parallel_calls": 0}
	profile["framing_chorus"] = map[string]any{"question_review_role": "systems_architect", "size": 3, "required_roles": []string{"systems_architect", "product_manager", "documentation_writer"}, "member_ballot_limits": map[string]int{"max_major_effort_selections": 1, "max_boundary_amendments": 1}, "counsel_priority_limits": map[string]int{"high": 2, "medium": 4, "low": 100}}
	profile["question_policy"] = map[string]int{"max_immediate_questions": 4}
	refs := profile["prompt_refs"].(map[string]any)
	promptCatalog := read(prompts)
	entries := promptCatalog["prompts"].([]any)
	for kind, id := range map[string]string{"framing_input_display": "r2-framing-display", "framing_ballot": "r2-ballot", "framing_question_generation": "r2-question-generation", "framing_counsel": "r2-counsel", "framing_questions_display": "r2-questions", "remediation_portfolio_display": "r2-portfolio"} {
		refs[kind] = map[string]string{"prompt_id": id}
		name := "prompts/" + id + ".md"
		entries = append(entries, map[string]string{"prompt_id": id, "file": name})
		if err := os.WriteFile(filepath.Join(filepath.Dir(prompts), name), []byte("Captured offline "+kind+" fixture.\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	promptCatalog["prompts"] = entries
	write(prompts, promptCatalog)
	write(profiles, profileCatalog)
	wire, err := os.ReadFile(profiles)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.DecodeProfileCatalogV4(wire, catalog.SemanticSourceUser); err != nil {
		t.Fatalf("invalid full-role fixture profile: %v\n%s", err, wire)
	}
}

func TestReviewRetargetChecksDownstreamAndRetainsCompletionPin(t *testing.T) {
	f := newReviewRetargetFixture(t, reviewRetargetFixtureOption{selection: func(p *catalog.Prepared) {
		onlyReview := p.Roles[0].Targets[0]
		onlyReview.TargetRef = "r2-review-only"
		onlyReview.SupportedProjectionRefs = []string{catalog.SuccessorReviewProjectionRef}
		p.CapturedTargets = append(p.CapturedTargets, onlyReview)
	}, input: func(fixture currentReviewFixture) { enableReviewRetargetFraming(t, fixture) }})
	owner, err := readJSON[AssignmentV1](f.reader, f.failure.Assignment)
	if err != nil || len(owner.RequiredDownstreamProjectionRefs) == 0 {
		t.Fatal("actual fixture did not capture downstream role requirements", err)
	}
	for _, target := range []string{"r2-review-only", "absent-target"} {
		before := waveManagedSnapshot(t, f.path)
		answer := writeStructuredCue(t, f.root, "reject-"+target+".json", f.state.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": f.failure.Assignment, "action": "dispatch_target", "target_ref": target}}})
		if _, err := (Service{}).Cue(context.Background(), CueInput{RunPath: f.path, AnswerPath: answer}); err == nil || !reflect.DeepEqual(before, waveManagedSnapshot(t, f.path)) || len(roleAttempts(t, f.path)) != 6 {
			t.Fatal("ineligible downstream/absent target changed recovery", target, err)
		}
	}
	answer := writeStructuredCue(t, f.root, "downstream-flash.json", f.state.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": f.failure.Assignment, "action": "dispatch_target", "target_ref": f.alternate}}})
	if _, err := (Service{}).Cue(context.Background(), CueInput{RunPath: f.path, AnswerPath: answer}); err != nil {
		t.Fatal(err)
	}
	state := readRunState(t, f.path)
	if state.PendingInteraction == nil || state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil || stepByRef(&state, "framing_input") == nil {
		t.Fatal("completed retarget did not reach the Framing input boundary")
	}
	brief, err := readJSON[framingInputBriefV1](f.reader, state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := submitReviewCue(t, f.path, brief.InteractionRef, map[string]any{"response_schema": framingInputResponseV2, "action": "use_presented", "presented_input_ref": brief.Facts.PresentedInputRef}); err != nil {
		t.Fatal("fixture-only Framing input failed", err)
	}
	for transition := 0; transition < 10; transition++ {
		state = readRunState(t, f.path)
		seen := map[string]bool{}
		for _, row := range state.AssignmentExecution.Assignments {
			assignment, err := readJSON[AssignmentV1](f.reader, row.AssignmentArtifactRef)
			if err != nil {
				t.Fatal(err)
			}
			if assignment.RoleID != "documentation_writer" || assignment.StageRef != "framing" {
				continue
			}
			decision, err := readJSON[AssignmentDecisionV1](f.reader, *row.DecisionRef)
			if err != nil || decision.SelectedTargetRef != f.alternate || assignment.TargetPolicySource != "approved_downstream_pin" {
				t.Fatal("downstream documentation assignment lost approved alternate", err)
			}
			seen[assignment.StepRef] = len(row.AttemptRefs) != 0 && row.Status == "selected"
			for _, attemptRef := range row.AttemptRefs {
				attempt, err := readJSON[inferenceAttemptWire](f.reader, attemptRef)
				if err != nil {
					t.Fatal(err)
				}
				envelope, err := readJSON[request.ExecutorRequestV8](f.reader, attempt.RequestRef)
				if err != nil || envelope.Target.TargetRef != f.alternate {
					t.Fatal("actual downstream request lost approved target", err)
				}
			}
		}
		if seen["framing_ballots"] && seen["framing_counsel"] {
			count := len(roleAttempts(t, f.path))
			if _, err := (Service{}).Continue(context.Background(), f.path); err != nil || len(roleAttempts(t, f.path)) != count {
				t.Fatal("downstream reopen replayed Review or lost its pin", err)
			}
			return
		}
		if state.PendingInteraction == nil {
			if _, err := (Service{}).Continue(context.Background(), f.path); err != nil {
				t.Fatal(err)
			}
			continue
		}
		log, err := ReadReducedRunLogV2(f.reader, f.path)
		if err != nil || log.State.Interactions[state.PendingInteraction.InteractionRef].Presentation != "framing_questions" {
			t.Fatal("unexpected boundary before actual downstream Counsel", err)
		}
		questions, err := readJSON[semanticQuestionBriefV1](f.reader, state.PendingInteraction.Brief)
		if err != nil {
			t.Fatal(err)
		}
		answers := []deliberate.SemanticTextAnswer{}
		for _, ref := range questions.Facts.PresentedQuestionRefs {
			answers = append(answers, deliberate.SemanticTextAnswer{QuestionRef: ref, Text: "Use an explicit expected result and retain the captured scope."})
		}
		if _, err := submitReviewCue(t, f.path, state.PendingInteraction.InteractionRef, map[string]any{"response_schema": deliberate.FramingTextAnswersV1Schema, "action": "continue", "questionnaire_ref": questions.Facts.QuestionnaireRef, "answers": answers}); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatal("actual downstream assignments did not reach the documentation role's complete required set")
}
