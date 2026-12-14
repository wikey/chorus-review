package review

import (
	"github.com/wikey/chorus-review/internal/responsecontract"
	productschema "github.com/wikey/chorus-review/schemas"
)

type Evidence struct {
	SourceRef string `json:"source_ref"`
	Quote     string `json:"quote,omitempty"`
	Location  string `json:"location,omitempty"`
}
type Finding struct {
	FindingType         string     `json:"finding_type"`
	Severity            *string    `json:"severity,omitempty"`
	Title               string     `json:"title"`
	Concern             string     `json:"concern"`
	Rationale           string     `json:"rationale"`
	Evidence            []Evidence `json:"evidence"`
	SuggestedAction     string     `json:"suggested_action"`
	ContextRef          string     `json:"context_ref,omitempty"`
	PropertyUnderStrain string     `json:"property_under_strain,omitempty"`
}
type Response struct {
	Findings []Finding `json:"findings"`
}

type ParseFact struct {
	SchemaVersion int    `json:"schema_version"`
	Parsed        bool   `json:"parsed"`
	ParsedEmpty   bool   `json:"parsed_empty"`
	FindingCount  int    `json:"finding_count"`
	Error         string `json:"error,omitempty"`
}

func Parse(content []byte) ParseFact { fact, _ := Decode(content); return fact }

// Decode performs the single strict canonical Review parse and preserves
// malformed, parsed-empty, and admitted outcomes without extraction or repair.
func Decode(content []byte) (ParseFact, *Response) {
	fact := ParseFact{SchemaVersion: 1}
	schema, err := productschema.Read("review-response-v1.schema.json")
	if err != nil {
		fact.Error = err.Error()
		return fact, nil
	}
	var response Response
	if err = responsecontract.Decode(schema, content, &response); err != nil {
		fact.Error = err.Error()
		return fact, nil
	}
	fact.Parsed = true
	fact.FindingCount = len(response.Findings)
	fact.ParsedEmpty = len(response.Findings) == 0
	return fact, &response
}
