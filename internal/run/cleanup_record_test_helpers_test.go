package run

import (
	"os"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func cleanupConsumerCounts(entries []store.RunLogEntryV2, step string) map[string]int {
	counts := map[string]int{}
	for _, entry := range entries {
		if entry.StepRef != nil && *entry.StepRef == step {
			counts[entry.Kind]++
		}
	}
	return counts
}

func mustReadCheckpointEvents(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
