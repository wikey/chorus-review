// Package responsecontract applies exact response schemas before typed decoding.
package responsecontract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Validate applies the supplied canonical or generation schema to one exact JSON
// value without repair or normalization.
func Validate(schemaBytes, content []byte) (any, error) {
	var schemaValue, value any
	if err := json.Unmarshal(schemaBytes, &schemaValue); err != nil {
		return nil, fmt.Errorf("invalid response schema: %w", err)
	}
	if err := decodeOne(content, &value, false); err != nil {
		return nil, fmt.Errorf("decode response JSON: %w", err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft7)
	const resource = "https://chorus-review.local/runtime-response-contract.json"
	if err := compiler.AddResource(resource, schemaValue); err != nil {
		return nil, fmt.Errorf("load response schema: %w", err)
	}
	schema, err := compiler.Compile(resource)
	if err != nil {
		return nil, fmt.Errorf("compile response schema: %w", err)
	}
	if err = schema.Validate(value); err != nil {
		return nil, fmt.Errorf("response schema rejection: %w", err)
	}
	return value, nil
}

// Decode validates exact schema bytes before strictly decoding typed content.
func Decode(schemaBytes, content []byte, out any) error {
	if _, err := Validate(schemaBytes, content); err != nil {
		return err
	}
	if err := decodeOne(content, out, true); err != nil {
		return fmt.Errorf("decode admitted response: %w", err)
	}
	return nil
}

func decodeOne(content []byte, out any, strict bool) error {
	decoder := json.NewDecoder(bytes.NewReader(content))
	if strict {
		decoder.DisallowUnknownFields()
	}
	if err := decoder.Decode(out); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("multiple JSON values")
		}
		return err
	}
	return nil
}
