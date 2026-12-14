package run

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

// Manual examples and a poor semantic peer share real fresh ingress. These
// assertions establish carriage, not question usefulness or provider quality.
// Independent readback owns those semantic judgments; no runtime judge is added.
func Test051QuestionMeaningReadback(t *testing.T) {
	reader, _, err := store.OpenWriter(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	read := func(dir, name string) []byte {
		t.Helper()
		body, err := os.ReadFile(filepath.Join("testdata", dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	marshal := func(value any) []byte {
		t.Helper()
		body, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	put := func(body []byte) store.ContentRef {
		t.Helper()
		ref, err := reader.PutBlob(body)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	spec := read("counsel051-readback", "source-spec.md")
	plan := read("counsel051-readback", "source-plan.md")
	aliases := map[string]deliberate.CounselSourceLocation{"source:S1": {ContentRef: put(spec)}, "source:S2": {ContentRef: put(plan)}}
	inventory := []string{"f-access", "f-retention", "f-filename", "f-terminology", "f-desktop"}
	concerns := []string{
		"The download plan omits the existing ownership check required for account isolation.",
		"The plan has no workflow that removes expired objects and metadata and retries failed deletion.",
		"The shared display filename makes two downloaded exports hard to distinguish.",
		"Export terminology differs across twelve translated help catalogs.",
		"The desktop-browser proposal expands beyond the accepted manual-web boundary.",
	}
	findings := []any{}
	for i, ref := range inventory {
		if !strings.Contains(string(plan), concerns[i]) {
			t.Fatal("finding differs from supplied plan", ref)
		}
		findings = append(findings, map[string]any{"finding": map[string]any{"stable_finding_ref": ref, "canonicalized_fields": map[string]any{"concern": concerns[i]}}, "source_refs": []store.ContentRef{aliases["source:S1"].ContentRef, aliases["source:S2"].ContentRef}})
	}
	input := put(marshal(map[string]any{"findings": findings}))
	for i, ref := range inventory {
		aliases["finding:"+ref] = deliberate.CounselSourceLocation{ContentRef: input, Pointer: fmt.Sprintf("/findings/%d", i)}
	}
	var task request.SemanticQuestionsTaskInput
	if err = json.Unmarshal(marshal(map[string]any{"findings": findings, "support_aliases": aliases}), &task); err != nil {
		t.Fatal(err)
	}
	var ballots []struct {
		RoleRef  string          `json:"role_ref"`
		Response json.RawMessage `json:"response"`
	}
	if err = json.Unmarshal(read("questions051-readback", "ballots.json"), &ballots); err != nil {
		t.Fatal(err)
	}
	for _, ballot := range ballots {
		value, err := deliberate.DecodeRawFindingBallot(ballot.Response, inventory, 2, 2)
		if err != nil {
			t.Fatal("manual ballot", ballot.RoleRef, err)
		}
		ref := put(marshal(value))
		task.Ballots = append(task.Ballots, request.SemanticQuestionsBallotInput{Alias: "ballot:" + ballot.RoleRef, RoleRef: ballot.RoleRef, BallotRef: ref, Response: value})
	}
	if len(task.Ballots) != 2 {
		t.Fatal("manual complete ballot set changed")
	}
	schema, err := productschema.Read("semantic-framing-questions-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	positive := read("questions051-readback", "questions.json")
	var poor map[string]any
	if err = json.Unmarshal(positive, &poor); err != nil {
		t.Fatal(err)
	}
	questions := poor["questions"].([]any)
	filename := questions[0].(map[string]any)
	filename["text"] = "Should clearer filenames and all twelve terminology catalogs both be completed as one release prerequisite?"
	filename["dependencies"] = []any{map[string]any{"question_ref": "q-terminology", "condition": "Any filename improvement requires the full terminology refresh first."}}
	filename["role_positions"].([]any)[1].(map[string]any)["position"] = "The architect opposes clearer filenames and requires terminology refresh instead."
	questions[2].(map[string]any)["premise"] = "The operator may prefer to assume an existing scheduler deletes both stores atomically at any required throughput."
	var admittedPositive deliberate.SemanticQuestionsV1
	for _, tc := range []struct {
		name, fault string
		body        []byte
	}{
		{"manual_questions", "", positive},
		{"admissible_poor_peer", "bundles independent optional work into a release gate; invents opposition/dependency; resolves missing feasibility by preference", marshal(poor)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			decode, policy := semanticQuestionAdmissionCallbacksV8(task, schema)
			value, err := decode(tc.body)
			if err != nil {
				t.Fatal(err)
			}
			if err = policy(value); err != nil {
				t.Fatal("meaning is not a runtime eligibility gate", err)
			}
			admitted := value.(deliberate.SemanticQuestionsV1)
			if len(admitted.Questions) != 4 {
				t.Fatal("manual question order/count changed")
			}
			var wire, normalized map[string]any
			if err = json.Unmarshal(tc.body, &wire); err != nil {
				t.Fatal(err)
			}
			body := marshal(admitted)
			if err = json.Unmarshal(body, &normalized); err != nil {
				t.Fatal(err)
			}
			for i, q := range admitted.Questions {
				original := wire["questions"].([]any)[i].(map[string]any)
				supports := original["support_refs"].([]any)
				if len(supports) != len(q.SupportRefs) {
					t.Fatal("support count changed")
				}
				for j, alias := range supports {
					if q.SupportRefs[j] != aliases[alias.(string)] {
						t.Fatal("support binding changed", alias)
					}
				}
				positions := original["role_positions"].([]any)
				for j, position := range q.RolePositions {
					refs := positions[j].(map[string]any)["ballot_refs"].([]any)
					if len(refs) != len(position.BallotRefs) {
						t.Fatal("ballot association count changed")
					}
					for k, alias := range refs {
						binding := task.BallotBindings()[alias.(string)]
						if position.RoleRef != binding.RoleRef || position.BallotRefs[k] != binding.ContentRef {
							t.Fatal("role-owned ballot changed", alias)
						}
					}
				}
			}
			var omitBindings func(any)
			omitBindings = func(value any) {
				switch v := value.(type) {
				case map[string]any:
					delete(v, "support_refs")
					delete(v, "ballot_refs")
					for _, child := range v {
						omitBindings(child)
					}
				case []any:
					for _, child := range v {
						omitBindings(child)
					}
				}
			}
			omitBindings(wire)
			omitBindings(normalized)
			if !reflect.DeepEqual(wire, normalized) {
				t.Fatal("admission changed questions, consequences, qualifications, attribution or dependencies")
			}
			ref := put(body)
			captured, err := readJSON[deliberate.SemanticQuestionsV1](reader, ref)
			if err != nil || !reflect.DeepEqual(captured, admitted) {
				t.Fatal("captured readback changed meaning", err)
			}
			if tc.fault == "" {
				admittedPositive = admitted
			}
			t.Logf("manual_case=%s raw=%s admitted=%s expected_independent_readback_fault=%q", tc.name, put(tc.body).BlobRef, ref.BlobRef, tc.fault)
		})
	}
	if len(admittedPositive.Questions) != 4 {
		t.Fatal("positive case did not complete")
	}
	questionnaire := put(marshal(admittedPositive))
	presented := []string{}
	for _, q := range admittedPositive.Questions {
		presented = append(presented, q.QuestionRef)
	}
	answerSchema, err := productschema.Read("framing-text-answers-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		CaseRef string                          `json:"case_ref"`
		Answers []deliberate.SemanticTextAnswer `json:"answers"`
	}
	if err = json.Unmarshal(read("questions051-readback", "answers.json"), &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 2 {
		t.Fatal("both manual answer cases are required")
	}
	for _, tc := range cases {
		t.Run(tc.CaseRef, func(t *testing.T) {
			response := deliberate.SemanticAnswersResponseV1{ResponseSchema: deliberate.FramingTextAnswersV1Schema, Action: "continue", QuestionnaireRef: questionnaire, Answers: tc.Answers}
			value, err := deliberate.DecodeSemanticAnswers(marshal(response), answerSchema, questionnaire, presented)
			if err != nil || !reflect.DeepEqual(value.Answers, tc.Answers) {
				t.Fatal("qualified/corrective/unresolved text changed", err)
			}
			t.Logf("manual_answer_case=%s admitted_response=%s", tc.CaseRef, put(marshal(value)).BlobRef)
		})
	}
}
