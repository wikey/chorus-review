package request

import "errors"

// renderFramingSourceParts purely renders supplied sources into their
// length-delimited presentation parts. It keeps the one real data fault — a
// genuinely unavailable source stays distinct from empty content — and
// performs no admission, comparison or trust decision of its own.
func renderFramingSourceParts(sources []PresentedSourceV2) ([]PartV2, error) {
	parts := make([]PartV2, 0, len(sources)*3)
	for _, source := range sources {
		if source.Content == nil {
			return nil, errors.New("Framing source is unavailable, not empty")
		}
		open, err := sourcePresentationOpenV1(source.Alias, source.ArtifactRole)
		if err != nil {
			return nil, err
		}
		parts = append(parts,
			PartV2{Kind: PartKindSourceOpen, PartRef: "source-open:" + source.DurableSourceRef, Content: open},
			PartV2{Kind: PartKindSourceContent, PartRef: "source:" + source.DurableSourceRef, Content: clone(source.Content)},
			PartV2{Kind: PartKindSourceClose, PartRef: "source-close:" + source.DurableSourceRef, Content: []byte("\nCHORUS_SOURCE_V1_END\n")})
	}
	return parts, nil
}
