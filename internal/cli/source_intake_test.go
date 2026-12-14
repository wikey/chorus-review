package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
	"go.yaml.in/yaml/v3"
)

const intakePayloadCanary = "REJECTED-SOURCE-BODY-CANARY"

// Setup writes only private inputs; blob ingress is not a run artifact.
func stageIntakeCLI(t *testing.T, root, mode string) []string {
	t.Helper()
	args := fixtureArgs(t, root, "")
	dir := filepath.Join(root, "input")
	bundle := catalog.ReviewBundleV1{ReviewBundleVersion: 1, SourceBaseDir: dir}
	file := func(ref, path string) {
		bundle.Sources = append(bundle.Sources, catalog.SourceItemV2{SourceRef: ref, File: path, ArtifactRole: "plan"})
	}
	blob := func(ref string, data []byte) {
		s, _, err := store.OpenWriter(filepath.Join(root, "storage"))
		if err != nil {
			t.Fatal(err)
		}
		content, err := s.PutBlob(data)
		if err != nil {
			t.Fatal(err)
		}
		bundle.Sources = append(bundle.Sources, catalog.SourceItemV2{SourceRef: ref, BlobRef: content.BlobRef, ArtifactRole: "plan"})
	}
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	large := bytes.Repeat([]byte{'x'}, catalog.MaxPresentedSourceBytes+1)
	copy(large, intakePayloadCanary)
	switch mode {
	case "count":
		for i := range catalog.MaxPresentedSources + 1 {
			file(fmt.Sprintf("count-ref-%d", i), "plan.md")
		}
	case "file":
		write("large.md", large)
		file("oversized-file", "large.md")
	case "blob":
		file("earlier", "private-missing-path")
		blob("oversized-blob", large)
		file("later-not-observed", "later-missing-path")
	case "aggregate":
		for i := range 7 {
			file(fmt.Sprintf("prior-%d", i+1), "private-missing-path")
		}
		write("full.md", large[:catalog.MaxPresentedSourceBytes])
		file("a", "full.md")
		blob("b", large[:catalog.MaxPresentedSourceBytes])
		file("c", "full.md")
		file("d", "full.md")
		write("extra.md", []byte(intakePayloadCanary))
		file(strings.Repeat("overlong-", 20), "extra.md")
		file("later-not-observed", "later-missing-path")
	case "escaped":
		write("large.md", large)
		file("unsafe\n\t\"ref", "large.md")
	case "expanded":
		write("large.md", large)
		file(strings.Repeat("é", 20), "large.md")
	case "unavailable":
		file("missing", "private-missing-path")
	case "valid":
		file("plan", "plan.md")
	default:
		t.Fatalf("unexpected intake fixture mode %s", mode)
	}
	data, err := yaml.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(args[len(args)-1], data, 0600); err != nil {
		t.Fatal(err)
	}
	return append([]string{"sing"}, args...)
}

func TestSourceIntakeCLI(t *testing.T) {
	for _, tc := range []struct {
		mode, want string
		omit       []string
	}{
		{"count", `configuration_decode_failed input_kind="review_bundle" source_class="presented"`, []string{"entry ", "count-ref-", "tested allowance", "earlier unavailable"}},
		{"file", `presented source entry 1 "oversized-file" exceeds 1048576 bytes (per_source_file; tested allowance 1048576 bytes)`, []string{"earlier unavailable"}},
		{"blob", `presented source entry 2 "oversized-blob" exceeds 1048576 bytes (per_source_blob; tested allowance 1048576 bytes); earlier unavailable sources: 1 (entry 1 "earlier")`, []string{"later-not-observed", "omitted"}},
		{"aggregate", `presented source aggregate exceeds 4194304 bytes (tested allowance 0 bytes for entry 12); earlier unavailable sources: 7 (entry 1 "prior-1", entry 2 "prior-2", entry 3 "prior-3", entry 4 "prior-4", entry 5 "prior-5"); 2 omitted`, []string{"prior-6", "prior-7", "overlong-", "later-not-observed"}},
		{"escaped", `entry 1 "unsafe\n\t\"ref" exceeds 1048576 bytes`, []string{"unsafe\n", "unsafe\t"}},
		{"expanded", `entry 1 exceeds 1048576 bytes`, []string{"é", `\u00e9`}},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			root := t.TempDir()
			args := stageIntakeCLI(t, root, tc.mode)
			var out, diagnostic bytes.Buffer
			code := Run(context.Background(), args, &out, &diagnostic)
			validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", out.Bytes())
			result := decodeResult(t, out.Bytes())
			if code != 1 || result["command"] != "sing" || result["outcome"] != "failed" || result["failure_code"] != "sing_failed" || result["run"] != nil || result["status"] != nil || result["log"] != nil || result["pending_interaction"] != nil {
				t.Fatalf("code=%d result=%v diagnostic=%q", code, result, diagnostic.String())
			}
			if !strings.Contains(diagnostic.String(), tc.want) || diagnostic.Len() > 800 {
				t.Fatalf("wrong or unbounded diagnostic: %q", diagnostic.String())
			}
			for _, forbidden := range append(tc.omit, intakePayloadCanary, "private-missing-path", "later-missing-path") {
				if strings.Contains(out.String(), forbidden) || strings.Contains(diagnostic.String(), forbidden) {
					t.Fatalf("unexpected output %q", forbidden)
				}
			}
			storage := filepath.Join(root, "storage")
			if entries, err := os.ReadDir(storage); !os.IsNotExist(err) && (err != nil || len(entries) != 0) {
				t.Fatalf("managed artifacts on refusal: %v %v", entries, err)
			}
		})
	}
	t.Run("ordinary unavailable is recorded", func(t *testing.T) {
		args := stageIntakeCLI(t, t.TempDir(), "unavailable")
		var out, diagnostic bytes.Buffer
		code := Run(context.Background(), args, &out, &diagnostic)
		validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", out.Bytes())
		result := decodeResult(t, out.Bytes())
		path, ok := result["run"].(string)
		if code != 0 || !ok || path == "" || result["outcome"] != "succeeded" || result["status"] != "failed" || strings.Contains(diagnostic.String(), "tested allowance") {
			t.Fatalf("ordinary unavailable: code=%d result=%v diagnostic=%q", code, result, diagnostic.String())
		}
		bytes, err := testProjectedStateBytes(path)
		if err != nil {
			t.Fatal(err)
		}
		state, err := runpkg.DecodeState(bytes)
		if err != nil {
			t.Fatal(err)
		}
		records := state.SourcePackage.SourceRecords
		if len(records) != 1 || records[0].SourceRef != "missing" || records[0].Materialization.State != "unavailable" || records[0].Materialization.Content != nil || len(records[0].Materialization.Diagnostics) != 1 || records[0].Materialization.Diagnostics[0].Code != "file_unavailable" {
			t.Fatalf("ordinary unavailable record: %+v", records)
		}
	})
}
