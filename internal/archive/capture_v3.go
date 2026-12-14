package archive

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

type v3Snapshot struct {
	RunDir, RunID         string
	LogBytes, ReportBytes []byte
	Entries               []store.RunLogEntryV2
	Blobs                 []store.ContentRef
}

// Capture requires exclusive custody while it selects one log prefix and
// inventories only that run's content directory. No stored state is read.
func captureV3Snapshot(runDir string) (v3Snapshot, *store.Store, error) {
	writer, err := store.OpenRunWriter(runDir)
	if err != nil {
		return v3Snapshot{}, nil, err
	}
	defer writer.Close()
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		return v3Snapshot{}, nil, err
	}
	wire, err := run.ReadReducedRunLogV2(reader, runDir)
	if err != nil {
		return v3Snapshot{}, nil, run.ClassifyMissingRunLogV2(reader, runDir, err)
	}
	if wire.FirstUnreadable != nil {
		return v3Snapshot{}, nil, wire.FirstUnreadable
	}
	if wire.State.RunID != filepath.Base(runDir) {
		return v3Snapshot{}, nil, errors.New("archive source run identity differs from log")
	}
	raw, err := os.ReadFile(filepath.Join(runDir, store.RunLogV2Name))
	if err != nil || !bytes.HasSuffix(raw, []byte{'\n'}) {
		return v3Snapshot{}, nil, errors.Join(errors.New("v2 log is not a complete prefix"), err)
	}
	// Only the v2 entry refs, not a type registry, define required content.
	required := map[string]int64{}
	for _, entry := range wire.Entries {
		for _, ref := range entry.Refs {
			if old, ok := required[ref.BlobRef]; ok && old != ref.ByteLength {
				return v3Snapshot{}, nil, errors.New("run log names conflicting content lengths")
			}
			required[ref.BlobRef] = ref.ByteLength
		}
	}
	root := filepath.Join(runDir, "blobs", "sha256")
	shards, err := os.ReadDir(root)
	if err != nil {
		return v3Snapshot{}, nil, err
	}
	refs := []store.ContentRef{}
	for _, shard := range shards {
		if !shard.IsDir() || len(shard.Name()) != 2 || strings.ToLower(shard.Name()) != shard.Name() {
			return v3Snapshot{}, nil, errors.New("invalid run content shard")
		}
		names, e := os.ReadDir(filepath.Join(root, shard.Name()))
		if e != nil {
			return v3Snapshot{}, nil, e
		}
		for _, name := range names {
			if !name.Type().IsRegular() || len(name.Name()) != 62 {
				return v3Snapshot{}, nil, errors.New("invalid run content member")
			}
			id := "sha256:" + shard.Name() + name.Name()
			if !digestRE.MatchString(id) {
				return v3Snapshot{}, nil, fmt.Errorf("invalid run content ref %q", id)
			}
			info, e := name.Info()
			if e != nil || info.Size() > MaxMemberBytes {
				return v3Snapshot{}, nil, errors.Join(errors.New("run content size unavailable or exceeds bound"), e)
			}
			refs = append(refs, store.ContentRef{BlobRef: id, ByteLength: info.Size()})
		}
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].BlobRef < refs[j].BlobRef })
	if len(refs) > MaxPayloadMembers-2 {
		return v3Snapshot{}, nil, errors.New("run content member count exceeds bound")
	}
	for _, ref := range refs {
		if size, ok := required[ref.BlobRef]; ok {
			if size != ref.ByteLength {
				return v3Snapshot{}, nil, fmt.Errorf("run content length disagrees with log %s", ref.BlobRef)
			}
			delete(required, ref.BlobRef)
		}
	}
	if len(required) > 0 {
		return v3Snapshot{}, nil, fmt.Errorf("run log references %d missing content members", len(required))
	}
	reportPath := filepath.Join(runDir, "report.md")
	var report []byte
	if info, e := os.Lstat(reportPath); e == nil {
		if !info.Mode().IsRegular() {
			return v3Snapshot{}, nil, errors.New("report member is not regular")
		}
		report, e = os.ReadFile(reportPath)
		if e != nil {
			return v3Snapshot{}, nil, e
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return v3Snapshot{}, nil, e
	}
	return v3Snapshot{RunDir: runDir, RunID: filepath.Base(runDir), LogBytes: raw, ReportBytes: report, Entries: wire.Entries, Blobs: refs}, reader, nil
}
