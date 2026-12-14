package archive

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wikey/chorus-review/internal/fsrename"
	"github.com/wikey/chorus-review/internal/store"
)

// CreateResult contains the successful source snapshot and archive identity.
type CreateResult struct {
	Source        string
	RunID         string
	Revision      int
	StateDigest   string
	Archive       string
	ArchiveDigest string
	ByteLength    int64
	MemberCount   int
}

// CreateError carries the stable archive-command-result failure code.
type CreateError struct {
	Code                 string
	Err                  error
	PublicationCompleted bool
}

func (e *CreateError) Error() string { return e.Err.Error() }
func (e *CreateError) Unwrap() error { return e.Err }

// Writer fault points are temp_created, manifest, member, stream, file_sync,
// close, publish, published, and dir_sync.
type Writer struct{ Fault func(string) error }

// Create captures one locked live-run snapshot and publishes a canonical,
// uncompressed, no-replace archive without mutating the source run.
func Create(ctx context.Context, source, output string) (CreateResult, error) {
	return (Writer{}).Create(ctx, source, output)
}

func (w Writer) Create(ctx context.Context, source, output string) (result CreateResult, err error) {
	result.Source, _ = filepath.Abs(source)
	result.Source = filepath.Clean(result.Source)
	result.Archive, _ = filepath.Abs(output)
	result.Archive = filepath.Clean(result.Archive)
	if !strings.HasSuffix(result.Archive, ".chorus") {
		return result, coded("archive_publication_failed", errors.New("archive destination must end in .chorus"))
	}
	if _, statErr := os.Lstat(result.Archive); statErr == nil {
		return result, coded("archive_destination_exists", errors.New("archive destination already exists"))
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return result, coded("archive_publication_failed", statErr)
	}
	snapshot, reader, snapErr := captureV3Snapshot(result.Source)
	if snapErr != nil {
		if errors.Is(snapErr, store.ErrRunBusy) {
			return result, coded("writer_conflict", errors.New("run writer is busy"))
		}
		return result, coded("invalid_live_run", snapErr)
	}
	result.Source, result.RunID = snapshot.RunDir, snapshot.RunID
	manifest, manifestBytes, manifestErr := buildManifest(snapshot)
	if manifestErr != nil {
		return result, coded("archive_limit_exceeded", manifestErr)
	}
	result.MemberCount = len(manifest.Members)
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	parent := filepath.Dir(result.Archive)
	dir, dirErr := fsrename.OpenParent(parent)
	if dirErr != nil {
		return result, coded("archive_publication_failed", errors.Join(errors.New("archive destination directory is invalid"), dirErr))
	}
	defer dir.Close()
	temp, tempErr := os.CreateTemp(parent, ".chorus-archive-")
	if tempErr != nil {
		return result, coded("archive_publication_failed", tempErr)
	}
	tempPath := temp.Name()
	published := false
	defer func() {
		_ = temp.Close()
		if !published {
			_ = os.Remove(tempPath)
		}
	}()
	if err = w.inject("temp_created"); err != nil {
		return result, coded("archive_publication_failed", err)
	}
	digest := sha256.New()
	counter := &countWriter{writer: io.MultiWriter(temp, digest)}
	tarWriter := tar.NewWriter(counter)
	writeMember := func(name string, size int64, input io.Reader) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := w.inject("member"); err != nil {
			return err
		}
		header := &tar.Header{Name: name, Mode: 0o600, Uid: 0, Gid: 0, Size: size, ModTime: time.Unix(0, 0).UTC(), Typeflag: tar.TypeReg, Format: tar.FormatUSTAR}
		if err := tarWriter.WriteHeader(header); err != nil {
			return err
		}
		written, err := io.Copy(tarWriter, &contextReader{ctx: ctx, reader: input, fault: func() error { return w.inject("stream") }})
		if err != nil || written != size {
			return errors.Join(fmt.Errorf("member %s wrote %d of %d bytes", name, written, size), err)
		}
		return nil
	}
	if err = w.inject("manifest"); err == nil {
		err = writeMember("manifest.json", int64(len(manifestBytes)), bytes.NewReader(manifestBytes))
	}
	for i := range manifest.Members {
		if err != nil {
			break
		}
		member := manifest.Members[i]
		switch member.Role {
		case "log":
			err = writeMember(member.Path, member.ByteLength, bytes.NewReader(snapshot.LogBytes))
		case "report":
			err = writeMember(member.Path, member.ByteLength, bytes.NewReader(snapshot.ReportBytes))
		case "blob":
			path, pathErr := reader.BlobPath(store.ContentRef{BlobRef: *member.BlobRef, ByteLength: member.ByteLength})
			if pathErr != nil {
				err = pathErr
				break
			}
			var input *os.File
			input, err = os.Open(path)
			if err == nil {
				err = writeMember(member.Path, member.ByteLength, input)
			}
			if input != nil {
				err = errors.Join(err, input.Close())
			}
		}
	}
	if err == nil {
		err = tarWriter.Close()
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return result, err
		}
		return result, coded("archive_publication_failed", err)
	}
	if err = w.inject("file_sync"); err == nil {
		err = temp.Sync()
	}
	if err == nil {
		err = w.inject("close")
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return result, coded("archive_publication_failed", err)
	}
	if _, verifyErr := Open(tempPath); verifyErr != nil {
		// A local member whose bytes no longer match its admitted identity
		// remains an invalid member, even though the trusted live resolver
		// deferred that verdict until archive ingress verifies the output.
		code := "archive_publication_failed"
		if errors.Is(verifyErr, errArchiveMemberDigestMismatch) {
			code = "archive_member_invalid"
		}
		return result, coded(code, fmt.Errorf("writer produced unverifiable archive: %w", verifyErr))
	}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if err = w.inject("publish"); err != nil {
		return result, coded("archive_publication_failed", err)
	}
	err = fsrename.NoReplace(tempPath, result.Archive)
	if errors.Is(err, os.ErrExist) {
		return result, coded("archive_destination_exists", errors.New("archive destination already exists"))
	}
	if err != nil {
		return result, coded("archive_publication_failed", err)
	}
	published = true
	if err = w.inject("published"); err == nil {
		err = w.inject("dir_sync")
	}
	if err == nil {
		err = dir.Sync()
	}
	if err != nil {
		return result, &CreateError{Code: "archive_publication_failed", Err: fmt.Errorf("archive is visible but synchronization was not acknowledged: %w", err), PublicationCompleted: true}
	}
	result.ArchiveDigest = "sha256:" + hex.EncodeToString(digest.Sum(nil))
	result.ByteLength = counter.count
	return result, nil
}

func buildManifest(snapshot v3Snapshot) (Manifest, []byte, error) {
	logDigest := digestBytes(snapshot.LogBytes)
	members := []ManifestMember{{Path: store.RunLogV2Name, Role: "log", ByteLength: int64(len(snapshot.LogBytes)), Digest: logDigest}}
	var reportPath *string
	if snapshot.ReportBytes != nil {
		path := "report.md"
		reportPath = &path
		members = append(members, ManifestMember{Path: path, Role: "report", ByteLength: int64(len(snapshot.ReportBytes)), Digest: digestBytes(snapshot.ReportBytes)})
	}
	for _, ref := range snapshot.Blobs {
		blobRef := ref.BlobRef
		members = append(members, ManifestMember{Path: blobPath(blobRef), Role: "blob", ByteLength: ref.ByteLength, Digest: blobRef, BlobRef: &blobRef})
	}
	var total int64
	for _, member := range members {
		if member.ByteLength > MaxMemberBytes || total > MaxPayloadBytes-member.ByteLength {
			return Manifest{}, nil, errors.New("archive member or aggregate exceeds bounds")
		}
		total += member.ByteLength
	}
	if len(members) > MaxPayloadMembers {
		return Manifest{}, nil, errors.New("archive member count exceeds bounds")
	}
	manifest := Manifest{Schema: "chorus-review.archive-manifest.v3", Format: "ustar", FormatVersion: 3,
		SourceRunID: snapshot.RunID, SourceLogDigest: logDigest,
		LogMember: store.RunLogV2Name, ReportMember: reportPath,
		LogEntryCount: len(snapshot.Entries), PayloadByteLength: total, Members: members}
	data, err := canonicalManifest(manifest)
	if err == nil && int64(len(data)) > MaxManifestBytes {
		err = errors.New("archive manifest exceeds bounds")
	}
	return manifest, data, err
}

func digestBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}
func coded(code string, err error) error { return &CreateError{Code: code, Err: err} }
func (w Writer) inject(point string) error {
	if w.Fault != nil {
		return w.Fault(point)
	}
	return nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
	fault  func() error
}

func (r *contextReader) Read(data []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if err := r.fault(); err != nil {
		return 0, err
	}
	return r.reader.Read(data)
}

type countWriter struct {
	writer io.Writer
	count  int64
}

func (w *countWriter) Write(data []byte) (int, error) {
	n, err := w.writer.Write(data)
	w.count += int64(n)
	return n, err
}
