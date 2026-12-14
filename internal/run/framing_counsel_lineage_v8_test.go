package run

import (
	"fmt"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
	"go.yaml.in/yaml/v3"
)

func TestCounselApprovedLineageV8(t *testing.T) {
	for _, hops := range []int{0, 1, 2, 4} {
		t.Run(fmt.Sprintf("valid_%d_hops", hops), func(t *testing.T) {
			f := newCounselLineageFixture(t, hops)
			if err := validateCounselLineageV8(f.reader, f.state, f.current(), f.role); err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, tc := range []struct {
		name   string
		hops   int
		mutate func(*counselLineageFixture)
	}{
		{"foreign_root_pin", 0, func(f *counselLineageFixture) { f.owner.ApprovedDownstreamPinRef = &f.other; f.publishLeaf() }},
		{"foreign_root_target", 0, func(f *counselLineageFixture) { f.decision.SelectedTargetRef = "alternate"; f.publishLeaf() }},
		{"foreign_role", 2, func(f *counselLineageFixture) { f.owner.RoleID = "other-role"; f.publishLeaf() }},
		{"foreign_configuration", 2, func(f *counselLineageFixture) { f.owner.ConfigurationResolutionRef = f.other; f.publishLeaf() }},
		{"foreign_instruction", 2, func(f *counselLineageFixture) { f.owner.RoleInstructionRef = f.other; f.publishLeaf() }},
		{"missing_predecessor", 2, func(f *counselLineageFixture) {
			f.owner.PredecessorAssignmentRef = stringPtr("missing")
			f.publishLeaf()
		}},
		{"cyclic_predecessor", 2, func(f *counselLineageFixture) {
			f.owner.PredecessorAssignmentRef = &f.owner.AssignmentRef
			f.publishLeaf()
		}},
		{"broken_supersession", 2, func(f *counselLineageFixture) {
			f.state.AssignmentExecution.Assignments[1].SupersededBy = stringPtr("other")
		}},
		{"closed_predecessor", 2, func(f *counselLineageFixture) { f.state.AssignmentExecution.Assignments[1].Status = "selected" }},
		{"stale_leaf", 2, func(f *counselLineageFixture) { f.state.AssignmentExecution.Assignments[2].Status = "superseded" }},
		{"duplicate_identity", 2, func(f *counselLineageFixture) {
			f.state.AssignmentExecution.Assignments = append(f.state.AssignmentExecution.Assignments, f.state.AssignmentExecution.Assignments[2])
		}},
		{"wrong_attempt_number", 2, func(f *counselLineageFixture) { f.owner.AttemptNumber++; f.publishLeaf() }},
		{"foreign_predecessor_content", 2, func(f *counselLineageFixture) { f.decision.PredecessorAssignmentRef = &f.other; f.publishLeaf() }},
		{"foreign_answer_pin", 2, func(f *counselLineageFixture) { f.owner.ApprovedDownstreamPinRef = &f.other; f.publishLeaf() }},
		{"foreign_operator_input", 2, func(f *counselLineageFixture) { f.decision.OperatorInputRef = &f.other; f.publishLeaf() }},
		{"unrooted_assignment", 2, func(f *counselLineageFixture) { f.unroot(f.current()) }},
		{"unrooted_decision", 2, func(f *counselLineageFixture) { f.unroot(*f.state.AssignmentExecution.Assignments[2].DecisionRef) }},
		{"unrooted_answer", 2, func(f *counselLineageFixture) { f.unroot(*f.decision.AnswerRef) }},
		{"wrong_answer_schema", 2, func(f *counselLineageFixture) { f.answer.CueSchema = "other"; f.publishAnswer() }},
		{"missing_answer_action", 2, func(f *counselLineageFixture) { f.answer.Response.AssignmentActions = nil; f.publishAnswer() }},
		{"foreign_answer_assignment", 2, func(f *counselLineageFixture) {
			f.answer.Response.AssignmentActions[0].AssignmentRef = f.other
			f.publishAnswer()
		}},
		{"duplicate_answer_action", 2, func(f *counselLineageFixture) {
			f.answer.Response.AssignmentActions = append(f.answer.Response.AssignmentActions, f.answer.Response.AssignmentActions[0])
			f.publishAnswer()
		}},
		{"foreign_answer_action", 2, func(f *counselLineageFixture) {
			f.answer.Response.AssignmentActions[0].Action = "dispatch_target"
			f.publishAnswer()
		}},
		{"same_target_retry_changes_target", 2, func(f *counselLineageFixture) { f.decision.SelectedTargetRef = "alternate"; f.publishLeaf() }},
		{"old_roster_unavailable", 2, func(f *counselLineageFixture) {
			f.state.ReviewControl.ApprovedReviewRecordRef = nil
			f.role = ballotRoleAuthorityV8{}
		}},
		{"owner_schema_copy", 2, func(f *counselLineageFixture) {
			f.owner.AssignmentSchema = "synthetic-captured-assignment"
			if validateAssignment(f.owner) == nil {
				f.t.Fatal("fresh assignment admission accepted invalid new schema")
			}
			f.publishLeaf()
		}},
		{"unreadable_decision", 2, func(f *counselLineageFixture) {
			f.state.AssignmentExecution.Assignments[2].DecisionRef = &f.other
		}},
		{"unreadable_answer", 2, func(f *counselLineageFixture) {
			f.decision.AnswerRef, f.decision.OperatorInputRef, f.owner.ApprovedDownstreamPinRef = &f.other, &f.other, &f.other
			f.publishLeaf()
		}},
		{"current_decision_missing", 2, func(f *counselLineageFixture) { f.state.AssignmentExecution.Assignments[2].DecisionRef = nil }},
		{"current_step_missing", 2, func(f *counselLineageFixture) { f.state.Steps = nil }},
		{"leaf_has_successor", 2, func(f *counselLineageFixture) {
			f.state.AssignmentExecution.Assignments[2].SupersededBy = stringPtr("next")
		}},
		{"owner_unavailable", 2, func(f *counselLineageFixture) {
			f.state.AssignmentExecution.Assignments[2].AssignmentArtifactRef = store.ContentRef{BlobRef: "sha256:" + strings.Repeat("f", 64), ByteLength: 1}
		}},
		{"owner_malformed", 2, func(f *counselLineageFixture) {
			f.state.AssignmentExecution.Assignments[2].AssignmentArtifactRef = f.other
		}},
		{"predecessor_unavailable", 2, func(f *counselLineageFixture) {
			f.state.AssignmentExecution.Assignments[1].AssignmentArtifactRef = store.ContentRef{BlobRef: "sha256:" + strings.Repeat("f", 64), ByteLength: 1}
		}},
	} {
		refusal := false
		switch tc.name {
		case "missing_predecessor", "cyclic_predecessor", "broken_supersession", "closed_predecessor", "stale_leaf", "duplicate_identity", "current_decision_missing", "current_step_missing", "leaf_has_successor", "owner_unavailable", "owner_malformed", "predecessor_unavailable":
			refusal = true
		}
		group := "captured_projection/"
		if refusal {
			group = "current_selection_and_needed_data/"
		}
		t.Run(group+tc.name, func(t *testing.T) {
			f := newCounselLineageFixture(t, tc.hops)
			tc.mutate(f)
			err := validateCounselLineageV8(f.reader, f.state, f.current(), f.role)
			if refusal && err == nil {
				t.Fatal("lineage lookup concealed current selection or needed data")
			}
			if !refusal && err != nil {
				t.Fatalf("lineage lookup re-admitted captured metadata: %v", err)
			}
		})
	}
}

type counselLineageFixture struct {
	t        *testing.T
	reader   *store.Store
	state    State
	role     ballotRoleAuthorityV8
	other    store.ContentRef
	owner    AssignmentV1
	decision AssignmentDecisionV1
	answer   capturedAssignmentRecoveryCue
}

func newCounselLineageFixture(t *testing.T, hops int) *counselLineageFixture {
	t.Helper()
	reader, _, err := store.OpenWriter(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	put := func(value string) store.ContentRef {
		ref, err := reader.PutBlob([]byte(value))
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	config, pin, instruction, shape, other := put("config"), put("approved"), put("instruction"), put("shape"), put("other")
	f := &counselLineageFixture{t: t, reader: reader, other: other}
	f.role = ballotRoleAuthorityV8{Role: catalog.Role{RoleID: "counsel"}, Resolved: ResolvedRoleV8{RoleInstructionRef: instruction}, Target: catalog.ResolvedTarget{TargetRef: "primary"}, Pin: pin}
	f.state = State{Configuration: ConfigurationState{Resolution: ArtifactRef{ConfigurationResolutionArtifactV8, config}}, ReviewControl: ReviewControlState{ApprovedReviewRecordRef: &pin}, Steps: []StepState{{StepRef: "framing_counsel", StageRef: "framing", Status: "awaiting_input"}}}
	for hop := 0; hop <= hops; hop++ {
		id := fmt.Sprintf("assignment-%06d", hop+1)
		f.owner = AssignmentV1{AssignmentSchema: AssignmentArtifactV1, AssignmentRef: id, ConfigurationResolutionRef: config, StageRef: "framing", StepRef: "framing_counsel", TaskRef: fmt.Sprintf("framing-counsel-%06d", hop+1), MemberID: "counsel", RoleID: "counsel", RoleInstructionRef: instruction, CanonicalResponseContractRef: shape, GenerationProjectionRef: shape, ProjectionRef: catalog.ProblemCounselProjectionRef, ConstructionInputRefs: []ArtifactRef{{ConfigurationResolutionArtifactV8, config}}, TargetPolicySource: "approved_downstream_pin", ApprovedDownstreamPinRef: &pin, CompatibleRegistryTargetRefs: []string{"primary", "alternate"}, RequiredDownstreamProjectionRefs: []string{}, ReviewMemberCompatibleTargetRefs: []string{}, AttemptNumber: hop + 1}
		f.decision = AssignmentDecisionV1{DecisionSchema: AssignmentDecisionArtifactV1, DecisionRef: fmt.Sprintf("decision-%d", hop), Source: "profile_policy", Action: "dispatch_profile_target", SelectedTargetRef: "primary", CommittedAt: "2026-09-30T12:00:00Z"}
		if hop > 0 {
			prior := &f.state.AssignmentExecution.Assignments[hop-1]
			prior.Status, prior.SupersededBy = "superseded", &id
			f.answer = capturedAssignmentRecoveryCue{CueSchema: "chorus-review.cue-response.v2", InteractionRef: fmt.Sprintf("interaction-%06d", hop), Response: assignmentRecoveryResponseV1{ResponseSchema: "chorus-review.assignment-recovery-response.v1", Action: "resolve_assignments", AssignmentActions: []assignmentRecoveryActionV1{{AssignmentRef: prior.AssignmentArtifactRef, Action: "retry_same_target"}}}}
			answerRef, err := putJSON(reader, f.answer)
			if hop%2 == 1 {
				var wire []byte
				wire, err = yaml.Marshal(f.answer)
				if err == nil {
					answerRef, err = reader.PutBlob(wire)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			f.owner.TargetPolicySource, f.owner.ApprovedDownstreamPinRef, f.owner.PredecessorAssignmentRef = "recovery_pin", &answerRef, &prior.AssignmentRef
			f.decision.Source, f.decision.Action, f.decision.AnswerRef, f.decision.OperatorInputRef, f.decision.PredecessorAssignmentRef = "operator_cue", "retry_same_target", &answerRef, &answerRef, &prior.AssignmentArtifactRef
			f.state.Steps[0].Inputs = append(f.state.Steps[0].Inputs, ArtifactRef{"chorus-review.cue-response.v2", answerRef})
		}
		f.state.AssignmentExecution.Assignments = append(f.state.AssignmentExecution.Assignments, AssignmentState{AssignmentRef: id, Status: "unresolved"})
		f.publishLeaf()
	}
	return f
}

func (f *counselLineageFixture) current() store.ContentRef {
	return f.state.AssignmentExecution.Assignments[len(f.state.AssignmentExecution.Assignments)-1].AssignmentArtifactRef
}

func (f *counselLineageFixture) unroot(ref store.ContentRef) {
	inputs := []ArtifactRef{}
	for _, input := range f.state.Steps[0].Inputs {
		if input.Content != ref {
			inputs = append(inputs, input)
		}
	}
	f.state.Steps[0].Inputs = inputs
}

func (f *counselLineageFixture) publishLeaf() {
	f.t.Helper()
	row := &f.state.AssignmentExecution.Assignments[len(f.state.AssignmentExecution.Assignments)-1]
	f.unroot(row.AssignmentArtifactRef)
	if row.DecisionRef != nil {
		f.unroot(*row.DecisionRef)
	}
	ref, err := putJSON(f.reader, f.owner)
	if err != nil {
		f.t.Fatal(err)
	}
	f.decision.AssignmentRef = ref
	decision, err := putJSON(f.reader, f.decision)
	if err != nil {
		f.t.Fatal(err)
	}
	row.AssignmentArtifactRef, row.DecisionRef = ref, &decision
	f.state.Steps[0].Inputs = append(f.state.Steps[0].Inputs, ArtifactRef{AssignmentArtifactV1, ref}, ArtifactRef{AssignmentDecisionArtifactV1, decision})
}

func (f *counselLineageFixture) publishAnswer() {
	f.t.Helper()
	f.unroot(*f.decision.AnswerRef)
	ref, err := putJSON(f.reader, f.answer)
	if err != nil {
		f.t.Fatal(err)
	}
	f.owner.ApprovedDownstreamPinRef, f.decision.AnswerRef, f.decision.OperatorInputRef = &ref, &ref, &ref
	f.state.Steps[0].Inputs = append(f.state.Steps[0].Inputs, ArtifactRef{"chorus-review.cue-response.v2", ref})
	f.publishLeaf()
}
