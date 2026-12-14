package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
	"go.yaml.in/yaml/v3"
)

// These readers are for policy bytes already required by construction or a
// domain projection. They do not recertify recorded calls or admitted effects.
func readCapturedV8ProfilePolicy(reader *store.Store, effective EffectiveProfileV8) (catalog.ProfileV3, error) {
	wire, err := reader.ReadBlob(effective.ResolvedProfileRef)
	if err != nil {
		return catalog.ProfileV3{}, err
	}
	return decodeCapturedV8ProfilePolicy(wire, effective)
}

func decodeCapturedV8ProfilePolicy(wire []byte, effective EffectiveProfileV8) (catalog.ProfileV3, error) {
	var profile catalog.ProfileV3
	// Preserve native syntax and representability/type faults before the
	// presence-sensitive checks; a decoded zero alone is not evidence of zero.
	if err := json.Unmarshal(wire, &profile); err != nil {
		return profile, err
	}
	if err := validateUniqueJSON(wire); err != nil {
		return profile, err
	}
	if profile.ProfileID != effective.ProfileID {
		return profile, errors.New("captured v8 profile differs from its effective identity")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(wire, &fields); err != nil {
		return profile, err
	}
	capacity := func(stage string, expected *int) error {
		raw, present := fields[stage]
		if expected == nil {
			if present {
				return fmt.Errorf("captured v8 profile %s contradicts its disabled effective stage", stage)
			}
			return nil
		}
		if !present {
			return fmt.Errorf("captured v8 profile %s is missing", stage)
		}
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return fmt.Errorf("captured v8 profile %s is null", stage)
		}
		var block map[string]json.RawMessage
		if err := json.Unmarshal(raw, &block); err != nil {
			return err
		}
		raw, present = block["max_parallel_calls"]
		if !present {
			return fmt.Errorf("captured v8 profile %s.max_parallel_calls is missing", stage)
		}
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return fmt.Errorf("captured v8 profile %s.max_parallel_calls is null", stage)
		}
		var value int
		if err := json.Unmarshal(raw, &value); err != nil {
			return err
		}
		if value < 0 {
			return fmt.Errorf("captured v8 profile %s.max_parallel_calls is negative", stage)
		}
		if value != *expected {
			return fmt.Errorf("captured v8 profile %s capacity differs from its effective policy", stage)
		}
		return nil
	}
	for _, stage := range []struct {
		name  string
		value *int
	}{{"review_chorus", &effective.ReviewMaxParallelCalls}, {"framing", effective.FramingMaxParallelCalls}, {"options_chorus", effective.OptionsMaxParallelCalls}} {
		if err := capacity(stage.name, stage.value); err != nil {
			return profile, err
		}
	}
	return profile, nil
}

func validateCapturedProfileCatalogIdentityV4(wire []byte) error {
	var header struct {
		Version *int `yaml:"catalog_version"`
	}
	if err := yaml.Unmarshal(wire, &header); err != nil {
		return err
	}
	if header.Version == nil || *header.Version != 4 {
		return errors.New("unsupported captured profile catalog identity: current construction requires catalog_version 4")
	}
	return nil
}
