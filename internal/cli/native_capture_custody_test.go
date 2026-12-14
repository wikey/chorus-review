package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// Preserve the captured-byte assertions of the historical v7 journeys at the
// actual current v8 ingress, before the native journey removes its sources.
type nativeFixtureInputSnapshot struct {
	Resolution run.ConfigurationResolutionV8
	Binding    run.BundleBindingV1
	Bytes      map[store.ContentRef][]byte
	ReportRefs []store.ContentRef
}

func captureNativeFixtureInputs(t *testing.T, runDir string) nativeFixtureInputSnapshot {
	t.Helper()
	state := readState(t, runDir)
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	data, err := reader.ReadBlob(state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	resolution, err := run.DecodeConfigurationResolutionV8(data)
	if err != nil {
		t.Fatal(err)
	}
	var binding run.BundleBindingV1
	data, err = reader.ReadBlob(state.Configuration.BundleBinding.Content)
	if err != nil || json.Unmarshal(data, &binding) != nil || run.ValidateBundleBindingV1(binding) != nil || resolution.BundleBindingRef != state.Configuration.BundleBinding.Content {
		t.Fatalf("current captured binding is invalid: %v", err)
	}
	snapshot := nativeFixtureInputSnapshot{Resolution: resolution, Binding: binding, Bytes: map[store.ContentRef][]byte{}}
	remember := func(ref store.ContentRef) []byte {
		t.Helper()
		data, readErr := reader.ReadBlob(ref)
		if readErr != nil {
			t.Fatal(readErr)
		}
		snapshot.Bytes[ref] = append([]byte{}, data...)
		return data
	}
	for _, origin := range resolution.Origins {
		captured := remember(origin.ContentRef)
		path := origin.AbsolutePath
		if path == "" {
			path = filepath.Join(binding.PhysicalRoot, filepath.FromSlash(origin.BundleMemberPath))
		}
		original, readErr := os.ReadFile(path)
		if readErr != nil || !bytes.Equal(captured, original) {
			t.Fatalf("captured current origin %s differs from %s: %v", origin.OriginID, path, readErr)
		}
	}
	for _, source := range state.SourcePackage.SourceRecords {
		if source.Materialization.Content == nil {
			t.Fatalf("current source %s was not materialized", source.SourceRef)
		}
		captured := remember(*source.Materialization.Content)
		original, readErr := os.ReadFile(source.ComputedReadPath)
		if readErr != nil || !bytes.Equal(captured, original) {
			t.Fatalf("captured current source %s differs from %s: %v", source.SourceRef, source.ComputedReadPath, readErr)
		}
	}
	for _, ref := range []store.ContentRef{state.Configuration.Resolution.Content, state.Configuration.BundleBinding.Content, resolution.CapturedTargetRegistryRef, resolution.EffectiveProfile.ResolvedProfileRef, resolution.EffectiveFocus.ResolvedFocusRef, binding.ManifestRef} {
		remember(ref)
	}
	// REPORT preserves its direct admitted roots. The v8 configuration is
	// intentionally not a registered recursive evidence type, in RefBuild too.
	snapshot.ReportRefs = []store.ContentRef{
		state.Configuration.Catalogs.RootConfiguration,
		state.Configuration.Catalogs.ReviewProfiles,
		state.Configuration.Catalogs.TargetCatalog,
		state.Configuration.Catalogs.Focuses,
		state.Configuration.Catalogs.Prompts,
		state.Configuration.Resolution.Content,
		state.Configuration.BundleBinding.Content,
		state.SourcePackage.ReviewBundleContent,
	}
	for _, source := range state.SourcePackage.SourceRecords {
		snapshot.ReportRefs = append(snapshot.ReportRefs, *source.Materialization.Content)
	}
	return snapshot
}

func assertNativeFixtureSnapshot(t *testing.T, reader run.CapturedBlobReader, state run.State, want nativeFixtureInputSnapshot) {
	t.Helper()
	data, err := reader.ReadBlob(state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	resolution, err := run.DecodeConfigurationResolutionV8(data)
	if err != nil || !reflect.DeepEqual(resolution, want.Resolution) {
		t.Fatalf("captured current resolution changed: %v", err)
	}
	var binding run.BundleBindingV1
	data, err = reader.ReadBlob(state.Configuration.BundleBinding.Content)
	if err != nil || json.Unmarshal(data, &binding) != nil || !reflect.DeepEqual(binding, want.Binding) {
		t.Fatalf("captured current binding changed: %v", err)
	}
	for ref, expected := range want.Bytes {
		data, readErr := reader.ReadBlob(ref)
		if readErr != nil || !bytes.Equal(data, expected) {
			t.Fatalf("captured current blob %s changed: %v", ref.BlobRef, readErr)
		}
	}
}
