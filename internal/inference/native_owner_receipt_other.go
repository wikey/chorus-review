//go:build !darwin || !arm64 || !cgo

package inference

import "errors"

// Only the native Darwin writer can adopt a new owner handoff. Other
// platforms project the facts already admitted into a captured run log.
func AdoptNativeOwnerReceipt(string, NativeOwnerBinding, string) (NativeOwnerReceipt, error) {
	return NativeOwnerReceipt{}, errors.New("native Darwin owner receipt adoption unavailable")
}
