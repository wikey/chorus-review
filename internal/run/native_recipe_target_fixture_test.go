package run

import (
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
)

// nativeRecipeTarget is the expected dispatch side of a code-selected native
// recipe. Matching consumes an already captured target. It neither observes
// the machine nor proves that the expected effective launch will occur.
// Target references and scheduler offsets do not change the invocation.
type nativeRecipeTarget struct {
	profile              inference.LaunchProfile
	provider, model, api string
	options              catalog.ModelOptions
}

func (expected nativeRecipeTarget) matches(target catalog.ResolvedTarget) bool {
	switch expected.profile.WiringKind {
	case inference.WiringMCPStdio, inference.WiringPiExtension:
	default:
		return false
	}
	if expected.profile.ClientRef == "" || expected.model == "" || target.ClientRef != expected.profile.ClientRef ||
		target.Client.ClientRef != expected.profile.ClientRef || target.WiringKind != expected.profile.WiringKind || target.Client.WiringKind != expected.profile.WiringKind ||
		target.Provider != expected.provider || target.Model != expected.model || target.API != expected.api ||
		!equalNativeOption(target.ModelOptions.Temperature, expected.options.Temperature) ||
		!equalNativeOption(target.ModelOptions.MaxOutputTokens, expected.options.MaxOutputTokens) ||
		!equalNativeOption(target.ModelOptions.ReasoningEffort, expected.options.ReasoningEffort) {
		return false
	}
	want, err := inference.ProfileDigest(expected.profile)
	if err != nil || target.ClientProfileSHA256 != want {
		return false
	}
	got, err := inference.ProfileDigest(target.Client)
	return err == nil && got == want
}

func equalNativeOption[T comparable](actual, expected *T) bool {
	if actual == nil || expected == nil {
		return actual == expected
	}
	return *actual == *expected
}
