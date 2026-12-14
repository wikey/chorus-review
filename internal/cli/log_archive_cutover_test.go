package cli

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/archive"
)

func TestArchiveCutoverAnchorsVerifiedLogAndRunLocalContentWithV2Result(t *testing.T) {
	root := t.TempDir()
	var out, diagnostic bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "ok")...), &out, &diagnostic); code != 0 {
		t.Fatalf("sing=%d %s", code, diagnostic.String())
	}
	runDir := decodeResult(t, out.Bytes())["run"].(string)
	report, err := os.ReadFile(filepath.Join(runDir, "report.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(report, []byte("[run evidence](run-log.jsonl)")) || bytes.Contains(report, []byte("](state.yaml)")) || bytes.Contains(report, []byte("](log.jsonl)")) {
		t.Fatal("generated report links to an absent archive member")
	}
	path := filepath.Join(root, "foreign.chorus")
	out.Reset()
	diagnostic.Reset()
	if code := runArchive(context.Background(), []string{runDir, "--output", path}, &out, &diagnostic); code != 0 {
		t.Fatalf("archive=%d %s", code, diagnostic.String())
	}
	var result map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &result); err != nil {
		t.Fatal(err)
	}
	validateCLIJSON(t, "../../schemas/archive-command-result-v2.schema.json", out.Bytes())
	if result["schema_version"] != "chorus-review.command-result.v2" || result["source_state_revision"] != nil || result["source_state_digest"] != nil {
		t.Fatalf("archive result still claims a stored state snapshot: %+v", result)
	}
	file, err := archive.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	manifest := file.Manifest()
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	validateCLIJSON(t, "../../schemas/archive-manifest-v3.schema.json", manifestBytes)
	if manifest.FormatVersion != 3 || manifest.StateMember != "" || manifest.SourceStateDigest != "" || manifest.LogMember != "run-log.jsonl" || manifest.ReportMember == nil || *manifest.ReportMember != "report.md" {
		t.Fatalf("archive is not a flat log-anchored run: %+v", manifest)
	}
	members := map[string]bool{}
	for _, member := range manifest.Members {
		members[member.Path] = true
	}
	links := regexp.MustCompile(`\]\((run-log\.jsonl|blobs/sha256/[0-9a-f]{2}/[0-9a-f]{62})\)`)
	blobLinks := 0
	for _, match := range links.FindAllSubmatch(report, -1) {
		relative := string(match[1])
		if _, err := os.Stat(filepath.Join(runDir, relative)); err != nil || !members[relative] {
			t.Fatalf("report link %q is absent from live run or archive: %v", relative, err)
		}
		if strings.HasPrefix(relative, "blobs/") {
			blobLinks++
		}
	}
	if blobLinks == 0 || !members["run-log.jsonl"] || !members["report.md"] {
		t.Fatal("report/manifest lacks the actual log, report, or linked blobs")
	}
	input, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	archiveReader := tar.NewReader(input)
	archivedReportFound := false
	for {
		header, e := archiveReader.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatal(e)
		}
		if header.Name == "report.md" {
			archived, e := io.ReadAll(archiveReader)
			if e != nil || !bytes.Equal(archived, report) {
				t.Fatalf("archive report differs from live report: %v", e)
			}
			archivedReportFound = true
		}
	}
	if !archivedReportFound {
		t.Fatal("flat archive omitted report bytes")
	}
	content := 0
	for _, member := range manifest.Members {
		if member.Role == "state" {
			t.Fatal("archive retained state member")
		}
		if member.Role == "blob" {
			content++
			if !strings.HasPrefix(member.Path, "blobs/sha256/") {
				t.Fatalf("archive member outside run: %s", member.Path)
			}
		}
	}
	if content == 0 {
		t.Fatal("archive omitted run-local content")
	}
	live, _, err := listenArchive(path, "json")
	validateCLIJSON(t, "../../schemas/listen-result-v2.schema.json", live)
	var summary map[string]any
	if decodeErr := json.Unmarshal(live, &summary); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if _, claimed := summary["state"]; claimed {
		t.Fatal("listen claims an absent state member")
	}
	if err != nil || !bytes.Contains(live, []byte(`"selected_profile"`)) || !bytes.Contains(live, []byte(`"log":"`+path+`#run-log.jsonl"`)) {
		t.Fatalf("foreign read-only summary failed: %v %s", err, live)
	}
}
