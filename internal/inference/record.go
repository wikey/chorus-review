// Package inference owns the inference-client submission boundary: launch
// profiles, hermetic launch custody, the submission-record receipt, attempt
// evidence tiering, and seam production for the run layer.
package inference

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/wikey/chorus-review/internal/responsecontract"
)

const (
	SubmissionRecordSchema  = "chorus-review.submission-record.v1"
	DuplicateArtifactSchema = "chorus-review.submission-duplicate.v1"
	SubmissionToolName      = "submit_chorus_result"
	recordFileName          = "submission-record.json"
	duplicatePattern        = "submission-duplicate-%03d.json"
	maxDuplicateArtifacts   = 8
	maxSubmissionBytes      = 8 << 20
)

const (
	AdmissionAccepted      = "accepted"
	AdmissionSchemaInvalid = "schema_invalid"
)

const (
	WriterMCPStdioServer    = "mcp_stdio_server"
	WriterControlledFixture = "controlled_fixture"
)

var (
	ErrDuplicateSubmission = errors.New("duplicate submission")
	ErrIncompleteRecord    = errors.New("incomplete submission record")
	ErrRecordAbsent        = errors.New("submission record absent")
)

// SubmissionRecord is the record body; BodySHA256 seals the exact body bytes.
type SubmissionRecord struct {
	RecordSchema           string `json:"record_schema"`
	AttemptNonce           string `json:"attempt_nonce"`
	GenerationSchemaSHA256 string `json:"generation_schema_sha256"`
	ToolName               string `json:"tool_name"`
	SubmissionBase64       string `json:"submission_base64"`
	SubmissionSHA256       string `json:"submission_sha256"`
	WriterMonotonicNS      int64  `json:"writer_monotonic_ns"`
	Admission              string `json:"admission"`
	Writer                 string `json:"writer"`
}

type sealedRecord struct {
	SubmissionRecord
	BodySHA256 string `json:"body_sha256"`
}

func digestHex(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// WriteSubmission validates the exact argument bytes with the single product
// validator, then exclusively creates the self-verifying record. A second
// submission is retained as a bounded numbered duplicate artifact and returns
// ErrDuplicateSubmission; the first record is never touched.
func WriteSubmission(evidenceDir, nonce, schemaDigest string, schemaBytes, args []byte, writer string, monotonicNS int64) (string, error) {
	if writer != WriterMCPStdioServer && writer != WriterControlledFixture {
		return "", errors.New("unknown record writer")
	}
	if len(args) == 0 || len(args) > maxSubmissionBytes {
		return "", errors.New("submission size out of bounds")
	}
	admission := AdmissionAccepted
	if writer == WriterMCPStdioServer && responsecontract.CheckExactResponseJSON(args) != nil {
		admission = AdmissionSchemaInvalid
	} else if _, err := responsecontract.Validate(schemaBytes, args); err != nil {
		admission = AdmissionSchemaInvalid
	}
	record := SubmissionRecord{
		RecordSchema:           SubmissionRecordSchema,
		AttemptNonce:           nonce,
		GenerationSchemaSHA256: schemaDigest,
		ToolName:               SubmissionToolName,
		SubmissionBase64:       base64.StdEncoding.EncodeToString(args),
		SubmissionSHA256:       digestHex(args),
		WriterMonotonicNS:      monotonicNS,
		Admission:              admission,
		Writer:                 writer,
	}
	content, err := sealRecord(record)
	if err != nil {
		return "", err
	}
	file, err := os.OpenFile(filepath.Join(evidenceDir, recordFileName), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		if dupErr := writeDuplicateArtifact(evidenceDir, record); dupErr != nil {
			return admission, errors.Join(ErrDuplicateSubmission, dupErr)
		}
		return admission, ErrDuplicateSubmission
	}
	if err != nil {
		return admission, err
	}
	defer file.Close()
	if _, err = file.Write(content); err != nil {
		return admission, err
	}
	if err = file.Sync(); err != nil {
		return admission, err
	}
	return admission, syncDir(evidenceDir)
}

func sealRecord(record SubmissionRecord) ([]byte, error) {
	body, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	sealed, err := json.Marshal(sealedRecord{SubmissionRecord: record, BodySHA256: digestHex(body)})
	if err != nil {
		return nil, err
	}
	return append(sealed, '\n'), nil
}

func writeDuplicateArtifact(evidenceDir string, record SubmissionRecord) error {
	record.RecordSchema = DuplicateArtifactSchema
	content, err := sealRecord(record)
	if err != nil {
		return err
	}
	for index := 1; index <= maxDuplicateArtifacts; index++ {
		name := filepath.Join(evidenceDir, fmt.Sprintf(duplicatePattern, index))
		file, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		defer file.Close()
		if _, err = file.Write(content); err != nil {
			return err
		}
		return file.Sync()
	}
	return errors.New("duplicate artifact bound exhausted")
}

func syncDir(dir string) error {
	handle, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer handle.Close()
	return handle.Sync()
}

// AdmittedSubmission is the controller-verified receipt.
type AdmittedSubmission struct {
	Record          SubmissionRecord
	Content         []byte
	DuplicateCount  int
	DuplicateBytes  [][]byte
	RecordSHA256    string
	MarkerPresent   bool
	MarkerRevision  string
	SchemaDigestOK  bool
	NonceOK         bool
	SelfVerified    bool
	AdmissionResult string
}

// ReadRecord re-verifies the sealed record: field closure, nonce, schema
// digest, canonical base64, submission digest, and the body seal. A claimed
// name with unverifiable content is ErrIncompleteRecord; absence is
// ErrRecordAbsent.
func ReadRecord(evidenceDir, nonce, schemaDigest string) (AdmittedSubmission, error) {
	admitted := AdmittedSubmission{}
	raw, err := os.ReadFile(filepath.Join(evidenceDir, recordFileName))
	if errors.Is(err, os.ErrNotExist) {
		admitted.DuplicateCount, admitted.DuplicateBytes = readDuplicates(evidenceDir)
		return admitted, ErrRecordAbsent
	}
	if err != nil {
		return admitted, err
	}
	admitted.RecordSHA256 = digestHex(raw)
	var sealed sealedRecord
	if err = decodeStrictJSON(raw, &sealed); err != nil {
		return admitted, ErrIncompleteRecord
	}
	body, err := json.Marshal(sealed.SubmissionRecord)
	if err != nil || digestHex(body) != sealed.BodySHA256 {
		return admitted, ErrIncompleteRecord
	}
	admitted.SelfVerified = true
	admitted.Record = sealed.SubmissionRecord
	record := sealed.SubmissionRecord
	content, err := base64.StdEncoding.Strict().DecodeString(record.SubmissionBase64)
	if err != nil || base64.StdEncoding.EncodeToString(content) != record.SubmissionBase64 || digestHex(content) != record.SubmissionSHA256 {
		return admitted, ErrIncompleteRecord
	}
	admitted.Content = content
	admitted.NonceOK = record.AttemptNonce == nonce
	admitted.SchemaDigestOK = record.GenerationSchemaSHA256 == schemaDigest
	admitted.AdmissionResult = record.Admission
	if record.RecordSchema != SubmissionRecordSchema || record.ToolName != SubmissionToolName ||
		(record.Writer != WriterMCPStdioServer && record.Writer != WriterControlledFixture) ||
		(record.Admission != AdmissionAccepted && record.Admission != AdmissionSchemaInvalid) {
		return admitted, ErrIncompleteRecord
	}
	if !admitted.NonceOK || !admitted.SchemaDigestOK {
		return admitted, errors.New("submission record identity mismatch")
	}
	admitted.DuplicateCount, admitted.DuplicateBytes = readDuplicates(evidenceDir)
	return admitted, nil
}

func readDuplicates(evidenceDir string) (int, [][]byte) {
	count := 0
	var retained [][]byte
	for index := 1; index <= maxDuplicateArtifacts; index++ {
		raw, err := os.ReadFile(filepath.Join(evidenceDir, fmt.Sprintf(duplicatePattern, index)))
		if err != nil {
			break
		}
		count++
		retained = append(retained, raw)
	}
	return count, retained
}

func decodeStrictJSON(data []byte, out any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("trailing content after submission record")
	}
	return nil
}
