package request

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func schemaBytes(t testing.TB, name string) []byte {
	t.Helper()
	data, err := productschema.Read(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestBuildForRoleV3TypedSourcePresentationAndAuthorityIdentity(t *testing.T) {
	input := successorBindingInput(t)
	input.Sources = []PresentedSourceV2{
		{DurableSourceRef: "spec-durable", Alias: "S1", ArtifactRole: "spec", Content: []byte("alpha without newline")},
		{DurableSourceRef: "contract-durable", Alias: "S2-µ", ArtifactRole: "contract-β", Content: []byte("CHORUS_SOURCE_V1\nCHORUS_SOURCE_V1_END\n")},
		{DurableSourceRef: "empty-durable", Alias: "S3", ArtifactRole: "research", Content: []byte{}},
		{DurableSourceRef: "same-durable", Alias: "S4", ArtifactRole: "plan", Content: []byte("alpha without newline")},
		{DurableSourceRef: "unavailable-durable", Alias: "S5", ArtifactRole: "tasks", Content: nil},
	}
	envelope, canonical, err := BuildForRoleV3(input)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := envelope.RenderedReusablePrefix, []byte("personafocus"); !bytes.Equal(got, want) {
		t.Fatalf("prefix=%q", got)
	}
	if len(envelope.ReusablePrefixParts) != 2 || envelope.ReusablePrefixParts[0].Kind != PartKindPersona || envelope.ReusablePrefixParts[1].Kind != PartKindFocus {
		t.Fatalf("prefix parts=%#v", envelope.ReusablePrefixParts)
	}
	if len(envelope.Sources) != 4 || len(envelope.SourceAliases) != 4 {
		t.Fatalf("sources=%#v aliases=%#v", envelope.Sources, envelope.SourceAliases)
	}
	wantRefs := []string{"source-open:spec-durable", "source:spec-durable", "source-close:spec-durable", "source-open:contract-durable", "source:contract-durable", "source-close:contract-durable", "source-open:empty-durable", "source:empty-durable", "source-close:empty-durable", "source-open:same-durable", "source:same-durable", "source-close:same-durable"}
	var sourceParts []PartV2
	for _, part := range envelope.RequestSuffixParts {
		if strings.HasPrefix(part.PartRef, "source") {
			sourceParts = append(sourceParts, part)
		}
	}
	if len(sourceParts) != len(wantRefs) {
		t.Fatalf("source parts=%#v", sourceParts)
	}
	for i, want := range wantRefs {
		if sourceParts[i].PartRef != want {
			t.Fatalf("part[%d]=%s want %s", i, sourceParts[i].PartRef, want)
		}
	}
	if got, want := sourceParts[0].Content, []byte("\n\nCHORUS_SOURCE_V1 {\"source_ref\":\"S1\",\"artifact_role\":\"spec\"}\n"); !bytes.Equal(got, want) {
		t.Fatalf("open=%q", got)
	}
	if !bytes.Equal(sourceParts[1].Content, input.Sources[0].Content) || !bytes.Equal(sourceParts[2].Content, []byte("\nCHORUS_SOURCE_V1_END\n")) || sourceParts[7].Content == nil || len(sourceParts[7].Content) != 0 {
		t.Fatalf("typed custody=%#v", sourceParts)
	}
	if bytes.Count(envelope.RenderedRequest, input.Sources[0].Content) != 2 {
		t.Fatal("identical source bytes were normalized, omitted, or multiplied")
	}
	if bytes.Contains(envelope.RenderedRequest, input.CanonicalSchema) || bytes.Contains(envelope.RenderedRequest, input.GenerationProjection.GenerationSchema) {
		t.Fatal("response shape leaked into rendered request")
	}
	if len(canonical) == 0 || envelope.SchemaVersion != 5 || envelope.RequestSchema != ExecutorRequestSchemaV5 {
		t.Fatal("missing canonical v5 envelope")
	}
	otherRole := input
	otherRole.Role = catalog.Role{RoleID: "other", Instruction: "other role"}
	other, otherBytes, err := BuildForRoleV3(otherRole)
	if err != nil || !bytes.Equal(envelope.RenderedReusablePrefix, other.RenderedReusablePrefix) || bytes.Equal(canonical, otherBytes) {
		t.Fatalf("role partition other=%#v err=%v", other, err)
	}
	changed := input
	changed.ConfigurationResolutionRef = contentRefForTest([]byte("different-binding"))
	if _, changedCanonical, err := BuildForRoleV3(changed); err != nil || bytes.Equal(canonical, changedCanonical) {
		t.Fatalf("binding authority identity err=%v", err)
	}
	requestSource, err := os.ReadFile("request.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"content_bytes", "parseRenderedRequest", "sourceLengthReader"} {
		if bytes.Contains(requestSource, []byte(forbidden)) {
			t.Fatalf("forbidden source presentation machinery %q", forbidden)
		}
	}
}

func TestBuildForRoleV3RejectsAliasAndUTF8AdmissionMatrix(t *testing.T) {
	base := successorConstructionInput(t)
	base.Sources = []PresentedSourceV2{{DurableSourceRef: "durable-one", Alias: "S1", ArtifactRole: "spec", Content: []byte("source")}, {DurableSourceRef: "durable-two", Alias: "S2", ArtifactRole: "plan", Content: []byte("other")}}
	cases := map[string]struct {
		mutate func(*ReviewConstructionInputV3)
		field  string
	}{
		"empty alias":            {func(v *ReviewConstructionInputV3) { v.Sources[0].Alias = "" }, "alias"},
		"duplicate alias":        {func(v *ReviewConstructionInputV3) { v.Sources[1].Alias = v.Sources[0].Alias }, "alias"},
		"two aliases one source": {func(v *ReviewConstructionInputV3) { v.Sources[1].DurableSourceRef = v.Sources[0].DurableSourceRef }, "durable"},
		"invalid content UTF-8":  {func(v *ReviewConstructionInputV3) { v.Sources[0].Content = []byte{0xff} }, "content"},
		"invalid alias UTF-8":    {func(v *ReviewConstructionInputV3) { v.Sources[0].Alias = string([]byte{0xff}) }, "alias"},
		"invalid role UTF-8":     {func(v *ReviewConstructionInputV3) { v.Sources[0].ArtifactRole = string([]byte{0xff}) }, "artifact_role"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			value := base
			value.Sources = append([]PresentedSourceV2{}, base.Sources...)
			tc.mutate(&value)
			_, canonical, err := BuildForRoleV3(value)
			sourceNamed := err != nil && (strings.Contains(err.Error(), value.Sources[0].DurableSourceRef) || strings.Contains(err.Error(), value.Sources[1].DurableSourceRef))
			if err == nil || canonical != nil || !sourceNamed || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("canonical=%x err=%v", canonical, err)
			}
		})
	}
	valid, _, err := BuildForRoleV3(base)
	if err != nil {
		t.Fatal(err)
	}
	valid.SourceAliases[0].SourceRef = "missing"
	if err := validateExecutorRequestBase(valid); err == nil || !strings.Contains(err.Error(), "alias") {
		t.Fatalf("missing alias resolution err=%v", err)
	}
	valid, _, _ = BuildForRoleV3(base)
	valid.SourceAliases = append(valid.SourceAliases, SourceAlias{Alias: "S1", SourceRef: "durable-two"})
	if err := validateExecutorRequestBase(valid); err == nil {
		t.Fatal("one alias resolving to multiple sources accepted")
	}
}

func successorConstructionInput(t testing.TB) ReviewConstructionInputV3 {
	t.Helper()
	canonical := schemaBytes(t, "review-response-v1.schema.json")
	mapping, err := catalog.SuccessorReviewGenerationContract()
	if err != nil {
		t.Fatal(err)
	}
	projection := GenerationProjection{ProjectionRef: mapping.ProjectionRef, CanonicalSHA256: "sha256:" + mapping.CanonicalSHA256, GenerationSchemaSHA256: "sha256:" + mapping.ProjectionSHA256, GenerationSchema: append([]byte{}, mapping.ProjectionBytes...), Enforcement: catalog.EnforcementSubmissionTool}
	target := catalog.ResolvedTarget{TargetRef: "fixture", ClientRef: "controlled", WiringKind: "in_process_fixture", Client: inference.LaunchProfile{ClientRef: "controlled", WiringKind: "in_process_fixture", Environment: []string{}, HermeticControls: map[string]any{}, SubmissionWiring: map[string]any{}, Limits: inference.Limits{TimeoutMS: 5000, TermGraceMS: 100, MaxStdoutBytes: 65536, MaxStderrBytes: 65536}, ClientOptions: map[string]string{}}, ClientProfileSHA256: "sha256:" + strings.Repeat("a", 64), Model: "fixture", SupportedProjectionRefs: []string{"review-response-v1-shared-v2"}}
	targetBytes, _ := json.Marshal(target)
	return ReviewConstructionInputV3{ProfileID: "aria", FocusID: "implementation-readiness", Role: catalog.Role{RoleID: "generalist", Instruction: "role"}, Target: target, AssignmentRef: contentRefForTest([]byte("assignment")), AssignmentDecisionRef: contentRefForTest([]byte("decision")), ConstructionInputRefs: []ArtifactRef{{ArtifactType: "chorus-review.prompt.test", Content: contentRefForTest([]byte("prompt"))}}, ResolvedTargetRef: contentRefForTest(targetBytes), ConfigurationResolutionRef: contentRefForTest([]byte("binding")), CanonicalResponseContractRef: contentRefForTest(canonical), GenerationProjectionRef: contentRefForTest(mapping.ProjectionBytes), ResponseAuthorityRef: contentRefForTest([]byte(AuthorityInstruction)), SourcePresentationContractRef: contentRefForTest([]byte(SourcePresentationContractV1)), PersonaPrompt: []byte("persona"), FocusPrompt: []byte("focus"), ReviewPrompt: []byte("review"), PlanSupport: []byte("support"), GoalContract: []byte("goal"), CanonicalSchema: canonical, GenerationProjection: projection, ResponseAuthority: []byte(AuthorityInstruction), SourcePresentationContract: []byte(SourcePresentationContractV1), Sources: []PresentedSourceV2{}}
}

func contentRefForTest(data []byte) store.ContentRef {
	sum := sha256.Sum256(data)
	return store.ContentRef{BlobRef: "sha256:" + hex.EncodeToString(sum[:]), ByteLength: int64(len(data))}
}
