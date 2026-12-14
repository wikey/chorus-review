package run

import (
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
)

// installedNativeDefinition is a code-owned template. Its recipe contains
// the other helper pins only. Product helpers come from the carried bundle.
// This type has no catalog, file or environment decoding path.
type installedNativeDefinition struct {
	target nativeRecipeTarget
	recipe inference.NativeRecipe
}

func (s Service) selectNativeRecipe(target catalog.ResolvedTarget, binding BundleBindingV1) *inference.NativeRecipe {
	if target.WiringKind == inference.WiringInProcessFixture {
		return nil
	}
	if s.nativeRecipeFor != nil {
		return s.nativeRecipeFor(target)
	}
	return selectInstalledNativeDefinition(target, binding, stockNativeDefinitions(target))
}

// Selection predicts which definition to assess. It makes no actual recipe
// observation and cannot confer a native entry or other execution authority.
func selectInstalledNativeDefinition(target catalog.ResolvedTarget, binding BundleBindingV1, definitions []installedNativeDefinition) *inference.NativeRecipe {
	if binding.Release.OperatingSystem != "darwin" || binding.Release.Architecture != "arm64" {
		return nil
	}
	var selected *installedNativeDefinition
	for i := range definitions {
		if !definitions[i].target.matches(target) {
			continue
		}
		if selected != nil {
			return nil
		}
		selected = &definitions[i]
	}
	if selected == nil {
		return nil
	}
	recipe := selected.recipe
	want := inference.LaunchAssessment{RecipeID: recipe.ID, Support: inference.LaunchSupportScoped}
	if !want.Valid() || !recipe.CredentialChannel.ValidFor(target.WiringKind) || recipe.ProductHelpers || recipe.Platform.OS != binding.Release.OperatingSystem || recipe.Platform.Arch != binding.Release.Architecture || recipe.Platform.Build == "" ||
		recipe.Selected.Helpers == nil || recipe.Helpers == nil || len(recipe.Selected.Helpers) != len(recipe.Helpers) {
		return nil
	}
	products, err := installedNativeProducts(binding, target.WiringKind)
	if err != nil {
		return nil
	}
	recipe.Helpers = append(products, recipe.Helpers...)
	recipe.ProductHelpers = true
	return &recipe
}
