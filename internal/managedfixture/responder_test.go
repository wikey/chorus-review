package managedfixture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func TestBehaviorV1VectorsMatchIndependentExpectedBytesTwice(t *testing.T) {
	t.Parallel()
	cases := []string{
		"review-nonempty",
		"review-no-findings",
		"grouping-nonempty",
		"framing-ballot-nonempty",
		"option-candidates-implicit-nonempty",
		"option-candidates-framed-general-nonempty",
		"option-candidates-framed-assigned-nonempty",
		"option-candidates-implicit-zero",
		"option-evaluations-nonempty",
	}
	for _, name := range cases {
		name := name
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			value, expected := behaviorVector(t, name)
			for attempt := 0; attempt < 2; attempt++ {
				actual, respondErr := Respond(value, value.FixtureExecutionBinding)
				if respondErr != nil {
					t.Fatal(respondErr)
				}
				if !bytes.Equal(actual, expected) {
					t.Fatalf("attempt %d output mismatch\nwant: %s\n got: %s", attempt+1, expected, actual)
				}
			}
		})
	}
}

func TestBehaviorV1RejectsUntrustedExecutionAuthority(t *testing.T) {
	base, _ := behaviorVector(t, "review-nonempty")
	for _, tc := range []struct {
		name   string
		mutate func(*request.ExecutorRequestV7, **catalog.FixtureExecutionBindingV1)
	}{
		{name: "absent request binding", mutate: func(value *request.ExecutorRequestV7, _ **catalog.FixtureExecutionBindingV1) {
			value.FixtureExecutionBinding = nil
		}},
		{name: "user supplied binding", mutate: func(value *request.ExecutorRequestV7, trusted **catalog.FixtureExecutionBindingV1) {
			binding := *value.FixtureExecutionBinding
			binding.TargetCatalogSource = catalog.TargetCatalogSourceUser
			value.FixtureExecutionBinding, *trusted = &binding, &binding
		}},
		{name: "unequal binding", mutate: func(_ *request.ExecutorRequestV7, trusted **catalog.FixtureExecutionBindingV1) {
			binding := **trusted
			binding.TargetCatalogRef.ByteLength++
			*trusted = &binding
		}},
		{name: "unsupported behavior", mutate: func(value *request.ExecutorRequestV7, trusted **catalog.FixtureExecutionBindingV1) {
			binding := *value.FixtureExecutionBinding
			binding.BehaviorIdentity = "chorus-review.managed-fixture-behavior.v2"
			value.FixtureExecutionBinding, *trusted = &binding, &binding
		}},
		{name: "cross manifest", mutate: func(_ *request.ExecutorRequestV7, trusted **catalog.FixtureExecutionBindingV1) {
			binding := **trusted
			binding.ManifestRef.BlobRef = "sha256:" + strings.Repeat("f", 64)
			*trusted = &binding
		}},
		{name: "provider capable fixture target", mutate: func(value *request.ExecutorRequestV7, _ **catalog.FixtureExecutionBindingV1) {
			value.Target.Provider = "forbidden-provider"
			value.ResolvedTargetRef = contentRef(mustJSON(t, value.Target))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := cloneRequest(t, base)
			trusted := value.FixtureExecutionBinding
			tc.mutate(&value, &trusted)
			if output, err := Respond(value, trusted); err == nil || len(output) != 0 {
				t.Fatalf("untrusted authority produced output %s", output)
			}
		})
	}
}

func TestBehaviorV1RejectsMalformedOrUnsupportedContexts(t *testing.T) {
	for _, tc := range []struct {
		name   string
		vector string
		mutate func(*request.ExecutorRequestV7)
	}{
		{name: "missing projection", vector: "review-nonempty", mutate: func(value *request.ExecutorRequestV7) {
			value.ResponseContract.GenerationProjection = nil
		}},
		{name: "malformed projection", vector: "review-nonempty", mutate: func(value *request.ExecutorRequestV7) {
			value.ResponseContract.GenerationProjection.GenerationSchema = []byte("{")
		}},
		{name: "future unsupported context", vector: "review-nonempty", mutate: func(value *request.ExecutorRequestV7) {
			value.ResponseContract.ModelCallBinding.ContextRef = "future-context.v9"
		}},
		{name: "missing stage input", vector: "grouping-nonempty", mutate: func(value *request.ExecutorRequestV7) {
			for index := range value.RequestSuffixParts {
				if strings.HasPrefix(value.RequestSuffixParts[index].PartRef, "stage-input:") {
					value.RequestSuffixParts[index].Content = nil
				}
			}
			rerender(value)
		}},
		{name: "malformed stage input", vector: "grouping-nonempty", mutate: func(value *request.ExecutorRequestV7) {
			disableVectorCase(value)
			for index := range value.RequestSuffixParts {
				if strings.HasPrefix(value.RequestSuffixParts[index].PartRef, "stage-input:") {
					value.RequestSuffixParts[index].Content = []byte("{")
				}
			}
			rerender(value)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, _ := behaviorVector(t, tc.vector)
			tc.mutate(&value)
			if output, err := Respond(value, value.FixtureExecutionBinding); err == nil || len(output) != 0 {
				t.Fatalf("invalid context produced output %s", output)
			}
		})
	}
}

func TestBehaviorV1RejectsDetachedSourcePresentation(t *testing.T) {
	value, _ := behaviorVector(t, "review-nonempty")
	value.SourceAliases[0].Alias = "detached"
	if output, err := Respond(value, value.FixtureExecutionBinding); err == nil || len(output) != 0 {
		t.Fatalf("detached source presentation produced output %s", output)
	}
}

func TestBehaviorV1RejectsDetachedDownstreamVectorMarker(t *testing.T) {
	value, _ := behaviorVector(t, "grouping-nonempty")
	value.ConstructionInputRefs[0].Content.ByteLength++
	if output, err := Respond(value, value.FixtureExecutionBinding); err == nil || len(output) != 0 {
		t.Fatalf("detached downstream marker produced output %s", output)
	}
}

func TestBehaviorV1PermitsEmptyReviewSources(t *testing.T) {
	value, _ := behaviorVector(t, "review-no-findings")
	disableVectorCase(&value)
	value.Sources = []request.Source{}
	value.SourceAliases = []request.SourceAlias{}
	suffix := value.RequestSuffixParts[:0]
	for _, part := range value.RequestSuffixParts {
		if part.Kind != request.PartKindSourceOpen && part.Kind != request.PartKindSourceClose && (part.Kind != request.PartKindSourceContent || !strings.HasPrefix(part.PartRef, "source:")) {
			suffix = append(suffix, part)
		}
	}
	value.RequestSuffixParts = suffix
	rerender(&value)
	actual, err := Respond(value, value.FixtureExecutionBinding)
	if err != nil || !bytes.Equal(bytes.TrimSpace(actual), []byte(`{"findings":[]}`)) {
		t.Fatalf("empty source response=%s err=%v", actual, err)
	}
}

func TestBehaviorV1PermitsZeroCandidates(t *testing.T) {
	value, _ := behaviorVector(t, "option-candidates-implicit-zero")
	disableVectorCase(&value)
	input := generationInput{
		Group:      deliberate.FrameGroup{GroupRef: "frame-group-000001", FindingRefs: []string{"finding-000001"}},
		SourceRefs: []string{"plan"},
		Sources:    []request.Source{},
	}
	for index := range value.RequestSuffixParts {
		if strings.HasPrefix(value.RequestSuffixParts[index].PartRef, "stage-input:") {
			value.RequestSuffixParts[index].Content = mustJSON(t, input)
		}
	}
	rerender(&value)
	actual, err := Respond(value, value.FixtureExecutionBinding)
	if err != nil || !bytes.Equal(bytes.TrimSpace(actual), []byte(`{"candidates":[],"stress_dimensions":[]}`)) {
		t.Fatalf("zero-candidate response=%s err=%v", actual, err)
	}
}

func TestFixtureContentCannotReachExternalWiring(t *testing.T) {
	result, err := inference.RunAttemptV2(context.Background(), inference.AttemptSpec{
		Profile:        inference.LaunchProfile{WiringKind: inference.WiringMCPStdio},
		FixtureContent: []byte(`{"forbidden":true}`),
	})
	if err == nil || !strings.Contains(err.Error(), "fixture content requires in-process fixture wiring") || result.Attempt.Nonce != "" {
		t.Fatalf("external fixture-content result=%#v err=%v", result, err)
	}
}

func TestBehaviorV1ResponseTraversesOrdinarySubmissionAdmission(t *testing.T) {
	value, expected := behaviorVector(t, "review-nonempty")
	content, err := Respond(value, value.FixtureExecutionBinding)
	if err != nil {
		t.Fatal(err)
	}
	profileEvidence, err := inference.EvidenceForV2(value.Target.Client, value.Target.ClientProfileSHA256)
	if err != nil {
		t.Fatal(err)
	}
	projection := value.ResponseContract.GenerationProjection
	result, err := inference.RunAttemptV2(context.Background(), inference.AttemptSpec{
		Profile:           value.Target.Client,
		ProfileEvidenceV2: profileEvidence,
		Target: inference.SeamTarget{
			TargetRef:              value.Target.TargetRef,
			Model:                  value.Target.Model,
			ExecutorKind:           value.Target.WiringKind,
			CanonicalSchemaSHA256:  value.ResponseContract.SHA256,
			ProjectionRef:          projection.ProjectionRef,
			GenerationSchemaSHA256: projection.GenerationSchemaSHA256,
			GenerationEnforcement:  catalog.EnforcementSubmissionTool,
		},
		SchemaBytes:    projection.GenerationSchema,
		AttemptRoot:    t.TempDir(),
		FixtureContent: content,
	})
	if err != nil || result.Outcome != inference.OutcomeAccepted || result.Process != nil || result.Evidence.Identity.Kind != inference.FixtureProcessKindV2 || !bytes.Equal(result.Admitted.Content, expected) {
		t.Fatalf("ordinary admission outcome=%q process=%#v evidence=%#v content=%s err=%v", result.Outcome, result.Process, result.Evidence, result.Admitted.Content, err)
	}
}

func TestResponderHasNoAmbientOrMutableRuntimeAuthority(t *testing.T) {
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		parsed, parseErr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		forbidden := map[string]bool{
			"crypto/rand": true, "io/fs": true, "math/rand": true, "math/rand/v2": true,
			"net": true, "net/http": true, "os": true, "os/exec": true, "path/filepath": true,
			"runtime": true, "syscall": true, "time": true,
		}
		for _, spec := range parsed.Imports {
			importPath, unquoteErr := strconv.Unquote(spec.Path.Value)
			if unquoteErr != nil {
				t.Fatal(unquoteErr)
			}
			if forbidden[importPath] || strings.HasPrefix(importPath, "net/") {
				t.Fatalf("responder imports ambient authority %q", importPath)
			}
		}
		for _, declaration := range parsed.Decls {
			general, ok := declaration.(*ast.GenDecl)
			if ok && general.Tok == token.VAR {
				t.Fatalf("%s declares mutable package-global state", path)
			}
		}
	}
}

func behaviorVector(t *testing.T, name string) (request.ExecutorRequestV7, []byte) {
	t.Helper()
	root := filepath.Join("..", "..", "packaging", "assets", "managed-fixture-behavior-v1")
	requestBytes, err := os.ReadFile(filepath.Join(root, name+".request.json"))
	if err != nil {
		t.Fatal(err)
	}
	expected, err := os.ReadFile(filepath.Join(root, name+".expected-output.json"))
	if err != nil {
		t.Fatal(err)
	}
	value, err := request.DecodeExecutorRequestV7(requestBytes)
	if err != nil {
		t.Fatal(err)
	}
	return value, expected
}

func cloneRequest(t *testing.T, value request.ExecutorRequestV7) request.ExecutorRequestV7 {
	t.Helper()
	data := mustJSON(t, value)
	var cloned request.ExecutorRequestV7
	if err := json.Unmarshal(data, &cloned); err != nil {
		t.Fatal(err)
	}
	return cloned
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func contentRef(data []byte) store.ContentRef {
	digest := sha256.Sum256(data)
	return store.ContentRef{BlobRef: "sha256:" + hex.EncodeToString(digest[:]), ByteLength: int64(len(data))}
}

func disableVectorCase(value *request.ExecutorRequestV7) {
	for index := range value.ConstructionInputRefs {
		if value.ConstructionInputRefs[index].ArtifactType == vectorInputArtifact {
			value.ConstructionInputRefs[index].ArtifactType = "chorus-review.source-content.v1"
		}
	}
}

func rerender(value *request.ExecutorRequestV7) {
	value.RenderedReusablePrefix = value.RenderedReusablePrefix[:0]
	for _, part := range value.ReusablePrefixParts {
		value.RenderedReusablePrefix = append(value.RenderedReusablePrefix, part.Content...)
	}
	value.RenderedRequest = append(value.RenderedRequest[:0], value.RenderedReusablePrefix...)
	for _, part := range value.RequestSuffixParts {
		value.RenderedRequest = append(value.RenderedRequest, part.Content...)
	}
}
