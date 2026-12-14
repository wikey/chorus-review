//go:build darwin && arm64

package main

import "github.com/wikey/chorus-review/internal/inference"

// Release builds must provide the actual Darwin SDK-backed private modes.
var _ = inference.DarwinOwnerBackendLinked
