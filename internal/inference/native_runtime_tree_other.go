//go:build !darwin && !linux

package inference

import "context"

func observeNativeRuntimeTree(context.Context, string, NativeRuntimeTree) NativeRuntimeTree {
	return NativeRuntimeTree{}
}
