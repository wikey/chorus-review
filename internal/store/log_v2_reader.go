package store

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

var ErrRunLogIncomplete = errors.New("run log absent or empty: incomplete run")

// RunLogDamageV2 identifies the first record the reader could not admit.
// Reporting may consume the preceding entries; continuation refuses damage.
type RunLogDamageV2 struct {
	Sequence int
	Reason   string
}

func (d *RunLogDamageV2) Error() string {
	return fmt.Sprintf("run log first unreadable sequence %d: %s", d.Sequence, d.Reason)
}

type RunLogReadV2 struct {
	FirstEnvelope   json.RawMessage
	Entries         []RunLogEntryV2
	FirstUnreadable *RunLogDamageV2
}

func (s *Store) ReadRunLogV2(runDir string) (RunLogReadV2, error) {
	if err := s.checkRunDir(runDir); err != nil {
		return RunLogReadV2{}, err
	}
	if s.authority != nil {
		absolute, err := filepath.Abs(runDir)
		if err != nil || absolute != s.boundRun {
			return RunLogReadV2{}, errors.New("locked log read does not belong to this run")
		}
		return s.authority.readLog()
	}
	path := filepath.Join(runDir, RunLogV2Name)
	if err := requireRegular(path); errors.Is(err, os.ErrNotExist) {
		return RunLogReadV2{}, ErrRunLogIncomplete
	} else if err != nil {
		return RunLogReadV2{}, err
	}
	file, err := os.Open(path)
	if err != nil {
		return RunLogReadV2{}, err
	}
	defer file.Close()
	return decodeRunLogV2(file)
}

// decodeRunLogV2 makes one admission pass over the wire bytes. Facts are parsed
// once with UseNumber so the pure reducer consumes typed in-memory values.
// DecodeRunLogV2Bytes admits a foreign archive's already integrity-checked
// member at its one ingress boundary. Reduction remains pure and separate.
func DecodeRunLogV2Bytes(raw []byte) (RunLogReadV2, error) {
	return decodeRunLogV2(bytes.NewReader(raw))
}

// FirstRunLogV2EnvelopeBytes reads only the bounded first JSON object. It
// preserves identity presence without choosing a supported contract.
func FirstRunLogV2EnvelopeBytes(raw []byte) (json.RawMessage, error) {
	reader := bufio.NewReaderSize(bytes.NewReader(raw), MaxRunLogEntryBytes+1)
	line, err := reader.ReadSlice('\n')
	if errors.Is(err, io.EOF) && len(line) == 0 {
		return nil, ErrRunLogIncomplete
	}
	if err != nil {
		reason := err.Error()
		if errors.Is(err, io.EOF) {
			reason = "unterminated final entry"
		} else if errors.Is(err, bufio.ErrBufferFull) {
			reason = "entry exceeds maximum encoded line size"
		}
		return nil, &RunLogDamageV2{Sequence: 1, Reason: reason}
	}
	if err := checkRunLogLineSize(len(line), nil); err != nil {
		return nil, &RunLogDamageV2{Sequence: 1, Reason: err.Error()}
	}
	return firstRunLogV2Object(line)
}

func firstRunLogV2Object(line []byte) (json.RawMessage, error) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(line[:len(line)-1], &object); err != nil {
		return nil, &RunLogDamageV2{Sequence: 1, Reason: "malformed entry: " + err.Error()}
	}
	if object == nil {
		return nil, &RunLogDamageV2{Sequence: 1, Reason: "first entry must be a JSON object"}
	}
	return append(json.RawMessage(nil), line[:len(line)-1]...), nil
}

func decodeRunLogV2(input io.Reader) (RunLogReadV2, error) {
	reader := bufio.NewReaderSize(input, MaxRunLogEntryBytes+1)
	result := RunLogReadV2{Entries: []RunLogEntryV2{}}
	for {
		sequence := len(result.Entries) + 1
		line, err := reader.ReadSlice('\n')
		if errors.Is(err, io.EOF) && len(line) == 0 {
			if sequence == 1 {
				return RunLogReadV2{}, ErrRunLogIncomplete
			}
			return result, nil
		}
		if err != nil {
			reason := err.Error()
			if errors.Is(err, io.EOF) {
				reason = "unterminated final entry"
			} else if errors.Is(err, bufio.ErrBufferFull) {
				reason = "entry exceeds maximum encoded line size"
			}
			result.FirstUnreadable = &RunLogDamageV2{sequence, reason}
			return result, nil
		}
		if err := checkRunLogLineSize(len(line), nil); err != nil {
			result.FirstUnreadable = &RunLogDamageV2{sequence, err.Error()}
			return result, nil
		}
		if sequence == 1 {
			first, firstErr := firstRunLogV2Object(line)
			if firstErr != nil {
				result.FirstUnreadable = firstErr.(*RunLogDamageV2)
				return result, nil
			}
			result.FirstEnvelope = first
		}
		var entry RunLogEntryV2
		decoder := json.NewDecoder(bytes.NewReader(line[:len(line)-1]))
		decoder.DisallowUnknownFields()
		decoder.UseNumber()
		if err := decoder.Decode(&entry); err != nil {
			result.FirstUnreadable = &RunLogDamageV2{sequence, "malformed entry: " + err.Error()}
			return result, nil
		}
		var trailing any
		if decoder.Decode(&trailing) != io.EOF {
			result.FirstUnreadable = &RunLogDamageV2{sequence, "entry contains trailing material"}
			return result, nil
		}
		if err := admitRunLogV2Envelope(entry, sequence); err != nil {
			result.FirstUnreadable = &RunLogDamageV2{sequence, err.Error()}
			return result, nil
		}
		result.Entries = append(result.Entries, entry)
	}
}

func admitRunLogV2Envelope(entry RunLogEntryV2, sequence int) error {
	if entry.LogSchema != RunLogSchemaV2 || entry.Sequence != sequence || !validRunLogKindV2(entry.Kind) || entry.Facts == nil || entry.Refs == nil {
		return errors.New("wrong schema, kind, facts, refs, or sequence")
	}
	at, err := time.Parse("2006-01-02T15:04:05.000000Z", entry.ObservedAt)
	if err != nil || at.UTC().Format("2006-01-02T15:04:05.000000Z") != entry.ObservedAt {
		return errors.New("invalid UTC observation")
	}
	if entry.StepRef != nil && *entry.StepRef == "" || entry.StageRef != nil && *entry.StageRef == "" {
		return errors.New("empty step or stage reference")
	}
	if sequence == 1 {
		if entry.Kind != "run_created" || entry.LayoutGeneration == nil || *entry.LayoutGeneration == "" {
			return errors.New("first entry lacks run creation or layout generation")
		}
	} else if entry.LayoutGeneration != nil {
		return errors.New("later entry restates layout generation")
	}
	for _, ref := range entry.Refs {
		if _, err := parseRef(ref); err != nil {
			return err
		}
	}
	return nil
}

func nextRunLogV2Sequence(path string) (int, error) {
	if err := requireRegular(path); errors.Is(err, os.ErrNotExist) {
		return 1, nil
	} else if err != nil {
		return 0, err
	}
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	read, err := decodeRunLogV2(file)
	if err != nil {
		return 0, err
	}
	if read.FirstUnreadable != nil {
		return 0, read.FirstUnreadable
	}
	return len(read.Entries) + 1, nil
}
