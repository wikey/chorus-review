package run

import (
	"errors"
	"os"
	"testing"
)

// withholdTestFiles removes fixture names temporarily without replacing the
// physical objects already observed by a locked reader.
func withholdTestFiles(t *testing.T, paths ...string) func() {
	t.Helper()
	moved := make([]string, 0, len(paths))
	restore := func() {
		t.Helper()
		for len(moved) != 0 {
			path := moved[len(moved)-1]
			moved = moved[:len(moved)-1]
			if err := os.Rename(path+".test-withheld", path); err != nil {
				t.Error(err)
			}
		}
	}
	t.Cleanup(restore)
	for _, path := range paths {
		if _, err := os.Lstat(path + ".test-withheld"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("fixture withholding destination must be absent: %s: %v", path, err)
		}
		if err := os.Rename(path, path+".test-withheld"); err != nil {
			t.Fatal(err)
		}
		moved = append(moved, path)
	}
	return restore
}
