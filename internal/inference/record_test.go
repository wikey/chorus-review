package inference

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var testSchema = []byte(`{"type":"object","additionalProperties":false,"required":["answer"],"properties":{"answer":{"type":"string"}}}`)

func writeValid(t *testing.T, dir, nonce, digest string) (string, []byte) {
	t.Helper()
	args := []byte(`{"answer":"forty-two"}`)
	admission, err := WriteSubmission(dir, nonce, digest, testSchema, args, WriterControlledFixture, 1)
	if err != nil || admission != AdmissionAccepted {
		t.Fatalf("write valid submission: admission=%q err=%v", admission, err)
	}
	return admission, args
}

func TestWriteAndAdmitAcceptedRecord(t *testing.T) {
	dir := t.TempDir()
	digest := digestHex(testSchema)
	_, args := writeValid(t, dir, "nonce-1", digest)
	admitted, err := ReadRecord(dir, "nonce-1", digest)
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if !admitted.SelfVerified || admitted.AdmissionResult != AdmissionAccepted {
		t.Fatalf("unexpected admission state: %+v", admitted)
	}
	if string(admitted.Content) != string(args) {
		t.Fatalf("candidate bytes not identical")
	}
	if admitted.Record.SubmissionSHA256 != digestHex(args) {
		t.Fatalf("submission digest mismatch")
	}
}

func TestSchemaInvalidSubmissionIsRecordedExactly(t *testing.T) {
	dir := t.TempDir()
	digest := digestHex(testSchema)
	args := []byte(`{"answer":42,"extra":true}`)
	admission, err := WriteSubmission(dir, "nonce-2", digest, testSchema, args, WriterControlledFixture, 1)
	if err != nil || admission != AdmissionSchemaInvalid {
		t.Fatalf("expected schema_invalid admission, got %q err=%v", admission, err)
	}
	admitted, err := ReadRecord(dir, "nonce-2", digest)
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if admitted.AdmissionResult != AdmissionSchemaInvalid || string(admitted.Content) != string(args) {
		t.Fatalf("exact rejected bytes not preserved: %+v", admitted)
	}
}

func TestDuplicateSubmissionRetainsSiblingArtifact(t *testing.T) {
	dir := t.TempDir()
	digest := digestHex(testSchema)
	writeValid(t, dir, "nonce-3", digest)
	second := []byte(`{"answer":"second"}`)
	_, err := WriteSubmission(dir, "nonce-3", digest, testSchema, second, WriterControlledFixture, 2)
	if !errors.Is(err, ErrDuplicateSubmission) {
		t.Fatalf("expected duplicate, got %v", err)
	}
	admitted, err := ReadRecord(dir, "nonce-3", digest)
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if admitted.DuplicateCount != 1 || len(admitted.DuplicateBytes) != 1 {
		t.Fatalf("duplicate artifact missing: %+v", admitted)
	}
	if !strings.Contains(string(admitted.DuplicateBytes[0]), base64.StdEncoding.EncodeToString(second)) {
		t.Fatalf("duplicate bytes not retained exactly")
	}
	if string(admitted.Content) == string(second) {
		t.Fatalf("first record was replaced by the duplicate")
	}
}

func TestIncompleteRecordFailsSelfVerification(t *testing.T) {
	dir := t.TempDir()
	digest := digestHex(testSchema)
	writeValid(t, dir, "nonce-4", digest)
	name := filepath.Join(dir, "submission-record.json")
	raw, _ := os.ReadFile(name)
	if err := os.WriteFile(name, raw[:len(raw)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadRecord(dir, "nonce-4", digest); !errors.Is(err, ErrIncompleteRecord) {
		t.Fatalf("expected incomplete record, got %v", err)
	}
}

func TestRecordMutationsFailAdmission(t *testing.T) {
	dir := t.TempDir()
	digest := digestHex(testSchema)
	writeValid(t, dir, "nonce-5", digest)
	name := filepath.Join(dir, "submission-record.json")
	raw, _ := os.ReadFile(name)
	var sealed map[string]any
	if err := json.Unmarshal(raw, &sealed); err != nil {
		t.Fatal(err)
	}
	mutations := map[string]func(map[string]any){
		"tampered_content": func(m map[string]any) {
			m["submission_base64"] = base64.StdEncoding.EncodeToString([]byte(`{"answer":"tampered"}`))
		},
		"wrong_tool":      func(m map[string]any) { m["tool_name"] = "other_tool" },
		"wrong_writer":    func(m map[string]any) { m["writer"] = "javascript_shim" },
		"wrong_admission": func(m map[string]any) { m["admission"] = "maybe" },
		"unknown_field":   func(m map[string]any) { m["extra_field"] = true },
		"bad_body_seal":   func(m map[string]any) { m["body_sha256"] = digestHex([]byte("x")) },
		"noncanonical_b64": func(m map[string]any) {
			m["submission_base64"] = base64.RawStdEncoding.EncodeToString([]byte(`{"answer":"forty-two"}`))
		},
	}
	for label, mutate := range mutations {
		copy := map[string]any{}
		for k, v := range sealed {
			copy[k] = v
		}
		mutate(copy)
		mutated, _ := json.Marshal(copy)
		if err := os.WriteFile(name, append(mutated, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadRecord(dir, "nonce-5", digest); err == nil {
			t.Fatalf("mutation %q was admitted", label)
		}
	}
}

func TestNonceAndSchemaDigestGates(t *testing.T) {
	dir := t.TempDir()
	digest := digestHex(testSchema)
	writeValid(t, dir, "nonce-6", digest)
	if _, err := ReadRecord(dir, "other-nonce", digest); err == nil {
		t.Fatal("nonce mismatch was admitted")
	}
	if _, err := ReadRecord(dir, "nonce-6", digestHex([]byte("other"))); err == nil {
		t.Fatal("schema digest mismatch was admitted")
	}
}

func TestAbsentRecord(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadRecord(dir, "n", "d"); !errors.Is(err, ErrRecordAbsent) {
		t.Fatalf("expected absent, got %v", err)
	}
}
