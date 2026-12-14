package run

import (
	"path/filepath"
	"strings"

	"github.com/wikey/chorus-review/internal/inference"
)

const (
	pinnedPiNode = "node/bin/node"
	pinnedClaude = "claude/claude"
)

var pinnedPiEntry = filepath.Join("pi", "node_modules", "@earendil-works", "pi-coding-agent", "dist", "bundle", "cli.js")

// nativeVendorPins contains only the executable and loaded runtime identity
// of an exact known client installation. It is not a launch definition and
// conveys no claim about settings, provider or invocation controls.
type nativeVendorPins struct {
	executable inference.NativeRecipeFile
	runtime    []inference.NativeRecipeFile
	tree       inference.NativeRuntimeTree
	entry      string
}

func pinnedNativeVendor(wiring, executable string) (nativeVendorPins, bool) {
	var none nativeVendorPins
	if !filepath.IsAbs(executable) || filepath.Clean(executable) != executable || strings.ContainsAny(executable, "\x00\t\r\n") {
		return none, false
	}
	baseFor := func(member string) (string, bool) {
		base, ok := strings.CutSuffix(executable, "/"+member)
		return base, ok && base != "" && base != "/"
	}
	pin := func(base, member, digest string) inference.NativeRecipeFile {
		return inference.NativeRecipeFile{Path: filepath.Join(base, filepath.FromSlash(member)), SHA256: "sha256:" + digest}
	}
	switch wiring {
	case inference.WiringPiExtension:
		root, ok := baseFor(pinnedPiNode)
		if !ok {
			return none, false
		}
		return nativeVendorPins{
			executable: pin(root, pinnedPiNode, "cc61696726abdfe8392297ecd75aa9863cd9b6435b202c0dc2266039f493da10"),
			runtime: []inference.NativeRecipeFile{
				pin(root, "pi/package-lock.json", "18a403a07e20d381f728488ad7d81c8236a0868622f7dc5177484f665459bef2"),
				pin(root, "pi/package.json", "1d9ddfae0b829501a08f9520dd78f9e544270699568318ef4dcffb7881ed8714"),
			},
			tree: inference.NativeRuntimeTree{
				Root:           filepath.Join(root, "pi", "node_modules"),
				ShapeSHA256:    "sha256:7acab3983e9e555e2f780f43c5e20ba1d969c43c25b8bb66d03796e8d152dcba",
				ContentsSHA256: "sha256:f3cdb2aa9dc34f95da54da43ba85e3e895ed9ec956bfd15a0fd8cda32cdb345e",
			},
			entry: filepath.Join(root, filepath.FromSlash(pinnedPiEntry)),
		}, true
	case inference.WiringMCPStdio:
		root, ok := baseFor(pinnedClaude)
		if !ok {
			return none, false
		}
		return nativeVendorPins{
			executable: pin(root, pinnedClaude, "64c327e92b2c5e0f78c0a980c5a518121e1f0d140ca771ca5dd4488d1a2dcb3f"),
			runtime:    []inference.NativeRecipeFile{},
		}, true
	default:
		return none, false
	}
}
