package archive

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

const oq010 = "../../testdata/m2-archive/format"

func TestPredecessorArchivesRejectAtManifestAdmission(t *testing.T) {
	for _, name := range []string{"terminal.chorus", "awaiting-input.chorus", "corrupt-member.chorus"} {
		t.Run(name, func(t *testing.T) {
			_, err := openThrough(filepath.Join(oq010, name), 2)
			var invalid *InvalidError
			if !errors.As(err, &invalid) || invalid.Stage != 2 || !strings.Contains(invalid.Reason, "unknown manifest schema") {
				t.Fatalf("got %v, want stage 2 predecessor rejection", err)
			}
		})
	}
}

func TestCanonicalHeaderMatchesOQ010(t *testing.T) {
	path := filepath.Join(oq010, "terminal.chorus")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Skip(err)
	}
	header, err := canonicalHeader("manifest.json", 5891)
	if err != nil || !bytes.Equal(header, data[:512]) {
		t.Fatalf("stdlib archive/tar is not the accepted canonical profile: %v", err)
	}
}

func TestStagedTamperingAndNoAdmission(t *testing.T) {
	source := filepath.Join(oq010, "terminal.chorus")
	original, err := os.ReadFile(source)
	if err != nil {
		t.Skip(err)
	}
	cases := []struct {
		name   string
		mutate func([]byte) []byte
		stage  int
	}{
		{"header", func(b []byte) []byte { b[100] = '7'; return b }, 1},
		{"manifest", func(b []byte) []byte { b[512] = '['; return b }, 2},
		{"member", func(b []byte) []byte { b[7168] ^= 1; return b }, 2},
		{"truncated", func(b []byte) []byte { return b[:len(b)-1] }, 1},
		{"trailing", func(b []byte) []byte { return append(b, 0) }, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bad.chorus")
			data := tc.mutate(append([]byte(nil), original...))
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			file, err := Open(path)
			if file != nil {
				t.Fatal("invalid archive exposed a reader")
			}
			var invalid *InvalidError
			if !errors.As(err, &invalid) || invalid.Stage != tc.stage {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestManifestStrictnessAndBounds(t *testing.T) {
	manifest := Manifest{Schema: "chorus-review.archive-manifest.v3", Format: "ustar", FormatVersion: 3,
		SourceRunID: "11111111-1111-4111-8111-111111111111", SourceLogDigest: "sha256:" + strings.Repeat("1", 64),
		LogMember: "run-log.jsonl", LogEntryCount: 1,
		Members: []ManifestMember{{Path: "run-log.jsonl", Role: "log", Digest: "sha256:" + strings.Repeat("1", 64)}},
	}
	data, err := canonicalManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseManifest(data); err != nil {
		t.Fatal(err)
	}
	old := manifest
	old.LogMember = "runs/" + old.SourceRunID + "/run-log.jsonl"
	old.Members = append([]ManifestMember(nil), manifest.Members...)
	old.Members[0].Path = old.LogMember
	if err := validateManifest(old); err == nil {
		t.Fatal("superseded nested v3 log was admitted")
	}
	reportPath := "report.md"
	withReport := manifest
	withReport.ReportMember = &reportPath
	withReport.Members = append([]ManifestMember(nil), manifest.Members...)
	withReport.Members = append(withReport.Members, ManifestMember{Path: reportPath, Role: "report", Digest: manifest.SourceLogDigest})
	if err := validateManifest(withReport); err != nil {
		t.Fatalf("flat report refused: %v", err)
	}
	oldReport := "runs/" + manifest.SourceRunID + "/report.md"
	withReport.ReportMember = &oldReport
	withReport.Members[1].Path = oldReport
	if err := validateManifest(withReport); err == nil {
		t.Fatal("superseded nested v3 report was admitted")
	}
	for _, bad := range [][]byte{
		bytes.Replace(data, []byte(`"archive_format":"ustar"`), []byte(`"archive_format":"ustar","archive_format":"ustar"`), 1),
		append([]byte(" "), data...),
		bytes.Replace(data, []byte(`"payload_byte_length":0`), []byte(`"payload_byte_length":68719476737`), 1),
		bytes.Repeat([]byte{' '}, int(MaxManifestBytes)+1),
	} {
		if _, err := parseManifest(bad); err == nil {
			t.Fatalf("invalid manifest accepted: %.80s", bad)
		}
	}
	atMemberBound := manifest
	atMemberBound.Members = append([]ManifestMember(nil), manifest.Members...)
	atMemberBound.Members[0].ByteLength = MaxMemberBytes
	atMemberBound.PayloadByteLength = MaxMemberBytes
	if err := validateManifest(atMemberBound); err != nil {
		t.Fatalf("per-member bound rejected: %v", err)
	}
	overMember := atMemberBound
	overMember.Members = append([]ManifestMember(nil), atMemberBound.Members...)
	overMember.Members[0].ByteLength = MaxMemberBytes + 1
	overMember.PayloadByteLength = MaxMemberBytes + 1
	if err := validateManifest(overMember); err == nil {
		t.Fatal("per-member bound accepted")
	}
	overLog := manifest
	overLog.LogEntryCount = MaxLogEntries + 1
	if err := validateManifest(overLog); err == nil {
		t.Fatal("log count bound accepted")
	}
	overCount := manifest
	overCount.Members = make([]ManifestMember, MaxPayloadMembers+1)
	if err := validateManifest(overCount); err == nil {
		t.Fatal("member count bound accepted")
	}
	tooLong := manifest
	tooLong.LogMember = "runs/" + manifest.SourceRunID + "/" + strings.Repeat("x", MaxPathBytes)
	if err := validateManifest(tooLong); err == nil {
		t.Fatal("path bound accepted")
	}
	large := filepath.Join(t.TempDir(), "large.chorus")
	file, err := os.Create(large)
	if err != nil {
		t.Fatal(err)
	}
	if err = file.Truncate(MaxPayloadBytes + MaxManifestBytes + int64(MaxPayloadMembers+1)*1024 + 1025); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	if _, err = scanFraming(large); err == nil {
		t.Fatal("aggregate physical bound accepted")
	}
}

func TestMemberBoundMatchesSchemaAndCanonicalUSTAR(t *testing.T) {
	if MaxMemberBytes != 8589934591 {
		t.Fatalf("MaxMemberBytes = %d", MaxMemberBytes)
	}
	data, err := os.ReadFile("../../schemas/archive-manifest-v3.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties struct {
			PayloadByteLength struct {
				Maximum int64 `json:"maximum"`
			} `json:"payload_byte_length"`
		} `json:"properties"`
		Defs struct {
			Member struct {
				Properties struct {
					ByteLength struct {
						Maximum int64 `json:"maximum"`
					} `json:"byte_length"`
				} `json:"properties"`
			} `json:"member"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	if got := schema.Defs.Member.Properties.ByteLength.Maximum; got != MaxMemberBytes {
		t.Fatalf("schema member maximum = %d, code maximum = %d", got, MaxMemberBytes)
	}
	if MaxPayloadBytes != 68719476736 || schema.Properties.PayloadByteLength.Maximum != MaxPayloadBytes {
		t.Fatalf("aggregate maximum: code=%d schema=%d", MaxPayloadBytes, schema.Properties.PayloadByteLength.Maximum)
	}
	header, err := canonicalHeader("member", MaxMemberBytes)
	if err != nil {
		t.Fatalf("USTAR rejected the public maximum: %v", err)
	}
	name, size, err := parseCanonicalHeader(header)
	if err != nil || name != "member" || size != MaxMemberBytes {
		t.Fatalf("maximum header parsed as %q %d: %v", name, size, err)
	}
	if _, err := canonicalHeader("member", MaxMemberBytes+1); err == nil {
		t.Fatal("USTAR accepted a member above the public maximum")
	}
}

func TestArchiveClosureUsesAdmittedIndexWithoutRecheckingDisk(t *testing.T) {
	ref := "sha256:" + strings.Repeat("a", 64)
	member := ManifestMember{Path: blobPath(ref), Role: "blob", ByteLength: 32 << 20, Digest: ref, BlobRef: &ref}
	// Production File values are constructed only by Open, which verified all
	// members at stage 3. This synthetic index has no archive on disk: a later
	// closure check must not reopen or hash an already admitted member.
	archiveFile := &File{path: filepath.Join(t.TempDir(), "absent.chorus"), blobs: map[string]ManifestMember{ref: member}}
	actual, data, err := archiveFile.ClosureBlob(store.ContentRef{BlobRef: ref, ByteLength: member.ByteLength}, false, false)
	if err != nil || actual.ByteLength != member.ByteLength || data != nil {
		t.Fatalf("post-ingress closure rechecked member: %v", err)
	}
	if _, _, err = archiveFile.ClosureBlob(store.ContentRef{BlobRef: ref, ByteLength: 1}, false, false); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("wrong length was accepted: %v", err)
	}
}
