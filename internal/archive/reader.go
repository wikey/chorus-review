package archive

import (
	"archive/tar"
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// InvalidError preserves the four-stage archive failure identity.
type InvalidError struct {
	Stage  int
	Reason string
	cause  error
}

func (e *InvalidError) Error() string {
	return fmt.Sprintf("archive invalid at stage %d: %s", e.Stage, e.Reason)
}
func (e *InvalidError) Unwrap() error { return e.cause }

func invalid(stage int, err error) error {
	var prior *InvalidError
	if errors.As(err, &prior) {
		return prior
	}
	return &InvalidError{Stage: stage, Reason: err.Error(), cause: err}
}

type outerMember struct {
	path       string
	size       int64
	dataOffset int64
}

// File is exposed only after all four verification stages complete.
type File struct {
	path     string
	manifest Manifest
	outer    []outerMember
	byPath   map[string]outerMember
	blobs    map[string]ManifestMember
	state    run.State
	admitted run.ReducedRunLog
	identity *run.RunContractIdentity
}

// Open completes all four framing, manifest, member, and state/closure verification
// stages before exposing archive content.
func Open(path string) (*File, error) { return openThrough(path, 4) }

func openThrough(path string, through int) (*File, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, invalid(1, err)
	}
	absolute = filepath.Clean(absolute)
	outer, err := scanFraming(absolute)
	if err != nil {
		return nil, invalid(1, err)
	}
	if through == 1 {
		return nil, nil
	}
	manifestBytes, err := readSection(absolute, outer[0])
	if err != nil {
		return nil, invalid(2, err)
	}
	manifest, err := parseManifest(manifestBytes)
	if err != nil {
		return nil, invalid(2, err)
	}
	if len(outer)-1 != len(manifest.Members) {
		return nil, invalid(2, errors.New("manifest member count disagrees with archive"))
	}
	for i, declared := range manifest.Members {
		actual := outer[i+1]
		if actual.path != declared.Path || actual.size != declared.ByteLength {
			return nil, invalid(2, fmt.Errorf("member declaration %d disagrees with archive", i))
		}
	}
	if through == 2 {
		return nil, nil
	}
	if err := verifyIntegrity(absolute, outer[1:], manifest); err != nil {
		return nil, invalid(3, err)
	}
	if through == 3 {
		return nil, nil
	}
	file := &File{path: absolute, manifest: manifest, outer: outer, byPath: map[string]outerMember{}, blobs: map[string]ManifestMember{}}
	for _, member := range outer {
		file.byPath[member.path] = member
	}
	for _, member := range manifest.Members {
		if member.BlobRef != nil {
			file.blobs[*member.BlobRef] = member
		}
	}
	if err := file.validateContent(); err != nil {
		return nil, invalid(4, err)
	}
	return file, nil
}

func scanFraming(path string) ([]outerMember, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.Join(errors.New("archive is not a regular file"), err)
	}
	const framingAllowance = MaxManifestBytes + int64(MaxPayloadMembers+1)*1024 + 1024
	if info.Size() > MaxPayloadBytes+framingAllowance {
		return nil, errors.New("archive exceeds aggregate framing bound")
	}
	members := make([]outerMember, 0)
	var offset, payload int64
	zero := make([]byte, 512)
	for {
		header := make([]byte, 512)
		if _, err := io.ReadFull(file, header); err != nil {
			return nil, errors.New("truncated archive header")
		}
		offset += 512
		if bytes.Equal(header, zero) {
			second := make([]byte, 512)
			if _, err := io.ReadFull(file, second); err != nil || !bytes.Equal(second, zero) {
				return nil, errors.New("archive lacks exactly two terminal zero blocks")
			}
			offset += 512
			var trailing [1]byte
			if n, err := file.Read(trailing[:]); n != 0 || !errors.Is(err, io.EOF) {
				return nil, errors.New("archive has bytes after terminal blocks")
			}
			if len(members) < 2 || members[0].path != "manifest.json" || offset != info.Size() {
				return nil, errors.New("archive has an incomplete member set or framing")
			}
			return members, nil
		}
		name, size, err := parseCanonicalHeader(header)
		if err != nil {
			return nil, err
		}
		if len(members) == 0 {
			if name != "manifest.json" || size > MaxManifestBytes {
				return nil, errors.New("manifest.json must be first and at most 16 MiB")
			}
		} else {
			if len(members)-1 >= MaxPayloadMembers || size > MaxMemberBytes || payload > MaxPayloadBytes-size {
				return nil, errors.New("payload count or size exceeds archive bounds")
			}
			payload += size
		}
		if err := validateOuterOrder(members, name); err != nil {
			return nil, err
		}
		members = append(members, outerMember{name, size, offset})
		if _, err := io.CopyN(io.Discard, file, size); err != nil {
			return nil, errors.New("truncated member payload")
		}
		offset += size
		padding := (512 - size%512) % 512
		if padding != 0 {
			pad := make([]byte, padding)
			if _, err := io.ReadFull(file, pad); err != nil || !allZero(pad) {
				return nil, errors.New("member has truncated or nonzero padding")
			}
			offset += padding
		}
	}
}

func parseCanonicalHeader(header []byte) (string, int64, error) {
	end := bytes.IndexByte(header[:100], 0)
	if end <= 0 || !allZero(header[end:100]) {
		return "", 0, errors.New("member name is not canonical NUL-padded ASCII")
	}
	name := string(header[:end])
	if !validASCIIPath(name) {
		return "", 0, errors.New("member path exceeds the 100-byte ASCII bound")
	}
	sizeField := header[124:136]
	if sizeField[11] != 0 {
		return "", 0, errors.New("member size is not canonical octal")
	}
	for _, b := range sizeField[:11] {
		if b < '0' || b > '7' {
			return "", 0, errors.New("member size is not canonical octal")
		}
	}
	size, err := strconv.ParseInt(string(sizeField[:11]), 8, 64)
	if err != nil {
		return "", 0, err
	}
	expected, err := canonicalHeader(name, size)
	if err != nil || !bytes.Equal(expected, header) {
		return "", 0, errors.New("member header is not canonical USTAR")
	}
	return name, size, nil
}

func canonicalHeader(name string, size int64) ([]byte, error) {
	var buffer bytes.Buffer
	writer := tar.NewWriter(&buffer)
	err := writer.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Uid: 0, Gid: 0, Size: size, ModTime: time.Unix(0, 0).UTC(), Typeflag: tar.TypeReg, Format: tar.FormatUSTAR})
	if err != nil {
		return nil, err
	}
	if buffer.Len() != 512 {
		return nil, errors.New("stdlib USTAR header length changed")
	}
	return append([]byte(nil), buffer.Bytes()...), nil
}

func validateOuterOrder(prior []outerMember, name string) error {
	if len(prior) == 0 {
		if name != "manifest.json" {
			return errors.New("manifest.json is not first")
		}
		return nil
	}
	index := len(prior) - 1
	if index == 0 {
		// Historical state-led archives pass framing; manifest admission
		// names their earlier build at stage 2, never exposing a v3 reader.
		if name != store.RunLogV2Name && (!strings.HasPrefix(name, "runs/") || (!strings.HasSuffix(name, "/run-log.jsonl") && !strings.HasSuffix(name, "/state.yaml"))) {
			return errors.New("unrecognized first run member")
		}
		return nil
	}
	old := strings.HasSuffix(prior[1].path, "/state.yaml")
	runBase := strings.TrimSuffix(prior[1].path, "run-log.jsonl")
	if old {
		runBase = strings.TrimSuffix(prior[1].path, "state.yaml")
		if index == 1 {
			if name != runBase+"log.jsonl" {
				return errors.New("historical log member differs from run")
			}
			return nil
		}
	}
	if index >= 1 {
		if name == runBase+"report.md" && (index == 1 && !old || index == 2 && old) {
			return nil
		}
		if !blobRE.MatchString(name) {
			return errors.New("unknown or reordered payload member")
		}
		previous := prior[len(prior)-1].path
		if blobRE.MatchString(previous) && previous >= name {
			return errors.New("blob members are not strictly sorted")
		}
	}
	return nil
}

var errArchiveMemberDigestMismatch = errors.New("archive member digest mismatch")

func verifyIntegrity(path string, outer []outerMember, manifest Manifest) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	var total int64
	for i, member := range outer {
		declared := manifest.Members[i]
		hash := sha256.New()
		if _, err := file.Seek(member.dataOffset, io.SeekStart); err != nil {
			return err
		}
		written, err := io.CopyN(hash, file, member.size)
		if err != nil || written != declared.ByteLength {
			return errors.New("member length mismatch")
		}
		digest := "sha256:" + hex.EncodeToString(hash.Sum(nil))
		if digest != declared.Digest {
			if declared.Role == "blob" {
				return fmt.Errorf("%w: member %s", errArchiveMemberDigestMismatch, member.path)
			}
			return fmt.Errorf("member %s digest mismatch", member.path)
		}
		total += written
	}
	if total != manifest.PayloadByteLength {
		return errors.New("aggregate payload length mismatch")
	}
	return nil
}

func (f *File) validateContent() error {
	raw, err := f.readPath(f.manifest.LogMember)
	if err != nil {
		return err
	}
	// Framing/integrity and semantic admission reopen the pathname. Pin
	// stage-four log facts to the exact bytes verified at stage three.
	digest := sha256.Sum256(raw)
	if f.manifest.SourceLogDigest != "sha256:"+hex.EncodeToString(digest[:]) {
		return fmt.Errorf("%w: member %s", errArchiveMemberDigestMismatch, f.manifest.LogMember)
	}
	decoded, err := store.DecodeRunLogV2Bytes(raw)
	if err != nil {
		return err
	}
	admitted, err := run.AdmitDecodedRunLogV2(decoded, f)
	if err != nil {
		return err
	}
	if admitted.FirstUnreadable != nil {
		return admitted.FirstUnreadable
	}
	if len(admitted.Entries) != f.manifest.LogEntryCount {
		return errors.New("v2 log entry count disagrees with manifest")
	}
	reduced := admitted.State
	state := run.StateFromReducedRunLogV2(reduced)
	if state.Run.RunID != f.manifest.SourceRunID {
		return errors.New("manifest source run disagrees with log")
	}
	for _, entry := range decoded.Entries {
		for _, ref := range entry.Refs {
			member, ok := f.blobs[ref.BlobRef]
			if !ok || member.ByteLength != ref.ByteLength {
				return fmt.Errorf("archive log reference absent: %s", ref.BlobRef)
			}
		}
	}
	f.admitted = reduced
	f.identity = admitted.Identity
	f.state = state
	return nil
}

func decodeArchiveLog(reader io.Reader) ([]store.LogEntry, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, store.MaxRunLogEntryBytes), store.MaxRunLogEntryBytes)
	entries := []store.LogEntry{}
	for scanner.Scan() {
		var entry store.LogEntry
		decoder := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&entry); err != nil || entry.LogSchema != "chorus-review.log-entry.v1" || entry.Sequence != len(entries)+1 {
			return nil, errors.New("log entry has invalid schema or sequence")
		}
		entry.Facts = nil
		entries = append(entries, entry)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, errors.New("log has no complete LF-terminated entry")
	}
	return entries, nil
}

func readSection(path string, member outerMember) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if _, err := file.Seek(member.dataOffset, io.SeekStart); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(file, member.size))
	if err == nil && int64(len(data)) != member.size {
		err = errors.New("member changed after archive verification")
	}
	return data, err
}
func (f *File) readPath(path string) ([]byte, error) {
	member, ok := f.byPath[path]
	if !ok {
		return nil, os.ErrNotExist
	}
	return readSection(f.path, member)
}
func (f *File) withPathReader(path string, consume func(io.Reader) error) error {
	member, ok := f.byPath[path]
	if !ok {
		return os.ErrNotExist
	}
	file, err := os.Open(f.path)
	if err != nil {
		return err
	}
	defer file.Close()
	return consume(io.NewSectionReader(file, member.dataOffset, member.size))
}
func (f *File) lastByte(path string) (byte, error) {
	member, ok := f.byPath[path]
	if !ok || member.size == 0 {
		return 0, errors.New("member is empty or absent")
	}
	file, err := os.Open(f.path)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	var one [1]byte
	_, err = file.ReadAt(one[:], member.dataOffset+member.size-1)
	return one[0], err
}
func allZero(data []byte) bool {
	for _, b := range data {
		if b != 0 {
			return false
		}
	}
	return true
}

func (f *File) AdmittedRunState() run.State { return f.state }

// AdmittedRunLog exposes the already-verified reduction for observational
// archive readers. It never reopens the log or reconstructs execution state.
func (f *File) AdmittedRunLog() run.ReducedRunLog { return f.admitted }

// AdmittedRunIdentity shares the checked container identity with REPORT.
func (f *File) AdmittedRunIdentity() *run.RunContractIdentity { return f.identity }
func (f *File) ReadBlob(ref store.ContentRef) ([]byte, error) {
	member, ok := f.blobs[ref.BlobRef]
	if !ok || member.ByteLength != ref.ByteLength {
		return nil, os.ErrNotExist
	}
	data, err := f.readPath(member.Path)
	if err != nil {
		return nil, err
	}
	// Open verifies the complete archive once, but a later caller can read
	// through a replaced pathname. Never serve different bytes under its
	// admitted ref, even if the archive changed after that first verification.
	sum := sha256.Sum256(data)
	if member.Digest != "sha256:"+hex.EncodeToString(sum[:]) {
		return nil, fmt.Errorf("%w: member %s", errArchiveMemberDigestMismatch, member.Path)
	}
	return data, nil
}
func (f *File) ResolveBlob(blobRef string) ([]byte, store.ContentRef, error) {
	member, ok := f.blobs[blobRef]
	if !ok {
		return nil, store.ContentRef{}, os.ErrNotExist
	}
	ref := store.ContentRef{BlobRef: blobRef, ByteLength: member.ByteLength}
	data, err := f.ReadBlob(ref)
	return data, ref, err
}
func (f *File) ClosureBlob(expected store.ContentRef, needData, unknownLength bool) (store.ContentRef, []byte, error) {
	member, ok := f.blobs[expected.BlobRef]
	if !ok || (!unknownLength && member.ByteLength != expected.ByteLength) {
		return store.ContentRef{}, nil, os.ErrNotExist
	}
	actual := store.ContentRef{BlobRef: expected.BlobRef, ByteLength: member.ByteLength}
	if needData {
		data, err := f.ReadBlob(actual)
		return actual, data, err
	}
	// Every archive member was checked against the manifest at stage-3 ingress.
	// The admitted index is authority for closure; a second disk read here
	// would re-verify the same member after the archive has been admitted.
	return actual, nil, nil
}
func (f *File) BlobPath(ref store.ContentRef) (string, error) {
	member, ok := f.blobs[ref.BlobRef]
	if !ok || member.ByteLength != ref.ByteLength {
		return "", os.ErrNotExist
	}
	return f.path + "#" + member.Path, nil
}
func (f *File) Path() string          { return f.path }
func (f *File) RunID() string         { return f.manifest.SourceRunID }
func (f *File) LogLocator() string    { return f.path + "#" + f.manifest.LogMember }
func (f *File) Manifest() Manifest    { return f.manifest }
func (f *File) ReportMember() *string { return f.manifest.ReportMember }
