package inference

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCleanupOperationDeadline(t *testing.T) {
	deadline := time.Now().Add(time.Hour)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	for _, tc := range []struct {
		name string
		at   time.Time
		want bool
	}{
		{"before", deadline.Add(-time.Nanosecond), true},
		{"at", deadline, false},
		{"after", deadline.Add(time.Nanosecond), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := cleanupWithinOperationDeadline(ctx, tc.at); got != tc.want {
				t.Fatalf("observed cleanup deadline=%v, want %v", got, tc.want)
			}
		})
	}
	cancel()
	if !cleanupWithinOperationDeadline(ctx, deadline.Add(-time.Second)) {
		t.Fatal("cancellation request erased established joins before the original bound")
	}
	if cleanupWithinOperationDeadline(ctx, deadline) || cleanupWithinOperationDeadline(ctx, deadline.Add(time.Second)) {
		t.Fatal("cancellation request extended the original bound")
	}
	expired, release := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer release()
	if cleanupWithinOperationDeadline(expired, time.Now().Add(-time.Hour)) {
		t.Fatal("expired operation admitted an earlier timestamp")
	}
	if !cleanupWithinOperationDeadline(context.Background(), time.Now()) {
		t.Fatal("unbounded caller gained an invented deadline")
	}
}

func TestRunAttemptV2FixtureCleanupOperationBound(t *testing.T) {
	for _, mode := range []string{"expired", "cancelled then expired", "cancelled before deadline"} {
		t.Run(mode, func(t *testing.T) {
			limit := 125 * time.Millisecond
			if mode == "cancelled before deadline" {
				limit = 5 * time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), limit)
			defer cancel()
			deadline, _ := ctx.Deadline()
			var observed []CleanupObservation
			ctx = WithCleanupBoundary(ctx, CleanupBoundary{Observe: func(o CleanupObservation) { observed = append(observed, o) }})
			returned := false
			result, err := RunAttemptV2(ctx, AttemptSpec{
				Profile: processV2FixtureProfile(), SchemaBytes: []byte(`{"type":"object"}`), AttemptRoot: t.TempDir(),
				FixtureBuild: func() ([]byte, error) {
					switch mode {
					case "expired":
						<-ctx.Done()
					case "cancelled then expired":
						cancel()
						time.Sleep(time.Until(deadline) + time.Millisecond)
					case "cancelled before deadline":
						cancel()
					}
					returned = true
					return []byte(`{}`), nil
				},
			})
			if err != nil || !returned || result.Process != nil || result.Outcome != OutcomeAccepted || !result.Evidence.Marker || result.Evidence.Submission.RecordState != RecordValid || !result.Evidence.Cleanup.Clean {
				t.Fatalf("finite callback semantics or physical return changed: %#v returned=%v err=%v", result, returned, err)
			}
			if _, err := os.Stat(result.Attempt.ClientWorkDir); !os.IsNotExist(err) {
				t.Fatalf("finite callback directory survives: %v", err)
			}
			if len(observed) != 1 || observed[0] != result.Cleanup || result.CleanupDone != nil || result.Cleanup.AttemptID != result.Attempt.Nonce || result.Cleanup.ClientRef != processV2FixtureProfile().ClientRef {
				t.Fatalf("finite callback lost exact observation: %#v observed=%#v", result, observed)
			}
			wantComplete := mode == "cancelled before deadline"
			if wantComplete && (!time.Now().Before(deadline) || !errors.Is(ctx.Err(), context.Canceled)) {
				t.Fatal("cancellation did not return before its original deadline")
			}
			if !wantComplete && time.Now().Before(deadline) {
				t.Fatal("expired callback did not cross its original deadline")
			}
			if result.Cleanup.Established() != wantComplete || !wantComplete && result.Cleanup.State != CleanupUnknown {
				t.Fatalf("finite callback completion ignored original operation bound: mode=%s cleanup=%#v ctx=%v", mode, result.Cleanup, ctx.Err())
			}
		})
	}
}

// These faults exercise local custody, not external-client qualification.
func TestRunAttemptV2LocalCleanupFaults(t *testing.T) {
	requireLinuxLauncherTest(t, "TestDarwinCatalogPreparationFaults057")
	for _, kind := range []string{WiringMCPStdio, WiringPiExtension} {
		for _, fault := range []string{"config marshal", "argv render", "argv empty", "argv nonstring", "argv empty command", "unknown wiring"} {
			t.Run(kind+"/"+fault, func(t *testing.T) {
				profile := processV2ExternalProfile("/bin/true", []any{placeholderClientExecutable}, 1000)
				profile.WiringKind = kind
				wantError := ""
				switch fault {
				case "config marshal":
					profile.SubmissionWiring["mcp_config"] = make(chan int)
					wantError = "unsupported type"
				case "argv render":
					delete(profile.SubmissionWiring, "argv")
					wantError = "argv template is required"
				case "argv empty":
					profile.SubmissionWiring["argv"] = []any{}
					wantError = "argv template is required"
				case "argv nonstring":
					profile.SubmissionWiring["argv"] = []any{1}
					wantError = "invalid submission_wiring.argv entry"
				case "argv empty command":
					profile.SubmissionWiring["argv"] = []any{""}
					wantError = "invalid submission_wiring.argv entry"
				case "unknown wiring":
					profile.WiringKind = "unknown"
					wantError = "unknown wiring kind"
				}
				schema := []byte(`{"type":"object"}`)
				result, err := RunAttemptV2(context.Background(), AttemptSpec{Profile: profile, SchemaBytes: schema, RenderedPrompt: []byte("prompt"), ServerBinary: "/bin/true", AttemptRoot: t.TempDir()})
				if err == nil || !strings.Contains(err.Error(), wantError) {
					t.Fatalf("wrong primary failure: %v", err)
				}
				if result.Process != nil || result.Outcome != "" || result.Attempt.ClientWorkDir == "" {
					t.Fatalf("error invented a process/outcome or lost custody: %#v", result)
				}
				if _, err := os.Stat(result.Attempt.ClientWorkDir); !os.IsNotExist(err) {
					t.Errorf("prepared client work survives error: %s (%v)", result.Attempt.ClientWorkDir, err)
				}
				stored, err := os.ReadFile(filepath.Join(result.Attempt.EvidenceDir, generationSchemaFileName))
				if err != nil || string(stored) != string(schema) {
					t.Errorf("prepared evidence was lost: %q, %v", stored, err)
				}
				cleanup := result.Evidence.Cleanup
				if !cleanup.RemovalAttempted || !cleanup.RemovalSucceeded || !cleanup.DirectoryAbsent || !cleanup.Clean {
					t.Errorf("local cleanup not reported: %#v", cleanup)
				}
			})
		}
	}
}

func TestCleanupObservationBoundary(t *testing.T) {
	t.Run("zero proof and nonserialization", func(t *testing.T) {
		if (CleanupObservation{}).Established() || NoLaunchCleanup("").Established() {
			t.Fatal("missing identity/observation became completion")
		}
		base, err := json.Marshal(AttemptResultV2{})
		if err != nil {
			t.Fatal(err)
		}
		withLive, err := json.Marshal(AttemptResultV2{Cleanup: NoLaunchCleanup("private-attempt"), CleanupDone: make(chan CleanupObservation)})
		if err != nil || string(base) != string(withLive) {
			t.Fatalf("live observation entered evidence: %q %v", withLive, err)
		}
		baseSpec, err := json.Marshal(AttemptSpec{})
		if err != nil {
			t.Fatal(err)
		}
		liveSpec, err := json.Marshal(AttemptSpec{FixtureBuild: func() ([]byte, error) { return nil, nil }})
		if err != nil || string(baseSpec) != string(liveSpec) {
			t.Fatalf("finite builder entered serializable spec: %q %v", liveSpec, err)
		}
	})
	t.Run("external local exit is joined by the actual owner", func(t *testing.T) {
		requireLinuxLauncherTest(t, "TestDarwinOwnedController057/normal-zero-grace (scoped join, never full graph)")
		var observed CleanupObservation
		ctx := WithCleanupBoundary(context.Background(), CleanupBoundary{Observe: func(o CleanupObservation) { observed = o }})
		result, err := RunAttemptV2(ctx, AttemptSpec{Profile: processV2ExternalProfile("/bin/true", []any{placeholderClientExecutable}, 1000), SchemaBytes: []byte(`{"type":"object"}`), ServerBinary: "/bin/true", AttemptRoot: t.TempDir()})
		if err != nil || result.Process == nil || !result.Process.Started || !result.Evidence.Cleanup.Clean || !result.Cleanup.Established() || result.Cleanup.AttemptID != result.Attempt.Nonce || observed != result.Cleanup {
			t.Fatalf("actual owner did not establish its joined client graph: %#v observed=%#v err=%v", result, observed, err)
		}
	})
	t.Run("denied fixture never invokes builder", func(t *testing.T) {
		denied := errors.New("controlled start denial")
		called := false
		ctx := WithCleanupBoundary(context.Background(), CleanupBoundary{GuardStart: func(func() error) error { return denied }})
		result, err := RunAttemptV2(ctx, AttemptSpec{Profile: processV2FixtureProfile(), SchemaBytes: []byte(`{"type":"object"}`), AttemptRoot: t.TempDir(), FixtureBuild: func() ([]byte, error) { called = true; return []byte(`{}`), nil }})
		marker, _ := ReadStartedMarker(result.Attempt.EvidenceDir, result.Attempt.Nonce)
		if !errors.Is(err, denied) || called || marker || !result.Cleanup.Established() || !result.Evidence.Cleanup.Clean {
			t.Fatalf("denied start performed fixture work: %#v called=%v marker=%v err=%v", result, called, marker, err)
		}
	})
	t.Run("marker write failure never invokes builder", func(t *testing.T) {
		called := false
		result, err := runAttemptV2(context.Background(), AttemptSpec{Profile: processV2FixtureProfile(), SchemaBytes: []byte(`{"type":"object"}`), AttemptRoot: t.TempDir(), FixtureBuild: func() ([]byte, error) { called = true; return []byte(`{}`), nil }}, func(root string, schema []byte) (Attempt, error) {
			attempt, err := PrepareAttempt(root, schema)
			if err == nil {
				err = os.Mkdir(filepath.Join(attempt.EvidenceDir, startedMarkerFileName), 0700)
			}
			return attempt, err
		})
		if err == nil || called || !result.Cleanup.Established() || !result.Evidence.Cleanup.Clean {
			t.Fatalf("failed marker started builder or lost cleanup: %#v called=%v err=%v", result, called, err)
		}
	})
	t.Run("successful start commits builder despite cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ctx = WithCleanupBoundary(ctx, CleanupBoundary{GuardStart: func(start func() error) error {
			err := start()
			cancel()
			return err
		}})
		called := false
		result, err := RunAttemptV2(ctx, AttemptSpec{Profile: processV2FixtureProfile(), SchemaBytes: []byte(`{"type":"object"}`), AttemptRoot: t.TempDir(), FixtureBuild: func() ([]byte, error) { called = true; return []byte(`{}`), nil }})
		if err != nil || !called || !result.Evidence.Marker || result.Outcome != OutcomeAccepted || !result.Cleanup.Established() {
			t.Fatalf("started fixture was abandoned: %#v called=%v err=%v", result, called, err)
		}
	})
	t.Run("builder error preserves prepared custody and primary error", func(t *testing.T) {
		primary := errors.New("controlled finite builder failure")
		result, err := RunAttemptV2(context.Background(), AttemptSpec{Profile: processV2FixtureProfile(), SchemaBytes: []byte(`{"type":"object"}`), AttemptRoot: t.TempDir(), FixtureBuild: func() ([]byte, error) { return nil, primary }})
		marker, _ := ReadStartedMarker(result.Attempt.EvidenceDir, result.Attempt.Nonce)
		if !errors.Is(err, primary) || result.Outcome != "" || !marker || !result.Cleanup.Established() || result.Process != nil || !result.Evidence.Cleanup.Clean {
			t.Fatalf("finite builder failure changed meaning or lost custody: %#v marker=%v err=%v", result, marker, err)
		}
	})
	t.Run("builders are fixture-only and exclusive before preparation", func(t *testing.T) {
		for _, profile := range []LaunchProfile{processV2FixtureProfile(), processV2ExternalProfile("/bin/true", nil, 1000)} {
			called := false
			var content []byte
			if profile.WiringKind == WiringInProcessFixture {
				content = []byte(`{}`)
			}
			result, err := runAttemptV2(context.Background(), AttemptSpec{Profile: profile, FixtureContent: content, FixtureBuild: func() ([]byte, error) { t.Fatal("invalid builder ran"); return nil, nil }}, func(string, []byte) (Attempt, error) { called = true; return Attempt{}, nil })
			if err == nil || !strings.Contains(err.Error(), "fixture builder requires exclusive in-process fixture wiring") || called || result.Attempt != (Attempt{}) {
				t.Fatalf("invalid fixture capability prepared: %#v %v", result, err)
			}
		}
	})
	t.Run("finite fixture peers overlap outside start mutex", func(t *testing.T) {
		var mu sync.Mutex
		boundary := CleanupBoundary{GuardStart: func(start func() error) error { mu.Lock(); defer mu.Unlock(); return start() }}
		ctx := WithCleanupBoundary(context.Background(), boundary)
		entered, release := make(chan struct{}, 2), make(chan struct{})
		finished := make(chan AttemptResultV2, 2)
		roots := []string{t.TempDir(), t.TempDir()}
		for _, root := range roots {
			go func(root string) {
				result, err := RunAttemptV2(ctx, AttemptSpec{Profile: processV2FixtureProfile(), SchemaBytes: []byte(`{"type":"object"}`), AttemptRoot: root, FixtureBuild: func() ([]byte, error) { entered <- struct{}{}; <-release; return []byte(`{}`), nil }})
				if err != nil {
					t.Errorf("fixture peer: %v", err)
				}
				finished <- result
			}(root)
		}
		count := 0
		for count < 2 {
			select {
			case <-entered:
				count++
			case <-time.After(time.Second):
				t.Error("fixture inference serialized under start mutex")
				count = 2
			}
		}
		close(release)
		for range 2 {
			select {
			case result := <-finished:
				if !result.Cleanup.Established() {
					t.Errorf("finite peer not joined: %#v", result)
				}
			case <-time.After(time.Second):
				t.Fatal("fixture peer failed to join")
			}
		}
	})
}

func TestPrepareAttemptPartialCleanup(t *testing.T) {
	primary := errors.New("controlled preparation failure")
	rollback := errors.New("controlled rollback failure")
	for _, fault := range []string{"root", "evidence", "client-work", "schema", "rollback"} {
		t.Run(fault, func(t *testing.T) {
			root := t.TempDir()
			sentinel := filepath.Join(root, "existing-custody")
			if err := os.WriteFile(sentinel, []byte("preserved"), 0o600); err != nil {
				t.Fatal(err)
			}
			var owned string
			mkdirAll := func(path string, mode os.FileMode) error {
				if path == root && fault == "root" {
					return primary
				}
				if err := os.MkdirAll(path, mode); err != nil {
					return err
				}
				if path != root {
					owned = filepath.Dir(path)
				}
				if filepath.Base(path) == fault {
					return primary
				}
				return nil
			}
			writeFile := func(path string, data []byte, mode os.FileMode) error {
				if err := os.WriteFile(path, data, mode); err != nil {
					return err
				}
				return primary // Includes a real partially materialized schema.
			}
			removals := 0
			removeAll := func(path string) error {
				removals++
				if path != owned || filepath.Dir(path) != root || !strings.HasPrefix(filepath.Base(path), "attempt-") {
					t.Fatalf("rollback escaped exclusively owned parent: %q", path)
				}
				if fault == "rollback" {
					return rollback
				}
				return os.RemoveAll(path)
			}
			attempt, err := prepareAttempt(root, []byte(`{"type":"object"}`), mkdirAll, writeFile, removeAll)
			if !errors.Is(err, primary) || attempt != (Attempt{}) {
				t.Fatalf("failure lost its identity or returned prepared custody: %#v %v", attempt, err)
			}
			if fault == "rollback" {
				if !errors.Is(err, rollback) || !strings.Contains(err.Error(), owned) {
					t.Fatalf("rollback failure/custody omitted: %v", err)
				}
			} else if owned != "" {
				if _, statErr := os.Stat(owned); !os.IsNotExist(statErr) {
					t.Errorf("partial preparation survives: %q %v", owned, statErr)
				}
			}
			wantRemovals := 1
			if fault == "root" {
				wantRemovals = 0
			}
			if removals != wantRemovals {
				t.Errorf("rollback count = %d, want %d", removals, wantRemovals)
			}
			data, readErr := os.ReadFile(sentinel)
			if readErr != nil || string(data) != "preserved" {
				t.Errorf("preexisting custody changed: %q %v", data, readErr)
			}
		})
	}
	t.Run("relative root has no effects", func(t *testing.T) {
		called := false
		attempt, err := prepareAttempt("relative", nil, func(string, os.FileMode) error { called = true; return nil }, os.WriteFile, os.RemoveAll)
		if err == nil || called || attempt != (Attempt{}) {
			t.Fatalf("relative-root refusal = %#v %v called=%v", attempt, err, called)
		}
	})
	t.Run("success retains exact schema and private modes", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "new-root")
		schema := []byte(`{"type":"object"}`)
		attempt, err := PrepareAttempt(root, schema)
		if err != nil {
			t.Fatal(err)
		}
		if len(attempt.Nonce) != 32 || filepath.Base(filepath.Dir(attempt.EvidenceDir)) != "attempt-"+attempt.Nonce || attempt.GenerationSchemaSHA256 != digestHex(schema) {
			t.Fatalf("prepared identity changed: %#v", attempt)
		}
		for _, path := range []string{filepath.Dir(attempt.EvidenceDir), attempt.EvidenceDir, attempt.ClientWorkDir} {
			info, err := os.Stat(path)
			if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
				t.Fatalf("private directory %q: %v %v", path, info, err)
			}
		}
		stored, err := os.ReadFile(attempt.GenerationSchemaPath)
		if err != nil || string(stored) != string(schema) {
			t.Fatalf("schema changed: %q %v", stored, err)
		}
		info, err := os.Stat(attempt.GenerationSchemaPath)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("private schema mode: %v %v", info, err)
		}
	})
}

func TestRunAttemptV2PreparedCleanupFaults(t *testing.T) {
	for _, fault := range []string{"fixture marker", "fixture submission", "prompt write", "config write", "identity read"} {
		t.Run(fault, func(t *testing.T) {
			if fault == "prompt write" || fault == "config write" {
				requireLinuxLauncherTest(t, "TestDarwinCatalogPreparationFaults057")
			}
			root := t.TempDir()
			profile := processV2ExternalProfile("/bin/true", []any{placeholderClientExecutable}, 1000)
			spec := AttemptSpec{Profile: profile, SchemaBytes: []byte(`{"type":"object"}`), RenderedPrompt: []byte("prompt"), ServerBinary: "/bin/true", AttemptRoot: root}
			if strings.HasPrefix(fault, "fixture ") {
				spec.Profile = processV2FixtureProfile()
			}
			if fault == "fixture submission" {
				spec.FixtureContent = make([]byte, maxSubmissionBytes+1)
			}
			if fault == "identity read" {
				if os.Geteuid() == 0 {
					t.Skip("root bypasses the execute-only file's read restriction")
				}
				client := filepath.Join(root, "execute-only-client")
				if err := os.WriteFile(client, []byte("#!/bin/sh\nexit 0\n"), 0o111); err != nil {
					t.Fatal(err)
				}
				spec.Profile.ClientExecutablePath = client
			}
			prepare := func(root string, schema []byte) (Attempt, error) {
				attempt, err := PrepareAttempt(root, schema)
				if err != nil {
					return attempt, err
				}
				var blocked string
				switch fault {
				case "fixture marker":
					blocked = filepath.Join(attempt.EvidenceDir, startedMarkerFileName)
				case "prompt write":
					blocked = filepath.Join(attempt.ClientWorkDir, promptFileName)
				case "config write":
					blocked = filepath.Join(attempt.ClientWorkDir, mcpConfigFileName)
				}
				if blocked != "" {
					if err := os.Mkdir(blocked, 0o700); err != nil {
						t.Fatal(err)
					}
				}
				return attempt, nil
			}
			result, err := runAttemptV2(context.Background(), spec, prepare)
			if fault == "identity read" {
				if err != nil || result.Outcome != OutcomeLaunchRefused {
					t.Fatalf("identity failure changed precedence: %#v %v", result, err)
				}
			} else if err == nil || result.Outcome != "" {
				t.Fatalf("missing original local failure or invented outcome: %#v %v", result, err)
			}
			if result.Process != nil || result.RenderedArgv != nil {
				t.Fatalf("post-preparation failure reached launch: %#v", result)
			}
			cleanup := result.Evidence.Cleanup
			if !cleanup.RemovalAttempted || !cleanup.RemovalSucceeded || !cleanup.DirectoryAbsent || !cleanup.Clean {
				t.Errorf("cleanup failed: %#v", cleanup)
			}
			stored, readErr := os.ReadFile(result.Attempt.GenerationSchemaPath)
			if readErr != nil || string(stored) != string(spec.SchemaBytes) {
				t.Errorf("evidence custody changed: %q %v", stored, readErr)
			}
		})
	}
	t.Run("pre-cancelled V2 preserves cancellation outcome", func(t *testing.T) {
		requireLinuxLauncherTest(t, "TestDarwinCatalogPreparationFaults057/pre-cancelled")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		root := t.TempDir()
		marker := filepath.Join(root, "launched")
		profile := processV2ExternalProfile("/bin/sh", []any{placeholderClientExecutable, "-c", `echo launched > "$1"`, "controlled-client", marker}, 1000)
		result, err := RunAttemptV2(ctx, AttemptSpec{Profile: profile, SchemaBytes: []byte(`{"type":"object"}`), ServerBinary: "/bin/true", AttemptRoot: root})
		if err != nil || result.Outcome != OutcomeTimeLimitExceeded || result.Evidence.Outcome != OutcomeTimeLimitExceeded || result.Process != nil || result.Evidence.Marker || result.Evidence.Submission.RecordState != RecordAbsent || !result.Evidence.Cleanup.Clean {
			t.Fatalf("pre-cancelled V2 altered outcome or invented launch: %#v %v", result, err)
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatalf("pre-cancelled client performed work: %v", err)
		}
		if _, err := os.Stat(result.Attempt.GenerationSchemaPath); err != nil {
			t.Fatalf("pre-cancelled attempt lost evidence: %v", err)
		}
	})
	t.Run("preparation failure never owns work", func(t *testing.T) {
		primary := errors.New("prepare failed")
		result, err := runAttemptV2(context.Background(), AttemptSpec{Profile: processV2FixtureProfile()}, func(string, []byte) (Attempt, error) { return Attempt{}, primary })
		if !errors.Is(err, primary) || result.Attempt != (Attempt{}) || result.Process != nil || result.Evidence.Cleanup.RemovalAttempted {
			t.Fatalf("preparation failure invented custody: %#v %v", result, err)
		}
	})
	t.Run("input refusals do not prepare", func(t *testing.T) {
		for _, spec := range []AttemptSpec{
			{Profile: processV2ExternalProfile("/bin/true", nil, 1000)},
			{Profile: processV2ExternalProfile("/bin/true", nil, 1000), ServerBinary: "/bin/true", FixtureContent: []byte(`{}`)},
		} {
			called := false
			result, err := runAttemptV2(context.Background(), spec, func(string, []byte) (Attempt, error) { called = true; return Attempt{}, nil })
			if err == nil || called || result.Attempt != (Attempt{}) || result.Process != nil || result.Evidence.Cleanup.RemovalAttempted {
				t.Fatalf("input refusal prepared custody: %#v %v called=%v", result, err, called)
			}
		}
	})
}
