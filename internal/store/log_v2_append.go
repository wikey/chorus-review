package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	RunLogV2Name        = "run-log.jsonl"
	MaxRunLogEntryBytes = 65536 // encoded line including its LF terminator
)

func checkRunLogLineSize(size int, step *string) error {
	if size <= MaxRunLogEntryBytes {
		return nil
	}
	label := "<run>"
	if step != nil && *step != "" {
		label = *step
	}
	return fmt.Errorf("step %s: run log entry size %d exceeds %d", label, size, MaxRunLogEntryBytes)
}

// AppendRunLogV2 publishes new content and appends its admitted entry while
// holding the run's nonblocking writer lock. External refs must have been
// durably published before this call. The admission callback checks the
// kind-specific facts before any new content or entry is published.
func (w *RunWriter) AppendRunLogV2(entry RunLogEntryV2, content [][]byte, admit func(RunLogEntryV2) error) (RunLogEntryV2, error) {
	if w == nil {
		return RunLogEntryV2{}, errors.New("writer is closed")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil || w.logV2Poisoned {
		return RunLogEntryV2{}, errors.New("run log writer is closed or has an uncertain append")
	}
	if admit == nil {
		return RunLogEntryV2{}, errors.New("run log admission is required")
	}
	path := filepath.Join(w.runDir, RunLogV2Name)
	if w.nextLogV2 == 0 {
		if w.authority != nil {
			return RunLogEntryV2{}, errors.New("reopened writer has no admitted log sequence")
		}
		next, err := nextRunLogV2Sequence(path)
		if err != nil {
			return RunLogEntryV2{}, err
		}
		w.nextLogV2 = next
	}
	if entry.Sequence != w.nextLogV2 {
		return RunLogEntryV2{}, fmt.Errorf("run log sequence %d, expected %d", entry.Sequence, w.nextLogV2)
	}
	if entry.LogSchema != RunLogSchemaV2 || !validRunLogKindV2(entry.Kind) || entry.Facts == nil || entry.Refs == nil || entry.ObservedAt == "" {
		return RunLogEntryV2{}, errors.New("invalid run log envelope")
	}
	if entry.Sequence == 1 {
		if entry.Kind != "run_created" || entry.LayoutGeneration == nil || *entry.LayoutGeneration == "" {
			return RunLogEntryV2{}, errors.New("first run log entry lacks layout generation")
		}
	} else if entry.LayoutGeneration != nil {
		return RunLogEntryV2{}, errors.New("later run log entry restates layout generation")
	}
	// The store checked and synced external content at publication. Reject an
	// absent member before an entry can reference it, without rehashing bytes.
	adoptRefs := entry.Refs
	if w.authority == nil {
		for _, ref := range entry.Refs {
			member, err := w.store.BlobPath(ref)
			if err != nil {
				return RunLogEntryV2{}, err
			}
			if err := requireRegular(member); err != nil {
				return RunLogEntryV2{}, err
			}
			info, err := os.Stat(member)
			if err != nil || info.Size() != ref.ByteLength {
				return RunLogEntryV2{}, errors.Join(errors.New("run log ref is not published at its declared length"), err)
			}
		}
	}
	entry.Refs = append([]ContentRef{}, entry.Refs...)
	for _, data := range content {
		digest := w.store.digest(data)
		ref := ContentRef{BlobRef: "sha256:" + digest, ByteLength: int64(len(data))}
		if _, err := parseRef(ref); err != nil {
			return RunLogEntryV2{}, err
		}
		entry.Refs = append(entry.Refs, ref)
	}
	if err := admit(entry); err != nil {
		return RunLogEntryV2{}, err
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return RunLogEntryV2{}, err
	}
	line = append(line, '\n')
	step := entry.StepRef
	if step == nil {
		if fact, ok := entry.Facts["step"].(string); ok {
			step = &fact
		}
	}
	if err := checkRunLogLineSize(len(line), step); err != nil {
		return RunLogEntryV2{}, err
	}
	var file *os.File
	if w.authority != nil {
		a := w.authority
		a.mu.Lock()
		defer a.mu.Unlock()
		file, err = a.sync(adoptRefs, true)
		if err != nil {
			w.logV2Poisoned = true
			return RunLogEntryV2{}, err
		}
		defer file.Close()
	}
	for _, data := range content {
		if _, err := w.store.PutBlob(data); err != nil {
			return RunLogEntryV2{}, err
		}
	}
	if err := inject(w.store.fault, "run-log.before_append"); err != nil {
		return RunLogEntryV2{}, err
	}
	var created bool
	if w.authority != nil {
		if err := w.authority.verifyLog(file, w.authority.log); err != nil {
			return RunLogEntryV2{}, err
		}
	} else {
		file, err = os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			if err := requireRegular(path); err != nil {
				return RunLogEntryV2{}, err
			}
			file, err = os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
		} else if err == nil {
			created = true
		}
		if err != nil {
			return RunLogEntryV2{}, err
		}
	}
	// A short write, callback failure, or failed sync leaves the current writer
	// unusable. Never overwrite or truncate a possibly torn tail.
	w.logV2Poisoned = true
	writePart := func(data []byte) error {
		n, err := file.Write(data)
		if err == nil && n != len(data) {
			return io.ErrShortWrite
		}
		return err
	}
	var writeErr error
	if w.store.fault != nil && len(line) > 1 {
		// Only injected test writers expose a crash between two write calls.
		// Production writers issue one append write for the complete line.
		half := len(line) / 2
		writeErr = writePart(line[:half])
		if writeErr == nil {
			writeErr = inject(w.store.fault, "run-log.after_partial_bytes")
		}
		if writeErr == nil {
			writeErr = writePart(line[half:])
		}
	} else {
		writeErr = writePart(line)
	}
	if writeErr == nil {
		writeErr = inject(w.store.fault, "run-log.after_append_bytes")
	}
	if writeErr == nil {
		writeErr = inject(w.store.fault, "run-log.file_sync")
	}
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if writeErr == nil {
		writeErr = inject(w.store.fault, "run-log.after_file_sync")
	}
	if writeErr == nil && w.authority != nil {
		a := w.authority
		a.log.size += int64(len(line))
		writeErr = a.verifyLog(file, a.log)
	}
	closeErr := file.Close()
	if writeErr != nil {
		return RunLogEntryV2{}, writeErr
	}
	if closeErr != nil {
		return RunLogEntryV2{}, closeErr
	}
	if created {
		if err := syncDirFault(w.runDir, w.store.fault, "run-log.dir_sync"); err != nil {
			return RunLogEntryV2{}, err
		}
	}
	if err := inject(w.store.fault, "run-log.after_dir_sync"); err != nil {
		return RunLogEntryV2{}, err
	}
	w.nextLogV2++
	w.logV2Poisoned = false
	return entry, nil
}
