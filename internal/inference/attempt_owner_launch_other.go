//go:build !linux

package inference

import (
	"context"
	"errors"
)

func runNativeOwned(context.Context, []string, string, Limits, []byte, int, int, string, string) (nativeLaunchResult, error) {
	return nativeLaunchResult{}, errors.New("native external cleanup owner requires Linux child-subreaper support")
}
