package responsecontract

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// ErrDuplicateResponseMember identifies a complete exact JSON response with a
// repeated decoded member name. It carries no input bytes or member text.
var ErrDuplicateResponseMember = errors.New("duplicate JSON member name")

// CheckExactResponseJSON detects only duplicate members in an already bounded
// external response. A nil result for incomplete, otherwise invalid, or
// over-depth JSON leaves that failure to the existing owner. This is not schema
// admission or a UTF-8 policy: names follow encoding/json's decoded equality.
func CheckExactResponseJSON(data []byte) error {
	// Decoder.Token does not enforce the full-value encoding/json depth limit.
	const maxDepth = 10_000
	type frame struct {
		names map[string]struct{} // nil for arrays
		key   bool
	}
	var stack []frame
	duplicate := false
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil
		}
		if delim, ok := token.(json.Delim); ok && (delim == '}' || delim == ']') {
			// Token validates delimiter matching and missing values.
			stack[len(stack)-1] = frame{}
			stack = stack[:len(stack)-1]
		} else {
			if len(stack) != 0 {
				parent := &stack[len(stack)-1]
				if parent.names != nil {
					if parent.key {
						name, ok := token.(string)
						if !ok {
							return nil
						}
						if _, exists := parent.names[name]; exists {
							duplicate = true
						} else {
							parent.names[name] = struct{}{}
						}
					}
					parent.key = !parent.key
				}
			}
			if delim, ok := token.(json.Delim); ok {
				if len(stack) == maxDepth {
					return nil
				}
				child := frame{}
				if delim == '{' {
					child.names = make(map[string]struct{})
					child.key = true
				}
				stack = append(stack, child)
			}
		}
		if len(stack) == 0 {
			if duplicate {
				if _, err := decoder.Token(); err == io.EOF {
					return ErrDuplicateResponseMember
				}
			}
			return nil
		}
	}
}
