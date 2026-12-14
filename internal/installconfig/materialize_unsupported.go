//go:build !linux && !darwin

package installconfig

import (
	"context"
	"errors"
)

func platformSupported() bool { return false }

func publishPlatform(_ context.Context, _ Input, plan materializationPlan) (Result, error) {
	return operationFailure(plan.result, 0, false, errors.New("unsupported platform publisher reached"))
}
