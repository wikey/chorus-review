package run

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/normalize"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

type questionProducer051 struct {
	reader      *store.Store
	state       State
	resolution  ConfigurationResolutionV8
	input       deliberate.FramingInputV2
	wave        rawBallotWaveV2
	responses   []deliberate.RawFindingBallotResponse
	sourceBytes [][]byte
}

func (f questionProducer051) put(t *testing.T, value any) store.ContentRef {
	t.Helper()
	ref, err := putJSON(f.reader, value)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}
func (f questionProducer051) blob(t *testing.T, data []byte) store.ContentRef {
	t.Helper()
	ref, err := f.reader.PutBlob(data)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}
func (f questionProducer051) remove(t *testing.T, ref store.ContentRef) {
	t.Helper()
	data, err := f.reader.ReadBlob(ref)
	if err != nil {
		t.Fatal(err)
	}
	path, err := f.reader.BlobPath(ref)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if got := f.blob(t, data); got != ref {
			t.Fatal("restored content address changed")
		}
	})
}

// Stored-state fixtures exercise projection and inert construction, not Sing/Continue or dispatch.
func newQuestionProducer051(t *testing.T, roles int, equal bool) questionProducer051 {
	t.Helper()
	reader, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "run"))
	if err != nil {
		t.Fatal(err)
	}
	f := questionProducer051{reader: reader}
	refs := []store.ContentRef{}
	for i, role := range []string{"spec", "plan", "constitution", "attachment"} {
		data := []byte("original " + role + " Ω\n")
		if i == 3 {
			data = []byte("binary Ω\n\x00\xff")
		}
		ref := f.blob(t, data)
		refs = append(refs, ref)
		f.sourceBytes = append(f.sourceBytes, data)
		if i != 3 {
			f.state.SourcePackage.SourceRecords = append(f.state.SourcePackage.SourceRecords, SourceRecord{SourceRef: role, RequestAlias: "S" + string(rune('1'+i)), ArtifactRole: role, Materialization: Materialization{Content: &ref}})
		}
	}
	contextRef := f.put(t, deliberate.ReviewContext{SourceRefs: refs})
	f.input = deliberate.FramingInputV2{Schema: deliberate.FramingInputSchemaV2, ReviewContextRef: contextRef, Findings: []deliberate.FramingFinding{
		{Finding: normalize.Finding{StableFindingRef: "f1", CanonicalizedFields: map[string]any{"description": "first complete finding Ω"}}, SourceRefs: []store.ContentRef{refs[0]}},
		{Finding: normalize.Finding{StableFindingRef: "f2", CanonicalizedFields: map[string]any{"description": "second finding with qualifications"}}, SourceRefs: []store.ContentRef{refs[1]}},
	}}
	inputRef, selectionRef := f.put(t, f.input), f.put(t, interactionOutcomeV2{Action: "use_presented"})
	f.wave = rawBallotWaveV2{Schema: rawBallotWaveV2Type, SelectedInputRef: inputRef, SelectionRef: selectionRef, RoleIDs: []string{}, BallotRefs: []store.ContentRef{}, ResponseRefs: []store.ContentRef{}}
	for _, role := range []string{"generalist", "systems_architect"}[:roles] {
		rationale := role + " original reasoning"
		if equal {
			rationale = "same reasoning, separate attribution"
		}
		response := deliberate.RawFindingBallotResponse{Judgments: []deliberate.RawFindingJudgment{
			{FindingRef: "f1", Disposition: "build", MajorEffort: true, Rationale: rationale, Amendments: []deliberate.FindingBoundaryAmendment{{Statement: "keep the external boundary", Rationale: "separate lifecycle", FindingRefs: []string{"f1", "f2"}}}},
			{FindingRef: "f2", Disposition: "defer", Rationale: "await evidence", Amendments: []deliberate.FindingBoundaryAmendment{}},
		}}
		data, _ := json.Marshal(response)
		admitted, err := deliberate.DecodeRawFindingBallot(data, []string{"f1", "f2"}, 2, 2)
		if err != nil {
			t.Fatal(err)
		}
		responseRef := f.put(t, admitted)
		ballotRef := f.put(t, rawFindingBallotV2{Schema: rawFindingBallotV2Type, RoleID: role, ResponseRef: responseRef})
		f.wave.RoleIDs = append(f.wave.RoleIDs, role)
		f.wave.BallotRefs = append(f.wave.BallotRefs, ballotRef)
		f.wave.ResponseRefs = append(f.wave.ResponseRefs, responseRef)
		f.responses = append(f.responses, admitted)
		f.resolution.ResolvedRoles = append(f.resolution.ResolvedRoles, ResolvedRoleV8{RoleID: role, RoleInstructionRef: f.blob(t, []byte("DONOR ROLE "+role)), ReviewInstructionRef: f.blob(t, []byte("DONOR REVIEW "+role)), OrderedTargetRefs: []string{"target-A"}})
	}
	approval := f.put(t, ReviewRecordV2{ReviewRecordSchema: "chorus-review.review-record.v2", FrozenRoster: []FrozenReviewRoleV2{{RoleID: "generalist", DownstreamTargetRef: "target-B"}, {RoleID: "systems_architect", DownstreamTargetRef: "target-A"}}})
	f.state.ReviewControl.ApprovedReviewRecordRef = &approval
	f.wave.ApprovedRosterRef = approval
	waveRef := f.put(t, f.wave)
	ballots := StepState{StepRef: "framing_ballots", StageRef: "framing", Status: "completed", Inputs: []ArtifactRef{{deliberate.FramingInputSchemaV2, inputRef}, {framingInputFamilyV8.ResultType, selectionRef}}, Outputs: []ArtifactRef{{rawBallotWaveV2Type, waveRef}}}
	inputs, err := framingQuestionsInputsV8(reader, ballots, waveRef)
	if err != nil {
		t.Fatal(err)
	}
	f.state.Steps = []StepState{{StepRef: "framing_input", Status: "completed", Inputs: []ArtifactRef{{"chorus-review.framing-attachment.v1", refs[3]}}}, ballots, {StepRef: "framing_questions", StageRef: "framing", Status: "running", Inputs: inputs}}
	cap := 100
	f.resolution.EffectiveProfile = EffectiveProfileV8{ProfileID: "test", QuestionReviewRole: "generalist", QuestionMaxImmediate: &cap}
	f.resolution.EffectiveFocus.FocusID = "design-review"
	for _, id := range []string{"target-A", "target-B", "target-C"} {
		target := catalog.ResolvedTarget{TargetRef: id, Model: id, SupportedProjectionRefs: []string{catalog.SemanticQuestionsProjectionRef}}
		f.resolution.CapturedTargetRegistry = append(f.resolution.CapturedTargetRegistry, ResolvedTargetV4{TargetRef: id, ResolvedTargetRef: f.put(t, target), SupportedProjectionRefs: target.SupportedProjectionRefs})
	}
	f.resolution.ReviewConstructionBinding = ReviewConstructionBindingV2{FocusPromptRef: f.blob(t, []byte("FOCUS criteria")), ResponseAuthorityRef: f.blob(t, []byte("Submit one complete result.")), SourcePresentationContractRef: f.blob(t, []byte("captured presentation metadata")), PersonaPromptRef: f.blob(t, []byte("DONOR PERSONA")), ReviewPromptRef: f.blob(t, []byte("DONOR PROFILE REVIEW"))}
	for _, item := range []struct {
		kind catalog.PromptKind
		id   string
		ref  store.ContentRef
	}{{catalog.PromptKindFocus, "focus", f.resolution.ReviewConstructionBinding.FocusPromptRef}, {catalog.PromptKindFramingQuestionGeneration, "questions", f.blob(t, []byte("QUESTION TASK criteria"))}} {
		f.resolution.PromptBindings = append(f.resolution.PromptBindings, catalog.CompiledPromptV3{PromptKind: item.kind, PromptID: item.id, Content: item.ref})
	}
	for _, item := range []struct{ kind, name string }{{"semantic-framing-questions-v1", "semantic-framing-questions-v1.schema.json"}, {"semantic-framing-questions-generation-v1", "generation/semantic-framing-questions-v1.shared.schema.json"}} {
		data, err := productschema.Read(item.name)
		if err != nil {
			t.Fatal(err)
		}
		f.resolution.DeliberationBinding = append(f.resolution.DeliberationBinding, ArtifactRef{"chorus-review." + item.kind + ".schema", f.blob(t, data)})
	}
	f.resolution.BundleBindingRef = f.put(t, BundleBindingV1{})
	f.state.Configuration.Resolution = ArtifactRef{ConfigurationResolutionArtifactV8, f.put(t, f.resolution)}
	return f
}

func Test051QuestionProducerPacket(t *testing.T) {
	for _, variant := range []string{"one_role", "two_roles", "equal_payloads", "zero_cap", "reversed_order", "copied_ballot", "copied_wave", "ballots_running", "pending", "wrong_question_step", "missing_wave", "missing_ballot", "bad_ballot_json", "missing_source"} {
		t.Run(variant, func(t *testing.T) {
			roles := 2
			if variant == "one_role" {
				roles = 1
			}
			f := newQuestionProducer051(t, roles, variant == "equal_payloads")
			positive, err := readSemanticQuestionOperandsV8(f.reader, f.state)
			if err != nil {
				t.Fatal(err)
			}
			want := positive.task
			switch variant {
			case "zero_cap":
				*f.resolution.EffectiveProfile.QuestionMaxImmediate = 0
			case "reversed_order":
				f.wave.BallotRefs[0], f.wave.BallotRefs[1] = f.wave.BallotRefs[1], f.wave.BallotRefs[0]
				want.Ballots[0], want.Ballots[1] = want.Ballots[1], want.Ballots[0]
			case "copied_ballot":
				response := f.responses[0]
				response.Judgments[0].Disposition = "captured-value"
				ref := f.put(t, response)
				f.wave.BallotRefs[0] = f.put(t, rawFindingBallotV2{Schema: "copied-schema", RoleID: "generalist", ResponseRef: ref})
				want.Ballots[0].Response = response
				want.Ballots[0].BallotRef = f.wave.BallotRefs[0]
				want.SupportAliases["ballot:generalist"] = deliberate.CounselSourceLocation{ContentRef: ref}
			case "copied_wave":
				f.wave.Schema = "copied-wave"
				f.wave.RoleIDs = []string{}
				f.wave.ResponseRefs = nil
			case "ballots_running":
				f.state.Steps[1].Status = "running"
			case "pending":
				f.state.PendingInteraction = &PendingInteraction{InteractionRef: "current"}
			case "wrong_question_step":
				f.state.Steps[2].StageRef = "options"
			case "missing_wave":
				f.state.Steps[2].Inputs = nil
			case "missing_ballot":
				f.remove(t, f.wave.BallotRefs[0])
			case "bad_ballot_json":
				f.wave.BallotRefs[0] = f.blob(t, []byte("{"))
			case "missing_source":
				f.remove(t, *f.state.SourcePackage.SourceRecords[0].Materialization.Content)
			}
			if variant == "reversed_order" || variant == "copied_ballot" || variant == "copied_wave" || variant == "bad_ballot_json" {
				f.state.Steps[2].Inputs[3].Content = f.put(t, f.wave)
			}
			got, err := readSemanticQuestionOperandsV8(f.reader, f.state)
			bad := variant == "ballots_running" || variant == "pending" || variant == "wrong_question_step" || strings.HasPrefix(variant, "missing_") || variant == "bad_ballot_json"
			if bad {
				if err == nil {
					t.Fatal("missing current join or actual operand accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.task, want) || !reflect.DeepEqual(got.task.Findings, f.input.Findings) {
				t.Fatal("complete task, original ordering or captured values changed")
			}
			if len(got.task.Ballots) != roles || len(got.sources) != 5 {
				t.Fatalf("packet sizes %d/%d", len(got.task.Ballots), len(got.sources))
			}
			if variant == "equal_payloads" && (f.wave.ResponseRefs[0] != f.wave.ResponseRefs[1] || got.task.Ballots[0].BallotRef == got.task.Ballots[1].BallotRef) {
				t.Fatal("equal responses lost separate role attribution")
			}
			for i := 0; i < 3; i++ {
				if !bytes.Equal(got.sources[i].Content, f.sourceBytes[i]) {
					t.Fatal("source bytes changed")
				}
			}
			if string(got.sources[3].Content) != "base64:"+base64.StdEncoding.EncodeToString(f.sourceBytes[3]) {
				t.Fatal("binary attachment changed")
			}
			wire, _ := json.Marshal(got.task)
			if bytes.Contains(wire, []byte("max_immediate_questions")) || bytes.Contains(wire, []byte(`"answers"`)) {
				t.Fatal("task includes cap/future answers")
			}
		})
	}
}

func Test051QuestionProducerPrincipal(t *testing.T) {
	for _, variant := range []string{"approved_B_not_original_A", "no_donor_bodies", "copied_record_metadata", "no_approval", "absent_role", "target_alias_is_not_role", "absent_target", "missing_target_body", "missing_record_body", "bad_record_json"} {
		t.Run(variant, func(t *testing.T) {
			f := newQuestionProducer051(t, 2, false)
			positive, err := readSemanticQuestionPrincipalV8(f.reader, f.state, f.resolution)
			if err != nil || positive.Target.TargetRef != "target-B" {
				t.Fatalf("positive pin: %#v %v", positive, err)
			}
			switch variant {
			case "no_donor_bodies":
				for _, role := range f.resolution.ResolvedRoles {
					f.remove(t, role.RoleInstructionRef)
					f.remove(t, role.ReviewInstructionRef)
				}
			case "copied_record_metadata":
				record, err := readJSON[ReviewRecordV2](f.reader, *f.state.ReviewControl.ApprovedReviewRecordRef)
				if err != nil {
					t.Fatal(err)
				}
				record.ReviewRecordSchema = "captured-record"
				record.ProviderSelectedCount = 999
				ref := f.put(t, record)
				f.state.ReviewControl.ApprovedReviewRecordRef = &ref
			case "no_approval":
				f.state.ReviewControl.ApprovedReviewRecordRef = nil
			case "absent_role":
				f.resolution.EffectiveProfile.QuestionReviewRole = "absent"
			case "target_alias_is_not_role":
				f.resolution.EffectiveProfile.QuestionReviewRole = "target-B"
			case "absent_target":
				f.resolution.CapturedTargetRegistry = f.resolution.CapturedTargetRegistry[:1]
			case "missing_target_body":
				f.remove(t, positive.TargetRef)
			case "missing_record_body":
				f.remove(t, *f.state.ReviewControl.ApprovedReviewRecordRef)
			case "bad_record_json":
				ref := f.blob(t, []byte("{"))
				f.state.ReviewControl.ApprovedReviewRecordRef = &ref
			}
			got, err := readSemanticQuestionPrincipalV8(f.reader, f.state, f.resolution)
			if variant != "approved_B_not_original_A" && variant != "no_donor_bodies" && variant != "copied_record_metadata" {
				if err == nil {
					t.Fatal("missing target join admitted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Target.TargetRef != "target-B" || got.Pin != *f.state.ReviewControl.ApprovedReviewRecordRef || got.Role.Instruction != "" || got.Role.ReviewInstruction != "" {
				t.Fatal("target pin or persona isolation changed")
			}
		})
	}
}

const questionResponse051 = `{"questions":[{"question_ref":"q1","text":"Which boundary should change?","premise":"The current boundary is assumed necessary.","asking_now_reason":"Different work follows from the boundary.","finding_refs":["f1"],"support_refs":["source:S1"],"offered_outcomes":[],"role_positions":[{"role_ref":"generalist","ballot_refs":["ballot:generalist"],"position":"Retain the boundary pending evidence.","qualifications":[]}],"dependencies":[]}]}`

func Test051QuestionProducerConstruction(t *testing.T) {
	f := newQuestionProducer051(t, 2, false)
	operands, err := readSemanticQuestionOperandsV8(f.reader, f.state)
	if err != nil {
		t.Fatal(err)
	}
	principal, err := readSemanticQuestionPrincipalV8(f.reader, f.state, f.resolution)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range f.resolution.ResolvedRoles {
		f.remove(t, role.RoleInstructionRef)
		f.remove(t, role.ReviewInstructionRef)
	}
	f.remove(t, f.resolution.ReviewConstructionBinding.PersonaPromptRef)
	f.remove(t, f.resolution.ReviewConstructionBinding.ReviewPromptRef)
	first, err := prepareSemanticQuestionCallV8(f.reader, f.state, f.resolution, operands, principal, 7, nil)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(first.envelope.RenderedRequest, []byte("DONOR")) || !bytes.Contains(first.envelope.RenderedRequest, []byte("FOCUS criteria")) || !bytes.Contains(first.envelope.RenderedRequest, []byte("QUESTION TASK criteria")) {
		t.Fatal("donor instructions active or task instructions missing")
	}
	if first.call.Target.TargetRef != "target-B" || first.call.ContextRef != catalog.ContextSemanticQuestions || first.envelope.EffectiveReviewInstructionRef == nil || *first.envelope.EffectiveReviewInstructionRef != principal.Resolved.ReviewInstructionRef {
		t.Fatal("route/provenance changed")
	}
	var task request.SemanticQuestionsTaskInput
	if err := json.Unmarshal(first.envelope.RequestSuffixParts[0].Content, &task); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(task, operands.task) {
		t.Fatal("constructed task changed")
	}
	owner, err := readJSON[AssignmentV1](f.reader, first.call.AssignmentRef)
	if err != nil {
		t.Fatal(err)
	}
	if owner.StepRef != "framing_questions" || owner.AttemptNumber != 1 || owner.TargetPolicySource != "approved_downstream_pin" || owner.ApprovedDownstreamPinRef == nil || *owner.ApprovedDownstreamPinRef != principal.Pin {
		t.Fatal("assignment pin changed")
	}
	second, err := prepareSemanticQuestionCallV8(f.reader, f.state, f.resolution, operands, principal, 7, &first.call.DecisionRef)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.wire, second.wire) || first.requestRef != second.requestRef {
		t.Fatal("recorded decision did not preserve exact request")
	}
	decision := first.call.DecisionRef
	row := AssignmentState{AssignmentArtifactRef: first.call.AssignmentRef, DecisionRef: &decision}
	for _, boundary := range []string{"initial", "hydrated"} {
		t.Run(boundary, func(t *testing.T) {
			call := first.call
			if boundary == "hydrated" {
				var err error
				call, err = hydrateCapturedSemanticQuestionCallV8(f.reader, row, first.envelope, f.resolution.BundleBindingRef, store.ContentRef{}, nil)
				if err != nil {
					t.Fatal(err)
				}
			}
			value, err := call.Parse([]byte(questionResponse051))
			if err != nil {
				t.Fatal(err)
			}
			if err := call.Semantic(value); err != nil {
				t.Fatal(err)
			}
			q := value.(deliberate.SemanticQuestionsV1).Questions[0]
			if q.RolePositions[0].BallotRefs[0] != operands.task.Ballots[0].BallotRef || q.SupportRefs[0] != operands.task.SupportAliases["source:S1"] {
				t.Fatal("fresh response aliases changed")
			}
			if err := call.Semantic(map[string]any{}); err == nil {
				t.Fatal("untyped result accepted")
			}
		})
	}
	// Captured hydration needs the stored task, not its former input publications or donor bodies.
	f.remove(t, operands.waveRef)
	f.remove(t, operands.selected.InputRef)
	f.remove(t, *f.state.ReviewControl.ApprovedReviewRecordRef)
	for _, variant := range []string{"captured_values", "missing_decision", "wrong_step", "bad_task_json", "missing_bundle"} {
		t.Run(variant, func(t *testing.T) {
			envelope := first.envelope
			envelope.RequestSuffixParts = append([]request.PartV2{}, envelope.RequestSuffixParts...)
			current := row
			bundle := f.resolution.BundleBindingRef
			switch variant {
			case "captured_values":
				envelope.Target.Model = "captured-model"
				envelope.ResponseContract.ArtifactType = "captured-artifact"
			case "missing_decision":
				current.DecisionRef = nil
			case "wrong_step":
				other := owner
				other.StepRef = "options_generate"
				current.AssignmentArtifactRef = f.put(t, other)
			case "bad_task_json":
				envelope.RequestSuffixParts[0].Content = []byte("{")
			case "missing_bundle":
				bundle = f.blob(t, []byte("missing bundle"))
				f.remove(t, bundle)
			}
			call, err := hydrateCapturedSemanticQuestionCallV8(f.reader, current, envelope, bundle, store.ContentRef{}, nil)
			if variant != "captured_values" {
				if err == nil {
					t.Fatal("missing current join or operand accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if call.Target.Model != "captured-model" || call.ContractType != "captured-artifact" {
				t.Fatal("captured metadata reinterpreted")
			}
		})
	}
}

func Test051QuestionProducerFreshAdmission(t *testing.T) {
	for _, variant := range []string{"question", "empty", "unknown_support", "misowned_ballot", "unknown_role_empty_ballots", "foreign_finding", "captured_schema"} {
		t.Run(variant, func(t *testing.T) {
			f := newQuestionProducer051(t, 2, false)
			operands, err := readSemanticQuestionOperandsV8(f.reader, f.state)
			if err != nil {
				t.Fatal(err)
			}
			_, schema, err := capturedForwardSchema(f.reader, f.resolution, "semantic-framing-questions-v1")
			if err != nil {
				t.Fatal(err)
			}
			data := []byte(questionResponse051)
			switch variant {
			case "empty":
				data = []byte(`{"questions":[]}`)
			case "unknown_support":
				data = bytes.Replace(data, []byte("source:S1"), []byte("foreign"), 1)
			case "misowned_ballot":
				data = bytes.Replace(data, []byte("ballot:generalist"), []byte("ballot:systems_architect"), 1)
			case "unknown_role_empty_ballots":
				data = bytes.Replace(data, []byte(`"role_ref":"generalist"`), []byte(`"role_ref":"foreign"`), 1)
				data = bytes.Replace(data, []byte(`["ballot:generalist"]`), []byte(`[]`), 1)
			case "foreign_finding":
				data = bytes.Replace(data, []byte(`"f1"`), []byte(`"foreign"`), 1)
			case "captured_schema":
				var shape map[string]any
				if err := json.Unmarshal(schema, &shape); err != nil {
					t.Fatal(err)
				}
				shape["$defs"].(map[string]any)["text"].(map[string]any)["minLength"] = 1000
				schema, err = json.Marshal(shape)
				if err != nil {
					t.Fatal(err)
				}
			}
			parse, semantic := semanticQuestionAdmissionCallbacksV8(operands.task, schema)
			value, err := parse(data)
			canonicalFault := variant == "unknown_support" || variant == "misowned_ballot" || variant == "unknown_role_empty_ballots" || variant == "captured_schema"
			if canonicalFault {
				if err == nil {
					t.Fatal("fresh binding/schema failure deferred")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			err = semantic(value)
			if variant == "foreign_finding" {
				if err == nil {
					t.Fatal("foreign finding admitted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
