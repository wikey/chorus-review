package archive

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/wikey/chorus-review/internal/run"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompositionArchiveLogRetainsVerifiedBytesBetweenIngressStages(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "candidate.chorus")
	original := []byte("original log wire\n")
	replacement := []byte("different logwire\n")
	if len(original) != len(replacement) {
		t.Fatal("test log swap must preserve size")
	}
	if e := os.WriteFile(path, original, 0600); e != nil {
		t.Fatal(e)
	}
	digest := sha256.Sum256(original)
	identity := fmt.Sprintf("sha256:%x", digest)
	member := outerMember{path: "run-log.jsonl", size: int64(len(original)), dataOffset: 0}
	manifest := Manifest{SourceLogDigest: identity, PayloadByteLength: int64(len(original)), LogMember: member.path, Members: []ManifestMember{{Path: member.path, Role: "log", ByteLength: member.size, Digest: identity}}}
	if e := verifyIntegrity(path, []outerMember{member}, manifest); e != nil {
		t.Fatalf("original bytes did not pass stage 3: %v", e)
	}
	changed := filepath.Join(root, "changed")
	if e := os.WriteFile(changed, replacement, 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(changed, path); e != nil {
		t.Fatal(e)
	}
	file := &File{path: path, manifest: manifest, byPath: map[string]outerMember{member.path: member}}
	if e := file.validateContent(); !errors.Is(e, errArchiveMemberDigestMismatch) {
		t.Fatalf("unverified stage-4 log bytes accepted or misclassified: %v", e)
	}
}
func TestCompositionArchiveUsesFlatUSTARAndAdmittedReduction(t *testing.T) {
	// A verified archive File must expose the same already-admitted log facts
	// used by live listen, rather than deriving stage outcomes from terminal State.
	var _ interface {
		AdmittedRunState() run.State
		AdmittedRunLog() run.ReducedRunLog
	} = (*File)(nil)
	ref := "sha256:" + strings.Repeat("a", 64)
	flat := blobPath(ref)
	if len(flat) != 78 || !validASCIIPath(flat) {
		t.Fatalf("flat member path invalid: %q (%d)", flat, len(flat))
	}
	nested := "runs/12345678-1234-4123-8123-123456789abc/" + flat
	if len(nested) != 120 || validASCIIPath(nested) {
		t.Fatalf("nested per-run path escaped 100-byte bound: %q (%d)", nested, len(nested))
	}
	// The canonical parser requires a NUL within the name field, so even a
	// formally 100-byte name with no NUL cannot become an accepted member.
	name := strings.Repeat("x", MaxPathBytes)
	header, e := canonicalHeader(name, 0)
	if e == nil {
		if _, _, e = parseCanonicalHeader(header); e == nil {
			t.Fatal("exactly 100-byte nonterminated USTAR name was admitted")
		}
	}
}
