package run

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func Test051NativeAssetContracts(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	validate := func(t *testing.T, name string, value any, want bool) {
		t.Helper()
		shape, e := productschema.Read(name + ".schema.json")
		if e != nil {
			t.Fatal(e)
		}
		wire, e := json.Marshal(value)
		if e != nil {
			t.Fatal(e)
		}
		_, e = responsecontract.Validate(shape, wire)
		if (e == nil) != want {
			t.Fatalf("%s admission=%v want=%v: %v", name, e == nil, want, e)
		}
	}
	object := func(t *testing.T, value any) map[string]any {
		t.Helper()
		wire, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		if err = json.Unmarshal(wire, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	t.Run("native output requires portfolio and refuses retired producers", func(t *testing.T) {
		out := framingOutputWireV2{Schema: framingOutputV2, FramingInputRef: ref, SelectionRef: ref, ConfigurationRef: ref, FramingStrategy: "component_preserving_chorus", PortfolioRef: &ref}
		validate(t, "framing-output-v2", out, true)
		for _, field := range []string{"unit_factor_wave_ref", "single_recommendation_ref"} {
			changed := object(t, out)
			changed[field] = ref
			validate(t, "framing-output-v2", changed, false)
		}
		changed := object(t, out)
		changed["framing_strategy"] = "single_proposer"
		validate(t, "framing-output-v2", changed, false)
		delete(changed, "portfolio_ref")
		changed["single_recommendation_ref"] = ref
		validate(t, "framing-output-v2", changed, false)
		out.PortfolioRef = nil
		validate(t, "framing-output-v2", out, false)
	})
	t.Run("Problem frame requires native accepted response", func(t *testing.T) {
		frame := optionsFrameWireV2{Schema: optionsFrameV2, PortfolioRef: ref, FramingOutputRef: ref, FramingInputRef: ref, SelectionRef: ref, ConfigurationRef: ref, FramingStrategy: "component_preserving_chorus", AcceptedAnswerRef: ref, AcceptedResponseRef: &ref, Units: []optionsFrameUnitWireV2{{UnitRef: "problem-1", ContentRef: ref, Origin: "operator_authored", Changes: []any{}}}}
		validate(t, "options-frame-v2", frame, true)
		changed := object(t, frame)
		changed["single_accepted_response_ref"] = ref
		validate(t, "options-frame-v2", changed, false)
		changed = object(t, frame)
		changed["framing_strategy"] = "single_proposer"
		validate(t, "options-frame-v2", changed, false)
		delete(changed, "accepted_response_ref")
		changed["single_accepted_response_ref"] = ref
		validate(t, "options-frame-v2", changed, false)
		frame.AcceptedResponseRef = nil
		validate(t, "options-frame-v2", frame, false)
		frame.AcceptedResponseRef = &ref
		frame.Units[0].Origin = "inherited_compiler"
		validate(t, "options-frame-v2", frame, false)
	})
	t.Run("Brief contains full submitted input", func(t *testing.T) {
		reader, _, e := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
		if e != nil {
			t.Fatal(e)
		}
		work, content := choiceWork(t, reader, "problem-1", "guidance-1")
		brief := deliberate.BuildImplementationBriefV3("r", ref, ref, ref, ref, []deliberate.BriefOptionUnitV3{{UnitRef: "problem-1", FrameContentRef: content, WorkFrame: work, Solution: collectorCompleteCandidate051().solutionV3(), Origin: deliberate.BriefOptionOriginV3{Kind: "authored", ChoiceAnswerRef: &ref}}})
		validate(t, "implementation-brief-v3", brief, true)
		wire, e := json.Marshal(brief)
		if e != nil {
			t.Fatal(e)
		}
		var raw map[string]any
		if e = json.Unmarshal(wire, &raw); e != nil {
			t.Fatal(e)
		}
		unit := raw["units"].([]any)[0].(map[string]any)
		unit["work_frame"] = map[string]any{}
		validate(t, "implementation-brief-v3", raw, false)
	})
	for _, name := range []string{"framed-option-candidates-v2", "generation/framed-option-candidates-general-v2.shared", "generation/framed-option-candidates-assigned-v2.shared"} {
		t.Run(name, func(t *testing.T) {
			free := collectorCompleteCandidate051()
			free.Emphasis = optionsCandidateEmphasisV8{}
			candidates := []optionsCandidateV8{free}
			if strings.Contains(name, "assigned") {
				directed := collectorCompleteCandidate051()
				p, g := "problem-1", "guidance-1"
				directed.Emphasis = optionsCandidateEmphasisV8{ProblemRef: &p, GuidanceRef: &g}
				candidates = append([]optionsCandidateV8{directed}, free)
			}
			value := map[string]any{"candidates": candidates}
			validate(t, name, value, true)
			wire, e := json.Marshal(value)
			if e != nil {
				t.Fatal(e)
			}
			var old map[string]any
			if e = json.Unmarshal(wire, &old); e != nil {
				t.Fatal(e)
			}
			old["candidates"].([]any)[0].(map[string]any)["emphasis"] = map[string]any{"factor_ref": nil, "direction_ref": nil}
			validate(t, name, old, false)
		})
	}
	for _, context := range []string{catalog.ContextOptionCandidatesFramedGeneralV2, catalog.ContextOptionCandidatesFramedAssignedV2, catalog.ContextOptionEvaluationsV2} {
		t.Run("mapping "+context, func(t *testing.T) {
			artifact := catalog.FramedOptionCandidatesArtifactTypeV2
			if context == catalog.ContextOptionEvaluationsV2 {
				artifact = catalog.FramedOptionEvaluationsArtifactTypeV2
			}
			mapping, e := catalog.GenerationContractForContext(artifact, context)
			if e != nil {
				t.Fatal(e)
			}
			canonical, e := productschema.Read(mapping.CanonicalSchema)
			if e != nil {
				t.Fatal(e)
			}
			if e = catalog.ValidateGenerationContract(mapping, canonical); e != nil {
				t.Fatal(e)
			}
		})
	}
}
