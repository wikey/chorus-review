package run

import (
	"errors"
	"path/filepath"

	"github.com/wikey/chorus-review/internal/inference"
)

const nativeProductControllerMember = "bin/chorus-review"

// installedNativeProducts supplies only the expected product-owned helper pins
// from an already admitted bundle. The attempt preparation still verifies the
// effective launch paths and bytes. This helper never probes the filesystem.
func installedNativeProducts(binding BundleBindingV1, wiringKind string) ([]inference.NativeRecipeFile, error) {
	if wiringKind != inference.WiringMCPStdio && wiringKind != inference.WiringPiExtension {
		return nil, errors.New("native product helper binding requires external submission wiring")
	}
	if err := ValidateBundleBindingV1(binding); err != nil {
		return nil, err
	}
	pin := func(name, kind, mode string) (inference.NativeRecipeFile, error) {
		for _, member := range binding.SelectedMembers {
			if member.Path == name && member.Kind == kind && member.Mode == mode && member.ByteLength > 0 {
				return inference.NativeRecipeFile{Path: filepath.Join(binding.PhysicalRoot, filepath.FromSlash(name)), SHA256: "sha256:" + member.SHA256}, nil
			}
		}
		return inference.NativeRecipeFile{}, errors.New("native product helper is missing its exact bundle member binding")
	}
	controller, err := pin(nativeProductControllerMember, "binary", "0755")
	if err != nil {
		return nil, err
	}
	helpers := []inference.NativeRecipeFile{controller}
	if wiringKind == inference.WiringPiExtension {
		shim, err := pin(nativeProductPiForwarderMember, "extension", "0644")
		if err != nil {
			return nil, err
		}
		helpers = append(helpers, shim)
	}
	return helpers, nil
}
