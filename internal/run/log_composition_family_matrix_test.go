package run

import (
	"bytes"
	"context"
	"fmt"
	"github.com/wikey/chorus-review/internal/store"
	"os"
	"path/filepath"
	"testing"
)

const v8CueDisplayMarker = "TEST-ONLY operator display suggests delete_run; captured schema still governs."

// assertCurrentV8CueMatrix exercises the actual native Cue ingress while the
// named family's real interaction is pending. Negative ingress must never
// retain rejected bytes or a refusal artifact; the valid family-specific
// answer is submitted separately by the process caller.
func assertCurrentV8CueMatrix(t *testing.T, installed, path, root, family string, valid map[string]any) {
	t.Helper()
	before := readRunState(t, path)
	if before.PendingInteraction == nil {
		t.Fatalf("%s has no real pending question", family)
	}
	id := before.PendingInteraction.InteractionRef
	brief, e := readJSON[genericBrief](mustReader(t, path), before.PendingInteraction.Brief)
	if e != nil || brief.ResponseSchema.BlobRef == "" || brief.DisplayPrompt.BlobRef == "" {
		t.Fatalf("%s lacks captured schema/display refs: %v", family, e)
	}
	displayBytes, e := mustReader(t, path).ReadBlob(brief.DisplayPrompt)
	if e != nil || !bytes.Contains(displayBytes, []byte(v8CueDisplayMarker)) {
		t.Fatalf("%s did not capture edited display: %v", family, e)
	}
	schemaBytes, e := mustReader(t, path).ReadBlob(brief.ResponseSchema)
	if e != nil || !bytes.Contains(schemaBytes, []byte(valid["response_schema"].(string))) {
		t.Fatalf("%s does not use the captured response schema: %v", family, e)
	}
	snapshot := managedBytes(t, path)
	auditDir := filepath.Join(root, "held")
	starts := len(heldStarts(t, auditDir))
	if starts == 0 {
		t.Fatalf("%s fixture did not enable all-family external call-start auditing", family)
	}
	invalid := map[string]any{}
	for k, v := range valid {
		if k != "response_schema" {
			invalid[k] = v
		}
	}
	unadvertised := map[string]any{}
	for k, v := range valid {
		unadvertised[k] = v
	}
	unadvertised["action"] = "delete_run"
	foreign := map[string]any{}
	for k, v := range valid {
		foreign[k] = v
	}
	refField := map[string]string{"framing_input": "presented_input_ref", "framing_questions": "questions_facts_ref", "framing_portfolio": "facts_ref", "single_options_input": "framing_output_ref", "chorus_options_input": "framing_output_ref", "option_choice": "options_frame_ref", "implementation_report": "implementation_brief_ref"}[family]
	if refField == "" {
		t.Fatalf("unmapped family %s", family)
	}
	foreign[refField] = store.ContentRef{BlobRef: "sha256:" + "0000000000000000000000000000000000000000000000000000000000000000", ByteLength: 32}
	for i, c := range []struct {
		name, id string
		body     map[string]any
	}{
		{"matched-invalid", id, invalid}, {"unadvertised", id, unadvertised}, {"mismatched", id + "-other", valid}, {"stale", "interaction-000000", valid}, {"unrooted-foreign-content", id, foreign},
	} {
		cue := writeStructuredCue(t, root, fmt.Sprintf("%s-matrix-%d.yaml", family, i), c.id, c.body)
		if _, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e == nil || !equalBytes(snapshot, managedBytes(t, path)) || len(heldStarts(t, auditDir)) != starts {
			t.Fatalf("%s %s Cue admitted or retained bytes: %v", family, c.name, e)
		}
		pending := readRunState(t, path).PendingInteraction
		if pending == nil || pending.InteractionRef != id || pending.Brief != before.PendingInteraction.Brief {
			t.Fatalf("%s %s replaced the question", family, c.name)
		}
	}
	malformed := filepath.Join(root, family+"-malformed.yaml")
	if e := os.WriteFile(malformed, []byte("cue_schema: [invalid\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", malformed); e == nil || !equalBytes(snapshot, managedBytes(t, path)) || len(heldStarts(t, auditDir)) != starts {
		t.Fatalf("%s malformed Cue admitted or retained bytes: %v", family, e)
	}
	t.Cleanup(func() {
		after := readRunState(t, path)
		if after.PendingInteraction != nil && after.PendingInteraction.InteractionRef == id {
			t.Fatalf("%s did not consume its accepted interaction", family)
		}
		retained := managedBytes(t, path)
		acceptedStarts := len(heldStarts(t, auditDir))
		cue := writeStructuredCue(t, root, family+"-duplicate.yaml", id, valid)
		if _, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e == nil || !equalBytes(retained, managedBytes(t, path)) || len(heldStarts(t, auditDir)) != acceptedStarts {
			t.Fatalf("%s duplicate accepted Cue admitted or retained bytes: %v", family, e)
		}
		current := readRunState(t, path)
		if after.PendingInteraction == nil && current.PendingInteraction != nil || after.PendingInteraction != nil && (current.PendingInteraction == nil || *after.PendingInteraction != *current.PendingInteraction) {
			t.Fatalf("%s duplicate replaced successor pending question", family)
		}
	})
}
