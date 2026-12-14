package catalog

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCurrentManagedPreparationUsesVerifiedSnapshots(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "chorus-review")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(t.TempDir(), "bundle.yaml")
	storage := filepath.Join(t.TempDir(), "absent-storage")
	writePreparationFile(t, bundle, []byte("review_bundle_version: 1\nsource_base_dir: /presented\nsources:\n  - {source_ref: plan, artifact_role: plan, blob_ref: sha256:presented}\n"))
	writePreparationFile(t, filepath.Join(root, "config.yaml"), []byte("configuration_version: 1\nprofiles_catalog: profiles.yaml\nfocuses_catalog: focuses.yaml\nprompts_catalog: prompts.yaml\ntarget_catalog: target-catalog.yaml\nstorage_root: "+storage+"\n"))
	// Any user-catalog read would both increment the probe and fail decoding.
	for _, name := range []string{"profiles.yaml", "focuses.yaml", "prompts.yaml", "target-catalog.yaml"} {
		writePreparationFile(t, filepath.Join(root, name), []byte("not an admitted catalog"))
	}
	extra := map[string][]byte{}
	collect := func(root string, member func(string) string) {
		t.Helper()
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			extra[member(filepath.ToSlash(rel))] = data
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	collect("../../packaging/assets/managed-fixture", func(rel string) string {
		if strings.HasPrefix(rel, "prompts/") {
			return "share/chorus-review/prompts/managed-fixture/" + strings.TrimPrefix(rel, "prompts/")
		}
		return "share/chorus-review/config/managed-fixture/" + rel
	})
	collect("../../schemas", func(rel string) string { return "share/chorus-review/schemas/" + rel })
	extra[managedTargetCatalogMember] = readPreparationProductFile(t, "packaging/assets/fixture-target-catalog.yaml")
	session := preparationSession(t, extra)
	opens := map[string]int{}
	deps := preparationDependencies{userConfigDir: func() (string, error) { return home, nil }, openFile: func(path string) (captureFile, error) { opens[path]++; return defaultCaptureOpen(path) }}
	prepared, err := prepareInitialV3WithDependencies(InitialSelection{ProfileID: "aria-fixture", FocusID: "implementation-readiness-fixture", FixtureCatalog: true, ReviewBundlePath: bundle}, func() (*InstalledSession, error) { return session, nil }, deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(opens) != 2 || opens[bundle] != 1 || opens[filepath.Join(root, "config.yaml")] != 1 {
		t.Fatalf("managed preparation read user inputs: %v", opens)
	}
	for i, captured := range prepared.CapturedInputs {
		if i == 0 || i == len(prepared.CapturedInputs)-1 {
			continue
		}
		origin := captured.Origin
		wantClass := OriginClassManagedFixture
		if i == 4 {
			wantClass = OriginClassVerifiedFixture
		}
		if origin.OriginClass != wantClass || origin.AbsolutePath != "" || origin.BundleMemberPath == "" || !bytes.Equal(captured.Bytes, extra[origin.BundleMemberPath]) || origin.ContentRef != contentRefForBytes(extra[origin.BundleMemberPath]) {
			t.Fatalf("detached managed snapshot: %+v", origin)
		}
	}
	if prepared.FixtureExecutionBinding == nil || prepared.FixtureExecutionBinding.ManifestRef != contentRefForBytes(session.ManifestBytes) {
		t.Fatal("verified manifest binding missing")
	}
	if _, err := os.Stat(storage); !os.IsNotExist(err) {
		t.Fatalf("read-only preparation created storage: %v", err)
	}
}
