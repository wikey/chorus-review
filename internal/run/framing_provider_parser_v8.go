package run

import (
	"errors"
	"unicode/utf8"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/inference"
)

var errFramingUTF8 = errors.New("invalid UTF-8 JSON")

// The bound MCP and Pi routes both submit through the product MCP writer.
// Only those provider callbacks use its member decision. The UTF-8 gate is
// still local to Framing, and the accepted body is passed on unchanged.
func framingProviderParserV8(wiring string, raw, admitted func([]byte) (any, error)) func([]byte) (any, error) {
	if wiring != inference.WiringMCPStdio && wiring != inference.WiringPiExtension {
		return raw
	}
	return func(body []byte) (any, error) {
		if !utf8.Valid(body) {
			return nil, errFramingUTF8
		}
		return admitted(body)
	}
}

func ballotResponseParsersV8(inventory []string, limits catalog.BallotLimits) (raw, admitted func([]byte) (any, error)) {
	return func(body []byte) (any, error) {
			return deliberate.DecodeRawFindingBallot(body, inventory, limits.MaxMajorEffortSelections, limits.MaxBoundaryAmendments)
		}, func(body []byte) (any, error) {
			return deliberate.DecodeAdmittedRawFindingBallot(body, inventory, limits.MaxMajorEffortSelections, limits.MaxBoundaryAmendments)
		}
}
