package report

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
	"testing"
)

type reportBlobFixture struct {
	ref  store.ContentRef
	data []byte
}

func (b reportBlobFixture) ReadBlob(ref store.ContentRef) ([]byte, error) {
	if ref == b.ref {
		return b.data, nil
	}
	return nil, errors.New("missing cited blob")
}
func (b reportBlobFixture) ResolveBlob(ref string) ([]byte, store.ContentRef, error) {
	if ref == b.ref.BlobRef {
		return b.data, b.ref, nil
	}
	return nil, store.ContentRef{}, errors.New("missing or corrupted cited blob")
}

func fixtureReportRef(data []byte) store.ContentRef {
	digest := sha256.Sum256(data)
	return store.ContentRef{BlobRef: fmt.Sprintf("sha256:%x", digest), ByteLength: int64(len(data))}
}
func TestMissingReportCitationMarksImplementationSectionUnavailable(t *testing.T) {
	cited := store.ContentRef{BlobRef: "sha256:0000000000000000000000000000000000000000000000000000000000000000", ByteLength: 1}
	payload, _ := json.Marshal(map[string]any{"report": map[string]any{"obligations": []any{map[string]any{"evidence": map[string]any{"evidence_refs": []any{map[string]any{"artifact_type": "chorus-review.test-citation.v1", "content": cited}}}}}}})
	reportRef := fixtureReportRef(payload)
	snapshot := Snapshot{State: run.State{Steps: []run.StepState{{StageRef: "implementation", Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.implementation-report.v2", Content: reportRef}}}}}, Blobs: reportBlobFixture{reportRef, payload}}
	r := renderer{snapshot: snapshot, evidence: collectEvidence(snapshot)}
	if !r.evidence.isAvailable(reportRef) {
		t.Fatal("report wrapper should be available")
	}
	if state := r.sectionState(9); state != unavailable {
		t.Fatalf("missing cited evidence labelled %s", state)
	}
}

type corruptCitationFixture struct {
	reportBlobFixture
	cited store.ContentRef
}

func (b corruptCitationFixture) ReadBlob(ref store.ContentRef) ([]byte, error) {
	if ref == b.cited {
		return []byte("corrupted citation"), nil
	}
	return b.reportBlobFixture.ReadBlob(ref)
}
func (b corruptCitationFixture) ResolveBlob(ref string) ([]byte, store.ContentRef, error) {
	if ref == b.cited.BlobRef {
		return nil, store.ContentRef{}, errors.New("digest mismatch")
	}
	return b.reportBlobFixture.ResolveBlob(ref)
}
func TestCorruptedReportCitationMarksSectionUnavailable(t *testing.T) {
	cited := store.ContentRef{BlobRef: "sha256:0000000000000000000000000000000000000000000000000000000000000000", ByteLength: 1}
	payload, _ := json.Marshal(map[string]any{"report": map[string]any{"obligations": []any{map[string]any{"evidence": map[string]any{"evidence_refs": []any{map[string]any{"artifact_type": "chorus-review.test-citation.v1", "content": cited}}}}}}})
	reportRef := fixtureReportRef(payload)
	snapshot := Snapshot{State: run.State{Steps: []run.StepState{{StageRef: "implementation", Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.implementation-report.v2", Content: reportRef}}}}}, Blobs: corruptCitationFixture{reportBlobFixture{reportRef, payload}, cited}}
	r := renderer{snapshot: snapshot, evidence: collectEvidence(snapshot)}
	if !r.evidence.isAvailable(reportRef) {
		t.Fatal("report wrapper should be available")
	}
	if state := r.sectionState(9); state != unavailable {
		t.Fatalf("corrupted citation labelled %s", state)
	}
}

type sharedParentFixture struct {
	reportRef, parentRef   store.ContentRef
	reportData, parentData []byte
}

func (b sharedParentFixture) ReadBlob(ref store.ContentRef) ([]byte, error) {
	switch ref {
	case b.reportRef:
		return b.reportData, nil
	case b.parentRef:
		return b.parentData, nil
	default:
		return nil, errors.New("missing descendant")
	}
}
func (b sharedParentFixture) ResolveBlob(ref string) ([]byte, store.ContentRef, error) {
	switch ref {
	case b.reportRef.BlobRef:
		return b.reportData, b.reportRef, nil
	case b.parentRef.BlobRef:
		return b.parentData, b.parentRef, nil
	default:
		return nil, store.ContentRef{}, errors.New("missing descendant")
	}
}
func TestReportSharedRegisteredParentAttributesMissingChildToSectionNine(t *testing.T) {
	child := store.ContentRef{BlobRef: "sha256:0000000000000000000000000000000000000000000000000000000000000000", ByteLength: 1}
	parentData, _ := json.Marshal(map[string]any{"provider_content_ref": child})
	parent := fixtureReportRef(parentData)
	reportData, _ := json.Marshal(map[string]any{"report": map[string]any{"obligations": []any{map[string]any{"evidence": map[string]any{"evidence_refs": []any{map[string]any{"artifact_type": "chorus-review.opaque-test.v1", "content": parent}, map[string]any{"artifact_type": "chorus-review.review-attempt.v3", "content": parent}}}}}}})
	reportRef := fixtureReportRef(reportData)
	blob := sharedParentFixture{reportRef, parent, reportData, parentData}
	snapshot := Snapshot{State: run.State{Steps: []run.StepState{{StageRef: "review", Inputs: []run.ArtifactRef{{ArtifactType: "chorus-review.review-attempt.v3", Content: parent}}}, {StageRef: "implementation", Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.implementation-report.v2", Content: reportRef}}}}}, Blobs: blob}
	r := renderer{snapshot: snapshot, evidence: collectEvidence(snapshot)}
	if !r.evidence.isAvailable(reportRef) || !r.evidence.isAvailable(parent) {
		t.Fatal("report and shared parent should remain readable")
	}
	if state := r.sectionState(9); state != unavailable {
		t.Fatalf("missing child of shared report citation labelled %s", state)
	}
	// Also exercise a separate consumer queued after the report wrapper but
	// before its nested citation: path ownership follows queue occurrences.
	snapshot.State.Steps[0], snapshot.State.Steps[1] = snapshot.State.Steps[1], snapshot.State.Steps[0]
	r = renderer{snapshot: snapshot, evidence: collectEvidence(snapshot)}
	if state := r.sectionState(9); state != unavailable {
		t.Fatalf("shared parent queued after report concealed child: %s", state)
	}
	snapshot.State.Steps = snapshot.State.Steps[:1]
	r = renderer{snapshot: snapshot, evidence: collectEvidence(snapshot)}
	if state := r.sectionState(9); state != unavailable {
		t.Fatalf("opaque and registered citations sharing bytes concealed child: %s", state)
	}
	wrongLength := parent
	wrongLength.ByteLength++
	reportData, _ = json.Marshal(map[string]any{"report": map[string]any{"obligations": []any{map[string]any{"evidence": map[string]any{"evidence_refs": []any{map[string]any{"artifact_type": "chorus-review.review-attempt.v3", "content": parent}, map[string]any{"artifact_type": "chorus-review.review-attempt.v3", "content": wrongLength}}}}}}})
	snapshot.Blobs = sharedParentFixture{reportRef, parent, reportData, parentData}
	r = renderer{snapshot: snapshot, evidence: collectEvidence(snapshot)}
	if state := r.sectionState(9); state != unavailable {
		t.Fatalf("same typed digest with different byte length concealed mismatch: %s", state)
	}
}

func TestMissingV2ImplementationReportIsUnavailableNotComplete(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:0000000000000000000000000000000000000000000000000000000000000000", ByteLength: 1}
	r := renderer{snapshot: Snapshot{State: run.State{Steps: []run.StepState{{Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.implementation-report.v2", Content: ref}}}}}}, evidence: &evidenceIndex{items: map[string]*evidenceItem{}, unavailable: map[int]bool{}}}
	if state := r.sectionState(9); state != unavailable {
		t.Fatalf("missing report labelled %s", state)
	}
	if sections := artifactSections("chorus-review.implementation-report.v2", "implementation_report"); len(sections) != 1 || sections[0] != 9 {
		t.Fatalf("report evidence not attributed to disposition section: %v", sections)
	}
}
