package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/archive"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// The fresh installed Ode successor derives selected units from admitted
// Framing/Options; predecessor operator-chosen v1 frame groups are historical.
func TestPackagedOdeNativeSelectedUnitsAndTerminalReport(t *testing.T) {
	testNativeManagedJourneys(t, []string{"ode-fixture"})
}

func TestOdeRequiredGuidanceBlockedCommandResult(t *testing.T) {
	for _, tc := range []struct {
		name, guidance, adapter, wantState, wantCode string
	}{
		{name: "unrequested", wantState: "absent", wantCode: "guidance_required"},
		{name: "malformed Spec Kit", guidance: "not a Spec Kit constitution\n", adapter: "speckit", wantState: "malformed", wantCode: "source_parse_failed"},
		{name: "malformed native", guidance: "[unterminated\n", adapter: "cr-native", wantState: "malformed", wantCode: "source_parse_failed"},
		{name: "required empty native", guidance: "project_guidance_version: 1\nscope: empty\nsources_consulted: []\narchitecture: []\nimplementation_patterns: []\ntest_runtime_constraints: []\nlimitations_and_unknowns: []\nunclassified_sections: []\n", adapter: "cr-native", wantState: "empty", wantCode: "guidance_required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			input := filepath.Join(root, "input")
			if err := os.MkdirAll(input, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(input, "spec.md"), []byte("# Feature\n\n### User Story 1 - Review (Priority: P1)\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(input, "plan.md"), []byte("plan\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			reviewBundle := fmt.Sprintf("review_bundle_version: 1\nsource_base_dir: %s\nsources:\n  - {source_ref: feature-spec, artifact_role: spec, file: spec.md}\n  - {source_ref: plan, artifact_role: plan, file: plan.md}\ngoal_contract: {type: speckit, source_ref: feature-spec}\n", filepath.ToSlash(input))
			if tc.adapter != "" {
				if err := os.WriteFile(filepath.Join(input, "guidance.yaml"), []byte(tc.guidance), 0o600); err != nil {
					t.Fatal(err)
				}
				role := "constitution"
				if tc.adapter == "cr-native" {
					role = "project-guidance-input"
				}
				reviewBundle = strings.Replace(reviewBundle, "goal_contract:", "  - {source_ref: guidance-input, artifact_role: "+role+", file: guidance.yaml}\ngoal_contract:", 1)
				reviewBundle += "project_guidance: {type: " + tc.adapter + ", source_ref: guidance-input}\n"
			}
			reviewBundlePath := filepath.Join(root, "review-bundle.yaml")
			if err := os.WriteFile(reviewBundlePath, []byte(reviewBundle), 0o600); err != nil {
				t.Fatal(err)
			}
			config := installReviewOnlyV3UserFixture(t, root, directCatalogYAML("/bin/true", []string{"generalist-primary"}, "role-review"))
			profilePath := filepath.Join(filepath.Dir(config), "profiles.yaml")
			profile, err := os.ReadFile(profilePath)
			if err != nil {
				t.Fatal(err)
			}
			profile = bytes.Replace(profile, []byte("profile_id: aria"), []byte("profile_id: ode"), 1)
			profile = bytes.Replace(profile, []byte("plan_support: {goal_contract: optional, project_guidance: optional}"), []byte("plan_support: {goal_contract: required, project_guidance: required}"), 1)
			if err := os.WriteFile(profilePath, profile, 0600); err != nil {
				t.Fatal(err)
			}
			activateInstalledTestBundle(t)
			args := []string{"sing", "--profile", "ode", "--focus", "implementation-readiness", "--review-bundle", reviewBundlePath}
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), args, &stdout, &stderr)
			if tc.adapter == "" {
				result := decodeResult(t, stdout.Bytes())
				if code != 1 || result["outcome"] != "failed" || result["run"] != nil {
					t.Fatalf("pre-storage block code=%d result=%v stderr=%s", code, result, stderr.String())
				}
				if _, err := os.Stat(filepath.Join(root, "storage")); !os.IsNotExist(err) {
					t.Fatalf("required-guidance preparation created storage: %v", err)
				}
				return
			}
			if code != 0 {
				t.Fatalf("code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
			}
			var result map[string]any
			if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &result); err != nil {
				t.Fatal(err)
			}
			runDir, _ := result["run"].(string)
			_, hasState := result["state"]
			if result["outcome"] != "succeeded" || result["status"] != "failed" || runDir == "" || hasState || result["log"] == nil || result["report"] == nil || result["pending_interaction"] != nil || result["failure_code"] != nil {
				t.Fatalf("blocked command result=%v", result)
			}
			state := readState(t, runDir)
			captureDualWrittenBoundary(t, runDir, "ListenFromReader", "blocked-root/failed-listen")
			captureDualWrittenBoundary(t, runDir, "report.Render", "blocked-root/failed-report")
			if tc.adapter == "cr-native" {
				captureDualWrittenBoundary(t, runDir, "archive.Write", "blocked-root/failed-archive")
				archivePath := filepath.Join(root, "blocked.chorus")
				stdout.Reset()
				stderr.Reset()
				if code := runArchive(context.Background(), []string{runDir, "--output", archivePath}, &stdout, &stderr); code != 0 {
					t.Fatalf("archive blocked root=%d %s", code, stderr.String())
				}
				pairedArchive := captureDualWrittenBoundary(t, runDir, "archive.Open", "blocked-root/failed-archive-ingress")
				opened, err := archive.Open(archivePath)
				if err != nil {
					t.Fatalf("open failed-root archive: %v", err)
				}
				if !reflect.DeepEqual(opened.AdmittedRunState(), pairedArchive.State) {
					t.Fatal("failed-root archive log reduction differs from paired live state")
				}
				captureDualWrittenBoundary(t, runDir, "archive.listen", "blocked-root/failed-archive-listen")
				if _, _, err := listenArchive(archivePath, "json"); err != nil {
					t.Fatalf("listen failed-root archive: %v", err)
				}
			}
			if state.Run.Status != "failed" || len(state.Steps[0].Attempts) != 0 {
				t.Fatalf("blocked state=%#v", state)
			}
			reader, _, err := store.OpenReader(runDir)
			if err != nil {
				t.Fatal(err)
			}
			if tc.adapter == "cr-native" {
				retained := false
				for _, source := range state.SourcePackage.SourceRecords {
					if source.SourceRef == "guidance-input" && source.Materialization.Content != nil {
						data, readErr := reader.ReadBlob(*source.Materialization.Content)
						retained = readErr == nil && bytes.Equal(data, []byte(tc.guidance))
					}
				}
				if !retained {
					t.Fatal("blocked native run did not retain exact raw guidance evidence")
				}
			}
			var support map[string]any
			sourceEvidence := false
			for _, step := range state.Steps {
				for _, input := range append(step.Inputs, step.Outputs...) {
					if input.ArtifactType == request.ExecutorRequestSchemaV7 {
						t.Fatal("blocked run materialized an executor request")
					}
					sourceEvidence = sourceEvidence || input.ArtifactType == "chorus-review.source-content.v1"
					if input.ArtifactType == "chorus-review.plan-support.v1" {
						data, _ := reader.ReadBlob(input.Content)
						_ = json.Unmarshal(data, &support)
					}
				}
			}
			guidance := support["project_guidance"].(map[string]any)
			diagnostics := guidance["diagnostics"].([]any)
			if !sourceEvidence || guidance["state"] != tc.wantState || len(diagnostics) != 1 || diagnostics[0].(map[string]any)["code"] != tc.wantCode {
				t.Fatalf("guidance=%v", guidance)
			}
			logBytes, err := os.ReadFile(filepath.Join(runDir, store.RunLogV2Name))
			if err != nil || !bytes.Contains(logBytes, []byte(`"pre_dispatch_blocked":true`)) {
				t.Fatalf("run_created evidence=%s err=%v", logBytes, err)
			}
		})
	}
}
