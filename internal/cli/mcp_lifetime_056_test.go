package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func Test056MCPSubmitLifetimeBoundary(t *testing.T) {
	dir := t.TempDir()
	args := []string{dir, "nonce", "digest", "9223372036855"}
	var output, diagnostic bytes.Buffer
	if code := runMCPSubmit(args, &output, &diagnostic); code != 2 {
		t.Fatalf("invalid lifetime code=%d stderr=%s", code, diagnostic.String())
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("invalid lifetime reached schema/evidence effects: %v %v", entries, err)
	}
	args[3] = "1"
	output.Reset()
	diagnostic.Reset()
	if code := runMCPSubmit(args, &output, &diagnostic); code != 1 {
		t.Fatalf("valid lifetime did not reach missing schema: %d %s", code, diagnostic.String())
	}
	if _, err = os.Stat(filepath.Join(dir, "server-handshake-failure.json")); err != nil {
		t.Fatalf("valid-lifetime file-effect control: %v", err)
	}
}
