package run

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// Historical request bytes remain readable as evidence, but a predecessor
// request cannot authorize current V8 work or the retained V7 recovery seam.
// Runs made before the
// log cutover are not replay inputs for spec 046's reduction comparison.
func TestCapturedV6FramingAndOptionsAreHistoricalOnly(t *testing.T) {
	fixtures := []struct {
		path, generationContext string
	}{
		{"../request/testdata/executor-request-v6-framing-documentation-writer.json", ""},
		{"../request/testdata/executor-request-v6-options-radical-pragmatist.json", "framed_general"},
	}
	for _, fixture := range fixtures {
		data, err := os.ReadFile(fixture.path)
		if err != nil {
			t.Fatal(err)
		}
		// The captured decoder is deliberately structural, not admission.
		// Historical bytes remain readable evidence but fail fresh admission.
		source, err := request.DecodeCapturedExecutorRequestV8(data)
		if err != nil {
			t.Fatalf("%s captured structural decode: %v", fixture.path, err)
		}
		if _, err := request.DecodeExecutorRequestV8(data); err == nil {
			t.Fatalf("%s entered fresh current V8 decoding", fixture.path)
		}
		if err := request.ValidateExecutorRequestV8(source); err == nil {
			t.Fatalf("%s structural evidence authorized current V8 work", fixture.path)
		}
		if _, err := request.DecodeExecutorRequest(data); err == nil {
			t.Fatalf("%s entered active v7 decoding", fixture.path)
		}
		context := source.ResponseContract.ModelCallBinding.ContextRef
		mapping, err := catalog.GenerationContractForContext(source.ResponseContract.ArtifactType, context)
		if err != nil || bytes.Equal(mustProductBytes(t, "schemas/"+mapping.CanonicalSchema), source.ResponseContract.CanonicalSchema) {
			t.Fatalf("%s predecessor canonical contract was not distinct from current: %v", fixture.path, err)
		}
		storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
		if err != nil {
			t.Fatal(err)
		}
		requestRef, err := storage.PutBlob(data)
		if err != nil {
			t.Fatal(err)
		}
		attemptRef, err := putJSON(storage, inferenceAttemptWire{RequestRef: requestRef})
		if err != nil {
			t.Fatal(err)
		}
		assignment := AssignmentV1{AssignmentRef: "captured", TaskRef: "captured-task", StageRef: "captured-stage", RoleID: source.RoleID}
		assignmentRef, err := putJSON(storage, assignment)
		if err != nil {
			t.Fatal(err)
		}
		prepared := catalog.Prepared{Profile: catalog.Profile{OptionsChorus: &catalog.OptionsChorus{GenerationContext: fixture.generationContext}}, CapturedTargets: []catalog.ResolvedTarget{source.Target}}
		failure := assignmentRecoveryFailure{Assignment: assignment, AssignmentContent: assignmentRef, AttemptRefs: []store.ContentRef{attemptRef}}
		action := assignmentRecoveryActionV1{Action: "retry_same_target", TargetRef: source.Target.TargetRef}
		if _, err := reconstructRecoveryCall(storage, State{}, prepared, failure, action, "interaction-000001"); err == nil || !strings.Contains(err.Error(), "invalid source stage request") {
			t.Fatalf("%s predecessor request authorized active recovery: %v", fixture.path, err)
		}
	}
}

// Fresh v3 Contrasto has a distinct Framing input and operator Options
// selection; the old implicit Grouping/frame path is retained below only as
// historical v7 comparison.
func TestRoleInstructionContrastoFramingOptionsImplementationBriefJourney(t *testing.T) {
	t.Run("selected-role-options", testCompositionChorusOptionsSelectionReachesRealGeneration)
	t.Run("captured-generation-prompt", testCompositionChorusEditedGenerationPromptReachesSelectedRequest)
}

func TestStageSourcesNativeUsesStoredDerivedGuidanceOnly(t *testing.T) {
	raw := []byte("# RAW-NATIVE-ONLY-MARKER\nproject_guidance_version: 1\n")
	derived := []byte(`{"project_guidance_version":1}`)
	prepared := catalog.Prepared{Sources: []catalog.MaterializedSource{{SourceRef: "project-guidance-input", ArtifactRole: "project-guidance-input", Content: raw}, {SourceRef: "plan", ArtifactRole: "plan", Content: []byte("plan")}}, ProjectGuidance: &catalog.SupportBinding{Type: "cr-native", SourceRef: "project-guidance-input"}, ProjectGuidanceBytes: derived}
	sources, refs := stageSources(prepared)
	if len(sources) != 2 || !equalStrings(refs, []string{"plan", "project-guidance"}) || sources[1].SourceRef != "project-guidance" || sources[1].ArtifactRole != "project-guidance" || !bytes.Equal(sources[1].Content, derived) {
		t.Fatalf("sources=%#v refs=%v", sources, refs)
	}
	derivedCount := 0
	for _, source := range sources {
		if bytes.Equal(source.Content, derived) {
			derivedCount++
		}
		if bytes.Contains(source.Content, raw) || bytes.Contains(source.Content, []byte("RAW-NATIVE-ONLY-MARKER")) {
			t.Fatalf("native source leakage: %#v", sources)
		}
	}
	if derivedCount != 1 {
		t.Fatalf("derived count=%d sources=%#v", derivedCount, sources)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestRecoveryRequestLegacyFramingLineageIncludesV7Recovery(t *testing.T) {
	prompt, err := os.ReadFile(productTestPath(t, "prompts/framing-ballot-v1.0.0.md"))
	if err != nil {
		t.Fatal(err)
	}
	source := request.ExecutorRequestV5{RequestSchema: request.ExecutorRequestSchemaV6, ResponseContract: request.ResponseContract{ArtifactType: catalog.FramingBallotArtifactType}}
	if !legacyFramingRecoveryPrompt(source, "framing-ballot@1.0.0", prompt) {
		t.Fatal("v6 source lineage rejected")
	}
	source.RequestSchema = request.ExecutorRequestSchemaV7
	source.FreshInvocation = &request.FreshInvocation{FreshnessRef: "recovery"}
	if !legacyFramingRecoveryPrompt(source, "framing-ballot@1.0.0", prompt) {
		t.Fatal("v7 recovery lineage rejected")
	}
	source.FreshInvocation = nil
	if legacyFramingRecoveryPrompt(source, "framing-ballot@1.0.0", prompt) {
		t.Fatal("ordinary v7 source admitted")
	}
}

func writeStructuredCue(t *testing.T, root, name, interaction string, response any) string {
	t.Helper()
	body, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	value := fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", interaction, body)
	return writeCue(t, root, name, value)
}
func mustReader(t *testing.T, run string) *store.Store {
	t.Helper()
	reader, _, err := store.OpenReader(run)
	if err != nil {
		t.Fatal(err)
	}
	return reader
}
