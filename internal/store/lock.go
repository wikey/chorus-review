//go:build linux || darwin

package store

import (
	"errors"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/unix"
)

type RunWriter struct {
	mu            sync.Mutex
	store         *Store
	runDir        string
	file          *os.File
	nextLogV2     int
	logV2Poisoned bool
	logV2Session  any // ephemeral admitted projection owned by the one run controller
	authority     *reopenedAuthority
}

func OpenRunWriter(runDir string) (*RunWriter, error) {
	store, _, err := OpenReader(runDir)
	if err != nil {
		return nil, err
	}
	absolute, err := filepath.Abs(runDir)
	if err != nil {
		return nil, err
	}
	return acquire(store, filepath.Clean(absolute))
}

// ShareRunLayoutAdmission lets one locked opener and its read-only view use
// the same ephemeral generation verdict while preserving distinct blob access.
func (w *RunWriter) ShareRunLayoutAdmission(reader *Store) error {
	if w == nil || w.store == nil || reader == nil || w.runDir != reader.boundRun || w.store.boundRun != reader.boundRun || reader.layoutAdmission == nil {
		return errors.New("layout admission does not belong to locked run")
	}
	w.store.layoutAdmission = reader.layoutAdmission
	return nil
}

func acquire(store *Store, runDir string) (*RunWriter, error) {
	if err := store.checkRunDir(runDir); err != nil {
		return nil, err
	}
	dir, err := openStoreDir(runDir)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	file, err := openLockedRunFile(dir, 0)
	if err != nil {
		return nil, err
	}
	return &RunWriter{store: store, runDir: runDir, file: file}, nil
}

func openLockedRunFile(dir *os.File, flags int) (*os.File, error) {
	file, err := openRegularAt(dir, "writer.lock", unix.O_RDWR|flags)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return nil, ErrRunBusy
		}
		return nil, err
	}
	return file, nil
}

// BindRunLogV2Session attaches one projection and its already admitted next
// sequence. Append must not parse the same prefix a second time. The session
// disappears with the lock; it is never durable or shared with another run.
func (w *RunWriter) BindRunLogV2Session(session any, nextSequence int) error {
	if w == nil || session == nil || nextSequence < 1 {
		return errors.New("run log session and next sequence are required")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil || w.logV2Session != nil || w.nextLogV2 != 0 && w.nextLogV2 != nextSequence {
		return errors.New("run log writer is closed or has a different admitted sequence")
	}
	w.logV2Session = session
	w.nextLogV2 = nextSequence
	return nil
}

func (w *RunWriter) RunLogV2Session() any {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	return w.logV2Session
}

func (w *RunWriter) Close() error {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	file := w.file
	w.file = nil
	if w.authority != nil {
		w.authority.close()
		w.authority = nil
	}
	w.logV2Session = nil
	return file.Close()
}
