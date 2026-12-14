package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	ErrCollision             = errors.New("content digest collision")
	ErrPresentedBlobMismatch = errors.New("presented blob digest mismatch")
	ErrRunBusy               = errors.New("run writer busy")
)

type ContentRef struct {
	BlobRef    string `json:"blob_ref" yaml:"blob_ref"`
	ByteLength int64  `json:"byte_length" yaml:"byte_length"`
}
type Warning struct {
	Path string      `json:"path"`
	Mode os.FileMode `json:"mode"`
}
type LogEntry struct {
	LogSchema  string          `json:"log_schema"`
	Sequence   int             `json:"sequence"`
	ObservedAt string          `json:"observed_at"`
	Kind       string          `json:"kind"`
	StageRef   *string         `json:"stage_ref"`
	StepRef    *string         `json:"step_ref"`
	SubjectRef *string         `json:"subject_ref"`
	Outcome    *string         `json:"outcome"`
	Refs       []ContentRef    `json:"refs"`
	Facts      json.RawMessage `json:"facts"`
}
type Event struct {
	Kind       string
	StageRef   *string
	StepRef    *string
	SubjectRef *string
	Outcome    *string
	Refs       []ContentRef
	Facts      any
}
type Store struct {
	root, blobs     string
	fault           faultFunc
	digest          func([]byte) string
	boundRun        string
	layoutAdmission *layoutAdmission
	authority       *reopenedAuthority
}
type layoutAdmission struct {
	once  sync.Once
	err   error
	value any
}

// AdmitRunLayoutOnce checks one run's generation only on the first semantic
// admission for this bound reader. A fresh opener receives a fresh token.
func (s *Store) AdmitRunLayoutOnce(runDir string, check func() error) error {
	_, err := s.AdmitRunContractOnce(runDir, func() (any, error) { return nil, check() })
	return err
}

// AdmitRunContractOnce shares the run owner's checked identity result through
// the existing opener. The store neither interprets it nor grants execution.
func (s *Store) AdmitRunContractOnce(runDir string, check func() (any, error)) (any, error) {
	if s == nil || s.boundRun != runDir || s.layoutAdmission == nil {
		return check()
	}
	s.layoutAdmission.once.Do(func() {
		s.layoutAdmission.value, s.layoutAdmission.err = check()
	})
	return s.layoutAdmission.value, s.layoutAdmission.err
}

func OpenWriter(root string) (*Store, []Warning, error) {
	return openWriter(root, nil)
}
func openWriter(root string, fault faultFunc) (*Store, []Warning, error) {
	if root == "" {
		return nil, nil, errors.New("storage root is required")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, nil, err
	}
	root = filepath.Clean(absolute)
	paths := []string{root}
	var warnings []Warning
	for _, path := range paths {
		created, err := ensureDir(path)
		if err != nil {
			return nil, nil, err
		}
		if !created {
			warning, err := modeWarning(path, true)
			if err != nil {
				return nil, nil, err
			}
			if warning != nil {
				warnings = append(warnings, *warning)
			}
		}
	}
	// The configured parent is outside the managed store. Sync the root's
	// name even after an earlier open left it visible but unacknowledged.
	parent, err := os.Open(filepath.Dir(root))
	if err != nil {
		return nil, nil, err
	}
	defer parent.Close()
	if err := syncHeldDir(parent, fault, "store.root_parent_sync"); err != nil {
		return nil, nil, err
	}
	return newStore(root, fault), warnings, nil
}
func OpenReader(runDir string) (*Store, []Warning, error) {
	absolute, err := filepath.Abs(runDir)
	if err != nil {
		return nil, nil, err
	}
	runDir = filepath.Clean(absolute)
	root := filepath.Dir(runDir)
	if !safeID(filepath.Base(runDir)) {
		return nil, nil, errors.New("run locator must be an existing storage/<id> directory")
	}
	// Both earlier v2 and v1 layouts must reach their own log-generation
	// admission before any current-generation content directory is required.
	// This reader binds the path but never supplies missing run content.
	paths := []string{root, runDir}
	for _, path := range paths {
		if err := requireDir(path); err != nil {
			return nil, nil, err
		}
	}
	var warnings []Warning
	for _, path := range paths {
		warning, err := modeWarning(path, true)
		if err != nil {
			return nil, nil, err
		}
		if warning != nil {
			warnings = append(warnings, *warning)
		}
	}
	bound := newStore(root, nil)
	bound.blobs = filepath.Join(runDir, "blobs", "sha256")
	bound.boundRun, bound.layoutAdmission = runDir, &layoutAdmission{}
	return bound, warnings, nil
}
func newStore(root string, fault faultFunc) *Store {
	return &Store{
		root: root, blobs: filepath.Join(root+".pre-run-inputs", "blobs", "sha256"), fault: fault,
		digest: func(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) },
	}
}
func (s *Store) Root() string { return s.root }
func (s *Store) AttemptRoot() string {
	return filepath.Join(filepath.Dir(filepath.Dir(s.blobs)), "attempts")
}
func (s *Store) BoundRun(runDir string) (*Store, error) {
	if err := s.checkRunDir(runDir); err != nil {
		return nil, err
	}
	path := filepath.Join(runDir, "blobs", "sha256")
	if err := requireDir(path); err != nil {
		return nil, err
	}
	bound := *s
	bound.blobs = path
	bound.boundRun, bound.layoutAdmission, bound.authority = runDir, &layoutAdmission{}, nil
	return &bound, nil
}
func (s *Store) DraftStore(path string) (*Store, error) {
	if filepath.Dir(path) != s.root || !strings.HasPrefix(filepath.Base(path), ".draft-") {
		return nil, errors.New("draft outside storage root")
	}
	if err := requireDir(filepath.Join(path, "blobs", "sha256")); err != nil {
		return nil, err
	}
	bound := *s
	bound.blobs = filepath.Join(path, "blobs", "sha256")
	bound.authority = nil
	return &bound, nil
}
func (s *Store) BlobPath(ref ContentRef) (string, error) {
	digest, err := parseRef(ref)
	if err != nil {
		return "", err
	}
	return filepath.Join(s.blobs, digest[:2], digest[2:]), nil
}

// PutBlob publishes exact bytes under their SHA-256 identity without replacement
// and treats non-identical existing bytes as a collision.
func (s *Store) PutBlob(data []byte) (ContentRef, error) {
	ref := ContentRef{"sha256:" + s.digest(data), int64(len(data))}
	digest, err := parseRef(ref)
	if err != nil {
		return ContentRef{}, errors.New("digest function returned invalid digest")
	}
	shard, err := s.openBlobShard(digest[:2])
	if err != nil {
		return ContentRef{}, err
	}
	defer shard.Close()
	_, err = atomicWriteAt(shard, digest[2:], data, s.fault, "blob", true)
	return ref, err
}

func (s *Store) openBlobShard(shard string) (*os.File, error) {
	base := filepath.Dir(filepath.Dir(s.blobs))
	var dir *os.File
	var err error
	if base == s.root+".pre-run-inputs" {
		parent, err := os.Open(filepath.Dir(base))
		if err != nil {
			return nil, err
		}
		dir, err = ensureSyncedStoreDirAt(parent, filepath.Base(base), s.fault, "blob.base_parent_sync")
		_ = parent.Close()
		if err != nil {
			return nil, err
		}
	} else if dir, err = openStoreDir(base); err != nil {
		return nil, err
	}
	for _, step := range []struct{ name, point string }{
		{"blobs", "blob.blobs_parent_sync"},
		{"sha256", "blob.sha256_parent_sync"},
		{shard, "blob.shard_parent_sync"},
	} {
		next, err := ensureSyncedStoreDirAt(dir, step.name, s.fault, step.point)
		_ = dir.Close()
		if err != nil {
			return nil, err
		}
		dir = next
	}
	return dir, nil
}

// PreRunInputs can read presented sources but cannot open a writer or create storage.
type PreRunInputs struct{ store *Store }

// OpenPreRunInputs binds the configured store's sibling input area without I/O.
func OpenPreRunInputs(root string) PreRunInputs {
	return PreRunInputs{store: newStore(filepath.Clean(root), nil)}
}

// ErrBlobOversized is exposed only by the selected-source intake accessor.
var ErrBlobOversized = errors.New("presented blob oversized")

func (p PreRunInputs) ResolveBlobBounded(blobRef string, maxBytes int64) ([]byte, ContentRef, error) {
	if maxBytes < 0 {
		return nil, ContentRef{}, errors.New("blob byte limit cannot be negative")
	}
	return p.store.resolveBlob(blobRef, maxBytes, true)
}

func (s *Store) ResolveBlob(blobRef string) ([]byte, ContentRef, error) {
	return s.resolveBlob(blobRef, -1, false)
}

func (s *Store) ResolveBlobBounded(blobRef string, maxBytes int64) ([]byte, ContentRef, error) {
	if maxBytes < 0 {
		return nil, ContentRef{}, errors.New("blob byte limit cannot be negative")
	}
	return s.resolveBlob(blobRef, maxBytes, false)
}

func (s *Store) resolveBlob(blobRef string, maxBytes int64, intake bool) ([]byte, ContentRef, error) {
	reference := ContentRef{BlobRef: blobRef}
	digest, err := parseRef(reference)
	if err != nil {
		return nil, ContentRef{}, err
	}
	if s.authority != nil {
		var admitted ContentRef
		data, err := s.authority.readBlob(reference, false, maxBytes, func(data []byte) error {
			_, ref, err := s.admitPresentedBlob(digest, data)
			admitted = ref
			return err
		})
		return data, admitted, err
	}
	path := filepath.Join(s.blobs, digest[:2], digest[2:])
	if err := requireRegular(path); err != nil {
		return nil, ContentRef{}, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, ContentRef{}, err
	}
	defer file.Close()
	var reader io.Reader = file
	if maxBytes >= 0 {
		reader = io.LimitReader(file, maxBytes+1)
	}
	data, err := io.ReadAll(reader)
	if intake && int64(len(data)) > maxBytes {
		return nil, ContentRef{}, ErrBlobOversized
	}
	if err != nil {
		return nil, ContentRef{}, err
	}
	if maxBytes >= 0 && int64(len(data)) > maxBytes {
		return nil, ContentRef{}, fmt.Errorf("blob exceeds %d bytes", maxBytes)
	}
	return s.admitPresentedBlob(digest, data)
}

func (s *Store) admitPresentedBlob(digest string, data []byte) ([]byte, ContentRef, error) {
	if s.digest(data) != digest {
		return nil, ContentRef{}, ErrPresentedBlobMismatch
	}
	return data, ContentRef{BlobRef: "sha256:" + digest, ByteLength: int64(len(data))}, nil
}

func (s *Store) ReadBlob(ref ContentRef) ([]byte, error) {
	if s.authority != nil {
		return s.authority.readTrustedBlob(ref)
	}
	digest, err := parseRef(ref)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(s.blobs, digest[:2], digest[2:])
	if err := requireRegular(path); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// TrustedBlobRef supplies the length of a run-local string-only reference
// already admitted into managed content. External blob references must still
// enter through ResolveBlob or ResolveBlobBounded to verify their identity.
func (s *Store) TrustedBlobRef(blobRef string) (ContentRef, error) {
	ref := ContentRef{BlobRef: blobRef}
	path, err := s.BlobPath(ref)
	if err != nil {
		return ContentRef{}, err
	}
	if err := requireRegular(path); err != nil {
		return ContentRef{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return ContentRef{}, err
	}
	ref.ByteLength = info.Size()
	return ref, nil
}

func (s *Store) ReadState(runDir string) ([]byte, error) {
	if err := s.checkRunDir(runDir); err != nil {
		return nil, err
	}
	path := filepath.Join(runDir, "state.yaml")
	if err := requireRegular(path); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}
func (s *Store) checkRunDir(runDir string) error {
	absolute, err := filepath.Abs(runDir)
	if err != nil {
		return err
	}
	if filepath.Dir(filepath.Clean(absolute)) != s.root || !safeID(filepath.Base(absolute)) {
		return errors.New("run path is outside this store")
	}
	return requireDir(absolute)
}

func parseRef(ref ContentRef) (string, error) {
	if !strings.HasPrefix(ref.BlobRef, "sha256:") || ref.ByteLength < 0 {
		return "", errors.New("invalid content ref")
	}
	digest := strings.TrimPrefix(ref.BlobRef, "sha256:")
	if len(digest) != 64 {
		return "", errors.New("invalid content ref")
	}
	if _, err := hex.DecodeString(digest); err != nil || strings.ToLower(digest) != digest {
		return "", errors.New("invalid content ref")
	}
	return digest, nil
}
func safeID(id string) bool {
	return id != "" && id != "." && id != ".." && filepath.Base(id) == id && !strings.ContainsAny(id, `/\\`)
}
func ensureDir(path string) (bool, error) {
	if err := os.Mkdir(path, 0o700); err == nil {
		return true, nil
	} else if !errors.Is(err, os.ErrExist) {
		return false, err
	}
	return false, requireDir(path)
}
func requireDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", path)
	}
	return nil
}
func requireRegular(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	return nil
}
func modeWarning(path string, directory bool) (*Warning, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	want := os.FileMode(0o600)
	if directory {
		want = 0o700
	}
	if info.Mode().Perm()&^want != 0 {
		return &Warning{path, info.Mode().Perm()}, nil
	}
	return nil, nil
}
