package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/store"
)

// testProjectedStateBytes supports pre-removal journey assertions that inspect
// YAML fields. It has only log-derived meaning, never independent state evidence.
func testProjectedStateBytes(runDir string) ([]byte, error) {
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		return nil, err
	}
	admitted, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil {
		return nil, err
	}
	if admitted.FirstUnreadable != nil {
		return nil, fmt.Errorf("first unreadable log sequence %d", admitted.FirstUnreadable.Sequence)
	}
	data, err := EncodeState(stateFromReducedRunLogV2(admitted.State))
	if err != nil {
		return nil, errors.Join(errors.New("test-only log projection"), err)
	}
	return data, nil
}
