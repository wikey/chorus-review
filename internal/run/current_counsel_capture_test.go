package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

func currentCompositionCaptureRoot(t *testing.T) string {
	t.Helper()
	root := os.Getenv("CHORUS_SC006_TRACE_ROOT")
	if root == "" {
		return t.TempDir()
	}
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		t.Fatal("SC006 composition root must be controlled and absolute")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	return root
}

// Relocate mutable fixture inputs BEFORE public preparation. Storage, executable
// bundle, finite client and fresh operator ingress remain outside the input tree.
func relocateCompositionCaptureInputs(t *testing.T, root, bundle string) string {
	t.Helper()
	if os.Getenv("CHORUS_SC006_TRACE_ROOT") == "" {
		return bundle
	}
	if root != os.Getenv("CHORUS_SC006_TRACE_ROOT") || bundle != filepath.Join(root, "review-bundle.yaml") {
		t.Fatal("unexpected SC006 composition input ownership")
	}
	configHome := filepath.Join(root, "input", "config-home")
	if err := os.Rename(filepath.Join(root, "config-home"), configHome); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(root, "input", "review-bundle.yaml")
	if err := os.Rename(bundle, moved); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", configHome)
	return moved
}

func deleteCapturedCounselInputs(t *testing.T, root, path string) {
	t.Helper()
	input := filepath.Join(root, "input")
	reader := mustReader(t, path)
	state := readRunState(t, path)
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	check := func(path string, ref store.ContentRef) {
		t.Helper()
		rel, err := filepath.Rel(input, path)
		if err != nil || !filepath.IsAbs(path) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Fatalf("mutable captured input escaped deletion tree: %s", path)
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			t.Fatalf("captured input was not an actual regular file: %s %v", path, err)
		}
		data, err := os.ReadFile(path)
		digest := sha256.Sum256(data)
		if err != nil || int64(len(data)) != ref.ByteLength || "sha256:"+hex.EncodeToString(digest[:]) != ref.BlobRef {
			t.Fatalf("actual input differs from recorded capture: %s %v", path, err)
		}
		paths[path] = true
	}
	for _, origin := range resolution.Origins {
		if origin.AbsolutePath != "" {
			check(origin.AbsolutePath, origin.ContentRef)
		} else if origin.BundleMemberPath == "" {
			t.Fatal("captured origin has neither mutable path nor immutable bundle member")
		}
	}
	for _, record := range state.SourcePackage.SourceRecords {
		if record.Selection.Kind == "file" && record.Materialization.Content != nil {
			check(record.ComputedReadPath, *record.Materialization.Content)
		}
	}
	if len(paths) < 10 || !paths[filepath.Join(input, "review-bundle.yaml")] || !paths[filepath.Join(input, "config-home", "chorus-review", "config.yaml")] {
		t.Fatal("SC006 did not encounter actual catalogs/prompts/configuration/bundle/sources")
	}
	if err := os.RemoveAll(input); err != nil {
		t.Fatal(err)
	}
	for path := range paths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("captured input survived deletion: %s %v", path, err)
		}
	}
	if _, err := os.Stat(input); !os.IsNotExist(err) {
		t.Fatal("captured input tree survived deletion", err)
	}
	if marker := os.Getenv("CHORUS_SC006_TRACE_MARKER"); marker != "" {
		if filepath.Dir(marker) != root {
			t.Fatal("SC006 marker escaped controlled root")
		}
		if err := os.WriteFile(marker, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("SC006 current Counsel: deleted %d actual recorded mutable input paths before preview/cue", len(paths))
}

func assertCurrentCounselSupplyPreview(t *testing.T, path string, state State, file, digest string, rejected bool) {
	t.Helper()
	reader := mustReader(t, path)
	admitted, err := ReadReducedRunLogV2(reader, path)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal("current supply preview admission", err)
	}
	interaction := state.PendingInteraction.InteractionRef
	presentation := admitted.State.Interactions[interaction].Recovery
	if presentation == nil || len(presentation.Failures) != 1 {
		t.Fatal("current supply preview lacks exact failed captured call")
	}
	prepared, _, err := restorePreparedV8(reader, state, *reviewStep(&state))
	if err != nil {
		t.Fatal(err)
	}
	response := assignmentRecoveryResponseV1{ResponseSchema: "chorus-review.assignment-recovery-response.v1", Action: "resolve_assignments", AssignmentActions: []assignmentRecoveryActionV1{{AssignmentRef: presentation.Failures[0].Assignment, Action: "operator_supply_response", ResponsePath: file, ResponseSHA256: digest, Preparation: "manual"}}}
	before := managedBytes(t, path)
	preview, err := prepareRecoveryAnswerWithRoles(reader, state, catalog.Prepared{}, prepared.Roles, &prepared, interaction, presentation, response)
	if err != nil || preview.Rejected != rejected || len(preview.Supplies) != 1 || !equalBytes(before, managedBytes(t, path)) {
		t.Fatalf("effect-free current operator preview rejected=%t: %+v %v", rejected, preview, err)
	}
}

func assertCurrentCounselSemanticRefusal(t *testing.T, root, installed, path, launches string, failed State, supply []byte) {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal(supply, &value); err != nil {
		t.Fatal(err)
	}
	value["items"].([]any)[0].(map[string]any)["finding_refs"] = []any{"not-a-captured-finding"}
	exact, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "foreign-finding-counsel.json")
	if err := os.WriteFile(file, exact, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(exact)
	ref := store.ContentRef{BlobRef: "sha256:" + hex.EncodeToString(digest[:]), ByteLength: int64(len(exact))}
	assertCurrentCounselSupplyPreview(t, path, failed, file, hex.EncodeToString(digest[:]), true)
	reader := mustReader(t, path)
	admitted, err := ReadReducedRunLogV2(reader, path)
	if err != nil {
		t.Fatal(err)
	}
	interaction := failed.PendingInteraction.InteractionRef
	failure := admitted.State.Interactions[interaction].Recovery.Failures[0]
	before, calls := managedBytes(t, path), mustReadCheckpointEvents(t, launches)
	cue := writeStructuredCue(t, root, "foreign-finding-counsel.yaml", interaction, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": file, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual"}}})
	out, err := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue)
	if err == nil || !bytes.Contains(out, []byte(`Counsel finding "not-a-captured-finding" is not in the selected inventory`)) || !equalBytes(before, managedBytes(t, path)) || !bytes.Equal(calls, mustReadCheckpointEvents(t, launches)) {
		t.Fatalf("semantic current supply refusal lost exact pre-effect boundary: %s %v", out, err)
	}
	after := readRunState(t, path)
	log, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || after.Run.Revision != failed.Run.Revision || !reflect.DeepEqual(after.PendingInteraction, failed.PendingInteraction) || len(log.Entries) != len(admitted.Entries) {
		t.Fatal("semantic refusal changed revision/pending/log", err)
	}
	if inter := log.State.Interactions[interaction]; !inter.Open || inter.Answer != nil || inter.RejectionReason != "" {
		t.Fatal("semantic refusal changed admitted interaction", inter)
	}
	if _, err := reader.ReadBlob(ref); err == nil {
		t.Fatal("preview/rejection retained rejected operator bytes")
	}
	if len(allArtifacts[OperatorStageResponseV1](reader, *stepByRef(&after, "framing_counsel"), "chorus-review.operator-stage-response.v1")) != 0 {
		t.Fatal("rejection retained operator evidence")
	}
	captureStoredReplayBoundary(t, path, "Service.Cue", "recovery/review-supply-rejected")
}

func assertCurrentCounselOperatorEvidence(t *testing.T, path string, before, after State, chosen AssignmentState, operator OperatorStageResponseV1, exact []byte) {
	t.Helper()
	reader := mustReader(t, path)
	if operator.StageSummary.State != "selected" || operator.Preparation != "manual" || operator.InteractionRef != before.PendingInteraction.InteractionRef || operator.AssignmentRef != chosen.AssignmentArtifactRef || operator.AdmissionFactRef == nil || operator.StructuredValueRef == nil || len(operator.SourceAttemptRefs) == 0 || len(chosen.AttemptRefs) != 0 {
		t.Fatal("selected operator response lost exact value-only lineage", operator, chosen)
	}
	data, err := reader.ReadBlob(operator.ExactResponseRef)
	digest := sha256.Sum256(exact)
	if err != nil || !bytes.Equal(data, exact) || operator.ExactResponseRef.ByteLength != int64(len(exact)) || operator.ExactResponseRef.BlobRef != "sha256:"+hex.EncodeToString(digest[:]) || chosen.SelectedValueRef == nil || *chosen.SelectedValueRef != *operator.StructuredValueRef {
		t.Fatal("selected operator response lost exact/designated/structured bytes", err)
	}
	attempt, err := readJSON[inferenceAttemptWire](reader, operator.SourceAttemptRefs[len(operator.SourceAttemptRefs)-1])
	if err != nil {
		t.Fatal(err)
	}
	admission, err := readJSON[ModelCallAdmissionV1](reader, *operator.AdmissionFactRef)
	if err != nil || admission.Authorship != "operator" || admission.GenerationStatus != "not_observed" || admission.CanonicalStatus != "accepted" || admission.SemanticStatus != "accepted" || admission.Outcome != "accepted" || admission.RequestRef != attempt.RequestRef || admission.DesignatedContentRef == nil || *admission.DesignatedContentRef != operator.ExactResponseRef || admission.StructuredValueRef == nil || *admission.StructuredValueRef != *operator.StructuredValueRef {
		t.Fatal("operator supply invented generation or lost captured-call admission", admission, err)
	}
	linked := false
	for _, prior := range before.AssignmentExecution.Assignments {
		if prior.AssignmentArtifactRef != attempt.AssignmentRef {
			continue
		}
		if !reflect.DeepEqual(prior.AttemptRefs, operator.SourceAttemptRefs) {
			t.Fatal("operator response lost original source attempts")
		}
		for _, row := range after.AssignmentExecution.Assignments {
			if row.AssignmentRef == prior.AssignmentRef && row.Status == "superseded" && row.SupersededBy != nil && *row.SupersededBy == chosen.AssignmentRef {
				linked = true
			}
		}
	}
	if !linked || chosen.DecisionRef == nil {
		t.Fatal("operator successor lacks exact predecessor supersession")
	}
	decision, err := readJSON[AssignmentDecisionV1](reader, *chosen.DecisionRef)
	if err != nil || decision.AnswerRef == nil || *decision.AnswerRef != operator.AnswerRef {
		t.Fatal("operator successor lost accepted answer linkage", err)
	}
	log, err := ReadReducedRunLogV2(reader, path)
	if err != nil || log.State.Interactions[operator.InteractionRef].Answer == nil || *log.State.Interactions[operator.InteractionRef].Answer != operator.AnswerRef {
		t.Fatal("operator response lost immutable interaction answer", err)
	}
	providerAttempts := func(state State) []ArtifactRef {
		var out []ArtifactRef
		for _, ref := range stepByRef(&state, "framing_counsel").Attempts {
			if ref.ArtifactType == "chorus-review.inference-attempt.v2" {
				out = append(out, ref)
			}
		}
		return out
	}
	if !reflect.DeepEqual(providerAttempts(before), providerAttempts(after)) {
		t.Fatal("operator supply invented a provider attempt")
	}
	data, err = json.Marshal(operator)
	var schemaValue any
	if err != nil || json.Unmarshal(data, &schemaValue) != nil {
		t.Fatal("operator schema value", err)
	}
	validateSchema(t, productTestPath(t, "schemas/operator-stage-response-v1.schema.json"), schemaValue)
	t.Logf("current operator response bound exact bytes=%d, failed request=%s, generation=not_observed", len(exact), fmt.Sprint(admission.RequestRef))
}
