package deliberate

import (
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/normalize"
	"github.com/wikey/chorus-review/internal/store"
)

func TestProjectReviewFindingsDeduplicatesSelectedContentAcrossRoles(t *testing.T) {
	same := store.ContentRef{BlobRef: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ByteLength: 27}
	plan := store.ContentRef{BlobRef: "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", ByteLength: 45}
	primary := []normalize.Position{{Role: "systems_architect", FindingIndex: 0}}
	duplicate := []normalize.Position{{Role: "qa_contracts", FindingIndex: 0}}
	finding := normalize.Finding{StableFindingRef: "finding-v1-fixture", Lane: "supported", CanonicalizedFields: map[string]any{"concern": "same verified source"}, SourcePositions: primary, DuplicatePositions: duplicate, Grounding: []normalize.Grounding{{SelectedSourceRef: "plan", Status: "supported", Diagnostics: []string{}}}}
	roles := []ReviewRoleOutcome{{RoleID: "systems_architect", Status: "selected", SelectedResultRef: &same}, {RoleID: "qa_contracts", Status: "selected", SelectedResultRef: &same}}
	projected, e := ProjectReviewFindings([]normalize.Finding{finding}, roles, []FramingSourceBinding{{SourceRef: "plan", ContentRef: plan}})
	if e != nil || len(projected) != 1 {
		t.Fatalf("projected=%+v err=%v", projected, e)
	}
	if !reflect.DeepEqual(projected[0].EvidenceRefs, []store.ContentRef{same}) || !reflect.DeepEqual(projected[0].SourceRefs, []store.ContentRef{plan}) || !reflect.DeepEqual(projected[0].Finding.SourcePositions, primary) || !reflect.DeepEqual(projected[0].Finding.DuplicatePositions, duplicate) {
		t.Fatalf("one content location lost separate role provenance: %+v", projected[0])
	}
}
