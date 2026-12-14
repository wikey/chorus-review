package report

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// Only the named root enters the snapshot. Descendants must be reached through
// recorded links, including Counsel's typed request inputs, rather than other steps.
func Test051SemanticQuestionNavigation(t *testing.T) {
	for _, root := range []string{"questionnaire", "packet", "answer", "presentation", "ballot_wave", "outcome", "pending", "counsel", "report", "unknown"} {
		for _, missing := range []bool{false, true} {
			name := root + "/available"
			if missing {
				name = root + "/missing_ballot_response"
			}
			t.Run(name, func(t *testing.T) {
				f := newFixture()
				f.state.Configuration.Resolution.ArtifactType = run.ConfigurationResolutionArtifactV8
				source := f.blobs.put([]byte("Original source: correctness remains unproven.\n"))
				support := f.blobs.put(map[string]string{"recorded": "question-specific support"})
				ballotResponse := f.blobs.put(map[string]string{"reasoning": "Original role advice remains independent of the later answer."})
				ballotRequest := f.blobs.put(map[string]any{"construction_input_refs": []run.ArtifactRef{{ArtifactType: "chorus-review.source-content.v1", Content: source}}})
				ballot := f.blobs.put(map[string]any{"ballot_schema": "chorus-review.raw-finding-ballot.v2", "role_id": "original-role", "response_ref": ballotResponse, "request_ref": ballotRequest})
				wave := f.blobs.put(map[string]any{"wave_schema": "chorus-review.raw-ballot-wave.v2", "role_ids": []string{"original-role"}, "ballot_refs": []store.ContentRef{ballot}})
				// Partial recorded values deliberately fail fresh admission. Navigation
				// projects their references and local identities, not their eligibility.
				positions := []any{map[string]any{"role_ref": "original-role", "ballot_refs": []store.ContentRef{ballot}}}
				if root == "presentation" {
					positions = []any{} // The complete ballot wave remains reachable independently.
				}
				questionnaire := f.blobs.put(map[string]any{"questions": []any{map[string]any{"question_ref": "q-c", "text": "", "finding_refs": []string{"finding-recorded"}, "support_refs": []any{map[string]any{"content_ref": support, "pointer": "/recorded"}}, "role_positions": positions, "offered_outcomes": []any{map[string]string{"outcome_ref": "o-defer"}}}}})
				facts := map[string]any{"presentation_schema": "chorus-review.semantic-question-presentation.v1", "questionnaire_ref": questionnaire, "ballot_wave_ref": wave, "presented_question_refs": []string{"q-c"}}
				presentation := f.blobs.put(facts)
				text := " \tKeep q-c bounded; leave correctness unresolved.\n"
				answers := []any{map[string]string{"question_ref": "q-c", "text": text}}
				packet := f.blobs.put(map[string]any{"packet_schema": "chorus-review.semantic-answer-packet.v1", "questionnaire_ref": questionnaire, "presented_question_refs": []string{"q-c"}, "answers": answers})
				answer := f.blobs.put(map[string]any{"cue_schema": "chorus-review.cue-response.v2", "response": map[string]any{"response_schema": "chorus-review.framing-text-answers.v1", "questionnaire_ref": questionnaire, "answers": answers}})
				outcome := f.blobs.put(map[string]any{"presentation_ref": presentation, "answer_ref": answer, "result_refs": []run.ArtifactRef{{ArtifactType: "chorus-review.semantic-answer-packet.v1", Content: packet}}})
				brief := f.blobs.put(map[string]any{"schema": "chorus-review.framing-questions-brief.v1", "facts": facts})
				counselRequest := f.blobs.put(map[string]any{"construction_input_refs": []run.ArtifactRef{{ArtifactType: "chorus-review.semantic-question-presentation.v1", Content: presentation}, {ArtifactType: "chorus-review.semantic-answer-packet.v1", Content: packet}}})
				counsel := f.blobs.put(map[string]any{"questions_facts_ref": presentation, "answer_packet_ref": packet, "roles": []any{map[string]any{"request_ref": counselRequest}}})
				kind, ref, section := "chorus-review.semantic-framing-questions.v1", questionnaire, 6
				switch root {
				case "packet":
					kind, ref = "chorus-review.semantic-answer-packet.v1", packet
				case "answer":
					kind, ref, section = "chorus-review.cue-response.v2", answer, 12
				case "presentation":
					kind, ref = "chorus-review.semantic-question-presentation.v1", presentation
				case "ballot_wave":
					kind, ref = "chorus-review.raw-ballot-wave.v2", wave
				case "outcome":
					kind, ref = "chorus-review.semantic-question-outcome.v1", outcome
				case "pending":
					kind, ref = "chorus-review.framing-questions-brief.v1", brief
				case "counsel":
					kind, ref = "chorus-review.counsel-wave.v1", counsel
				case "report":
					portfolio := f.blobs.put(map[string]any{"origin": "counsel_wave", "origin_root": counsel})
					work := f.blobs.put(map[string]any{"response": map[string]string{"response_schema": "chorus-review.problem-portfolio-response.v1"}, "presentation_ref": portfolio})
					frame := f.blobs.put(map[string]any{"accepted_answer_ref": work})
					implementation := f.blobs.put(map[string]any{"implementation_brief_schema": "chorus-review.implementation-brief.v3", "options_frame_ref": frame})
					kind, ref, section = "chorus-review.implementation-report.v2", f.blobs.put(map[string]any{"implementation_brief_ref": implementation}), 9
				case "unknown":
					kind = "chorus-review.unknown-question.v1"
				}
				f.state.Steps = []run.StepState{{StepRef: "framing_questions", StageRef: "framing", Status: "completed", Outputs: []run.ArtifactRef{{ArtifactType: kind, Content: ref}}}}
				if root == "pending" {
					step := "framing_questions"
					f.state.Steps = nil
					f.state.NextStepRef = &step
					f.state.PendingInteraction = &run.PendingInteraction{InteractionRef: "recorded", Brief: brief}
				}
				if missing {
					delete(f.blobs, ballotResponse.BlobRef)
				}
				snapshot := f.snapshot(f.state, false)
				index := collectEvidence(snapshot)
				if root == "unknown" {
					if index.items[blobKey(support.BlobRef)] != nil || index.items[blobKey(ballot.BlobRef)] != nil {
						t.Fatal("unknown type acquired guessed payload semantics")
					}
					return
				}
				for label, expected := range map[string]store.ContentRef{"questionnaire": questionnaire, "support": support, "ballot": ballot, "request": ballotRequest, "response": ballotResponse, "source": source} {
					if root == "ballot_wave" && (label == "questionnaire" || label == "support") {
						continue
					}
					item := index.items[blobKey(expected.BlobRef)]
					if item == nil {
						t.Fatalf("%s root lost indirect %s", root, label)
					}
					if item.available == (missing && label == "response") {
						t.Fatalf("%s availability=%v", label, item.available)
					}
				}
				for _, local := range []string{"q-c", "o-defer", "finding-recorded"} {
					if root != "ballot_wave" && !slices.Contains(index.items[blobKey(questionnaire.BlobRef)].semanticRefs, local) {
						t.Errorf("local identity lost: %s", local)
					}
				}
				if root == "packet" || root == "outcome" || root == "counsel" || root == "report" {
					item := index.items[blobKey(packet.BlobRef)]
					if item == nil {
						t.Fatal("answer packet lost")
					}
					var recorded struct{ Answers []struct{ Text string } }
					if err := json.Unmarshal(item.data, &recorded); err != nil || len(recorded.Answers) != 1 || recorded.Answers[0].Text != text {
						t.Fatal("verbatim answer lost", err)
					}
				}
				if missing && !index.unavailable[section] {
					t.Fatalf("missing original ballot lost section %d", section)
				}
				rendered, err := renderProjection(snapshot)
				if err != nil || root != "ballot_wave" && !bytes.Contains(rendered, []byte(questionnaire.BlobRef)) || !bytes.Contains(rendered, []byte(ballotResponse.BlobRef)) {
					t.Fatal("render omitted questionnaire/original ballot", err)
				}
			})
		}
	}
}
