//go:build !darwin || !arm64 || !cgo

package inference

import (
	"context"
	"errors"
)

const nativePreparedOwnerAvailable = false

func nativeLaunchPlatform() NativeRecipePlatform { return NativeRecipePlatform{} }

func runPreparedNativeOwner(context.Context, AttemptSpec, Attempt, NativeOwnerBinding, []string, nativeLaunchEnvironment, []byte) (nativeLaunchResult, bool, error) {
	return nativeLaunchResult{start: ownerKnownNoStart}, false, errors.New("prepared Darwin owner unavailable")
}
