//go:build darwin && !cgo

package inference

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDarwinUnavailableLaunchDoesNotStart(t *testing.T) {
	root := t.TempDir()
	client := filepath.Join(root, "start-canary")
	marker := filepath.Join(root, "started")
	if err := os.WriteFile(client, []byte("#!/bin/sh\nprintf started > \"${0%/*}/started\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	assertNotStarted := func() {
		t.Helper()
		if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected zero starts, marker stat: %v", err)
		}
	}
	argv := []string{client, marker}
	limits := Limits{TimeoutMS: 1_000, MaxStdoutBytes: 1_024, MaxStderrBytes: 1_024}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	result := LaunchClientWithStdin(ctx, argv, nil, root, limits, []byte("test"))
	if result.Started || !strings.Contains(string(result.Stderr), "nonreaping child wait unavailable") || result.TimeLimitExceeded {
		t.Fatalf("legacy path did not refuse on unavailable wait: %#v", result)
	}
	assertNotStarted()

	spec := AttemptSpec{
		Profile: LaunchProfile{
			ClientRef: "fixture", ClientExecutablePath: client, WiringKind: WiringMCPStdio, Limits: limits,
			SubmissionWiring: map[string]any{"argv": []any{placeholderClientExecutable, marker}},
		},
		SchemaBytes:  []byte(`{"type":"object"}`),
		ServerBinary: client,
		AttemptRoot:  filepath.Join(root, "attempts"),
	}
	native, err := RunAttemptV2(ctx, spec)
	if err != nil || native.Process != nil || len(native.RenderedArgv) != 2 || native.RenderedArgv[0] != client || native.RenderedArgv[1] != marker || native.Cleanup.Reason != "native_external_operation_uncertain" {
		t.Fatalf("current path did not reach the unavailable owner with the canary: process=%#v argv=%v cleanup=%#v err=%v", native.Process, native.RenderedArgv, native.Cleanup, err)
	}
	assertNotStarted()

	// Verify the independent witness really detects an invoked client. This
	// is the fixture shell itself, not either Chorus launch path.
	if err := exec.CommandContext(ctx, client).Run(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "started" {
		t.Fatalf("launch canary not sensitive: marker=%q err=%v", got, err)
	}
}
