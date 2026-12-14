package report

import (
	"fmt"
	"testing"

	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

type retiredCacheReads struct {
	fakeBlobs
	reads, resolves map[string]int
}

func (r *retiredCacheReads) ReadBlob(ref store.ContentRef) ([]byte, error) {
	r.reads[ref.BlobRef]++
	return r.fakeBlobs.ReadBlob(ref)
}

func (r *retiredCacheReads) ResolveBlob(ref string) ([]byte, store.ContentRef, error) {
	r.resolves[ref]++
	return r.fakeBlobs.ResolveBlob(ref)
}

func TestRetiredCacheCollectorOpaque(t *testing.T) {
	for _, tc := range []struct {
		kind, parentField string
		former            []refDecl
	}{
		{"chorus-review.semantic-cache-key.v7", "semantic_cache_key_ref", []refDecl{}},
		{"chorus-review.provider-cache.v3", "cache_record_ref", []refDecl{
			{[]string{"semantic_key"}, refSemanticCacheKeyV7},
			{[]string{"provider_content"}, refContent},
			{[]string{"producing_evidence", "[]"}, refTyped},
		}},
	} {
		for _, variant := range []string{"first-child", "different-child", "unparsed-bytes"} {
			t.Run(tc.kind+"/"+variant, func(t *testing.T) {
				f := newFixture()
				poison := f.blobs.put([]byte("former child must remain unread: " + variant))
				delete(f.blobs, poison.BlobRef)
				positive := f.blobs.put([]byte("registered child remains reachable"))
				request := f.blobs.put(map[string]any{"fixture_execution_binding": map[string]any{"manifest_ref": positive}})
				var body any = map[string]any{
					"provider_content": poison,
					"semantic_key":     poison,
					"producing_evidence": []run.ArtifactRef{{
						ArtifactType: "chorus-review.executor-request.v7", Content: poison,
					}},
				}
				if variant == "unparsed-bytes" {
					body = []byte("retired opaque content is not JSON\n")
				}
				retired := f.blobs.put(body)
				parent := f.blobs.put(map[string]any{tc.parentField: retired, "request_ref": request})
				f.state.Steps = []run.StepState{{StepRef: "review", StageRef: "review", Status: "completed", Attempts: []run.ArtifactRef{{ArtifactType: run.ReviewAttemptArtifactV3, Content: parent}}}}
				collect := func() (*evidenceIndex, *retiredCacheReads) {
					reads := &retiredCacheReads{fakeBlobs: f.blobs, reads: map[string]int{}, resolves: map[string]int{}}
					snapshot := f.snapshot(f.state, false)
					snapshot.Blobs = reads
					return collectEvidence(snapshot), reads
				}
				check := func(index *evidenceIndex, reads *retiredCacheReads) error {
					for _, ref := range []store.ContentRef{parent, retired, request, positive} {
						if !index.isAvailable(ref) || reads.reads[ref.BlobRef] == 0 {
							return fmt.Errorf("registered parent/control or opaque blob not actually encountered: %s", ref.BlobRef)
						}
					}
					item := index.items[blobKey(retired.BlobRef)]
					if !containsString(item.kinds, tc.kind) {
						return fmt.Errorf("retired child did not retain its declared type %s", tc.kind)
					}
					if index.items[blobKey(poison.BlobRef)] != nil || reads.reads[poison.BlobRef] != 0 || reads.resolves[poison.BlobRef] != 0 {
						return fmt.Errorf("retired child was traversed: reads=%d resolves=%d", reads.reads[poison.BlobRef], reads.resolves[poison.BlobRef])
					}
					return nil
				}
				if registeredArtifactType(tc.kind) {
					t.Error("retired cache type still has a traversal contract")
				}
				if index, reads := collect(); check(index, reads) != nil {
					t.Error(check(index, reads))
				}
				// Restore only the former registration, leaving the same production
				// collector, parent, bytes and oracle in place for sensitivity.
				if tc.parentField == "cache_record_ref" || variant == "unparsed-bytes" {
					prior, present := typeRegistry[tc.kind]
					func() {
						typeRegistry[tc.kind] = tc.former
						defer func() {
							if present {
								typeRegistry[tc.kind] = prior
							} else {
								delete(typeRegistry, tc.kind)
							}
						}()
						index, reads := collect()
						if check(index, reads) == nil {
							t.Error("opaque-leaf witness did not detect restored traversal/decoding")
						}
					}()
				}
			})
		}
	}
}
