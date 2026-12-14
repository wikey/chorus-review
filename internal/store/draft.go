package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// RunDraft owns only bytes copied for one prospective run. Input ingress lives
// outside this directory and is never removed on draft rejection.
type RunDraft struct {
	store    *Store
	path     string
	id       string
	promoted bool
}

func (s *Store) CreateRunDraft(id string) (*RunDraft, error) {
	if s == nil || !safeID(id) || s.root == "" {
		return nil, errors.New("invalid draft run identity")
	}
	path := filepath.Join(s.root, ".draft-"+id)
	if err := os.Mkdir(path, 0700); err != nil {
		return nil, err
	}
	draft := &RunDraft{store: s, path: path, id: id}
	for _, dir := range []string{filepath.Join(path, "blobs"), filepath.Join(path, "blobs", "sha256")} {
		if _, err := ensureDir(dir); err != nil {
			_ = draft.Discard()
			return nil, err
		}
	}
	return draft, nil
}
func (d *RunDraft) Store() (*Store, error) {
	if d == nil || d.promoted || !strings.HasPrefix(filepath.Base(d.path), ".draft-") {
		return nil, errors.New("inactive run draft")
	}
	return d.store.DraftStore(d.path)
}
func (d *RunDraft) Discard() error {
	if d == nil || d.promoted {
		return nil
	}
	if filepath.Dir(d.path) != d.store.root || filepath.Base(d.path) != ".draft-"+d.id {
		return errors.New("draft path differs from its owning run")
	}
	return os.RemoveAll(d.path)
}
func (d *RunDraft) Promote() (*RunWriter, string, error) {
	if d == nil || d.promoted {
		return nil, "", errors.New("run draft already promoted")
	}
	target := filepath.Join(d.store.root, d.id)
	if filepath.Dir(d.path) != d.store.root || filepath.Base(d.path) != ".draft-"+d.id {
		return nil, "", errors.New("draft path differs from its owning run")
	}
	parent, err := openStoreDir(d.store.root)
	if err != nil {
		return nil, "", err
	}
	defer parent.Close()
	name := filepath.Base(d.path)
	parentFD := int(parent.Fd())
	dir, err := openStoreDirAt(parent, name)
	if err != nil {
		return nil, "", err
	}
	defer dir.Close()
	lock, err := openLockedRunFile(dir, unix.O_CREAT|unix.O_EXCL)
	if err != nil {
		return nil, "", err
	}
	defer func() {
		if lock != nil {
			_ = lock.Close()
		}
	}()
	if err = lock.Sync(); err != nil {
		return nil, "", err
	}
	if err = syncDraftBlobLayout(dir, d.store.fault); err != nil {
		return nil, "", err
	}
	if err = inject(d.store.fault, "draft.publish"); err != nil {
		return nil, "", err
	}
	if err = renameNoReplaceAt(parentFD, name, parentFD, d.id); err != nil {
		return nil, "", err
	}
	d.promoted = true
	if err = syncHeldDir(parent, d.store.fault, "draft.dir_sync"); err != nil {
		return nil, target, err
	}
	bound, err := d.store.BoundRun(target)
	if err != nil {
		return nil, target, err
	}
	writer := &RunWriter{store: bound, runDir: target, file: lock}
	lock = nil
	return writer, target, nil
}

// PutBlob has already synchronized any content and shard entries. Include the
// empty initial layout as well, since a draft can be promoted with no blobs.
func syncDraftBlobLayout(dir *os.File, fault faultFunc) error {
	blobs, err := openStoreDirAt(dir, "blobs")
	if err != nil {
		return err
	}
	defer blobs.Close()
	sha256, err := openStoreDirAt(blobs, "sha256")
	if err != nil {
		return err
	}
	defer sha256.Close()
	if err := syncHeldDir(sha256, fault, "draft.sha256_dir_sync"); err != nil {
		return err
	}
	if err := syncHeldDir(blobs, fault, "draft.blobs_dir_sync"); err != nil {
		return err
	}
	return syncHeldDir(dir, fault, "draft.file_tree_sync")
}
