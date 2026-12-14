package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func Test051CounselRequestCapsAndPersona(t *testing.T) {
	t.Setenv("CHORUS_TEST_COUNSEL_ATTACHMENT", "1")
	counter := filepath.Join(t.TempDir(), "processes")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
	noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
	after := func(t *testing.T, root, installed, path string, prior State, _ semanticQuestionBriefV1) {
		reader := mustReader(t, path)
		resolution, err := readJSON[ConfigurationResolutionV8](reader, prior.Configuration.Resolution.Content)
		if err != nil {
			t.Fatal(err)
		}
		expectedLimits := map[string]int{"high": 2, "medium": 4, "low": 100}
		if !reflect.DeepEqual(resolution.EffectiveProfile.CounselPriorityLimits, expectedLimits) {
			t.Fatal("wrong initial captured profile limits")
		}
		selected, err := readSelectedBallotInputV8(reader, prior)
		if err != nil {
			t.Fatal(err)
		}
		attachment := []byte("native Counsel attachment: Ω\n\x00\xff")
		digest := sha256.Sum256(attachment)
		attachmentRef := store.ContentRef{BlobRef: "sha256:" + hex.EncodeToString(digest[:]), ByteLength: int64(len(attachment))}
		alias := ""
		for i, ref := range selected.Sources {
			if ref == attachmentRef {
				alias = fmt.Sprintf("framing-attachment-%03d", i+1)
			}
		}
		if alias == "" {
			t.Fatal("fresh alternate-input attachment was not selected")
		}
		rooted := false
		for _, input := range stepByRef(&prior, "framing_input").Inputs {
			rooted = rooted || input.ArtifactType == "chorus-review.framing-attachment.v1" && input.Content == attachmentRef
		}
		actual, err := reader.ReadBlob(attachmentRef)
		if err != nil || !rooted || !bytes.Equal(actual, attachment) {
			t.Fatal("fresh Cue lost exact attachment publication", err)
		}
		profilePath := filepath.Join(runFixtureConfigRoot(filepath.Join(root, "config-home")), "profiles.yaml")
		profile, err := os.ReadFile(profilePath)
		if err != nil {
			t.Fatal(err)
		}
		changed := bytes.Replace(profile, []byte("counsel_priority_limits: {high: 2, medium: 4, low: 100}"), []byte("counsel_priority_limits: {high: 2, medium: 4, low: 0}"), 1)
		if bytes.Equal(profile, changed) {
			t.Fatal("live profile limit mutation did not apply")
		}
		if err = os.WriteFile(profilePath, changed, 0600); err != nil {
			t.Fatal(err)
		}
		// One-invocation boundary semantics: the answers Cue already settled
		// and published the Counsel wave and landed on the portfolio boundary.
		// The live profile is mutated after the fact: the recorded requests
		// must still show the captured resolution, and reopening at the
		// boundary must neither launch a provider nor re-read the live file.
		beforePublication, err := os.ReadFile(counter)
		if err != nil {
			t.Fatal(err)
		}
		out, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
		if err != nil {
			t.Fatalf("settled portfolio boundary reopen failed: %s %v", out, err)
		}
		afterPublication, err := os.ReadFile(counter)
		if err != nil || !bytes.Equal(beforePublication, afterPublication) {
			t.Fatal("boundary reopen launched another provider", err)
		}
		state := readRunState(t, path)
		step := stepByRef(&state, "framing_counsel")
		if step == nil || step.Status != "completed" || state.PendingInteraction == nil || stepByRef(&state, "framing_portfolio") == nil {
			t.Fatal("three current Counsel results did not reach direct authoring")
		}
		promptBytes := map[catalog.PromptKind][]byte{}
		for _, prompt := range resolution.PromptBindings {
			if prompt.PromptKind == catalog.PromptKindPersona || prompt.PromptKind == catalog.PromptKindFocus || prompt.PromptKind == catalog.PromptKindFramingCounsel {
				data, err := reader.ReadBlob(prompt.Content)
				if err != nil {
					t.Fatal(err)
				}
				promptBytes[prompt.PromptKind] = data
			}
		}
		if len(promptBytes) != 3 {
			t.Fatal("captured prompt inventory incomplete")
		}
		authority, err := reader.ReadBlob(resolution.ReviewConstructionBinding.ResponseAuthorityRef)
		if err != nil {
			t.Fatal(err)
		}
		canonicalRef, canonical, err := capturedForwardSchema(reader, resolution, "problem-counsel-v2")
		if err != nil {
			t.Fatal(err)
		}
		projectionRef, projection, err := capturedForwardSchema(reader, resolution, "problem-counsel-generation-v2")
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, input := range step.Inputs {
			if input.ArtifactType != request.ExecutorRequestSchemaV8 {
				continue
			}
			wire, err := reader.ReadBlob(input.Content)
			if err != nil {
				t.Fatal(err)
			}
			call, err := request.DecodeCapturedExecutorRequestV8(wire)
			if err != nil {
				t.Fatal(err)
			}
			if seen[call.RoleID] {
				t.Fatal("duplicate native Counsel role")
			}
			seen[call.RoleID] = true
			if call.ResponseContract.ModelCallBinding == nil || call.ResponseContract.ModelCallBinding.ContextRef != catalog.ContextProblemCounsel || call.ResponseContract.ArtifactType != catalog.ProblemCounselArtifactType || call.ResponseContract.GenerationProjection == nil || call.ResponseContract.GenerationProjection.ProjectionRef != catalog.ProblemCounselProjectionRef {
				t.Fatal("actual call lost current Counsel contract")
			}
			if call.CanonicalResponseContractRef != canonicalRef || call.GenerationProjectionRef != projectionRef || !bytes.Equal(call.ResponseContract.CanonicalSchema, canonical) || !bytes.Equal(call.ResponseContract.GenerationProjection.GenerationSchema, projection) {
				t.Fatal("actual call substituted captured schema bytes")
			}
			if len(call.ReusablePrefixParts) != 3 || len(call.RequestSuffixParts) < 3 {
				t.Fatal("actual call lost full prompt/task parts")
			}
			for i, kind := range []catalog.PromptKind{catalog.PromptKindPersona, catalog.PromptKindFocus, catalog.PromptKindFramingCounsel} {
				if !bytes.Equal(call.ReusablePrefixParts[i].Content, promptBytes[kind]) || !bytes.Contains(call.RenderedRequest, promptBytes[kind]) {
					t.Fatalf("actual role %s lost captured %s", call.RoleID, kind)
				}
			}
			if call.ReusablePrefixParts[0].Kind != request.PartKindPersona || call.ReusablePrefixParts[1].Kind != request.PartKindFocus || call.ReusablePrefixParts[2].Kind != request.PartKindReview || call.RequestSuffixParts[0].Kind != request.PartKindRoleInstruction {
				t.Fatal("actual prompt part order changed")
			}
			foundRole := false
			for _, role := range resolution.ResolvedRoles {
				if role.RoleID == call.RoleID {
					foundRole = true
					body, err := reader.ReadBlob(role.RoleInstructionRef)
					if err != nil {
						t.Fatal(err)
					}
					if call.CounselRoleInstructionRef == nil || *call.CounselRoleInstructionRef != role.RoleInstructionRef || !bytes.Equal(call.RequestSuffixParts[0].Content, body) {
						t.Fatal("actual Counsel replaced its role instruction")
					}
				}
			}
			if !foundRole {
				t.Fatal("actual Counsel role is not captured")
			}
			last := call.RequestSuffixParts[len(call.RequestSuffixParts)-1]
			if last.Kind != request.PartKindResponseAuthority || !bytes.Equal(last.Content, authority) {
				t.Fatal("actual call lost captured response authority")
			}
			var task request.CounselTaskInput
			if err = json.Unmarshal(call.RequestSuffixParts[1].Content, &task); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(task.PriorityLimits, expectedLimits) || !reflect.DeepEqual(task.Findings, selected.Input.Findings) || task.QuestionContext == nil || len(task.QuestionContext.Questions) == 0 || len(task.QuestionContext.Answers) != len(task.QuestionContext.Questions) || task.OwnBallot == nil || task.OwnBallot.RoleRef != call.RoleID || bytes.Contains(call.RequestSuffixParts[1].Content, []byte(`"ballots"`)) {
				t.Fatal("actual Counsel task lost captured limits/findings/Questions/ballots")
			}
			if task.SupportAliases["source:"+alias] != (deliberate.CounselSourceLocation{ContentRef: attachmentRef}) || task.SupportAliases["selected-framing-input"] != (deliberate.CounselSourceLocation{ContentRef: selected.InputRef}) {
				t.Fatal("actual task alias does not locate original attachment/selection")
			}
			for i, finding := range selected.Input.Findings {
				if task.SupportAliases["finding:"+finding.Finding.StableFindingRef] != (deliberate.CounselSourceLocation{ContentRef: selected.InputRef, Pointer: fmt.Sprintf("/findings/%d", i)}) {
					t.Fatal("actual finding alias lost its recorded location")
				}
			}
			sourceID := "attachment:" + attachmentRef.BlobRef
			sourceFound, aliasFound := false, false
			expectedBody := []byte("base64:" + base64.StdEncoding.EncodeToString(attachment))
			for _, source := range call.Sources {
				if source.SourceRef == sourceID {
					sourceFound = source.ArtifactRole == "operator-attachment-base64" && bytes.Equal(source.Content, expectedBody)
				}
			}
			for _, source := range call.SourceAliases {
				if source.SourceRef == sourceID {
					aliasFound = source.Alias == alias
				}
			}
			if !sourceFound || !aliasFound || !bytes.Contains(call.RenderedRequest, expectedBody) {
				t.Fatal("actual request lost attachment presentation bytes/alias")
			}
		}
		if len(seen) != 3 {
			t.Fatalf("native Counsel requests=%d, want3", len(seen))
		}
		admittedCount := 0
		for _, row := range state.AssignmentExecution.Assignments {
			owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
			if err != nil {
				t.Fatal(err)
			}
			if owner.StepRef != "framing_counsel" {
				continue
			}
			if row.Status != "selected" || len(row.AttemptRefs) != 1 {
				t.Fatal("captured limits failed independent admission after live profile mutation")
			}
			attempt, err := readJSON[inferenceAttemptWire](reader, row.AttemptRefs[0])
			if err != nil || attempt.AdmissionFactRef == nil {
				t.Fatal("missing actual Counsel attempt", err)
			}
			admission, err := readJSON[ModelCallAdmissionV1](reader, *attempt.AdmissionFactRef)
			if err != nil || admission.Outcome != "accepted" || admission.SemanticStatus != "accepted" {
				t.Fatal("actual Counsel admission failed", err)
			}
			admittedCount++
		}
		launches, err := os.ReadFile(counter)
		if err != nil || bytes.Count(launches, []byte{'\n'}) != 10 || admittedCount != 3 {
			t.Fatalf("native Review/ballot/Questions/Counsel launch inventory changed: %q admitted=%d %v", launches, admittedCount, err)
		}
	}
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "", noop, after)
}
