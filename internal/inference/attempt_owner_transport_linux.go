//go:build linux

package inference

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	ownerTransportMode = "helper"
	ownerFrameLimit    = 64 << 10
)

type ownerInvocation struct {
	AttemptNonce string   `json:"attempt_nonce"`
	ClientRef    string   `json:"client_ref"`
	Executable   string   `json:"executable"`
	Argv         []string `json:"argv"`
	WorkDir      string   `json:"work_dir"`
}

type ownerFrame struct {
	Kind           string `json:"kind"`
	Sequence       uint64 `json:"sequence"`
	AttemptNonce   string `json:"attempt_nonce"`
	ClientRef      string `json:"client_ref"`
	RequestSHA256  string `json:"request_sha256"`
	InvocationSize int64  `json:"invocation_size,omitempty"`
	ExecutionNS    int64  `json:"execution_deadline_mono_ns,omitempty"`
	OperationNS    int64  `json:"operation_deadline_mono_ns,omitempty"`
	GraceNS        int64  `json:"term_grace_ns,omitempty"`
	Started        *bool  `json:"started,omitempty"`
	ExitCode       *int   `json:"exit_code,omitempty"`
	ExitSignal     string `json:"exit_signal,omitempty"`
	Closed         *bool  `json:"lineage_closed,omitempty"`
	Boundary       string `json:"missing_boundary,omitempty"`
	ObservedNS     int64  `json:"observed_mono_ns,omitempty"`
	Diagnostic     string `json:"start_diagnostic,omitempty"`
	ControlValid   *bool  `json:"control_valid,omitempty"`
}

type attemptOwnerResult struct {
	StartKnown           ownerStartKnowledge
	StartDiagnostic      string
	StartObservedAt      time.Time
	ProcessStatusKnown   bool
	ExitCode             *int
	ExitSignal           string
	LineageClosed        bool
	ProtocolSealed       bool
	ProtocolValid        bool
	HelperJoined         bool
	WithinBound          bool
	HelperExitCode       *int
	FinalObservedAt      time.Time
	EOFObservedAt        time.Time
	HelperWaitObservedAt time.Time
	Boundary             string
}

// EstablishedComplete requires independent start, lineage, protocol, helper,
// and deadline facts. LineageClosed alone is never a completion receipt.
func (r attemptOwnerResult) EstablishedComplete() bool {
	return r.StartKnown != ownerStartUnknown && r.LineageClosed && r.ProtocolSealed && r.ProtocolValid && r.HelperJoined && r.WithinBound && (r.StartKnown != ownerKnownStarted || r.ProcessStatusKnown)
}

type preparedAttemptOwner struct {
	mu                      sync.Mutex
	writeMu                 sync.Mutex
	finishMu                sync.Mutex
	conn                    *net.UnixConn
	helper                  *os.Process
	inv                     ownerInvocation
	digest                  string
	executionBound          time.Time
	operationBound          time.Time
	executionNS             int64
	operationNS             int64
	sequenceOut             uint64
	sequenceIn              uint64
	state                   ownerStartKnowledge
	startSent               bool
	cancelSent              bool
	sealSent                bool
	protocolValid           bool
	startDiagnostic         string
	clientStatus            *ownerFrame
	observationsWithinBound bool
	startObservedAt         time.Time
	finalObservedAt         time.Time
	eofObservedAt           time.Time
	helperWaitObservedAt    time.Time
	final                   *ownerFrame
	pending                 *ownerFrame
	finalReceived           bool
	waitOnce                sync.Once
	waitDone                chan struct{}
	waitState               *os.ProcessState
	waitErr                 error
	controlLost             bool
	dropFrame               func(ownerFrame) bool
}

func validateOwnerInvocation(inv ownerInvocation) error {
	if inv.AttemptNonce == "" || inv.ClientRef == "" || inv.Executable == "" || !filepath.IsAbs(inv.Executable) || !filepath.IsAbs(inv.WorkDir) || len(inv.Argv) == 0 || inv.Argv[0] == "" {
		return errors.New("incomplete selected-client invocation identity")
	}
	if bytes.IndexByte([]byte(inv.AttemptNonce), 0) >= 0 || bytes.IndexByte([]byte(inv.ClientRef), 0) >= 0 || bytes.IndexByte([]byte(inv.Executable), 0) >= 0 || bytes.IndexByte([]byte(inv.WorkDir), 0) >= 0 {
		return errors.New("selected-client invocation contains a NUL byte")
	}
	for _, item := range inv.Argv {
		if bytes.IndexByte([]byte(item), 0) >= 0 {
			return errors.New("selected-client argument contains a NUL byte")
		}
	}
	return nil
}

func ownerInvocationDigest(inv ownerInvocation) (string, error) {
	b, err := json.Marshal(inv)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// Linux limits argv+environment bytes by the smaller of one quarter of the
// stack limit and the kernel's 6 MiB ceiling. JSON escaping needs at most six
// bytes per input byte. This bounds transient transfer without narrowing exec.
func maxPreparedInvocationBytes() int64 {
	budget := int64(6 << 20)
	var stack unix.Rlimit
	if unix.Getrlimit(unix.RLIMIT_STACK, &stack) == nil && stack.Cur != unix.RLIM_INFINITY {
		candidate := int64(stack.Cur / 4)
		minimum := int64(32 * os.Getpagesize())
		if candidate < minimum {
			candidate = minimum
		}
		if candidate < budget {
			budget = candidate
		}
	}
	return budget*6 + (64 << 10)
}

func prepareInvocationFile(inv ownerInvocation) (*os.File, int64, string, error) {
	payload, err := json.Marshal(inv)
	if err != nil {
		return nil, 0, "", err
	}
	if int64(len(payload)) > maxPreparedInvocationBytes() {
		return nil, 0, "", errors.New("prepared invocation exceeds Linux exec-derived transfer bound")
	}
	writer, err := os.CreateTemp(inv.WorkDir, ".chorus-attempt-owner-*")
	if err != nil {
		return nil, 0, "", err
	}
	name := writer.Name()
	cleanup := func() { _ = writer.Close(); _ = os.Remove(name) }
	if err := writer.Chmod(0o600); err != nil {
		cleanup()
		return nil, 0, "", err
	}
	reader, err := os.Open(name)
	if err != nil {
		cleanup()
		return nil, 0, "", err
	}
	// The prepared bytes exist only in the unlinked inode. Both descriptors
	// stay reserved until the writer closes, and no durability sync is needed.
	if err := os.Remove(name); err != nil {
		reader.Close()
		cleanup()
		return nil, 0, "", err
	}
	if _, err := writer.Write(payload); err != nil {
		reader.Close()
		cleanup()
		return nil, 0, "", err
	}
	if err := writer.Close(); err != nil {
		reader.Close()
		_ = os.Remove(name)
		return nil, 0, "", err
	}
	info, err := reader.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		reader.Close()
		_ = os.Remove(name)
		if err != nil {
			return nil, 0, "", err
		}
		return nil, 0, "", errors.New("prepared invocation is not a private regular file")
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || stat.Nlink != 0 {
		reader.Close()
		return nil, 0, "", errors.New("prepared invocation was not unlinked")
	}
	sum := sha256.Sum256(payload)
	return reader, int64(len(payload)), hex.EncodeToString(sum[:]), nil
}

func monotonicNowNS() (int64, error) {
	var ts unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_MONOTONIC, &ts); err != nil {
		return 0, err
	}
	return ts.Sec*1_000_000_000 + ts.Nsec, nil
}

// monoDeadline conservatively maps a Go deadline into CLOCK_MONOTONIC. Sampling
// time.Now before the syscall subtracts the conversion latency rather than
// extending the caller's bound.
func monoDeadline(deadline time.Time) (int64, error) {
	sample := time.Now()
	delta := deadline.Sub(sample)
	mono, err := monotonicNowNS()
	if err != nil {
		return 0, err
	}
	spent := time.Since(sample)
	delta -= spent
	if delta <= 0 {
		return 0, errors.New("fixed operation bound expired before helper startup")
	}
	return mono + delta.Nanoseconds(), nil
}

func localDeadlineFromMono(target int64) (time.Time, error) {
	sample := time.Now()
	mono, err := monotonicNowNS()
	if err != nil {
		return time.Time{}, err
	}
	delta := time.Duration(target - mono)
	if delta <= 0 {
		return time.Time{}, errors.New("private helper operation bound already expired")
	}
	// sample precedes CLOCK_MONOTONIC, so this is conservatively early.
	return sample.Add(delta), nil
}

func newSeqpacketPair() (*os.File, *os.File, error) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	return os.NewFile(uintptr(fds[0]), "attempt-owner-parent-control"), os.NewFile(uintptr(fds[1]), "attempt-owner-helper-control"), nil
}

func asUnixConn(file *os.File) (*net.UnixConn, error) {
	conn, err := net.FileConn(file)
	if err != nil {
		return nil, err
	}
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		conn.Close()
		return nil, errors.New("private control socket is not a Unix packet connection")
	}
	return unixConn, nil
}

func prepareAttemptOwner(ctx context.Context, inv ownerInvocation, clientFiles [3]*os.File, executionBound, operationBound time.Time, termGrace time.Duration) (*preparedAttemptOwner, error) {
	if err := validateOwnerInvocation(inv); err != nil {
		return nil, err
	}
	for _, f := range clientFiles {
		if f == nil {
			return nil, errors.New("all selected-client stdio files are required")
		}
	}
	if !executionBound.After(time.Now()) || !operationBound.After(time.Now()) || termGrace < 0 {
		return nil, errors.New("invalid fixed execution/operation bounds")
	}
	operationNS, err := monoDeadline(operationBound)
	if err != nil {
		return nil, err
	}
	executionNS, err := monoDeadline(executionBound)
	if err != nil {
		return nil, err
	}
	digest, err := ownerInvocationDigest(inv)
	if err != nil {
		return nil, err
	}
	if executionNS <= 0 || operationNS <= 0 {
		return nil, errors.New("converted monotonic bounds are invalid")
	}
	invocationFile, invocationSize, invocationDigest, err := prepareInvocationFile(inv)
	if err != nil {
		return nil, err
	}
	defer invocationFile.Close()
	if !executionBound.After(time.Now()) || !operationBound.After(time.Now()) {
		return nil, errors.New("fixed bounds expired while preparing private invocation")
	}
	if invocationDigest != digest {
		return nil, errors.New("prepared invocation digest changed")
	}
	prepare := ownerFrame{Kind: "PREPARE", Sequence: 1, AttemptNonce: inv.AttemptNonce, ClientRef: inv.ClientRef, RequestSHA256: digest, InvocationSize: invocationSize, ExecutionNS: executionNS, OperationNS: operationNS, GraceNS: termGrace.Nanoseconds()}
	prepareBytes, err := json.Marshal(prepare)
	if err != nil {
		return nil, err
	}
	if len(prepareBytes) > ownerFrameLimit {
		return nil, errors.New("private PREPARE exceeds packet bound")
	}
	parentFile, helperFile, err := newSeqpacketPair()
	if err != nil {
		return nil, err
	}
	parentConn, err := asUnixConn(parentFile)
	if err != nil {
		parentFile.Close()
		helperFile.Close()
		return nil, err
	}
	parentFile.Close()
	nullIn, err := os.OpenFile(os.DevNull, os.O_RDONLY, 0)
	if err != nil {
		parentConn.Close()
		helperFile.Close()
		return nil, err
	}
	nullOut, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		nullIn.Close()
		parentConn.Close()
		helperFile.Close()
		return nil, err
	}
	nullErr, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		nullIn.Close()
		nullOut.Close()
		parentConn.Close()
		helperFile.Close()
		return nil, err
	}
	helperExe, err := os.Executable()
	if err != nil {
		nullIn.Close()
		nullOut.Close()
		nullErr.Close()
		parentConn.Close()
		helperFile.Close()
		return nil, err
	}
	// The helper must not share the controller's foreground group. Cleanup signals
	// target individually owned child PIDs, never a borrowed process group.
	proc, err := os.StartProcess(helperExe, []string{helperExe, attemptOwnerPrivateMode, ownerTransportMode, strconv.FormatInt(operationNS, 10)}, &os.ProcAttr{
		Dir: "/", Env: nil, Files: []*os.File{nullIn, nullOut, nullErr, helperFile, clientFiles[0], clientFiles[1], clientFiles[2], invocationFile}, Sys: &syscall.SysProcAttr{Setpgid: true},
	})
	nullIn.Close()
	nullOut.Close()
	nullErr.Close()
	helperFile.Close()
	if err != nil {
		parentConn.Close()
		return nil, err
	}
	p := &preparedAttemptOwner{conn: parentConn, helper: proc, inv: inv, digest: digest, executionBound: executionBound, operationBound: operationBound, executionNS: executionNS, operationNS: operationNS, sequenceOut: 0, sequenceIn: 0, state: ownerStartUnknown, protocolValid: true, observationsWithinBound: true, waitDone: make(chan struct{})}
	p.startHelperWait()
	if err := p.send(prepare); err != nil {
		p.controlLost = true
		return p, fmt.Errorf("send private PREPARE: %w", err)
	}
	frame, err := p.receiveUntil(ctx, operationBound)
	if errors.Is(err, context.Canceled) {
		// Cancellation forbids START but does not lose this control socket.
		// Consume READY before the ordinary no-start terminal exchange, using
		// the original bound rather than the canceled caller as a read limit.
		if cancelErr := p.Cancel(); cancelErr != nil {
			p.controlLost = true
			return p, fmt.Errorf("cancel private preparation: %w", cancelErr)
		}
		frame, err = p.receiveUntil(nil, operationBound)
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			_ = p.Cancel()
		}
		p.controlLost = true
		return p, fmt.Errorf("private helper readiness unknown: %w", err)
	}
	if err := p.accept(frame, "READY"); err != nil {
		p.controlLost = true
		return p, err
	}
	return p, nil
}

func validateResponseFrame(f ownerFrame, expected string) error {
	if f.InvocationSize != 0 || f.ExecutionNS != 0 || f.OperationNS != 0 || f.GraceNS != 0 {
		return errors.New("unexpected private response payload")
	}
	switch expected {
	case "READY":
		if f.Started != nil || f.ExitCode != nil || f.ExitSignal != "" || f.Closed != nil || f.Boundary != "" || f.Diagnostic != "" || f.ObservedNS != 0 || f.ControlValid != nil {
			return errors.New("invalid READY fields")
		}
	case "STARTED":
		if f.Started == nil || !*f.Started || f.ExitCode != nil || f.ExitSignal != "" || f.Closed != nil || f.Boundary != "" || f.ControlValid != nil || f.ObservedNS != 0 {
			return errors.New("invalid STARTED fields")
		}
	case "NO_START":
		if f.Started == nil || *f.Started || f.ExitCode != nil || f.ExitSignal != "" || f.Closed != nil || f.Boundary != "" || f.ControlValid != nil || f.ObservedNS != 0 {
			return errors.New("invalid NO_START fields")
		}
	case "CLIENT_STATUS":
		if f.Started == nil || !*f.Started || f.Closed != nil || f.ControlValid != nil || f.ObservedNS <= 0 || f.Boundary != "" || f.Diagnostic != "" || (f.ExitCode == nil) == (f.ExitSignal == "") {
			return errors.New("invalid CLIENT_STATUS fields")
		}
	case "SEAL_PROPOSE":
		if f.Started == nil || f.Closed == nil || f.ControlValid != nil || f.ObservedNS <= 0 || f.ExitCode != nil || f.ExitSignal != "" {
			return errors.New("invalid SEAL_PROPOSE fields")
		}
	case "FINAL":
		if f.Started == nil || f.Closed == nil || f.ControlValid == nil || f.ObservedNS <= 0 || (*f.Started == false && (f.ExitCode != nil || f.ExitSignal != "")) || (f.ExitCode != nil && f.ExitSignal != "") {
			return errors.New("invalid FINAL fields")
		}
	default:
		return errors.New("unexpected private response kind")
	}
	return nil
}

func (p *preparedAttemptOwner) startHelperWait() {
	p.waitOnce.Do(func() {
		go func() {
			state, err := p.helper.Wait()
			observed := time.Now()
			p.mu.Lock()
			p.waitState, p.waitErr, p.helperWaitObservedAt = state, err, observed
			p.mu.Unlock()
			close(p.waitDone)
		}()
	})
}

func (p *preparedAttemptOwner) identity(frame *ownerFrame) error {
	if frame.AttemptNonce != p.inv.AttemptNonce || frame.ClientRef != p.inv.ClientRef || frame.RequestSHA256 != p.digest {
		return errors.New("private control identity mismatch")
	}
	return nil
}

func (p *preparedAttemptOwner) send(frame ownerFrame) error {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	return p.sendLocked(frame)
}

func (p *preparedAttemptOwner) sendLocked(frame ownerFrame) error {
	_ = p.conn.SetWriteDeadline(p.operationBound)
	p.mu.Lock()
	p.sequenceOut++
	frame.Sequence = p.sequenceOut
	p.mu.Unlock()
	frame.AttemptNonce, frame.ClientRef, frame.RequestSHA256 = p.inv.AttemptNonce, p.inv.ClientRef, p.digest
	return writeOwnerFrame(p.conn, frame)
}

func (p *preparedAttemptOwner) accept(frame ownerFrame, expected string) error {
	if err := p.identity(&frame); err != nil {
		return err
	}
	if err := validateResponseFrame(frame, expected); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if frame.Sequence != p.sequenceIn+1 {
		return fmt.Errorf("private control sequence mismatch: got %d want %d", frame.Sequence, p.sequenceIn+1)
	}
	p.sequenceIn = frame.Sequence
	if frame.Kind != expected {
		return fmt.Errorf("private control state mismatch: got %s want %s", frame.Kind, expected)
	}
	return nil
}

func (p *preparedAttemptOwner) Start(ctx context.Context) ownerStartKnowledge {
	p.writeMu.Lock()
	p.mu.Lock()
	if p.finalReceived || p.controlLost || p.startSent || p.state != ownerStartUnknown {
		p.mu.Unlock()
		p.writeMu.Unlock()
		return ownerStartUnknown
	}
	if p.cancelSent {
		p.mu.Unlock()
		p.writeMu.Unlock()
		return p.awaitStartAck(false)
	}
	preCancelled := !time.Now().Before(p.executionBound) || !time.Now().Before(p.operationBound)
	if ctx != nil {
		select {
		case <-ctx.Done():
			preCancelled = true
		default:
		}
	}
	if preCancelled {
		p.mu.Unlock()
		p.writeMu.Unlock()
		if p.Cancel() != nil {
			p.markUnknown()
			return ownerStartUnknown
		}
		return p.awaitStartAck(false)
	}
	p.startSent = true
	p.mu.Unlock()
	sendErr := p.sendLocked(ownerFrame{Kind: "START"})
	p.writeMu.Unlock()
	if sendErr != nil {
		p.markUnknown()
		return ownerStartUnknown
	}
	for {
		frame, err := p.receiveUntil(ctx, p.operationBound)
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			_ = p.Cancel()
			ctx = nil
			continue
		}
		if err != nil {
			_ = p.Cancel()
			p.markUnknown()
			return ownerStartUnknown
		}
		if frame.Kind != "STARTED" && frame.Kind != "NO_START" {
			p.mu.Lock()
			copy := frame
			p.pending = &copy
			p.mu.Unlock()
			_ = p.Cancel()
			p.markUnknown()
			return ownerStartUnknown
		}
		if err := p.accept(frame, frame.Kind); err != nil {
			_ = p.Cancel()
			p.markUnknown()
			return ownerStartUnknown
		}
		p.mu.Lock()
		if frame.Kind == "STARTED" {
			p.state = ownerKnownStarted
		} else {
			p.state = ownerKnownNoStart
		}
		p.startDiagnostic = frame.Diagnostic
		p.startObservedAt = time.Now()
		state := p.state
		p.mu.Unlock()
		return state
	}
}

func (p *preparedAttemptOwner) awaitStartAck(allowStarted bool) ownerStartKnowledge {
	frame, err := p.receiveUntil(nil, p.operationBound)
	if err != nil || (frame.Kind != "NO_START" && !(allowStarted && frame.Kind == "STARTED")) || p.accept(frame, frame.Kind) != nil {
		p.markUnknown()
		return ownerStartUnknown
	}
	p.mu.Lock()
	if frame.Kind == "NO_START" {
		p.state = ownerKnownNoStart
	} else {
		p.state = ownerKnownStarted
	}
	p.startDiagnostic = frame.Diagnostic
	p.startObservedAt = time.Now()
	state := p.state
	p.mu.Unlock()
	return state
}

func (p *preparedAttemptOwner) Cancel() error {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	p.mu.Lock()
	if p.cancelSent || p.finalReceived || p.sealSent {
		p.mu.Unlock()
		return nil
	}
	p.cancelSent = true
	p.mu.Unlock()
	if err := p.sendLocked(ownerFrame{Kind: "CANCEL"}); err != nil {
		p.markUnknown()
		return err
	}
	return nil
}

func (p *preparedAttemptOwner) markUnknown() {
	p.mu.Lock()
	p.protocolValid = false
	p.controlLost = true
	p.mu.Unlock()
}

func (p *preparedAttemptOwner) receiveUntil(ctx context.Context, bound time.Time) (ownerFrame, error) {
	for time.Now().Before(bound) {
		if ctx != nil {
			select {
			case <-ctx.Done():
				return ownerFrame{}, ctx.Err()
			default:
			}
		}
		deadline := time.Now().Add(50 * time.Millisecond)
		if bound.Before(deadline) {
			deadline = bound
		}
		_ = p.conn.SetReadDeadline(deadline)
		frame, err := readOwnerFrame(p.conn)
		if err == nil && p.dropFrame != nil && p.dropFrame(frame) {
			continue
		}
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			continue
		}
		return frame, err
	}
	return ownerFrame{}, errors.New("private control fixed bound exhausted")
}

func (p *preparedAttemptOwner) sealControl() error {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	p.mu.Lock()
	if p.sealSent {
		p.mu.Unlock()
		return nil
	}
	p.sealSent = true
	p.mu.Unlock()
	if err := p.sendLocked(ownerFrame{Kind: "SEAL"}); err != nil {
		p.markUnknown()
		return err
	}
	if err := p.conn.CloseWrite(); err != nil {
		p.markUnknown()
		return err
	}
	return nil
}

func (p *preparedAttemptOwner) rememberStatus(frame ownerFrame) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.clientStatus != nil {
		sameCode := p.clientStatus.ExitCode != nil && frame.ExitCode != nil && *p.clientStatus.ExitCode == *frame.ExitCode
		sameSignal := p.clientStatus.ExitCode == nil && frame.ExitCode == nil && p.clientStatus.ExitSignal != "" && p.clientStatus.ExitSignal == frame.ExitSignal
		if !sameCode && !sameSignal {
			p.protocolValid = false
		}
		return
	}
	copy := frame
	p.clientStatus = &copy
	if frame.ObservedNS <= 0 || frame.ObservedNS >= p.operationNS {
		p.observationsWithinBound = false
	}
}

func (p *preparedAttemptOwner) Finish() attemptOwnerResult {
	p.finishMu.Lock()
	defer p.finishMu.Unlock()
	p.mu.Lock()
	state := p.state
	p.mu.Unlock()
	if state == ownerStartUnknown {
		_ = p.Cancel()
	}
	var result attemptOwnerResult
	result.StartKnown = state
	result.StartDiagnostic = p.startDiagnostic
	var proposed, finalSeen, eofSeen bool
	var closureObservedNS int64
	var finalFrame, proposalFrame *ownerFrame
	for time.Now().Before(p.operationBound) {
		p.mu.Lock()
		pending := p.pending
		p.pending = nil
		p.mu.Unlock()
		var frame ownerFrame
		var err error
		if pending != nil {
			frame = *pending
		} else {
			frame, err = p.receiveUntil(nil, p.operationBound)
		}
		if errors.Is(err, io.EOF) {
			p.eofObservedAt = time.Now()
			eofSeen = true
			break
		}
		if err != nil {
			p.markUnknown()
			if errors.Is(err, net.ErrClosed) || !time.Now().Before(p.operationBound) {
				break
			}
			continue
		}
		if err := p.identity(&frame); err != nil {
			p.markUnknown()
			continue
		}
		expected := frame.Kind
		if expected != "CLIENT_STATUS" && expected != "SEAL_PROPOSE" && expected != "FINAL" && expected != "STARTED" && expected != "NO_START" {
			p.markUnknown()
			continue
		}
		// A valid sequence is not a valid phase history. The terminal proposal
		// permits one FINAL, and FINAL permits only the ordered EOF.
		if finalSeen || proposed && frame.Kind != "FINAL" || !proposed && frame.Kind == "FINAL" {
			p.markUnknown()
			continue
		}
		if err := p.accept(frame, expected); err != nil {
			p.markUnknown()
			continue
		}
		observed := time.Now()
		switch frame.Kind {
		case "STARTED", "NO_START":
			p.mu.Lock()
			if p.state == ownerStartUnknown {
				if frame.Kind == "STARTED" && p.startSent {
					p.state = ownerKnownStarted
					p.startDiagnostic = frame.Diagnostic
					p.startObservedAt = observed
				}
				if frame.Kind == "NO_START" {
					p.state = ownerKnownNoStart
					p.startDiagnostic = frame.Diagnostic
					p.startObservedAt = observed
				}
			} else {
				p.protocolValid = false
			}
			p.mu.Unlock()
		case "CLIENT_STATUS":
			p.rememberStatus(frame)
		case "SEAL_PROPOSE":
			proposed = true
			proposalFrame = &frame
			closureObservedNS = frame.ObservedNS
			p.mu.Lock()
			if frame.Started == nil || *frame.Started != (p.state == ownerKnownStarted) {
				p.protocolValid = false
			}
			p.mu.Unlock()
			if frame.Diagnostic != "" && result.StartDiagnostic == "" {
				result.StartDiagnostic = frame.Diagnostic
			}
			if frame.Boundary != "" {
				result.Boundary = frame.Boundary
			}
			if err := p.sealControl(); err != nil {
				result.Boundary = "failed to seal private control prefix"
			}
		case "FINAL":
			if closureObservedNS > 0 && frame.ObservedNS < closureObservedNS {
				p.markUnknown()
			}
			if proposalFrame == nil || proposalFrame.Closed == nil || frame.Closed == nil || *proposalFrame.Closed != *frame.Closed {
				p.markUnknown()
			}
			closureObservedNS = frame.ObservedNS
			finalSeen = true
			finalFrame = &frame
			p.finalObservedAt = observed
			p.mu.Lock()
			p.finalReceived = true
			p.final = &frame
			p.mu.Unlock()
			result.LineageClosed = proposalFrame != nil && proposalFrame.Closed != nil && *proposalFrame.Closed && frame.Closed != nil && *frame.Closed
			if frame.ExitCode != nil || frame.ExitSignal != "" {
				p.rememberStatus(frame)
			}
			if frame.Diagnostic != "" && result.StartDiagnostic == "" {
				result.StartDiagnostic = frame.Diagnostic
			}
			if frame.Boundary != "" {
				result.Boundary = frame.Boundary
			}
		}
	}
	if !eofSeen && result.Boundary == "" {
		result.Boundary = "private FINAL/EOF observation exceeded operation bound"
	}
	p.mu.Lock()
	state = p.state
	localProtocolValid := p.protocolValid
	result.StartDiagnostic = p.startDiagnostic
	result.StartObservedAt = p.startObservedAt
	result.FinalObservedAt = p.finalObservedAt
	result.EOFObservedAt = p.eofObservedAt
	p.mu.Unlock()
	result.StartKnown = state
	if p.clientStatus != nil {
		result.ExitCode = p.clientStatus.ExitCode
		result.ExitSignal = p.clientStatus.ExitSignal
		result.ProcessStatusKnown = true
	}
	if finalFrame != nil {
		if finalFrame.Started == nil || ((*finalFrame.Started) != (state == ownerKnownStarted)) {
			localProtocolValid = false
		}
		if finalFrame.ControlValid == nil || !*finalFrame.ControlValid {
			localProtocolValid = false
		}
	}
	if !proposed || !finalSeen || !eofSeen || !p.sealSent {
		localProtocolValid = false
	}
	result.ProtocolSealed = proposed && finalSeen && eofSeen && p.sealSent && finalFrame != nil && finalFrame.ControlValid != nil && *finalFrame.ControlValid
	result.ProtocolValid = localProtocolValid && result.ProtocolSealed
	waitDeadline := p.operationBound
	select {
	case <-p.waitDone:
		p.mu.Lock()
		result.HelperWaitObservedAt = p.helperWaitObservedAt
		waitState, waitErr := p.waitState, p.waitErr
		p.mu.Unlock()
		result.HelperJoined = waitErr == nil && waitState != nil
		if waitState != nil && waitState.Exited() {
			code := waitState.ExitCode()
			result.HelperExitCode = &code
		}
		if waitErr != nil || waitState == nil || !waitState.Success() {
			if result.Boundary == "" {
				result.Boundary = "helper join failed"
			}
		}
	case <-time.After(time.Until(waitDeadline)):
		if result.Boundary == "" {
			result.Boundary = "helper wait exceeded operation bound"
		}
	}
	now := time.Now()
	result.WithinBound = eofSeen && finalSeen && proposed && closureObservedNS > 0 && closureObservedNS < p.operationNS && p.startObservedAt.Before(p.operationBound) && !p.finalObservedAt.IsZero() && p.finalObservedAt.Before(p.operationBound) && !p.eofObservedAt.IsZero() && p.eofObservedAt.Before(p.operationBound) && !result.HelperWaitObservedAt.IsZero() && result.HelperWaitObservedAt.Before(p.operationBound) && now.Before(p.operationBound)
	if !result.WithinBound && result.Boundary == "" {
		result.Boundary = "one or more ownership observations were late or missing"
	}
	if !result.HelperJoined || result.HelperExitCode == nil || *result.HelperExitCode != 0 {
		result.ProtocolValid = false
	}
	_ = p.conn.Close()
	return result
}

func (p *preparedAttemptOwner) closeControlForTest() { _ = p.conn.Close() }

func writeOwnerFrame(conn *net.UnixConn, frame ownerFrame) error {
	b, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	if len(b) == 0 || len(b) > ownerFrameLimit {
		return errors.New("private control frame exceeds bound")
	}
	n, oobn, err := conn.WriteMsgUnix(b, nil, nil)
	if err != nil {
		return err
	}
	if n != len(b) || oobn != 0 {
		return errors.New("short or ancillary private control write")
	}
	return nil
}

func readOwnerFrame(conn *net.UnixConn) (ownerFrame, error) {
	if err := validateSeqpacketSocket(conn); err != nil {
		return ownerFrame{}, err
	}
	buf := make([]byte, ownerFrameLimit)
	oob := make([]byte, 256)
	n, oobn, flags, _, err := conn.ReadMsgUnix(buf, oob)
	if oobn > 0 {
		closeReceivedRights(oob[:oobn])
	}
	if err != nil {
		return ownerFrame{}, err
	}
	if flags&(unix.MSG_TRUNC|unix.MSG_CTRUNC) != 0 {
		return ownerFrame{}, errors.New("truncated private control frame")
	}
	if oobn != 0 {
		return ownerFrame{}, errors.New("ancillary private control data rejected")
	}
	return decodeOwnerFrameBytes(buf[:n], flags)
}

func validateSeqpacketSocket(conn *net.UnixConn) error {
	raw, err := conn.SyscallConn()
	if err != nil {
		return err
	}
	var checkErr error
	if err := raw.Control(func(fd uintptr) {
		typ, e := unix.GetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_TYPE)
		if e != nil {
			checkErr = e
			return
		}
		if typ != unix.SOCK_SEQPACKET {
			checkErr = errors.New("private control socket is not SOCK_SEQPACKET")
			return
		}
		sa, e := unix.Getsockname(int(fd))
		if e != nil {
			checkErr = e
			return
		}
		if _, ok := sa.(*unix.SockaddrUnix); !ok {
			checkErr = errors.New("private control socket is not AF_UNIX")
		}
	}); err != nil {
		return err
	}
	return checkErr
}

func closeReceivedRights(oob []byte) {
	for len(oob) >= unix.CmsgLen(0) {
		h, data, rest, err := unix.ParseOneSocketControlMessage(oob)
		if err != nil {
			if len(oob) >= unix.SizeofCmsghdr {
				hdr := (*unix.Cmsghdr)(unsafe.Pointer(&oob[0]))
				if hdr.Level == unix.SOL_SOCKET && hdr.Type == unix.SCM_RIGHTS && hdr.Len >= uint64(unix.SizeofCmsghdr) {
					start := unix.CmsgLen(0)
					end := int(hdr.Len)
					if end > len(oob) {
						end = len(oob)
					}
					for i := start; i+4 <= end; i += 4 {
						_ = unix.Close(int(binary.NativeEndian.Uint32(oob[i : i+4])))
					}
				}
			}
			return
		}
		if h.Level == unix.SOL_SOCKET && h.Type == unix.SCM_RIGHTS {
			for i := 0; i+4 <= len(data); i += 4 {
				_ = unix.Close(int(binary.NativeEndian.Uint32(data[i : i+4])))
			}
		}
		if len(rest) >= len(oob) {
			return
		}
		oob = rest
	}
}

func decodeOwnerFrameBytes(buf []byte, flags int) (ownerFrame, error) {
	if flags&(unix.MSG_TRUNC|unix.MSG_CTRUNC) != 0 {
		return ownerFrame{}, errors.New("truncated private control frame")
	}
	if len(buf) == 0 || len(buf) > ownerFrameLimit {
		return ownerFrame{}, errors.New("empty or oversized private control frame")
	}
	var frame ownerFrame
	if err := decodeCanonicalStrictJSON(buf, &frame); err != nil {
		return ownerFrame{}, fmt.Errorf("malformed private control frame: %w", err)
	}
	return frame, nil
}

func decodeCanonicalStrictJSON(raw []byte, target any) error {
	typeOf := reflect.TypeOf(target)
	if typeOf == nil || typeOf.Kind() != reflect.Pointer {
		return errors.New("strict JSON target must be a pointer")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := consumeCanonicalJSON(dec, typeOf.Elem()); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("trailing private JSON data")
	}
	typed := json.NewDecoder(bytes.NewReader(raw))
	typed.DisallowUnknownFields()
	if err := typed.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := typed.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("trailing private JSON data")
	}
	return nil
}

func consumeCanonicalJSON(dec *json.Decoder, typ reflect.Type) error {
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok == nil {
		return errors.New("null is not allowed in private JSON")
	}
	switch typ.Kind() {
	case reflect.Struct:
		if tok != json.Delim('{') {
			return errors.New("private JSON object expected")
		}
		fields := make(map[string]reflect.Type, typ.NumField())
		for i := 0; i < typ.NumField(); i++ {
			tag := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]
			if tag == "" {
				tag = typ.Field(i).Name
			}
			if tag != "-" {
				fields[tag] = typ.Field(i).Type
			}
		}
		seen := make(map[string]struct{})
		for dec.More() {
			keyToken, err := dec.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return errors.New("private JSON object key must be a string")
			}
			fieldType, ok := fields[key]
			if !ok {
				return fmt.Errorf("noncanonical or unknown private JSON key %q", key)
			}
			if _, ok := seen[key]; ok {
				return fmt.Errorf("duplicate private JSON key %q", key)
			}
			seen[key] = struct{}{}
			if err := consumeCanonicalJSON(dec, fieldType); err != nil {
				return fmt.Errorf("field %s: %w", key, err)
			}
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim('}') {
			return errors.New("unterminated private JSON object")
		}
	case reflect.Slice, reflect.Array:
		if tok != json.Delim('[') {
			return errors.New("private JSON array expected")
		}
		for dec.More() {
			if err := consumeCanonicalJSON(dec, typ.Elem()); err != nil {
				return err
			}
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim(']') {
			return errors.New("unterminated private JSON array")
		}
	case reflect.String:
		if _, ok := tok.(string); !ok {
			return errors.New("private JSON string expected")
		}
	case reflect.Bool:
		if _, ok := tok.(bool); !ok {
			return errors.New("private JSON boolean expected")
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if _, ok := tok.(json.Number); !ok {
			return errors.New("private JSON integer expected")
		}
	default:
		return fmt.Errorf("unsupported private JSON field type %s", typ)
	}
	return nil
}

func helperMonoDeadline(ns int64) (time.Time, error) { return localDeadlineFromMono(ns) }

func runAttemptOwnerHelper(args []string) int {
	if len(args) != 1 {
		return 2
	}
	opNS, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || opNS <= 0 {
		return 2
	}
	bound, err := helperMonoDeadline(opNS)
	if err != nil {
		return 2
	}
	for fd := 3; fd <= 7; fd++ {
		unix.CloseOnExec(fd)
	}
	controlFile := os.NewFile(3, "attempt-owner-control")
	clientFiles := [3]*os.File{os.NewFile(4, "client-stdin"), os.NewFile(5, "client-stdout"), os.NewFile(6, "client-stderr")}
	invocationFile := os.NewFile(7, "prepared-invocation")
	if controlFile == nil || clientFiles[0] == nil || clientFiles[1] == nil || clientFiles[2] == nil || invocationFile == nil {
		return 2
	}
	connAny, err := net.FileConn(controlFile)
	controlFile.Close()
	if err != nil {
		return 2
	}
	conn, ok := connAny.(*net.UnixConn)
	if !ok {
		connAny.Close()
		return 2
	}
	defer conn.Close()
	defer func() {
		for _, f := range clientFiles {
			_ = f.Close()
		}
	}()
	_ = conn.SetReadDeadline(bound)
	prepare, err := readOwnerFrame(conn)
	if err != nil {
		_ = invocationFile.Close()
		return 2
	}
	if err := validatePrepareFrame(prepare, opNS); err != nil {
		_ = invocationFile.Close()
		return 2
	}
	inv, err := readPreparedInvocation(invocationFile, prepare.InvocationSize, prepare.RequestSHA256)
	_ = invocationFile.Close()
	if err != nil || inv.AttemptNonce != prepare.AttemptNonce || inv.ClientRef != prepare.ClientRef {
		return 2
	}
	owner, err := newAttemptChildOwner()
	if err != nil {
		return 3
	}
	self, err := os.Executable()
	if err != nil {
		return 3
	}
	if err := owner.preflight(self, bound); err != nil {
		return 3
	}
	digest, _ := ownerInvocationDigest(inv)
	session := &helperSession{conn: conn, owner: owner, inv: inv, digest: digest, operationBound: bound, operationNS: opNS, executionNS: prepare.ExecutionNS, grace: time.Duration(prepare.GraceNS), inSeq: 1, outSeq: 0, controlValid: true}
	if err := session.send(ownerFrame{Kind: "READY"}); err != nil {
		return 4
	}
	return session.run(clientFiles)
}

type helperSession struct {
	conn             *net.UnixConn
	owner            *attemptChildOwner
	inv              ownerInvocation
	digest           string
	operationBound   time.Time
	operationNS      int64
	executionNS      int64
	grace            time.Duration
	inSeq            uint64
	outSeq           uint64
	clientStatusSent bool
	actualStarted    bool
	startDiagnostic  string
	controlValid     bool
	cancelSeen       bool
}

func validatePrepareFrame(f ownerFrame, opNS int64) error {
	if f.Kind != "PREPARE" || f.Sequence != 1 || f.InvocationSize <= 0 || f.InvocationSize > maxPreparedInvocationBytes() || f.AttemptNonce == "" || f.ClientRef == "" || f.OperationNS != opNS || f.ExecutionNS <= 0 || f.OperationNS <= 0 || f.GraceNS < 0 || f.Started != nil || f.ExitCode != nil || f.ExitSignal != "" || f.Closed != nil || f.Boundary != "" || f.ObservedNS != 0 || f.Diagnostic != "" || f.ControlValid != nil {
		return errors.New("invalid private PREPARE")
	}
	if len(f.RequestSHA256) != 64 {
		return errors.New("private PREPARE invocation digest is malformed")
	}
	return nil
}

func readPreparedInvocation(file *os.File, size int64, expectedDigest string) (ownerInvocation, error) {
	info, err := file.Stat()
	if err != nil {
		return ownerInvocation{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || info.Size() != size {
		return ownerInvocation{}, errors.New("prepared invocation file metadata mismatch")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Nlink != 0 {
		return ownerInvocation{}, errors.New("prepared invocation file is not unlinked")
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(file, payload); err != nil {
		return ownerInvocation{}, err
	}
	var extra [1]byte
	if n, err := file.Read(extra[:]); n != 0 || !errors.Is(err, io.EOF) {
		return ownerInvocation{}, errors.New("prepared invocation has trailing bytes")
	}
	sum := sha256.Sum256(payload)
	if hex.EncodeToString(sum[:]) != expectedDigest {
		return ownerInvocation{}, errors.New("prepared invocation digest mismatch")
	}
	var inv ownerInvocation
	if err := decodeCanonicalStrictJSON(payload, &inv); err != nil {
		return ownerInvocation{}, err
	}
	if err := validateOwnerInvocation(inv); err != nil {
		return ownerInvocation{}, err
	}
	return inv, nil
}

func (s *helperSession) send(f ownerFrame) error {
	_ = s.conn.SetWriteDeadline(s.operationBound)
	s.outSeq++
	f.Sequence = s.outSeq
	f.AttemptNonce, f.ClientRef, f.RequestSHA256 = s.inv.AttemptNonce, s.inv.ClientRef, s.digest
	return writeOwnerFrame(s.conn, f)
}

func (s *helperSession) receive() (ownerFrame, error) {
	f, err := readOwnerFrame(s.conn)
	if err != nil {
		return f, err
	}
	if f.Sequence != s.inSeq+1 || f.AttemptNonce != s.inv.AttemptNonce || f.ClientRef != s.inv.ClientRef || f.RequestSHA256 != s.digest {
		return f, errors.New("private control sequence/identity mismatch")
	}
	if f.Kind != "START" && f.Kind != "CANCEL" && f.Kind != "SEAL" {
		return f, errors.New("unknown private command")
	}
	if f.InvocationSize != 0 || f.ExecutionNS != 0 || f.OperationNS != 0 || f.GraceNS != 0 || f.ObservedNS != 0 || f.Diagnostic != "" || f.ControlValid != nil || f.Started != nil || f.ExitCode != nil || f.ExitSignal != "" || f.Closed != nil || f.Boundary != "" {
		return f, errors.New("unexpected private command fields")
	}
	s.inSeq = f.Sequence
	if f.Kind == "CANCEL" {
		if s.cancelSeen {
			return f, errors.New("duplicate private cancellation command")
		}
		s.cancelSeen = true
	}
	return f, nil
}

// run keeps control reads and child waits on one executor. After ECHILD it
// waits for the parent's ordered SEAL and write-half EOF before it reports FINAL.
func (s *helperSession) run(clientFiles [3]*os.File) int {
	_ = s.conn.SetReadDeadline(s.operationBound)
	first, err := s.receive()
	if err != nil {
		s.controlValid = false
		closeErr := s.closeWithoutStart()
		return s.finishTerminal(false, closeErr == nil, errorString(err))
	}
	if first.Kind == "CANCEL" {
		if err := s.closeWithoutStart(); err != nil {
			return s.finishTerminal(false, false, err.Error())
		}
		if err := s.send(ownerFrame{Kind: "NO_START", Started: boolPtr(false)}); err != nil {
			s.controlValid = false
		}
		return s.finishTerminal(false, s.owner.drain() == nil, "")
	}
	if first.Kind != "START" {
		s.controlValid = false
		closeErr := s.closeWithoutStart()
		return s.finishTerminal(false, closeErr == nil, "unexpected initial private command")
	}
	monoNow, monoErr := monotonicNowNS()
	if monoErr != nil || monoNow >= s.executionNS || monoNow >= s.operationNS {
		if err := s.closeWithoutStart(); err != nil {
			return s.finishTerminal(false, false, err.Error())
		}
		s.startDiagnostic = "execution or operation bound elapsed before client start"
		if err := s.send(ownerFrame{Kind: "NO_START", Started: boolPtr(false), Diagnostic: s.startDiagnostic}); err != nil {
			s.controlValid = false
		}
		return s.finishTerminal(false, true, "")
	}
	start, startErr := s.owner.startClient(s.inv.Executable, s.inv.Argv, s.inv.WorkDir, clientFiles[:])
	for _, f := range clientFiles {
		_ = f.Close()
	}
	if !start.Started {
		if err := s.closeWithoutStart(); err != nil {
			return s.finishTerminal(false, false, err.Error())
		}
		s.startDiagnostic = errorString(startErr)
		if err := s.send(ownerFrame{Kind: "NO_START", Started: boolPtr(false), Diagnostic: s.startDiagnostic}); err != nil {
			s.controlValid = false
		}
		return s.finishTerminal(false, true, "")
	}
	s.actualStarted = true
	s.startDiagnostic = errorString(startErr)
	if err := s.send(ownerFrame{Kind: "STARTED", Started: boolPtr(true), Diagnostic: s.startDiagnostic}); err != nil {
		s.controlValid = false
	}
	cancelRequested := startErr != nil
	for {
		if err := s.owner.drain(); err == nil {
			if err := s.sendClientStatus(); err != nil {
				s.controlValid = false
				cancelRequested = true
			}
			return s.finishTerminal(true, true, "")
		} else if !errors.Is(err, errOwnerActive) {
			s.controlValid = false
			return s.finishTerminal(true, false, err.Error())
		}
		if err := s.sendClientStatus(); err != nil {
			s.controlValid = false
			cancelRequested = true
		}
		monoNow, clockErr := monotonicNowNS()
		if clockErr != nil {
			s.controlValid = false
			cancelRequested = true
		}
		if clockErr == nil && monoNow >= s.executionNS {
			cancelRequested = true
		}
		if clockErr == nil && monoNow >= s.operationNS {
			return s.finishTerminal(true, false, "operation bound exhausted")
		}
		_ = s.conn.SetReadDeadline(time.Now().Add(5 * time.Millisecond))
		command, readErr := s.receive()
		if readErr != nil {
			if ne, ok := readErr.(net.Error); ok && ne.Timeout() {
			} else {
				s.controlValid = false
				cancelRequested = true
			}
		} else if command.Kind == "CANCEL" {
			cancelRequested = true
		} else {
			s.controlValid = false
			cancelRequested = true
		}
		if cancelRequested {
			if err := s.owner.cancel(s.operationBound, s.grace); err != nil {
				return s.finishTerminal(true, false, err.Error())
			}
			// Re-enter the authoritative wait. ECHILD, not a signal result, closes the domain.
		}
	}
}

func boolPtr(v bool) *bool { return &v }
func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (s *helperSession) sendClientStatus() error {
	if !s.actualStarted || s.clientStatusSent {
		return nil
	}
	status, known := s.owner.selectedClientStatus()
	if !known {
		return nil
	}
	observed, err := monotonicNowNS()
	if err != nil {
		return err
	}
	frame := ownerFrame{Kind: "CLIENT_STATUS", Started: boolPtr(true), ObservedNS: observed}
	if status.Exited() {
		code := status.ExitStatus()
		frame.ExitCode = &code
	} else if status.Signaled() {
		frame.ExitSignal = status.Signal().String()
	} else {
		return errors.New("selected client status is not terminal")
	}
	if err := s.send(frame); err != nil {
		return err
	}
	s.clientStatusSent = true
	return nil
}

func (s *helperSession) closeWithoutStart() error {
	s.owner.mu.Lock()
	s.owner.startsClosed = true
	s.owner.mu.Unlock()
	return s.owner.drain()
}

// finishTerminal proposes the observed child-domain result, then consumes the
// ordered command prefix through SEAL and write-half EOF before sending FINAL.
func (s *helperSession) finishTerminal(started, closed bool, boundary string) int {
	if closeErr := s.owner.close(); closeErr != nil {
		closed = false
		if boundary == "" {
			boundary = closeErr.Error()
		}
	}
	observed, clockErr := monotonicNowNS()
	if clockErr != nil || observed >= s.operationNS {
		closed = false
		if boundary == "" {
			boundary = "child closure observation missed operation bound"
		}
	}
	if err := s.sendClientStatus(); err != nil {
		s.controlValid = false
		if boundary == "" {
			boundary = err.Error()
		}
	}
	if err := s.send(ownerFrame{Kind: "SEAL_PROPOSE", Started: boolPtr(started), Closed: boolPtr(closed), ObservedNS: observed, Diagnostic: s.startDiagnostic, Boundary: boundary}); err != nil {
		return 20
	}
	sealed, prefixValid := s.readSealPrefix()
	controlValid := s.controlValid && sealed && prefixValid
	final := ownerFrame{Kind: "FINAL", Started: boolPtr(started), Closed: boolPtr(closed), ControlValid: boolPtr(controlValid), ObservedNS: observed, Diagnostic: s.startDiagnostic, Boundary: boundary}
	if !controlValid && final.Boundary == "" {
		final.Boundary = "private control prefix was invalid or unsealed"
	}
	if s.actualStarted {
		status, known := s.owner.selectedClientStatus()
		if known {
			if status.Exited() {
				code := status.ExitStatus()
				final.ExitCode = &code
			} else if status.Signaled() {
				final.ExitSignal = status.Signal().String()
			}
		} else {
			final.Boundary = "selected client terminal status unavailable"
			final.Closed = boolPtr(false)
		}
	}
	if err := s.send(final); err != nil {
		return 21
	}
	return 0
}

func (s *helperSession) readSealPrefix() (bool, bool) {
	valid := true
	seenSeal := false
	for time.Now().Before(s.operationBound) {
		_ = s.conn.SetReadDeadline(s.operationBound)
		// The same validator retains command history across every phase.
		frame, err := s.receive()
		if errors.Is(err, io.EOF) {
			return seenSeal, valid && seenSeal
		}
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				return false, false
			}
			valid = false
			continue
		}
		if seenSeal {
			valid = false
			continue
		}
		switch frame.Kind {
		case "CANCEL":
		case "SEAL":
			seenSeal = true
		default:
			valid = false
		}
	}
	return false, false
}
