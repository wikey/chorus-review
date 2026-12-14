//go:build linux

package inference

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

type failedNativeWriter struct{ err error }

func (w failedNativeWriter) Write([]byte) (int, error) { return 0, w.err }

func TestNativeOwnedStartAndNoStart(t *testing.T) {
	work := t.TempDir()
	limits := Limits{TimeoutMS: 1500, TermGraceMS: 0}
	started, err := runNativeOwned(context.Background(), []string{"/bin/sh", "-c", "printf native-output; exit 7"}, work, limits, []byte("request"), 128, 128, "native-start", "client")
	if err != nil || started.start != ownerKnownStarted || !started.process.Started || started.process.ExitCode == nil || *started.process.ExitCode != 7 || !started.complete || string(started.process.Stdout) != "native-output" {
		t.Fatalf("known start not faithfully joined: err=%v result=%+v", err, started)
	}
	missing, err := runNativeOwned(context.Background(), []string{"/not/a/selected/client"}, work, limits, nil, 128, 128, "native-no-start", "client")
	if err != nil || missing.start != ownerKnownNoStart || missing.process.Started || !missing.complete {
		t.Fatalf("known no-start did not join owner and streams: err=%v result=%+v", err, missing)
	}
}

func TestNativeOwnedInputEPIPEAndSignalStatus(t *testing.T) {
	payload := make([]byte, 2<<20)
	result, err := runNativeOwned(context.Background(), []string{"/bin/true"}, t.TempDir(), Limits{TimeoutMS: 1500, TermGraceMS: 0}, payload, 64, 64, "native-input", "client")
	if err != nil || result.start != ownerKnownStarted || !result.process.Started || result.process.ExitCode == nil || *result.process.ExitCode != 0 || !result.complete {
		t.Fatalf("early stdin EPIPE lost physical completion: err=%v result=%+v", err, result)
	}
	signaled, err := runNativeOwned(context.Background(), []string{"/bin/sh", "-c", "kill -TERM $$"}, t.TempDir(), Limits{TimeoutMS: 1500, TermGraceMS: 0}, nil, 64, 64, "native-signal", "client")
	if err != nil || signaled.start != ownerKnownStarted || !signaled.process.Started || signaled.process.ExitSignal != "terminated" || !signaled.complete {
		t.Fatalf("selected client signal status was not retained: err=%v result=%+v", err, signaled)
	}
}

func TestNativeOwnedCancellationBeforeExecutionBound(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ops := nativeIOOps{afterStart: func(state ownerStartKnowledge) {
		if state != ownerKnownStarted {
			t.Errorf("start state=%v", state)
		}
		cancel()
	}}
	result, err := runNativeOwnedWithIO(ctx, []string{"/bin/sleep", "4"}, t.TempDir(), Limits{TimeoutMS: 3000, TermGraceMS: 0}, nil, 64, 64, "native-cancel", "client", ops)
	if err != nil || result.start != ownerKnownStarted || !result.process.Started || !result.process.TimeLimitExceeded || result.process.ElapsedMS >= 3000 {
		t.Fatalf("cooperative cancellation lost start/clock facts: err=%v result=%+v", err, result)
	}
}

func TestNativeOwnedSeparatelyRetainedStdoutWriterIsNotEOF(t *testing.T) {
	var retained *os.File
	ops := nativeIOOps{beforeStart: func(files [3]*os.File) error {
		fd, err := syscall.Dup(int(files[1].Fd()))
		if err != nil {
			return err
		}
		syscall.CloseOnExec(fd)
		retained = os.NewFile(uintptr(fd), "parent-retained-stdout")
		return nil
	}}
	defer func() {
		if retained != nil {
			_ = retained.Close()
		}
	}()
	result, err := runNativeOwnedWithIO(context.Background(), []string{"/bin/true"}, t.TempDir(), Limits{TimeoutMS: 900, TermGraceMS: 0}, nil, 64, 64, "native-held-writer", "client", ops)
	if err != nil || result.start != ownerKnownStarted || !result.process.Started || result.complete || result.boundary == "" {
		t.Fatalf("separately retained writer was promoted to EOF: err=%v result=%+v", err, result)
	}
}

func TestNativeOwnedCloseAndOutputIOFailuresRemainUnknown(t *testing.T) {
	var closeTarget *os.File
	closeFailure := errors.New("injected endpoint close failure")
	closeOps := nativeIOOps{beforeStart: func(files [3]*os.File) error { closeTarget = files[1]; return nil }, close: func(file *os.File) error {
		err := file.Close()
		if file == closeTarget {
			return errors.Join(err, closeFailure)
		}
		return err
	}}
	closed, err := runNativeOwnedWithIO(context.Background(), []string{"/bin/true"}, t.TempDir(), Limits{TimeoutMS: 1200, TermGraceMS: 0}, nil, 64, 64, "native-close-error", "client", closeOps)
	if err != nil || closed.start != ownerKnownStarted || closed.complete || closed.boundary == "" {
		t.Fatalf("endpoint close error did not remain unknown: err=%v result=%+v", err, closed)
	}
	writeFailure := errors.New("injected output write failure")
	writeOps := nativeIOOps{wrapWriter: func(index int, dst io.Writer) io.Writer {
		if index == 0 {
			return failedNativeWriter{err: writeFailure}
		}
		return dst
	}}
	written, err := runNativeOwnedWithIO(context.Background(), []string{"/bin/sh", "-c", "printf output"}, t.TempDir(), Limits{TimeoutMS: 1200, TermGraceMS: 0}, nil, 64, 64, "native-output-error", "client", writeOps)
	if err != nil || written.start != ownerKnownStarted || written.complete || written.boundary == "" {
		t.Fatalf("early output error did not remain unknown: err=%v result=%+v", err, written)
	}
}

func TestNativeOwnedLostStartAckRemainsUnknown(t *testing.T) {
	dropped := false
	ops := nativeIOOps{dropFrame: func(frame ownerFrame) bool {
		if !dropped && frame.Kind == "STARTED" {
			dropped = true
			return true
		}
		return false
	}}
	result, err := runNativeOwnedWithIO(context.Background(), []string{"/bin/true"}, t.TempDir(), Limits{TimeoutMS: 1500, TermGraceMS: 0}, nil, 64, 64, "native-lost-ack", "client", ops)
	var uncertain *NativeStartUncertainError
	if !dropped || !errors.As(err, &uncertain) || result.start != ownerStartUnknown || result.process.Started || result.complete {
		t.Fatalf("lost STARTED ack was promoted: err=%v result=%+v dropped=%v", err, result, dropped)
	}
}

func TestNativeNoStartRequiresAllPhysicalFacts(t *testing.T) {
	observation := nativeAttemptCleanup("attempt", "client", true, true, false, false, true, true, "owner stream join missing")
	if observation.State != CleanupUnknown || observation.Reason == "client_not_launched" {
		t.Fatalf("known no-start bypassed incomplete ownership: %+v", observation)
	}
	noOperation := nativeAttemptCleanup("attempt", "client", false, true, false, false, false, true, "")
	if !noOperation.Established() || noOperation.Reason != "client_not_launched" {
		t.Fatalf("source-supported prelaunch no-op changed: %+v", noOperation)
	}
}

func TestNativeUncertainStartPreservesCanonicalAdmission(t *testing.T) {
	schema := []byte(`{"type":"object"}`)
	controls := map[string]any{}
	profile := LaunchProfile{ClientRef: "native-semantic-preservation", WiringKind: WiringMCPStdio, ClientExecutablePath: "/bin/true", ClientDeclaredControls: &controls, SubmissionWiring: map[string]any{
		"argv":       []any{"{client_executable}"},
		"mcp_config": map[string]any{"mcpServers": map[string]any{"chorus": map[string]any{"command": "{server_binary}", "args": []any{"mcp-submit", "{evidence_dir}", "{nonce}", "{schema_sha256}", "{lifetime_ms}"}}}},
	}, Limits: Limits{TimeoutMS: 1000, TermGraceMS: 0, MaxStdoutBytes: 256, MaxStderrBytes: 256}, ClientOptions: map[string]string{}}
	result, err := runAttemptV2WithNative(context.Background(), AttemptSpec{Profile: profile, SchemaBytes: schema, RenderedPrompt: []byte("prompt"), ServerBinary: "/bin/true", AttemptRoot: t.TempDir()}, PrepareAttempt, func(_ context.Context, _ []string, workDir string, _ Limits, _ []byte, _, _ int, attemptID, clientRef string) (nativeLaunchResult, error) {
		evidenceDir := filepath.Join(filepath.Dir(workDir), "evidence")
		if err := WriteStartedMarker(evidenceDir, attemptID, MCPProtocolRevision, true); err != nil {
			return nativeLaunchResult{}, err
		}
		if _, err := WriteSubmission(evidenceDir, attemptID, digestHex(schema), schema, []byte(`{}`), WriterControlledFixture, time.Now().UnixNano()); err != nil {
			return nativeLaunchResult{}, err
		}
		return nativeLaunchResult{start: ownerStartUnknown, operationBound: time.Now().Add(time.Second)}, &NativeStartUncertainError{Observation: CleanupObservation{State: CleanupUnknown, AttemptID: attemptID, ClientRef: clientRef, Reason: "external_client_start_uncertain"}}
	})
	if err != nil {
		t.Fatalf("physical uncertainty escaped as an error and hid semantic result: %v", err)
	}
	if result.Admitted.AdmissionResult != AdmissionAccepted || string(result.Admitted.Content) != `{}` || result.Outcome != OutcomeAccepted {
		t.Fatalf("canonical admitted value was lost under physical uncertainty: admitted=%+v outcome=%q", result.Admitted, result.Outcome)
	}
	if result.Cleanup.State != CleanupUnknown || result.Cleanup.Established() || result.Cleanup.Reason == "client_not_launched" {
		t.Fatalf("uncertain start was represented as clean: %+v", result.Cleanup)
	}
}
