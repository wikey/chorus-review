//go:build !linux && !darwin

package cli

import "github.com/wikey/chorus-review/internal/progress"

func openAttachedProgress(int) progress.Sink { return nil }
