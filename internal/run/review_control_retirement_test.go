package run

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestReviewSpecificRecoveryFileRetired(t *testing.T) {
	_, here, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("source path unavailable")
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(here), "review_control.go")); !os.IsNotExist(err) {
		t.Fatalf("Review-specific recovery file remains: %v", err)
	}
}
