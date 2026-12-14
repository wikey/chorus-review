package cli

import (
	"fmt"

	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// testProjectedStateBytes is test-only migration of old YAML assertions. Its
// bytes come from one admitted log, not an independent persisted comparison.
func testProjectedStateBytes(runDir string) ([]byte, error) {
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		return nil, err
	}
	admitted, err := runpkg.ReadReducedRunLogV2(reader, runDir)
	if err != nil {
		return nil, err
	}
	if admitted.FirstUnreadable != nil {
		return nil, fmt.Errorf("first unreadable log sequence %d", admitted.FirstUnreadable.Sequence)
	}
	return runpkg.EncodeState(runpkg.StateFromReducedRunLogV2(admitted.State))
}
