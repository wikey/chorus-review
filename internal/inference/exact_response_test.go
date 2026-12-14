package inference

import (
	"bytes"
	"errors"
	"testing"
)

// Only the product MCP writer owns a fresh external provider submission. The
// approved duplicate refusal therefore reuses the existing complete invalid
// record: exact bytes and digest, unchanged admission vocabulary, no cause.
func TestWriteSubmissionRejectsDuplicateMembersWithExactEvidence(t *testing.T) {
	dup := []byte(`{"answer":"first","answer":"forty-two"}`)
	dir := t.TempDir()
	digest := digestHex(testSchema)
	admission, err := WriteSubmission(dir, "nonce-dup", digest, testSchema, dup, WriterMCPStdioServer, 7)
	if err != nil || admission != AdmissionSchemaInvalid {
		t.Fatalf("expected one invalid admission for the duplicate, got %q err=%v", admission, err)
	}
	admitted, err := ReadRecord(dir, "nonce-dup", digest)
	if err != nil {
		t.Fatalf("admit duplicate record: %v", err)
	}
	if !admitted.SelfVerified || admitted.AdmissionResult != AdmissionSchemaInvalid || admitted.Record.Writer != WriterMCPStdioServer || admitted.Record.WriterMonotonicNS != 7 {
		t.Fatalf("duplicate record lost its exact sealing: %+v", admitted)
	}
	if !bytes.Equal(admitted.Content, dup) || admitted.Record.SubmissionSHA256 != digestHex(dup) {
		t.Fatal("duplicate refusal did not retain the exact emitted bytes and digest")
	}
	// The coarse class is unchanged: an ordinary schema-invalid body and a
	// duplicate body are indistinguishable to later readers, which is the
	// approved label-only boundary.
	other := t.TempDir()
	if admission, err = WriteSubmission(other, "nonce-dup", digest, testSchema, []byte(`{"answer":42}`), WriterMCPStdioServer, 8); err != nil || admission != AdmissionSchemaInvalid {
		t.Fatalf("ordinary invalid admission changed: %q %v", admission, err)
	}
	if plain, err := ReadRecord(other, "nonce-dup", digest); err != nil || plain.AdmissionResult != admitted.AdmissionResult {
		t.Fatalf("duplicate and ordinary invalid admission classes differ: %+v %v", plain, err)
	}
}

// The controlled fixture writer is not an external provider route and keeps its
// established tolerance; the approved exception is MCP-only.
func TestDuplicateSubmissionPreservesControlledFixtureBehavior(t *testing.T) {
	dup := []byte(`{"answer":"first","answer":"forty-two"}`)
	dir := t.TempDir()
	digest := digestHex(testSchema)
	if admission, err := WriteSubmission(dir, "nonce-fixture", digest, testSchema, dup, WriterControlledFixture, 1); err != nil || admission != AdmissionAccepted {
		t.Fatalf("controlled fixture route changed: %q %v", admission, err)
	}
	admitted, err := ReadRecord(dir, "nonce-fixture", digest)
	if err != nil || admitted.AdmissionResult != AdmissionAccepted || !bytes.Equal(admitted.Content, dup) {
		t.Fatalf("fixture route did not preserve its accepted record: %+v %v", admitted, err)
	}
	// Size and writer authority still precede the new decision.
	if _, err := WriteSubmission(dir, "nonce", digest, testSchema, []byte("{}"), "unknown_writer", 1); err == nil || errors.Is(err, ErrDuplicateSubmission) {
		t.Fatal("unknown writer no longer refused first")
	}
	if _, err := WriteSubmission(t.TempDir(), "nonce", digest, testSchema, make([]byte, maxSubmissionBytes+1), WriterMCPStdioServer, 1); err == nil {
		t.Fatal("oversize MCP arguments no longer refused before admission")
	}
}
