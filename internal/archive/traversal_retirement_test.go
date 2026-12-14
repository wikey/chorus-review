package archive

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRetiredArchiveTraversalHasNoProductionFiles(t *testing.T) {
	_, here, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("source path unavailable")
	}
	for _, name := range []string{"registry.go", "closure.go"} {
		if _, err := os.Lstat(filepath.Join(filepath.Dir(here), name)); !os.IsNotExist(err) {
			t.Fatalf("retired traversal %s remains: %v", name, err)
		}
	}
}
