package catalog

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/wikey/chorus-review/internal/responsecontract"
	productschema "github.com/wikey/chorus-review/schemas"
)

func TestGenerationContractMappingIsClosedAndMatchesEmbeddedCanonicalBytes(t *testing.T) {
	cases := []struct {
		artifact, canonical, projection, canonicalDigest, projectionDigest string
	}{
		{ReviewArtifactType, "review-response-v1.schema.json", "review-response-v1-shared-v2", "1f4efd85d497e5faa4956d01d7dee3ec85bfea90b0ebb347603511d5686a819f", "1884372e476792e26c613cad94af37165a849fcdad9fc7780cf72f8a16454f01"},
		{GroupingArtifactType, "v4-grouping-response-v1.schema.json", "grouping-response-v1-shared", "2622a684bf2c61098697bcc8f0ca86de35dfb92b84568fe9b47a96208c4d8cb7", "3ea515638c38267cc843cdb42c91b21c07d9dcf433bd7bc1b251b58930e343e6"},
		{FramingBallotArtifactType, "v4-framing-ballot-response-v1.schema.json", "framing-ballot-response-v1-shared", "beefd3aaeb0577cfe8884f50f33e12a33262d25446306281c97c2f1330d29b4c", "4d7cc92df1bb8ae3964b08a3e32f2e8724284e8918a834e7e307bc629a17e46d"},
		{OptionCandidatesArtifactType, "v4-option-candidates-response-v1.schema.json", "option-candidates-response-v1-shared", "e61bf66acdc11ef471bc3a28e006f7905e2cb1ff9f08b23a70d6f777064938d5", "e01dcb325a191326178471106aa084675f7376072a9c8bb2409003e0ad85598a"},
		{OptionEvaluationsArtifactType, "v4-option-evaluations-response-v1.schema.json", "option-evaluations-response-v1-shared", "e4b565296399a4cffeaf52c7684df8afb178eee6f940b589eeddd83362597c20", "23b94523ade54478f5f140bb2950431cddd5821596ee02de811700fae0b98058"},
	}
	for _, tc := range cases {
		t.Run(tc.projection, func(t *testing.T) {
			contract, err := GenerationContractFor(tc.artifact)
			if err != nil {
				t.Fatal(err)
			}
			canonical, err := productschema.Read(tc.canonical)
			if err != nil {
				t.Fatal(err)
			}
			projection, err := productschema.Read(contract.ProjectionSchema)
			if err != nil {
				t.Fatal(err)
			}
			if contract.CanonicalSchema != tc.canonical || contract.ProjectionRef != tc.projection || contract.CanonicalSHA256 != tc.canonicalDigest || contract.ProjectionSHA256 != tc.projectionDigest || !bytes.Equal(contract.ProjectionBytes, projection) {
				t.Fatalf("mapping = %#v", contract)
			}
			if err := ValidateGenerationContract(contract, canonical); err != nil {
				t.Fatal(err)
			}
			changed := bytes.Clone(canonical)
			changed[len(changed)-1] ^= 1
			if err := ValidateGenerationContract(contract, changed); err == nil {
				t.Fatal("changed canonical bytes matched mapping")
			}
		})
	}
	if _, err := GenerationContractFor("chorus-review.unknown.v1"); err == nil {
		t.Fatal("unknown artifact acquired a projection")
	}
}

func TestOptionCandidateContextProjectionsExposeExactFiniteDomains(t *testing.T) {
	cases := []struct {
		context, projection string
		minimum, maximum    int
		accepted, rejected  []string
	}{
		{ContextOptionCandidatesImplicit, OptionCandidatesImplicitProjectionRef, 0, 4, []string{"focused", "open"}, []string{"arbitrary"}},
		{ContextOptionCandidatesGeneral, OptionCandidatesFramedGeneralProjectionRef, 0, 2, []string{"arbitrary"}, []string{""}},
		{ContextOptionCandidatesAssigned, OptionCandidatesFramedAssignedProjectionRef, 2, 2, []string{"focused", "integrated"}, []string{"open"}},
	}
	value := func(count int, emphasis string) []byte {
		candidates := make([]map[string]any, count)
		for i := range candidates {
			candidates[i] = map[string]any{"title": "t", "implementation_path_summary": "p", "stress_dimension_refs": []string{"d"}, "emphasis": emphasis, "tradeoffs": []string{"t"}, "expected_changes": []string{}, "verification_expectations": []string{}, "residual_risks": []string{}, "source_refs": []string{}}
		}
		data, _ := json.Marshal(map[string]any{"candidates": candidates, "stress_dimensions": []any{}})
		return data
	}
	for _, tc := range cases {
		t.Run(tc.context, func(t *testing.T) {
			contract, err := GenerationContractForContext(OptionCandidatesArtifactType, tc.context)
			if err != nil || contract.ProjectionRef != tc.projection {
				t.Fatalf("contract=%#v err=%v", contract, err)
			}
			for _, count := range []int{tc.minimum, tc.maximum} {
				if _, err = responsecontract.Validate(contract.ProjectionBytes, value(count, tc.accepted[0])); err != nil {
					t.Fatalf("count %d rejected: %v", count, err)
				}
			}
			if tc.minimum > 0 {
				if _, err = responsecontract.Validate(contract.ProjectionBytes, value(tc.minimum-1, tc.accepted[0])); err == nil {
					t.Fatal("below-minimum count accepted")
				}
			}
			if _, err = responsecontract.Validate(contract.ProjectionBytes, value(tc.maximum+1, tc.accepted[0])); err == nil {
				t.Fatal("above-maximum count accepted")
			}
			for _, emphasis := range tc.accepted {
				if _, err = responsecontract.Validate(contract.ProjectionBytes, value(max(1, tc.minimum), emphasis)); err != nil {
					t.Fatalf("emphasis %q rejected: %v", emphasis, err)
				}
			}
			for _, emphasis := range tc.rejected {
				if _, err = responsecontract.Validate(contract.ProjectionBytes, value(max(1, tc.minimum), emphasis)); err == nil {
					t.Fatalf("emphasis %q accepted", emphasis)
				}
			}
		})
	}
	if _, err := GenerationContractForContext(OptionCandidatesArtifactType, ContextReview); err == nil {
		t.Fatal("wrong context acquired an Option Candidates projection")
	}
}

func TestSuccessorReviewGenerationContractIsAdditiveAndExact(t *testing.T) {
	contract, err := SuccessorReviewGenerationContract()
	if err != nil {
		t.Fatal(err)
	}
	if contract.ArtifactType != ReviewArtifactType || contract.CanonicalSHA256 != ReviewSchemaDigest || contract.ProjectionRef != "review-response-v1-shared-v2" || contract.ProjectionSchema != "generation/review-response-v1.shared-v2.schema.json" || contract.ProjectionSHA256 != "1884372e476792e26c613cad94af37165a849fcdad9fc7780cf72f8a16454f01" {
		t.Fatalf("contract=%#v", contract)
	}
	predecessor, err := productschema.Read("generation/review-response-v1.shared.schema.json")
	if err != nil || digestBytes(predecessor) != "b21e0af2384155e480a14b7cf89838a1db410aaf027f1246526e882a7e899ade" {
		t.Fatalf("predecessor err=%v", err)
	}
	if bytes.Equal(contract.ProjectionBytes, predecessor) {
		t.Fatal("successor reused predecessor bytes")
	}
}

func TestGenerationEnforcementIsTheSubmissionToolForEveryWiringKind(t *testing.T) {
	fixture := ResolvedTarget{WiringKind: "in_process_fixture", Model: "fixture"}
	mcp := ResolvedTarget{WiringKind: "mcp_stdio", Provider: "anthropic-subscription", API: "claude-code-print", Model: "claude-opus-5"}
	pi := ResolvedTarget{WiringKind: "pi_extension", Provider: "openai-codex", API: "openai-codex-responses", Model: "gpt-5.6-sol"}
	for _, artifact := range []string{ReviewArtifactType, GroupingArtifactType, FramingBallotArtifactType, OptionCandidatesArtifactType, OptionEvaluationsArtifactType} {
		for _, target := range []ResolvedTarget{fixture, mcp, pi} {
			if got, err := GenerationEnforcementFor(target, artifact); err != nil || got != EnforcementSubmissionTool {
				t.Fatalf("%s %s = %q, %v", target.WiringKind, artifact, got, err)
			}
		}
	}
	if _, err := GenerationEnforcementFor(mcp, "chorus-review.unknown.v1"); err == nil {
		t.Fatal("unknown artifact selected enforcement")
	}
	unknown := ResolvedTarget{WiringKind: "http_polling", Model: "m"}
	if _, err := GenerationEnforcementFor(unknown, ReviewArtifactType); err == nil {
		t.Fatal("unknown wiring selected enforcement")
	}
	providerFixture := ResolvedTarget{WiringKind: "in_process_fixture", Provider: "p", API: "a", Model: "m"}
	if _, err := GenerationExecutorKind(providerFixture); err == nil {
		t.Fatal("provider-bearing fixture accepted")
	}
	modelless := ResolvedTarget{WiringKind: "mcp_stdio"}
	if _, err := GenerationExecutorKind(modelless); err == nil {
		t.Fatal("modelless client accepted")
	}
}
