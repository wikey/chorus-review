package run

import (
	"os"
	"path/filepath"

	"github.com/wikey/chorus-review/internal/store"
)

// createRunFixture builds a test-only run root. Production uses draft promotion.
func createRunFixture(storage *store.Store, id string) (*store.RunWriter, string, error) {
	path := filepath.Join(storage.Root(), id)
	for _, dir := range []string{path, filepath.Join(path, "blobs"), filepath.Join(path, "blobs", "sha256")} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			return nil, "", err
		}
	}
	if err := os.WriteFile(filepath.Join(path, "writer.lock"), nil, 0o600); err != nil {
		return nil, "", err
	}
	writer, err := store.OpenRunWriter(path)
	return writer, path, err
}
