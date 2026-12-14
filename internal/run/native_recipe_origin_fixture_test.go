package run

import "github.com/wikey/chorus-review/internal/inference"

func stockNativeProviderOrigin(wiring string) string {
	switch wiring {
	case inference.WiringPiExtension:
		return "https://api.openai.com"
	case inference.WiringMCPStdio:
		return "https://api.anthropic.com"
	default:
		return ""
	}
}
