package inference

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClientLifecycleNoCommandBoundary(t *testing.T) {
	requireLinuxLauncherTest(t, "TestDarwinCatalogNoCommandBoundary057")
	client, server := buildLifecycleExecutables(t)
	for _, mode := range []string{"empty_config", "cooperative_delay", "uncooperative_delay"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			count, serverStarted := filepath.Join(root, "calls"), filepath.Join(root, "server-started")
			observedServer := filepath.Join(root, "observed-server")
			if err := os.WriteFile(observedServer, []byte("#!/bin/sh\nprintf started > '"+serverStarted+"'\nexec '"+server+"' \"$@\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			script := "#!/bin/sh\nexport CHORUS_FIXTURE_COUNT_FILE='" + count + "'\n"
			if mode != "empty_config" {
				script += "export CHORUS_FIXTURE_DELAY_TASK=review\n"
			}
			if mode == "cooperative_delay" {
				script += "export CHORUS_FIXTURE_COOPERATIVE_DELAY=1\n"
			}
			script += "exec '" + client + "' \"$@\"\n"
			wrapper := filepath.Join(root, "client")
			if err := os.WriteFile(wrapper, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			spec := lifecycleSpec(t, wrapper, server)
			config := spec.Profile.SubmissionWiring["mcp_config"].(map[string]any)
			if mode == "empty_config" {
				config["mcpServers"] = map[string]any{}
			} else {
				config["mcpServers"].(map[string]any)["chorus"].(map[string]any)["command"] = observedServer
			}
			var err error
			spec.ProfileEvidenceV2, err = EvidenceForV2(spec.Profile, "sha256:"+strings.Repeat("c", 64))
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			deadline, _ := ctx.Deadline()
			type returned struct {
				result AttemptResultV2
				err    error
			}
			done := make(chan returned, 1)
			go func() { result, err := RunAttemptV2(ctx, spec); done <- returned{result, err} }()
			joined := false
			t.Cleanup(func() {
				cancel()
				if !joined {
					select {
					case <-done:
					case <-time.After(10 * time.Second):
						t.Error("no-command client failed to join")
					}
				}
			})
			if mode != "empty_config" {
				for {
					if data, err := os.ReadFile(count); err == nil && string(data) == "call\n" {
						break
					}
					select {
					case got := <-done:
						joined = true
						t.Fatalf("client returned before delay readiness: %v %+v", got.err, got.result)
					default:
					}
					if time.Now().After(deadline.Add(-time.Second)) {
						t.Fatal("delay readiness missed original operation")
					}
					time.Sleep(time.Millisecond)
				}
				cancel()
			}
			got := <-done
			joined = true
			result := got.result
			if got.err != nil || result.Process == nil || !result.Process.Started || result.Evidence.Marker || result.Evidence.Submission.RecordState != RecordAbsent || !result.Evidence.Cleanup.Clean || !time.Now().Before(deadline) {
				t.Fatalf("actual no-command execution changed: %v %+v", got.err, result)
			}
			validateProcessV2Record(t, result)
			if _, err := os.Stat(serverStarted); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("pre-server branch actually launched the configured server", err)
			}
			// This wrapper/client configuration is not independently characterized
			// as a no-configured-command graph. A joined owner cannot qualify it.
			if result.Cleanup.Established() || result.Cleanup.State != CleanupUnknown {
				t.Fatalf("uncharacterized client/config graph became complete: %+v", result.Cleanup)
			}
			wantOutcome := OutcomeWiringFailure
			if mode != "empty_config" {
				wantOutcome = OutcomeTimeLimitExceeded
				if !errors.Is(ctx.Err(), context.Canceled) || !result.Process.TimeLimitExceeded {
					t.Fatal("cancellation was replaced with a different operation bound")
				}
			}
			if result.Outcome != wantOutcome {
				t.Fatal("no-command semantic outcome changed", result.Outcome)
			}
			facts, _ := json.Marshal(map[string]any{"mode": mode, "process": result.Process, "nonce": result.Attempt.Nonce, "config": string(result.MCPConfig), "marker": result.Evidence.Marker, "record_state": result.Evidence.Submission.RecordState, "cleanup_established": result.Cleanup.Established(), "cleanup_reason": result.Cleanup.Reason, "original_deadline": deadline, "server_start_observed": false})
			t.Logf("T003_R2_NO_COMMAND_FACTS %s", facts)
		})
	}
}
