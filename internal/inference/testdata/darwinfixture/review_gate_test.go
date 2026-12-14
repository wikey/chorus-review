package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// The private guest batch selects one named fixture driver. The baseline
// proof command remains limited to its own finite proof actors.
func TestNativeReviewHeldGate057(t *testing.T) {
	batch, client := os.Getenv("CHORUS057_T012_BATCH"), os.Getenv("CHORUS057_T012_CLIENT")
	if batch == "" && client == "" {
		t.Skip("authenticated private guest batch not selected")
	}
	mode := os.Getenv("CHORUS057_T012_MODE")
	if batch != "/Users/some/Chorus057-T012-batch-11" || client != "pi" && client != "claude" || mode != "stock-result-faults" {
		t.Fatal("unrecognized held guest case")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 52*time.Second)
	defer cancel()
	if err := checkGuest(ctx); err != nil {
		t.Fatal(err)
	}
	if physical, err := filepath.EvalSymlinks(batch); err != nil || physical != batch {
		t.Fatal("private batch root is not physical")
	}
	runner := filepath.Join(batch, "driver", "bin", "native-review-fixture.test")
	st, err := os.Lstat(runner)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0700 {
		t.Fatal("sealed native Review test driver is unavailable")
	}
	caseDir, err := os.MkdirTemp(batch, "pf-cell.")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("fixture_case=%s client=%s\n", filepath.Base(caseDir), client)
	if err := verifyWithHeldFixture(ctx, caseDir, func(ctx context.Context, dir string, port int, lease *os.File) error {
		until, ok := ctx.Deadline()
		if !ok || time.Until(until) < 43*time.Second || ctx.Err() != nil {
			return errors.New("insufficient time for the bounded Review fixture and owner join")
		}
		cell, stop := context.WithTimeout(ctx, 41*time.Second)
		defer stop()
		cmd := exec.CommandContext(cell, runner, "-test.run=^TestNativeReviewHeldDriver057$", "-test.v", "-test.timeout=39s")
		cmd.Dir, cmd.Env = dir, append(actorEnvironment(dir), "CHORUS057_T012_BATCH="+batch, "CHORUS057_T012_CLIENT="+client, "CHORUS057_T012_MODE="+mode, "CHORUS057_T012_HELD_PORT="+strconv.Itoa(port))
		cmd.ExtraFiles = []*os.File{lease}
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
		cmd.WaitDelay = time.Second
		return cmd.Run()
	}); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("held_review_cell=%s passed\n", client)
}
