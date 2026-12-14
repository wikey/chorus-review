package catalog

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverUserConfigurationCleansAbsolutePlatformRoot(t *testing.T) {
	base := t.TempDir()
	unclean := filepath.Join(base, "nested", "..") + string(filepath.Separator)
	root, path, err := discoverUserConfiguration(func() (string, error) { return unclean, nil })
	wantRoot := filepath.Join(base, "chorus-review")
	if err != nil || root != wantRoot || path != filepath.Join(wantRoot, "config.yaml") {
		t.Fatalf("discovery = %q/%q, err=%v", root, path, err)
	}
}

func TestInitialSourceClassMatrixIsClosed(t *testing.T) {
	for _, cell := range []struct {
		name      string
		selection InitialSelection
		semantic  SemanticSourceClass
		target    TargetCatalogSource
		wantErr   bool
	}{
		{name: "user ordinary", selection: InitialSelection{ProfileID: "custom", FocusID: "focus"}, semantic: SemanticSourceUser, target: TargetCatalogSourceUser},
		{name: "user fixture", selection: InitialSelection{ProfileID: "custom", FocusID: "focus", FixtureCatalog: true}, semantic: SemanticSourceUser, target: TargetCatalogSourceVerifiedFixture},
		{name: "managed fixture", selection: InitialSelection{ProfileID: "custom-fixture", FocusID: "focus-fixture", FixtureCatalog: true}, semantic: SemanticSourceManagedFixture, target: TargetCatalogSourceVerifiedFixture},
		{name: "managed ordinary", selection: InitialSelection{ProfileID: "custom-fixture", FocusID: "focus-fixture"}, wantErr: true},
		{name: "mixed profile", selection: InitialSelection{ProfileID: "custom-fixture", FocusID: "focus", FixtureCatalog: true}, wantErr: true},
		{name: "mixed focus", selection: InitialSelection{ProfileID: "custom", FocusID: "focus-fixture", FixtureCatalog: true}, wantErr: true},
	} {
		t.Run(cell.name, func(t *testing.T) {
			semantic, target, err := initialSourceClasses(cell.selection)
			if (err != nil) != cell.wantErr || !cell.wantErr && (semantic != cell.semantic || target != cell.target) {
				t.Fatalf("source classes = %q/%q, err=%v", semantic, target, err)
			}
		})
	}
}

func TestFixtureExecutionBindingPinsVerifiedManifestBytes(t *testing.T) {
	session := preparationSession(t, nil)
	targetRef := contentRefForBytes([]byte("target catalog"))
	binding, err := session.fixtureExecutionBinding(targetRef)
	if err != nil || binding.TargetCatalogRef != targetRef || binding.ManifestRef != contentRefForBytes(session.ManifestBytes) {
		t.Fatalf("fixture binding = %#v, %v", binding, err)
	}
	session.ManifestBytes = []byte("changed manifest")
	if _, err = session.fixtureExecutionBinding(targetRef); err == nil {
		t.Fatal("manifest bytes detached from verified identity")
	}
}

func preparationSession(t *testing.T, extra map[string][]byte) *InstalledSession {
	t.Helper()
	files := map[string][]byte{
		"share/chorus-review/schemas/review-response-v1.schema.json":         readPreparationProductFile(t, "schemas/review-response-v1.schema.json"),
		"share/chorus-review/schemas/review-control-facts-v2.schema.json":    readPreparationProductFile(t, "schemas/review-control-facts-v2.schema.json"),
		"share/chorus-review/schemas/review-control-response-v1.schema.json": readPreparationProductFile(t, "schemas/review-control-response-v1.schema.json"),
		"share/chorus-review/schemas/review-control-facts-v3.schema.json":    readPreparationProductFile(t, "schemas/review-control-facts-v3.schema.json"),
		"share/chorus-review/schemas/review-control-response-v2.schema.json": readPreparationProductFile(t, "schemas/review-control-response-v2.schema.json"),
	}
	for name, data := range extra {
		files[name] = data
	}
	manifest := []byte("verified manifest")
	manifestSum := sha256.Sum256(manifest)
	return &InstalledSession{
		ManifestBytes:                  manifest,
		ManifestSHA256:                 fmt.Sprintf("%x", manifestSum),
		ManagedFixtureBehaviorIdentity: ManagedFixtureBehaviorIdentityV1,
		ReadMember: func(name string) ([]byte, error) {
			data, ok := files[name]
			if !ok {
				return nil, fmt.Errorf("bundle member %q is not selected", name)
			}
			return append([]byte{}, data...), nil
		},
	}
}

func writePreparationFile(t *testing.T, name string, data []byte) {
	t.Helper()
	if err := os.WriteFile(name, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func readPreparationProductFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(productPath(t, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}
