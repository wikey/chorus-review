package managedfixture

import (
	"encoding/json"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	productschema "github.com/wikey/chorus-review/schemas"
)

func Test051SemanticQuestionFixture(t *testing.T) {
	for _, variant := range []string{"one_role", "three_roles", "recorded_alias", "drifted_source", "drifted_ballot", "missing_ballots"} {
		t.Run(variant, func(t *testing.T) {
			req, finding := fixtureSelectedRequest(t, "ballot-task:")
			ballot, err := fixtureBallot(req)
			if err != nil {
				t.Fatal(err)
			}
			var response deliberate.RawFindingBallotResponse
			if err = json.Unmarshal(ballot, &response); err != nil {
				t.Fatal(err)
			}
			var selected deliberate.FramingInputV2
			if err = json.Unmarshal(req.RequestSuffixParts[1].Content, &selected); err != nil {
				t.Fatal(err)
			}
			packet := request.SemanticQuestionsTaskInput{Findings: selected.Findings, Ballots: []request.SemanticQuestionsBallotInput{}, SupportAliases: map[string]deliberate.CounselSourceLocation{"finding:" + finding: {ContentRef: capturedContentRef(req.RequestSuffixParts[1].Content), Pointer: "/findings/0"}, "source:S2": {ContentRef: fixturePlanRef()}}}
			roles := []string{"generalist"}
			if variant == "three_roles" {
				roles = []string{"systems_architect", "product_manager", "documentation_reviewer"}
			}
			for _, role := range roles {
				packet.Ballots = append(packet.Ballots, request.SemanticQuestionsBallotInput{Alias: "ballot:" + role, RoleRef: role, BallotRef: capturedContentRef([]byte(role)), Response: response})
			}
			req.SourceAliases = []request.SourceAlias{{SourceRef: "spec", Alias: "S1"}, {SourceRef: "plan", Alias: "S2"}, {SourceRef: "constitution", Alias: "S3"}}
			req.RequestSchema = request.ExecutorRequestSchemaV8
			req.ResponseContract.ModelCallBinding = &request.ModelCallContextBinding{ContextRef: catalog.ContextSemanticQuestions}
			switch variant {
			case "recorded_alias":
				req.SourceAliases[1].Alias = "captured-plan"
				packet.SupportAliases["source:captured-plan"] = packet.SupportAliases["source:S2"]
				delete(packet.SupportAliases, "source:S2")
			case "drifted_source":
				for i, p := range req.RequestSuffixParts {
					if p.PartRef == "source:plan" {
						req.RequestSuffixParts[i].Content = []byte("different plan")
					}
				}
			case "drifted_ballot":
				packet.Ballots[0].Response.Judgments[0].Rationale = "different reasoning"
			case "missing_ballots":
				packet.Ballots = nil
			}
			task, err := json.Marshal(packet)
			if err != nil {
				t.Fatal(err)
			}
			req.RequestSuffixParts[0] = request.PartV2{Kind: request.PartKindSourceContent, PartRef: "question-generation-task:fixture", Content: task}
			raw, err := RespondCapturedV8(req)
			if variant == "drifted_source" || variant == "drifted_ballot" || variant == "missing_ballots" {
				if err == nil {
					t.Fatal("unsupported fixture shape rendered")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			checkFixtureShape(t, raw, "semantic-framing-questions-v1.schema.json", "generation/semantic-framing-questions-v1.shared.schema.json")
			schema, err := productschema.Read("semantic-framing-questions-v1.schema.json")
			if err != nil {
				t.Fatal(err)
			}
			value, err := deliberate.DecodeSemanticQuestions(raw, schema, packet.SupportAliases, packet.BallotBindings())
			if err != nil {
				t.Fatal(err)
			}
			if err = deliberate.ValidateAdmittedSemanticQuestions(value, []string{finding}); err != nil {
				t.Fatal(err)
			}
			if len(value.Questions) != 1 || len(value.Questions[0].RolePositions) != len(roles) || len(value.Questions[0].OfferedOutcomes) != 2 {
				t.Fatalf("fixture shape lost original roles/alternatives: %s", raw)
			}
		})
	}
}
