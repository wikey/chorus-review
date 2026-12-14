package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func assert051FramingContinuation(t *testing.T, reader *store.Store, path, counter string, prefix, count []byte, state State, resolution ConfigurationResolutionV8, schema, request store.ContentRef) {
	t.Helper()
	if len(resolution.ResolvedRoles) == 0 || len(state.SourcePackage.SourceRecords) == 0 || state.SourcePackage.SourceRecords[0].Materialization.Content == nil {
		t.Fatal("native continuation fixture lacks captured construction inputs")
	}
	admitted, err := ReadReducedRunLogV2(reader, path)
	if err != nil || admitted.FirstUnreadable != nil || len(admitted.Entries) == 0 || !slices.Contains(admitted.Entries[0].Refs, resolution.ReviewBundleRef) {
		t.Fatal("fixture Review bundle is not an outer required run root", err)
	}
	cases := []struct {
		name    string
		remove  store.ContentRef
		refusal bool
	}{
		{"ordinary", store.ContentRef{}, false},
		{"old profile body absent", resolution.EffectiveProfile.ResolvedProfileRef, false},
		{"old focus body absent", resolution.EffectiveFocus.ResolvedFocusRef, false},
		{"old role instructions absent", resolution.ResolvedRoles[0].RoleInstructionRef, false},
		{"old Review schema absent", resolution.ReviewConstructionBinding.CanonicalReviewSchemaRef, false},
		{"required run root absent", resolution.ReviewBundleRef, true},
		{"old response schema body absent", schema, false},
		{"old source body absent", *state.SourcePackage.SourceRecords[0].Materialization.Content, false},
		{"needed captured request absent", request, true},
		{"needed bundle binding absent", state.Configuration.BundleBinding.Content, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.remove.BlobRef != "" {
				data, err := reader.ReadBlob(tc.remove)
				if err != nil {
					t.Fatal("missing ordinary fixture bytes", err)
				}
				name, err := reader.BlobPath(tc.remove)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(name); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					got, err := reader.PutBlob(data)
					if err != nil || got != tc.remove {
						t.Fatal("restore exact test-owned construction bytes", err)
					}
				})
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			result, err := (Service{}).Continue(ctx, path)
			logAfter, readErr := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
			countAfter, countErr := os.ReadFile(counter)
			if readErr != nil || countErr != nil || !bytes.Equal(logAfter, prefix) || !bytes.Equal(countAfter, count) {
				t.Fatal("cancelled continuation changed the prefix or launched a process", readErr, countErr)
			}
			if tc.refusal {
				if err == nil {
					t.Fatal("continuation concealed needed captured data")
				}
				if tc.name == "required run root absent" && !strings.Contains(err.Error(), "required run root content") {
					t.Fatalf("required root refusal came from the wrong boundary: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("continuation reopened construction-only data: %v", err)
			}
			if result.Status == nil || *result.Status != "running" {
				t.Fatalf("continuation left its captured runnable plan: %#v", result)
			}
		})
	}
}
