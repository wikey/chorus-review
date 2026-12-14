package run

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// TestOptionsCompletedFramingPublicationHistory translates the deleted
// pre-native coverage of the Options root reader's publication-history
// contract. History outputs (briefs, retries, operator responses and unrelated
// prefixes) are tolerated around the published framing output. Artificial
// contradictory metadata sentinels prove projection, not reachable crashes.
// Missing published data and incomplete workflow states still fail. Native
// process witnesses, not these synthetic prefixes, establish recovery.
func TestOptionsCompletedFramingPublicationHistory(t *testing.T) {
	for _, origin := range []struct {
		name     string
		strategy string
		owner    string
	}{
		{"chorus", "component_preserving_chorus", "framing_portfolio"},
	} {
		for _, tc := range []struct {
			name    string
			history []string
			fault   string
		}{
			{"ordinary", nil, ""},
			{"provider_retry", []string{InteractionBriefArtifactV2}, ""},
			{"provider_multiple_retries", []string{InteractionBriefArtifactV2, InteractionBriefArtifactV2}, ""},
			{"operator_supply", []string{InteractionBriefArtifactV2, "chorus-review.operator-stage-response.v1"}, ""},
			{"retry_then_supply", []string{InteractionBriefArtifactV2, InteractionBriefArtifactV2, "chorus-review.operator-stage-response.v1"}, ""},
			{"multiple_operator_responses", []string{"chorus-review.operator-stage-response.v1", "chorus-review.operator-stage-response.v1"}, ""},
			{"unrelated_prefix", []string{"chorus-review.portfolio-work.v1"}, ""},
			{"history_after_output", nil, "history_after_output"},
			{"non_final_closed_result", nil, "non_final_closed_result"},
			{"open_step", nil, "open_step"},
			{"open_reduction", nil, "open_reduction"},
			{"stopped", nil, "stopped"},
			{"incomplete", nil, "incomplete"},
			{"wrong_strategy", nil, "wrong_strategy"},
			{"wrong_configuration", nil, "wrong_configuration"},
			{"admitted_schema_marker", nil, "admitted_schema_marker"},
			{"missing_owner_root", nil, "missing_owner_root"},
			{"malformed_wrapper", nil, "malformed_wrapper"},
			{"unavailable_wrapper", nil, "unavailable_wrapper"},
		} {
			t.Run(origin.name+"/"+tc.name, func(t *testing.T) {
				reader, _, err := store.OpenWriter(t.TempDir() + "/store")
				if err != nil {
					t.Fatal(err)
				}
				ref := func(value string) store.ContentRef {
					t.Helper()
					r, e := reader.PutBlob([]byte(value))
					if e != nil {
						t.Fatal(e)
					}
					return r
				}
				configuration, work := ref("configuration"), ref("work")
				foreign := ref("foreign")
				output := framingOutputWireV2{Schema: framingOutputV2, FramingInputRef: ref("input"), SelectionRef: ref("selection"), ConfigurationRef: configuration, FramingStrategy: origin.strategy}
				output.PortfolioRef = &work
				if tc.fault == "wrong_strategy" {
					output.FramingStrategy = "recorded-strategy-marker"
				} else if tc.fault == "wrong_configuration" {
					output.ConfigurationRef = foreign
				} else if tc.fault == "admitted_schema_marker" {
					output.Schema = "admitted-schema-marker"
				} else if tc.fault == "missing_owner_root" {
					output.PortfolioRef = nil
				}
				wire, err := json.Marshal(output)
				if err != nil {
					t.Fatal(err)
				}
				if tc.fault == "malformed_wrapper" {
					wire = []byte(`{"output_schema":`)
				}
				outputRef, err := reader.PutBlob(wire)
				if err != nil {
					t.Fatal(err)
				}
				if tc.fault == "unavailable_wrapper" {
					outputRef.BlobRef = "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
				}
				step := StepState{StepRef: origin.owner, StageRef: "framing", Status: "completed"}
				for i, kind := range tc.history {
					step.Outputs = append(step.Outputs, ArtifactRef{kind, ref("history-" + strconv.Itoa(i))})
				}
				final := ArtifactRef{framingOutputV2, outputRef}
				step.Outputs = append(step.Outputs, final)
				closed := ReducedLogStep{Status: "closed", Outcome: "completed", Result: &outputRef}
				switch tc.fault {
				case "history_after_output":
					step.Outputs = []ArtifactRef{final, {InteractionBriefArtifactV2, foreign}}
				case "non_final_closed_result":
					closed.Result = &foreign
				case "open_step":
					step.Status = "running"
				case "open_reduction":
					closed.Status = "running"
				case "stopped":
					closed.Outcome = "stopped"
				case "incomplete":
					step.Outputs = nil
				}
				state := State{Configuration: ConfigurationState{Resolution: ArtifactRef{ConfigurationResolutionArtifactV8, configuration}}, Steps: []StepState{step}}
				log := ReducedRunLog{Steps: map[string]ReducedLogStep{origin.owner: closed}}
				got, root, err := readOptionsCompletedFramingV8(reader, log, state)
				refuse := tc.fault == "open_step" || tc.fault == "open_reduction" || tc.fault == "stopped" || tc.fault == "incomplete" || tc.fault == "missing_owner_root" || tc.fault == "malformed_wrapper" || tc.fault == "unavailable_wrapper"
				if refuse {
					if err == nil {
						t.Fatal("unavailable completed-publication data accepted")
					}
					return
				}
				if err != nil || root != outputRef {
					t.Fatalf("completed root lost: %v, %v", root, err)
				}
				if got.PortfolioRef == nil || *got.PortfolioRef != work {
					t.Fatalf("native portfolio lost: %v", got.PortfolioRef)
				}
				if got.FramingStrategy != output.FramingStrategy || got.ConfigurationRef != output.ConfigurationRef || got.Schema != output.Schema {
					t.Fatal("recorded output metadata was reconstructed")
				}
			})
		}
	}
}
