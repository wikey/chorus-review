//go:build !linux && !darwin

package installconfig

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMaterializeUnsupportedPlatformBeforeInventory(t *testing.T) {
	input := validInput(t)
	name := input.SeedBinding.Members[0].Path
	if err := os.Remove(filepath.Join(input.Session.PhysicalRoot, filepath.FromSlash(name))); err != nil {
		t.Fatal(err)
	}
	result, err := Materialize(context.Background(), input)
	var inputErr *InputError
	if !errors.As(err, &inputErr) || inputErr.Class != UnsupportedPlatform || result.Entries != nil {
		t.Fatalf("result=%#v err=%#v", result, err)
	}
	if _, statErr := os.Stat(input.DestinationRoot); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("unsupported platform touched destination: %v", statErr)
	}
}
