package run

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func assert051NativeBundleProjection(t *testing.T, reader *store.Store, path, counter string, prefix, count []byte, state State) {
	t.Helper()
	// The completion basis keeps the review step running and marks the
	// downstream handoff with the factual completion reference.
	if reviewStep(&state) == nil || state.ReviewControl.CompletedReviewRef == nil || stepByRef(&state, "framing_input") == nil {
		t.Fatal("fixture lacks native post-Review route")
	}
	for _, name := range []string{"ordinary", "captured schema metadata", "copied manifest reference", "active Review still validates", "pre-handoff Review still validates", "older configuration still validates", "missing binding", "malformed binding", "changed root identity", "unavailable root", "symlink root", "changed manifest pin", "changed member binding"} {
		t.Run(name, func(t *testing.T) {
			local := state
			local.Steps = append([]StepState{}, state.Steps...)
			binding, err := readJSON[BundleBindingV1](reader, state.Configuration.BundleBinding.Content)
			if err != nil {
				t.Fatal(err)
			}
			refusal, physical := false, false
			switch name {
			case "captured schema metadata", "active Review still validates", "pre-handoff Review still validates", "older configuration still validates":
				binding.BindingSchema = "synthetic-captured-binding"
				if ValidateBundleBindingV1(binding) == nil {
					t.Fatal("fresh binding validator accepted invalid new metadata")
				}
				if name == "active Review still validates" {
					local.ReviewControl.CompletedReviewRef, refusal = nil, true
				}
				if name == "pre-handoff Review still validates" {
					stepByRef(&local, "framing_input").StepRef, refusal = "synthetic-absent-native-handoff", true
				}
				if name == "older configuration still validates" {
					local.Configuration.Resolution.ArtifactType, refusal = ConfigurationResolutionArtifactV6, true
				}
			case "copied manifest reference":
				binding.ManifestRef = store.ContentRef{}
			case "changed root identity":
				binding.RootIdentity.Inode++
				refusal, physical = true, true
			case "unavailable root":
				binding.PhysicalRoot = filepath.Join(t.TempDir(), "absent-bundle")
				refusal, physical = true, true
			case "symlink root":
				alias := filepath.Join(t.TempDir(), "bundle-link")
				if err := os.Symlink(binding.PhysicalRoot, alias); err != nil {
					t.Fatal(err)
				}
				binding.PhysicalRoot, refusal, physical = alias, true, true
			case "changed manifest pin":
				binding.ManifestSHA256 = strings.Repeat("f", 64)
				binding.ManifestRef.BlobRef = "sha256:" + binding.ManifestSHA256
				refusal, physical = true, true
			case "changed member binding":
				if len(binding.SelectedMembers) == 0 {
					t.Fatal("fixture has no physical member inventory")
				}
				binding.SelectedMembers[0].SHA256 = strings.Repeat("f", 64)
				refusal, physical = true, true
			}
			local.Configuration.BundleBinding.Content, err = putJSON(reader, binding)
			if err != nil {
				t.Fatal(err)
			}
			if name == "missing binding" {
				local.Configuration.BundleBinding.Content = store.ContentRef{BlobRef: "sha256:" + strings.Repeat("e", 64), ByteLength: 1}
				refusal = true
			}
			if name == "malformed binding" {
				local.Configuration.BundleBinding.Content = mustBlob(t, reader, "not JSON")
				refusal = true
			}
			err = validateCapturedBundle(reader, local)
			after, logErr := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
			calls, callErr := os.ReadFile(counter)
			if logErr != nil || callErr != nil || !bytes.Equal(after, prefix) || !bytes.Equal(calls, count) {
				t.Fatal("bundle probe published or dispatched", logErr, callErr)
			}
			if refusal {
				if err == nil {
					t.Fatal("bundle projection concealed required custody or data")
				}
				if physical && !strings.HasPrefix(err.Error(), "bundle_relocated:") && err.Error() != "bundle_custody_mismatch: manifest binding changed" && err.Error() != "bundle_custody_mismatch: member binding changed" {
					t.Fatalf("physical custody was not the refusing boundary: %v", err)
				}
			} else if err != nil {
				t.Fatalf("native bundle reader re-admitted captured metadata: %v", err)
			}
		})
	}
}
