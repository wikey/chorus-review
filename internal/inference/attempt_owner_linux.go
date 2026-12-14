//go:build linux

package inference

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const attemptOwnerPrivateMode = "--chorus-private-attempt-owner-probe"

type attemptChildOwner struct {
	mu                sync.Mutex
	intact            bool
	clientAttemptUsed bool
	clientStarted     bool
	clientPID         int
	clientState       *unix.WaitStatus
	lastPID           int
	lastStatus        unix.WaitStatus
	probePassed       bool
	startsClosed      bool
	cancelRequested   bool
	termCutoff        time.Time
	operationBound    time.Time
	sigchld           chan os.Signal
}

var (
	errOwnerActive      = errors.New("owned child work remains active")
	errOwnerTaskRetired = errors.New("owner task list changed during discovery")
)

type ownerStartResult struct {
	PID     int
	Started bool
}

func newAttemptChildOwner() (*attemptChildOwner, error) {
	if err := unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0); err != nil {
		return nil, fmt.Errorf("enable child subreaper: %w", err)
	}
	var enabled int32
	if _, _, errno := unix.Syscall6(unix.SYS_PRCTL, unix.PR_GET_CHILD_SUBREAPER, uintptr(unsafe.Pointer(&enabled)), 0, 0, 0, 0); errno != 0 {
		return nil, fmt.Errorf("verify child subreaper: %w", errno)
	}
	if enabled != 1 {
		return nil, errors.New("child subreaper capability not active")
	}
	o := &attemptChildOwner{intact: true, sigchld: make(chan os.Signal, 1)}
	signal.Notify(o.sigchld, syscall.SIGCHLD)
	return o, nil
}

// RunAttemptOwnerPrivateMode handles only finite probe modes. Call it before
// ordinary CLI initialization. The modes do not read catalogs or client data.
func RunAttemptOwnerPrivateMode(args []string) (bool, int) {
	if len(args) == 0 || args[0] != attemptOwnerPrivateMode {
		return false, 0
	}
	if len(args) == 2 && args[1] == "leaf" {
		return true, runAttemptOwnerProbeLeaf()
	}
	if len(args) == 2 && args[1] == "parent" {
		return true, runAttemptOwnerProbeParent()
	}
	if len(args) == 3 && args[1] == "helper" {
		return true, runAttemptOwnerHelper(args[2:])
	}
	return true, 2
}

func runAttemptOwnerProbeParent() int {
	barrier := os.NewFile(3, "probe-barrier")
	report := os.NewFile(4, "probe-report")
	if barrier == nil || report == nil {
		return 2
	}
	defer barrier.Close()
	defer report.Close()
	self, err := os.Executable()
	if err != nil {
		return 3
	}
	leaf, err := os.StartProcess(self, []string{self, attemptOwnerPrivateMode, "leaf"}, &os.ProcAttr{
		Dir: "/", Env: nil, Files: []*os.File{os.Stdin, os.Stdout, os.Stderr, barrier},
	})
	if err != nil {
		return 4
	}
	pid := leaf.Pid
	if err := leaf.Release(); err != nil {
		return 5
	}
	var encoded [8]byte
	binary.LittleEndian.PutUint64(encoded[:], uint64(pid))
	if _, err := report.Write(encoded[:]); err != nil {
		return 6
	}
	return 0
}

func runAttemptOwnerProbeLeaf() int {
	barrier := os.NewFile(3, "probe-barrier")
	if barrier == nil {
		return 2
	}
	defer barrier.Close()
	var release [1]byte
	if _, err := io.ReadFull(barrier, release[:]); err != nil || release[0] != 1 {
		return 7
	}
	return 0
}

func (o *attemptChildOwner) startProcess(path string, argv []string, dir string, files []*os.File) (ownerStartResult, error) {
	return o.startProcessWithSys(path, argv, dir, files, nil)
}

func (o *attemptChildOwner) startProcessWithSys(path string, argv []string, dir string, files []*os.File, sys *syscall.SysProcAttr) (ownerStartResult, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.startProcessLocked(path, argv, dir, files, sys)
}

func (o *attemptChildOwner) startProcessLocked(path string, argv []string, dir string, files []*os.File, sys *syscall.SysProcAttr) (ownerStartResult, error) {
	if !o.intact {
		return ownerStartResult{}, errors.New("child owner custody is not intact")
	}
	if o.startsClosed {
		return ownerStartResult{}, errors.New("child owner spawning is closed")
	}
	if len(files) < 3 || files[0] == nil || files[1] == nil || files[2] == nil {
		return ownerStartResult{}, errors.New("stdio descriptors 0-2 must be supplied explicitly")
	}
	proc, err := os.StartProcess(path, argv, &os.ProcAttr{Dir: dir, Env: nil, Files: files, Sys: sys})
	if err != nil {
		return ownerStartResult{}, err
	}
	result := ownerStartResult{PID: proc.Pid, Started: true}
	if err := proc.Release(); err != nil {
		o.intact = false
		return result, fmt.Errorf("client/helper started but process handle release failed: %w", err)
	}
	return result, nil
}

// startClient consumes the sole start attempt before calling os.StartProcess.
// A failed call cannot be retried, and a post-start Release error retains
// Started=true so callers cannot misclassify it as a known no-start.
func (o *attemptChildOwner) startClient(path string, argv []string, dir string, files []*os.File) (ownerStartResult, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.probePassed || o.startsClosed || o.clientAttemptUsed {
		return ownerStartResult{}, errors.New("client start is not authorized in this owner phase")
	}
	o.clientAttemptUsed = true
	defer func() { o.startsClosed = true }()
	if len(files) != 3 || files[0] == nil || files[1] == nil || files[2] == nil {
		return ownerStartResult{}, errors.New("selected client must receive only explicit descriptors 0-2")
	}
	// Give the selected client its own group, as the normal launcher does. The
	// helper still signals only the unreaped PIDs it owns.
	result, err := o.startProcessLocked(path, argv, dir, files, &syscall.SysProcAttr{Setpgid: true})
	if result.Started {
		o.clientStarted = true
		o.clientPID = result.PID
	}
	return result, err
}

// drain performs the sole all-child wait. Zero means active. Only terminal
// statuses discharge a selected-client identity. ECHILD is conclusive only
// after starts are irrevocably closed and custody remains intact.
func (o *attemptChildOwner) drain() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.intact {
		return errors.New("child wait custody is not intact")
	}
	if !o.startsClosed {
		return errors.New("cannot conclude child domain while starts remain possible")
	}
	for {
		var status unix.WaitStatus
		pid, err := unix.Wait4(-1, &status, unix.WALL|unix.WNOHANG, nil)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if errors.Is(err, syscall.ECHILD) {
			return nil
		}
		if err != nil {
			o.intact = false
			return fmt.Errorf("all-child wait: %w", err)
		}
		if pid == 0 {
			return errOwnerActive
		}
		o.lastPID, o.lastStatus = pid, status
		if pid == o.clientPID && (status.Exited() || status.Signaled()) {
			copy := status
			o.clientState = &copy
			o.clientPID = 0
		}
	}
}

func (o *attemptChildOwner) selectedClientStatus() (unix.WaitStatus, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.clientState == nil {
		return 0, false
	}
	return *o.clientState, true
}

// currentChildrenLocked discovers only direct children of this process's
// threads. It selects signal targets; only Wait4 establishes closure.
func (o *attemptChildOwner) currentChildrenLocked() ([]int, error) {
	entries, err := filepath.Glob("/proc/self/task/*/children")
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, errors.New("cannot enumerate owner task children")
	}
	seen := map[int]struct{}{}
	for _, name := range entries {
		b, readErr := os.ReadFile(name)
		if readErr != nil {
			if errors.Is(readErr, os.ErrNotExist) {
				return nil, errOwnerTaskRetired
			}
			return nil, fmt.Errorf("read owner child list: %w", readErr)
		}
		for _, field := range strings.Fields(string(b)) {
			pid, parseErr := strconv.Atoi(field)
			if parseErr != nil || pid <= 0 {
				return nil, errors.New("malformed owner child list")
			}
			seen[pid] = struct{}{}
		}
	}
	out := make([]int, 0, len(seen))
	for pid := range seen {
		out = append(out, pid)
	}
	return out, nil
}

func (o *attemptChildOwner) signalChildren(sig syscall.Signal) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.intact {
		return errors.New("cannot signal with lost child custody")
	}
	for retries := 0; retries < 4; retries++ {
		children, err := o.currentChildrenLocked()
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if errors.Is(err, errOwnerTaskRetired) {
			continue
		}
		if err != nil {
			o.intact = false
			return err
		}
		for _, pid := range children {
			if err := unix.Kill(pid, sig); err != nil && !errors.Is(err, unix.ESRCH) {
				o.intact = false
				return fmt.Errorf("signal owned child %d: %w", pid, err)
			}
		}
		return nil
	}
	return errors.New("owner task-child enumeration kept changing")
}

func (o *attemptChildOwner) cancel(bound time.Time, grace time.Duration) error {
	o.mu.Lock()
	if o.operationBound.IsZero() || !bound.Equal(o.operationBound) {
		o.mu.Unlock()
		return errors.New("cancellation must use the original operation bound")
	}
	if !o.cancelRequested {
		o.cancelRequested = true
		o.termCutoff = time.Now().Add(grace)
		if bound.Before(o.termCutoff) {
			o.termCutoff = bound
		}
	}
	cutoff := o.termCutoff
	o.mu.Unlock()
	if !time.Now().Before(bound) {
		return errors.New("child closure unknown: fixed operation bound exhausted")
	}
	if err := o.signalChildren(syscall.SIGTERM); err != nil {
		return err
	}
	for time.Now().Before(cutoff) {
		err := o.drain()
		if err == nil {
			if !time.Now().Before(bound) {
				return errors.New("child closure unknown: fixed bound expired before confirmation")
			}
			return nil
		}
		if !errors.Is(err, errOwnerActive) {
			return err
		}
		time.Sleep(time.Millisecond)
	}
	for {
		if !time.Now().Before(bound) {
			return errors.New("child closure unknown: fixed operation bound exhausted")
		}
		if err := o.signalChildren(syscall.SIGKILL); err != nil {
			return err
		}
		err := o.drain()
		if err == nil {
			if !time.Now().Before(bound) {
				return errors.New("child closure unknown: fixed bound expired before confirmation")
			}
			return nil
		}
		if !errors.Is(err, errOwnerActive) {
			return err
		}
		time.Sleep(time.Millisecond)
	}
}

// preflight starts the private product-executable probe with explicit barrier
// and report descriptors. Its fixed bound covers setup, adoption and final wait.
func (o *attemptChildOwner) preflight(probeExecutable string, bound time.Time) error {
	o.mu.Lock()
	if !o.operationBound.IsZero() {
		o.mu.Unlock()
		return errors.New("private preflight already attempted")
	}
	o.operationBound = bound
	o.mu.Unlock()
	if !bound.After(time.Now()) {
		return errors.New("preflight bound already exhausted")
	}
	barrierR, barrierW, err := os.Pipe()
	if err != nil {
		return err
	}
	reportR, reportW, err := os.Pipe()
	if err != nil {
		barrierR.Close()
		barrierW.Close()
		return err
	}
	finished := false
	defer func() {
		barrierR.Close()
		barrierW.Close()
		reportR.Close()
		reportW.Close()
		if !finished {
			o.probeFailureCleanup(bound)
		}
	}()
	result, startErr := o.startProcess(probeExecutable, []string{probeExecutable, attemptOwnerPrivateMode, "parent"}, "/", []*os.File{os.Stdin, os.Stdout, os.Stderr, barrierR, reportW})
	if startErr != nil {
		return fmt.Errorf("start private ownership probe: %w", startErr)
	}
	barrierR.Close()
	reportW.Close()
	_ = reportR.SetReadDeadline(bound)
	var encoded [8]byte
	if _, err := io.ReadFull(reportR, encoded[:]); err != nil {
		return fmt.Errorf("read private probe leaf identity: %w", err)
	}
	leafPID := int(binary.LittleEndian.Uint64(encoded[:]))
	if leafPID <= 0 {
		return errors.New("private probe reported invalid leaf identity")
	}
	o.mu.Lock()
	o.startsClosed = true
	o.mu.Unlock()
	for time.Now().Before(bound) {
		err := o.drain()
		if o.lastPID == result.PID {
			if !o.lastStatus.Exited() || o.lastStatus.ExitStatus() != 0 {
				return fmt.Errorf("private probe parent returned unexpected status: %v", o.lastStatus)
			}
			if !errors.Is(err, errOwnerActive) {
				return errors.New("held private probe leaf was not active in all-child WNOHANG wait")
			}
			children, childErr := o.childrenSnapshot()
			if childErr != nil {
				return childErr
			}
			found := false
			for _, pid := range children {
				if pid == leafPID {
					found = true
					break
				}
			}
			if !found {
				return errors.New("reported probe leaf was not adopted by the helper")
			}
			_ = barrierW.SetWriteDeadline(bound)
			if _, err := barrierW.Write([]byte{1}); err != nil {
				return fmt.Errorf("release private probe leaf: %w", err)
			}
			for time.Now().Before(bound) {
				waitErr := o.drain()
				if o.lastPID == leafPID && (!o.lastStatus.Exited() || o.lastStatus.ExitStatus() != 0) {
					return fmt.Errorf("private probe leaf returned unexpected status: %v", o.lastStatus)
				}
				if waitErr == nil && o.lastPID == leafPID {
					if !time.Now().Before(bound) {
						return errors.New("private probe closure observed after fixed bound")
					}
					finished = true
					o.mu.Lock()
					o.probePassed = true
					o.startsClosed = false
					o.mu.Unlock()
					return nil
				}
				if waitErr != nil && !errors.Is(waitErr, errOwnerActive) {
					return waitErr
				}
				time.Sleep(time.Millisecond)
			}
			return errors.New("private probe final wait exceeded fixed bound")
		}
		if err != nil && !errors.Is(err, errOwnerActive) {
			return err
		}
		time.Sleep(time.Millisecond)
	}
	return errors.New("private probe adoption exceeded fixed bound")
}

func (o *attemptChildOwner) childrenSnapshot() ([]int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for retries := 0; retries < 4; retries++ {
		children, err := o.currentChildrenLocked()
		if errors.Is(err, errOwnerTaskRetired) {
			continue
		}
		return children, err
	}
	return nil, errors.New("owner task-child enumeration kept changing")
}

func (o *attemptChildOwner) probeFailureCleanup(bound time.Time) {
	// EOF releases the held leaf in the private probe protocol. If it did not
	// start, the subsequent authoritative wait still handles ECHILD honestly.
	o.startsClosed = true
	_ = o.signalChildren(syscall.SIGKILL)
	for time.Now().Before(bound) {
		err := o.drain()
		if err == nil {
			return
		}
		if !errors.Is(err, errOwnerActive) {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func (o *attemptChildOwner) close() error {
	o.mu.Lock()
	if !o.probePassed {
		o.mu.Unlock()
		return errors.New("cannot close child-owner signal domain before successful preflight")
	}
	o.startsClosed = true
	o.mu.Unlock()
	err := o.drain()
	if err != nil {
		return fmt.Errorf("owner close without joined child domain: %w", err)
	}
	signal.Stop(o.sigchld)
	return nil
}
