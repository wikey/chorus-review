package run

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

type identityBlobProbe struct {
	data  map[string][]byte
	reads int
}

func (p *identityBlobProbe) ReadBlob(ref store.ContentRef) ([]byte, error) {
	p.reads++
	data, ok := p.data[ref.BlobRef]
	if !ok {
		return nil, os.ErrNotExist
	}
	if int64(len(data)) != ref.ByteLength {
		return nil, errors.New("required blob length mismatch")
	}
	return data, nil
}

func identityWire(t *testing.T, configuration []byte) (store.RunLogReadV2, *identityBlobProbe, store.ContentRef, []byte) {
	t.Helper()
	ref := store.ContentRef{BlobRef: fmt.Sprintf("sha256:%x", sha256.Sum256(configuration)), ByteLength: int64(len(configuration))}
	refs := make([]store.ContentRef, 9)
	for i := range refs {
		refs[i] = ref
	}
	facts, err := json.Marshal(map[string]any{"run_id": "66666666-6666-4666-8666-666666666666", "revision": 1, "pre_dispatch_blocked": false, "layout_generation": RunLocalLayoutGeneration, "source_count": 0, "source_base_dir": "/captured", "configuration_artifact_type": ConfigurationResolutionArtifactV8})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := store.NewRunLogEntryV2(1, time.Unix(1, 0), "run_created", nil, nil, refs, facts, RunLocalLayoutGeneration)
	if err != nil {
		t.Fatal(err)
	}
	first, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	log := append(first, '\n')
	wire, err := store.DecodeRunLogV2Bytes(log)
	if err != nil || wire.FirstUnreadable != nil {
		t.Fatalf("synthetic identity fixture: %v %v", err, wire.FirstUnreadable)
	}
	return wire, &identityBlobProbe{data: map[string][]byte{ref.BlobRef: configuration}}, ref, log
}

func mutateIdentityWire(t *testing.T, log []byte, field, value string) store.RunLogReadV2 {
	t.Helper()
	var root map[string]json.RawMessage
	if err := json.Unmarshal(bytes.TrimSpace(log), &root); err != nil {
		t.Fatal(err)
	}
	target := root
	if field == "configuration_artifact_type" {
		target = map[string]json.RawMessage{}
		if err := json.Unmarshal(root["facts"], &target); err != nil {
			t.Fatal(err)
		}
	}
	if value == "" {
		delete(target, field)
	} else {
		target[field] = json.RawMessage(value)
	}
	if field == "configuration_artifact_type" {
		root["facts"], _ = json.Marshal(target)
	}
	first, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := store.DecodeRunLogV2Bytes(append(first, '\n'))
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func TestRunContractIdentityPresenceAndPrecedence(t *testing.T) {
	for _, field := range []string{"layout_generation", "configuration_artifact_type", "configuration_resolution_schema"} {
		for _, tc := range []struct{ name, value, want string }{
			{"absent", "", "missing"}, {"null", "null", "null"}, {"number", "3", "malformed"}, {"boolean", "true", "malformed"}, {"object", "{}", "malformed"}, {"array", "[]", "malformed"}, {"empty", `""`, "malformed"}, {"whitespace", `" \t "`, "malformed"}, {"foreign", `"opaque-foreign-contract"`, "unsupported"},
		} {
			t.Run(field+"/synthetic-"+tc.name, func(t *testing.T) {
				body := []byte(`{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`)
				if field == "configuration_resolution_schema" {
					object := map[string]json.RawMessage{}
					if tc.value != "" {
						object[field] = json.RawMessage(tc.value)
					}
					body, _ = json.Marshal(object)
				}
				wire, probe, _, log := identityWire(t, body)
				if field != "configuration_resolution_schema" {
					wire = mutateIdentityWire(t, log, field, tc.value)
					probe.data = nil // Later physical damage must not override this identity.
				}
				_, err := admitRunContract(wire, probe)
				if err == nil || !strings.Contains(err.Error(), tc.want+" "+field) {
					t.Fatalf("first identity fault: %v", err)
				}
				wantReads := 0
				if field == "configuration_resolution_schema" {
					wantReads = 1
				}
				if probe.reads != wantReads {
					t.Fatalf("wrong boundary read count: %d want %d", probe.reads, wantReads)
				}
			})
		}
	}
	t.Run("foreign-generation-before-invalid-typed-ref", func(t *testing.T) {
		_, probe, _, log := identityWire(t, []byte(`{}`))
		wire := mutateIdentityWire(t, log, "layout_generation", `"foreign-generation"`)
		wire = mutateIdentityWire(t, append(wire.FirstEnvelope, '\n'), "refs", `"invalid refs"`)
		if wire.FirstUnreadable == nil || len(wire.Entries) != 0 || len(wire.FirstEnvelope) == 0 {
			t.Fatal("wire reader did not preserve raw identity before typed damage")
		}
		if _, err := admitRunContract(wire, probe); err == nil || !strings.Contains(err.Error(), "unsupported layout_generation") || probe.reads != 0 {
			t.Fatalf("foreign generation lost to payload damage: %v reads=%d", err, probe.reads)
		}
	})
	for _, raw := range []string{`{"layout_generation":`, `{"layout_generation":"foreign"}`, "null\n", "[]\n"} {
		t.Run("physical-framing-or-decode/"+raw, func(t *testing.T) {
			wire, err := store.DecodeRunLogV2Bytes([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			probe := &identityBlobProbe{}
			if _, err := admitRunContract(wire, probe); err == nil || strings.Contains(err.Error(), "unsupported") || probe.reads != 0 {
				t.Fatalf("physical/decode fault became provenance: %v", err)
			}
		})
	}
	for _, body := range []string{`{`, `null`, `[]`, `{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"} trailing`} {
		t.Run("configuration-decode/"+body, func(t *testing.T) {
			wire, probe, _, _ := identityWire(t, []byte(body))
			if _, err := admitRunContract(wire, probe); err == nil || !strings.Contains(err.Error(), "configuration decode fault") || probe.reads != 1 {
				t.Fatalf("configuration decode fault lost: %v reads=%d", err, probe.reads)
			}
		})
	}
	t.Run("missing-config-is-physical", func(t *testing.T) {
		wire, probe, _, _ := identityWire(t, []byte(`{}`))
		probe.data = nil
		if _, err := admitRunContract(wire, probe); !errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "unsupported") || probe.reads != 1 {
			t.Fatalf("missing required bytes lost: %v reads=%d", err, probe.reads)
		}
	})
}

func TestRunContractReportReceipt(t *testing.T) {
	wire, probe, ref, log := identityWire(t, []byte(`{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`))
	identity, err := admitRunContract(wire, probe)
	if err != nil {
		t.Fatal(err)
	}
	configuration := ArtifactRef{ArtifactType: ConfigurationResolutionArtifactV8, Content: ref}
	probe.reads = 0
	if err := AdmitReportContract(log, configuration, probe, identity); err != nil || probe.reads != 0 {
		t.Fatalf("matching receipt re-admitted: %v reads=%d", err, probe.reads)
	}
	if err := AdmitReportContract(log, configuration, probe, nil); err != nil || probe.reads != 1 {
		t.Fatalf("standalone snapshot did not use shared admission: %v reads=%d", err, probe.reads)
	}
	for _, tc := range []struct {
		name     string
		log      []byte
		config   ArtifactRef
		identity *RunContractIdentity
	}{
		{"unminted", log, configuration, &RunContractIdentity{}},
		{"different-first-bytes", append([]byte(" "), log...), configuration, identity},
		{"different-configuration", log, ArtifactRef{ArtifactType: ConfigurationResolutionArtifactV8}, identity},
		{"foreign-snapshot-type", log, ArtifactRef{ArtifactType: ConfigurationResolutionArtifactV6, Content: ref}, identity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe.reads = 0
			if err := AdmitReportContract(tc.log, tc.config, probe, tc.identity); err == nil || probe.reads != 0 {
				t.Fatalf("receipt mismatch admitted or read new content: %v reads=%d", err, probe.reads)
			}
		})
	}
}

func TestRunContractOpenerResult(t *testing.T) {
	storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	writer, dir, err := createRunFixture(storage, "66666666-6666-4666-8666-666666666666")
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	storage, err = storage.BoundRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`)
	_, _, expected, log := identityWire(t, body)
	ref, err := storage.PutBlob(body)
	if err != nil || ref != expected {
		t.Fatalf("actual fixture config: %v", err)
	}
	path := filepath.Join(dir, store.RunLogV2Name)
	if err := os.WriteFile(path, log, 0600); err != nil {
		t.Fatal(err)
	}
	reader, _, err := store.OpenReader(dir)
	if err != nil {
		t.Fatal(err)
	}
	first, err := ReadReducedRunLogV2(reader, dir)
	if err != nil || first.FirstUnreadable != nil || first.Identity == nil {
		t.Fatalf("first admission: %v %v", err, first.FirstUnreadable)
	}
	blobPath, err := storage.BlobPath(ref)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(blobPath); err != nil {
		t.Fatal(err)
	}
	second, err := ReadReducedRunLogV2(reader, dir)
	if err != nil || first.Identity != second.Identity {
		t.Fatalf("opener recomputed its identity result: %v", err)
	}
	fresh, _, err := store.OpenReader(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadReducedRunLogV2(fresh, dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fresh opener borrowed old admission: %v", err)
	}
}
