package inference

import (
	"runtime"
	"testing"
)

// Bare launch has no native owner or run entry on Darwin. These predecessor
// cases exercise the Linux launcher; keep their existing assertions intact.
func requireLinuxLauncherTest(t *testing.T, counterpart string) {
	t.Helper()
	if runtime.GOOS == "darwin" {
		t.Skipf("Linux launcher contract; Darwin witness: %s", counterpart)
	}
}
