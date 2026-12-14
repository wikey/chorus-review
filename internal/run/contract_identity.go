package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/wikey/chorus-review/internal/store"
)

type contractBlobReader interface {
	ReadBlob(store.ContentRef) ([]byte, error)
}

// RunContractIdentity binds a checked creation envelope and its configuration.
// It is opener-local evidence of contract identity, not permission to execute.
// Private fields prevent callers from minting a successful result themselves.
type RunContractIdentity struct {
	first         []byte
	configuration store.ContentRef
}

func classifyContractIdentity(fields map[string]json.RawMessage, field, supported string) error {
	raw, present := fields[field]
	if !present {
		return fmt.Errorf("missing %s identity in run container", field)
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return fmt.Errorf("null %s identity in run container", field)
	}
	var value string
	if json.Unmarshal(raw, &value) != nil || strings.TrimSpace(value) == "" {
		return fmt.Errorf("malformed %s identity in run container", field)
	}
	if value != supported {
		return fmt.Errorf("unsupported %s %q; supported contract is %q", field, value, supported)
	}
	return nil
}

func contractObject(raw []byte, boundary string) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("%s decode fault: %w", boundary, err)
	}
	if fields == nil {
		return nil, fmt.Errorf("%s decode fault: required JSON object", boundary)
	}
	return fields, nil
}

func admitRunContract(wire store.RunLogReadV2, blobs contractBlobReader) (*RunContractIdentity, error) {
	if len(wire.FirstEnvelope) == 0 {
		if wire.FirstUnreadable != nil {
			return nil, wire.FirstUnreadable
		}
		return nil, store.ErrRunLogIncomplete
	}
	first, err := contractObject(wire.FirstEnvelope, "run creation envelope")
	if err != nil {
		return nil, err
	}
	if err := classifyContractIdentity(first, "layout_generation", RunLocalLayoutGeneration); err != nil {
		return nil, err
	}
	facts, err := contractObject(first["facts"], "run creation facts")
	if err != nil {
		return nil, err
	}
	if err := classifyContractIdentity(facts, "configuration_artifact_type", ConfigurationResolutionArtifactV8); err != nil {
		return nil, err
	}
	// The wire reader owns envelope/ref validity. Identity is inspected first
	// so foreign generations never follow configuration or payload refs.
	if len(wire.Entries) == 0 {
		if wire.FirstUnreadable != nil {
			return nil, wire.FirstUnreadable
		}
		return nil, store.ErrRunLogIncomplete
	}
	entry := wire.Entries[0]
	if entry.Kind != "run_created" || len(entry.Refs) < 9 {
		return nil, errors.New("run creation envelope lacks required root references")
	}
	if blobs == nil {
		return nil, errors.New("required run configuration reader is unavailable")
	}
	ref := entry.Refs[7]
	data, err := blobs.ReadBlob(ref)
	if err != nil {
		return nil, fmt.Errorf("required run configuration %s is unavailable: %w", ref.BlobRef, err)
	}
	configuration, err := contractObject(data, "run configuration")
	if err != nil {
		return nil, err
	}
	if err := classifyContractIdentity(configuration, "configuration_resolution_schema", ConfigurationResolutionSchemaV8); err != nil {
		return nil, err
	}
	return &RunContractIdentity{first: append([]byte(nil), wire.FirstEnvelope...), configuration: ref}, nil
}

func (identity *RunContractIdentity) matches(first []byte, configuration ArtifactRef) bool {
	return identity != nil && bytes.Equal(identity.first, first) && configuration.ArtifactType == ConfigurationResolutionArtifactV8 && configuration.Content == identity.configuration
}

// AdmitReportContract checks supplied snapshot identity before evidence reads.
// A matching opener result is reused. A standalone snapshot uses the same
// container check over one wire envelope, never a second log reduction.
func AdmitReportContract(log []byte, configuration ArtifactRef, blobs contractBlobReader, identity *RunContractIdentity) error {
	first, err := store.FirstRunLogV2EnvelopeBytes(log)
	if err != nil {
		return err
	}
	if identity == nil {
		wire, err := store.DecodeRunLogV2Bytes(append(append([]byte(nil), first...), '\n'))
		if err != nil {
			return err
		}
		identity, err = admitRunContract(wire, blobs)
		if err != nil {
			return err
		}
	}
	if !identity.matches(first, configuration) {
		return errors.New("report snapshot differs from its admitted run contract identity")
	}
	return nil
}
