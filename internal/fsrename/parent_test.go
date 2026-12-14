//go:build linux || darwin

package fsrename

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestPublicationParent057(t *testing.T) {
	special := filepath.Join(t.TempDir(), "fifo")
	if err := unix.Mkfifo(special, 0600); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		dir, err := OpenParent(special)
		if dir != nil {
			_ = dir.Close()
		}
		result <- err
	}()
	select {
	case err := <-result:
		if !errors.Is(err, unix.ENOTDIR) {
			t.Fatalf("publication parent did not refuse special file: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("publication parent open blocked on a FIFO")
	}
}
