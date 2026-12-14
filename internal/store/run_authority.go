//go:build linux || darwin

package store

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"golang.org/x/sys/unix"
)

// reopenedAuthority belongs to one active writer. It retains observations of
// names actually used by that writer, not bytes, decisions, or a projection.
type reopenedAuthority struct {
	mu        sync.Mutex
	root, dir *os.File
	lock      *os.File
	fault     faultFunc
	log       diskObservation
	logSeen   bool
	damage    *RunLogDamageV2
	refs      map[ContentRef]referenceObservation
}

type diskObservation struct {
	dev, ino uint64
	size     int64
	kind     uint32
}

type referenceObservation struct {
	file   diskObservation
	dirs   [3]diskObservation
	synced bool
}

func diskStat(st unix.Stat_t) diskObservation {
	return diskObservation{uint64(st.Dev), st.Ino, st.Size, uint32(st.Mode) & unix.S_IFMT}
}

func observeFD(f *os.File) (diskObservation, error) {
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return diskObservation{}, err
	}
	return diskStat(st), nil
}

func observeName(dir *os.File, name string) (diskObservation, error) {
	var st unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return diskObservation{}, err
	}
	return diskStat(st), nil
}

func sameObservedDiskObject(a, b diskObservation) bool {
	return a.dev == b.dev && a.ino == b.ino && a.kind == b.kind && (a.kind == unix.S_IFDIR || a.size == b.size)
}

func requireObservedName(dir *os.File, name string, held diskObservation) error {
	named, err := observeName(dir, name)
	if err != nil {
		return fmt.Errorf("observe %s: %w", name, err)
	}
	if !sameObservedDiskObject(held, named) {
		return fmt.Errorf("observed storage name or length changed: %s", name)
	}
	return nil
}

// BindReopenedAuthority gives this locked reader a physical read boundary.
// Ordinary OpenReader callers never bind one and never synchronize or mutate.
func (w *RunWriter) BindReopenedAuthority(reader *Store) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil || reader == nil || w.authority != nil || reader.authority != nil || reader.boundRun != w.runDir {
		return errors.New("reopened authority requires its active run writer and bound reader")
	}
	root, err := openStoreDir(filepath.Dir(w.runDir))
	if err != nil {
		return err
	}
	dir, err := openStoreDirAt(root, filepath.Base(w.runDir))
	if err != nil {
		_ = root.Close()
		return err
	}
	a := &reopenedAuthority{root: root, dir: dir, lock: w.file, fault: w.store.fault, refs: make(map[ContentRef]referenceObservation)}
	if err := a.verifyRun(); err != nil {
		a.close()
		return err
	}
	w.authority, reader.authority = a, a
	return nil
}

func (a *reopenedAuthority) verifyRun() error {
	var root unix.Stat_t
	if err := unix.Lstat(a.root.Name(), &root); err != nil {
		return err
	}
	heldRoot, err := observeFD(a.root)
	if err != nil {
		return err
	}
	if !sameObservedDiskObject(heldRoot, diskStat(root)) {
		return errors.New("observed storage root changed")
	}
	if err := verifyHeldChild(a.root, a.dir); err != nil {
		return err
	}
	return verifyHeldChild(a.dir, a.lock)
}

func verifyHeldChild(parent, file *os.File) error {
	held, err := observeFD(file)
	if err != nil {
		return err
	}
	return requireObservedName(parent, filepath.Base(file.Name()), held)
}

func (a *reopenedAuthority) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	_ = a.dir.Close()
	_ = a.root.Close()
	a.refs = nil
}

func (a *reopenedAuthority) readLog() (RunLogReadV2, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f, err := openRegularAt(a.dir, RunLogV2Name, unix.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return RunLogReadV2{}, ErrRunLogIncomplete
	}
	if err != nil {
		return RunLogReadV2{}, err
	}
	defer f.Close()
	opened, err := observeFD(f)
	if err != nil {
		return RunLogReadV2{}, err
	}
	if err := inject(a.fault, "adopt.log_after_open"); err != nil {
		return RunLogReadV2{}, err
	}
	wire, err := decodeRunLogV2(f)
	if err != nil {
		return RunLogReadV2{}, err
	}
	if err := a.verifyLog(f, opened); err != nil {
		return RunLogReadV2{}, err
	}
	a.log, a.logSeen, a.damage = opened, true, wire.FirstUnreadable
	return wire, nil
}

func (a *reopenedAuthority) verifyLog(file *os.File, expected diskObservation) error {
	held, err := observeFD(file)
	if err != nil {
		return err
	}
	if !sameObservedDiskObject(held, expected) || a.logSeen && !sameObservedDiskObject(held, a.log) {
		return errors.New("observed run log identity or length changed")
	}
	if err := requireObservedName(a.dir, RunLogV2Name, held); err != nil {
		return err
	}
	return a.verifyRun()
}

type reopenedBlob struct {
	dirs []*os.File
	file *os.File
	obs  referenceObservation
}

func (a *reopenedAuthority) openBlob(ref ContentRef, checkLength bool) (*reopenedBlob, error) {
	digest, err := parseRef(ref)
	if err != nil {
		return nil, err
	}
	b := &reopenedBlob{dirs: []*os.File{a.dir}}
	for index, component := range []string{"blobs", "sha256", digest[:2]} {
		dir, err := openStoreDirAt(b.dirs[len(b.dirs)-1], component)
		if err != nil {
			b.close()
			return nil, err
		}
		b.dirs = append(b.dirs, dir)
		b.obs.dirs[index], err = observeFD(dir)
		if err != nil {
			b.close()
			return nil, err
		}
	}
	b.file, err = openRegularAt(b.dirs[len(b.dirs)-1], digest[2:], unix.O_RDONLY)
	if err != nil {
		b.close()
		return nil, err
	}
	b.obs.file, err = observeFD(b.file)
	if err != nil || checkLength && b.obs.file.size != ref.ByteLength {
		b.close()
		return nil, errors.Join(errors.New("observed reference does not have its required length"), err)
	}
	ref.ByteLength = b.obs.file.size
	if seen, ok := a.refs[ref]; ok {
		if !sameObservedDiskObject(seen.file, b.obs.file) {
			b.close()
			return nil, errors.New("observed reference identity or length changed")
		}
		for i := range seen.dirs {
			if !sameObservedDiskObject(seen.dirs[i], b.obs.dirs[i]) {
				b.close()
				return nil, errors.New("observed reference directory changed")
			}
		}
		b.obs.synced = seen.synced
	}
	return b, nil
}

func (b *reopenedBlob) verify() error {
	held, err := observeFD(b.file)
	if err != nil {
		return err
	}
	if !sameObservedDiskObject(held, b.obs.file) {
		return errors.New("opened reference changed length")
	}
	for i := 1; i < len(b.dirs); i++ {
		if err := verifyHeldChild(b.dirs[i-1], b.dirs[i]); err != nil {
			return err
		}
	}
	return requireObservedName(b.dirs[len(b.dirs)-1], filepath.Base(b.file.Name()), held)
}

func (b *reopenedBlob) close() {
	if b.file != nil {
		_ = b.file.Close()
	}
	for i := len(b.dirs) - 1; i > 0; i-- {
		_ = b.dirs[i].Close()
	}
}

func (a *reopenedAuthority) readTrustedBlob(ref ContentRef) ([]byte, error) {
	return a.readBlob(ref, true, ref.ByteLength, nil)
}

func (a *reopenedAuthority) readBlob(ref ContentRef, checkLength bool, maxBytes int64, admit func([]byte) error) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	b, err := a.openBlob(ref, checkLength)
	if err != nil {
		return nil, err
	}
	defer b.close()
	if err := inject(a.fault, "adopt.ref_after_open"); err != nil {
		return nil, err
	}
	var input io.Reader = b.file
	if maxBytes >= 0 && maxBytes < math.MaxInt64 {
		input = io.LimitReader(b.file, maxBytes+1)
	}
	data, err := io.ReadAll(input)
	if err != nil {
		return nil, err
	}
	if maxBytes >= 0 && int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("blob exceeds %d bytes", maxBytes)
	}
	if int64(len(data)) != b.obs.file.size {
		return nil, errors.New("read length differs from opened reference")
	}
	if err := errors.Join(b.verify(), a.verifyRun()); err != nil {
		return nil, err
	}
	if admit != nil {
		if err := admit(data); err != nil {
			return nil, err
		}
	}
	ref.ByteLength = b.obs.file.size
	a.refs[ref] = b.obs
	return data, nil
}

// SyncReopenedAuthority synchronizes read observations under the same writer
// that will use them. No data or semantic decision is decoded by this step.
func (w *RunWriter) SyncReopenedAuthority() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil || w.logV2Poisoned {
		return errors.New("run writer is closed or has an uncertain append")
	}
	if w.authority == nil {
		return nil // a freshly promoted writer already owns its synchronized publications
	}
	a := w.authority
	a.mu.Lock()
	defer a.mu.Unlock()
	file, err := a.sync(nil, false)
	if err != nil {
		w.logV2Poisoned = true
	}
	if file != nil {
		_ = file.Close()
	}
	return err
}

// sync returns the exact held, synchronized log file. A caller intending to
// append requests append access and keeps that descriptor until publication.
// The caller holds a.mu throughout.
func (a *reopenedAuthority) sync(extra []ContentRef, forAppend bool) (*os.File, error) {
	if !a.logSeen {
		return nil, errors.New("reopened writer has not observed a current log prefix")
	}
	if a.damage != nil {
		return nil, a.damage
	}
	if err := a.verifyRun(); err != nil {
		return nil, err
	}
	flags := unix.O_RDONLY
	if forAppend {
		flags = unix.O_RDWR | unix.O_APPEND
	}
	file, err := openRegularAt(a.dir, RunLogV2Name, flags)
	if err != nil {
		return nil, err
	}
	synced := false
	defer func() {
		if !synced {
			_ = file.Close()
		}
	}()
	if err := a.verifyLog(file, a.log); err != nil {
		return nil, err
	}
	refs, seen := make([]ContentRef, 0, len(a.refs)+len(extra)), make(map[ContentRef]bool)
	for ref := range a.refs {
		seen[ref] = true
		refs = append(refs, ref)
	}
	for _, ref := range extra {
		if !seen[ref] {
			seen[ref] = true
			refs = append(refs, ref)
		}
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].BlobRef < refs[j].BlobRef })
	for _, ref := range refs {
		if err := a.syncRef(ref); err != nil {
			return nil, fmt.Errorf("required reference %s: %w", ref.BlobRef, err)
		}
	}
	if err := syncHeldDir(file, a.fault, "adopt.log_file_sync"); err != nil {
		return nil, err
	}
	if err := syncHeldDir(a.dir, a.fault, "adopt.run_dir_sync"); err != nil {
		return nil, err
	}
	if err := syncHeldDir(a.root, a.fault, "adopt.root_dir_sync"); err != nil {
		return nil, err
	}
	if err := a.verifyLog(file, a.log); err != nil {
		return nil, err
	}
	synced = true
	return file, nil
}

func (a *reopenedAuthority) syncRef(ref ContentRef) error {
	b, err := a.openBlob(ref, true)
	if err != nil {
		return err
	}
	defer b.close()
	if err := b.verify(); err != nil {
		return err
	}
	if !b.obs.synced {
		if err := syncHeldDir(b.file, a.fault, "adopt.ref_file_sync"); err != nil {
			return err
		}
		for i := len(b.dirs) - 1; i > 0; i-- {
			if err := syncHeldDir(b.dirs[i], a.fault, "adopt.ref_dir_sync"); err != nil {
				return err
			}
		}
		if err := b.verify(); err != nil {
			return err
		}
		b.obs.synced = true
	}
	a.refs[ref] = b.obs
	return nil
}
