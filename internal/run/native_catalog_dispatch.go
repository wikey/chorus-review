package run

import (
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
)

const nativeProductPiForwarderMember = "share/chorus-review/executors/pi-shim/extension.mjs"

func (s Service) hasNativeOwner() bool {
	return s.nativeRecipeFor != nil || inference.NativeCatalogOwnerAvailable()
}

// Ordinary native dispatch depends on the platform backend and verified
// bundle target, not a client, provider, model, or credential allowlist. The
// injected selector only drives isolated assessment fixtures.
func (s Service) selectNativeDispatch(target catalog.ResolvedTarget, binding BundleBindingV1) (bool, *inference.NativeRecipe) {
	if target.WiringKind != inference.WiringMCPStdio && target.WiringKind != inference.WiringPiExtension {
		return false, nil
	}
	if s.nativeRecipeFor != nil {
		return false, s.nativeRecipeFor(target)
	}
	return inference.NativeCatalogOwnerAvailable() && binding.Release.OperatingSystem == "darwin" && binding.Release.Architecture == "arm64", nil
}
