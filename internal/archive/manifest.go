package archive

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/wikey/chorus-review/internal/store"
)

const (
	MaxManifestBytes  int64 = 16 << 20
	MaxPayloadMembers       = 100000
	MaxPathBytes            = 100
	MaxMemberBytes    int64 = 1<<33 - 1
	MaxPayloadBytes   int64 = 64 << 30
	MaxLogEntries           = 10000000
)

var (
	runIDRE  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	digestRE = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	blobRE   = regexp.MustCompile(`^blobs/sha256/[0-9a-f]{2}/[0-9a-f]{62}$`)
)

// Manifest is the canonical first-member value. Field order is wire order.
type Manifest struct {
	Schema            string           `json:"archive_manifest_schema"`
	Format            string           `json:"archive_format"`
	FormatVersion     int              `json:"archive_format_version"`
	SourceRunID       string           `json:"source_run_id"`
	SourceLogDigest   string           `json:"source_log_digest"`
	SourceRevision    int              `json:"-"`
	SourceStateDigest string           `json:"-"`
	StateMember       string           `json:"-"`
	LogMember         string           `json:"log_member"`
	ReportMember      *string          `json:"report_member"`
	LogEntryCount     int              `json:"log_entry_count"`
	PayloadByteLength int64            `json:"payload_byte_length"`
	Members           []ManifestMember `json:"members"`
}

type ManifestMember struct {
	Path       string  `json:"member_path"`
	Role       string  `json:"semantic_role"`
	ByteLength int64   `json:"byte_length"`
	Digest     string  `json:"content_digest"`
	BlobRef    *string `json:"blob_ref,omitempty"`
}

func canonicalManifest(m Manifest) ([]byte, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func parseManifest(data []byte) (Manifest, error) {
	if int64(len(data)) > MaxManifestBytes {
		return Manifest{}, errors.New("manifest exceeds 16 MiB")
	}
	if !json.Valid(data) || len(data) == 0 || data[len(data)-1] != '\n' {
		return Manifest{}, errors.New("manifest is not one LF-terminated JSON value")
	}
	if err := rejectDuplicateKeys(data); err != nil {
		return Manifest{}, err
	}
	var header struct {
		Schema string `json:"archive_manifest_schema"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return Manifest{}, err
	}
	if header.Schema != "chorus-review.archive-manifest.v3" {
		return Manifest{}, errors.New("unknown manifest schema or archive format")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var manifest Manifest
	if err := decoder.Decode(&manifest); err != nil {
		return Manifest{}, fmt.Errorf("manifest schema: %w", err)
	}
	if err := validateManifest(manifest); err != nil {
		return Manifest{}, err
	}
	canonical, err := canonicalManifest(manifest)
	if err != nil || !bytes.Equal(canonical, data) {
		return Manifest{}, errors.New("manifest is not compact canonical JSON in schema field order")
	}
	return manifest, nil
}

func validateManifest(m Manifest) error {
	if m.Schema != "chorus-review.archive-manifest.v3" || m.Format != "ustar" || m.FormatVersion != 3 {
		return errors.New("unknown manifest schema or archive format")
	}
	if !runIDRE.MatchString(m.SourceRunID) || !digestRE.MatchString(m.SourceLogDigest) {
		return errors.New("invalid source log identity")
	}
	if m.LogMember != store.RunLogV2Name || (m.ReportMember != nil && *m.ReportMember != "report.md") {
		return errors.New("manifest log or report member is not at archive root")
	}
	if m.LogEntryCount < 1 || m.LogEntryCount > MaxLogEntries || len(m.Members) < 1 || len(m.Members) > MaxPayloadMembers {
		return errors.New("manifest count exceeds bounds")
	}
	seenPath, seenBlob := map[string]bool{}, map[string]bool{}
	logCount, reportCount := 0, 0
	var total int64
	for i, member := range m.Members {
		if !validASCIIPath(member.Path) || member.ByteLength < 0 || member.ByteLength > MaxMemberBytes || !digestRE.MatchString(member.Digest) || seenPath[member.Path] {
			return fmt.Errorf("invalid or duplicate member declaration %q", member.Path)
		}
		seenPath[member.Path] = true
		if total > MaxPayloadBytes-member.ByteLength {
			return errors.New("manifest aggregate payload exceeds 64 GiB")
		}
		total += member.ByteLength
		switch member.Role {
		case "log":
			logCount++
			if member.Path != m.LogMember || member.BlobRef != nil || i != 0 {
				return errors.New("log member declaration is inconsistent")
			}
		case "report":
			reportCount++
			if m.ReportMember == nil || member.Path != *m.ReportMember || member.BlobRef != nil || i != 1 {
				return errors.New("report member declaration is inconsistent")
			}
		case "blob":
			if member.BlobRef == nil || !digestRE.MatchString(*member.BlobRef) || !blobRE.MatchString(member.Path) || member.Path != blobPath(*member.BlobRef) || member.Digest != *member.BlobRef || seenBlob[*member.BlobRef] {
				return fmt.Errorf("blob declaration %q is inconsistent", member.Path)
			}
			seenBlob[*member.BlobRef] = true
			if i > 0 && m.Members[i-1].Role == "blob" && m.Members[i-1].Path >= member.Path {
				return errors.New("blob members are not strictly sorted")
			}
		default:
			return fmt.Errorf("unknown semantic role %q", member.Role)
		}
	}
	if logCount != 1 || reportCount > 1 || (m.ReportMember == nil) != (reportCount == 0) || total != m.PayloadByteLength || total > MaxPayloadBytes {
		return errors.New("manifest member table or aggregate is inconsistent")
	}
	if m.Members[0].Digest != m.SourceLogDigest {
		return errors.New("source log digest disagrees with log member")
	}
	return nil
}

func validASCIIPath(path string) bool {
	if len(path) == 0 || len(path) > MaxPathBytes {
		return false
	}
	for i := range []byte(path) {
		if path[i] < 0x20 || path[i] > 0x7e {
			return false
		}
	}
	return !strings.Contains(path, "\\")
}

func blobPath(ref string) string {
	digest := strings.TrimPrefix(ref, "sha256:")
	if len(digest) != 64 {
		return ""
	}
	return "blobs/sha256/" + digest[:2] + "/" + digest[2:]
}

func rejectDuplicateKeys(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	var parse func() error
	parse = func() error {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return err
				}
				key, ok := keyToken.(string)
				if !ok || seen[key] {
					return fmt.Errorf("manifest contains duplicate key %q", key)
				}
				seen[key] = true
				if err := parse(); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			return err
		case '[':
			for decoder.More() {
				if err := parse(); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			return err
		default:
			return errors.New("invalid JSON delimiter")
		}
	}
	if err := parse(); err != nil {
		return err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("manifest contains trailing JSON")
	}
	return nil
}

func refForMember(member ManifestMember) store.ContentRef {
	return store.ContentRef{BlobRef: member.Digest, ByteLength: member.ByteLength}
}
