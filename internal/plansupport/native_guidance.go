package plansupport

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"go.yaml.in/yaml/v3"
)

const nativeGuidanceByteLimit = 262144
const nativeGuidanceEntryLimit = 512

func parseNativeGuidance(data []byte) (GuidanceDocument, []byte, bool, *Diagnostic) {
	var document GuidanceDocument
	if len(data) > nativeGuidanceByteLimit {
		return document, nil, false, nativeContractFailure()
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var syntax yaml.Node
	if err := decoder.Decode(&syntax); err != nil {
		if errors.Is(err, io.EOF) {
			return document, nil, false, nativeSourceFailure("selected project guidance contains no YAML document")
		}
		return document, nil, false, nativeSourceFailure("selected project guidance YAML is invalid")
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return document, nil, false, nativeSourceFailure("selected project guidance must contain exactly one YAML document")
	}
	if nativeForbiddenYAML(&syntax) {
		return document, nil, false, nativeSourceFailure("selected project guidance uses forbidden YAML structure")
	}
	if len(syntax.Content) != 1 || validateNativeDocument(syntax.Content[0]) != nil {
		return document, nil, false, nativeContractFailure()
	}
	root := syntax.Content[0]
	if err := root.Decode(&document); err != nil {
		return document, nil, false, nativeContractFailure()
	}
	consulted := map[string]bool{}
	for _, source := range document.SourcesConsulted {
		consulted[source] = true
	}
	for _, items := range [][]GuidanceItem{document.Architecture, document.ImplementationPatterns, document.TestRuntimeConstraints} {
		for _, item := range items {
			for _, source := range item.SourceRefs {
				if !consulted[source] {
					return document, nil, false, nativeContractFailure()
				}
			}
		}
	}
	encoded, err := json.Marshal(document)
	if err != nil || len(encoded) > nativeGuidanceByteLimit {
		return document, nil, false, nativeContractFailure()
	}
	empty := len(document.Architecture)+len(document.ImplementationPatterns)+len(document.TestRuntimeConstraints)+len(document.LimitationsAndUnknowns)+len(document.UnclassifiedSections) == 0
	return document, encoded, empty, nil
}

func nativeForbiddenYAML(node *yaml.Node) bool {
	if node.Anchor != "" || node.Kind == yaml.AliasNode {
		return true
	}
	if node.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			identity := key.Tag + "\x00" + key.Value
			if key.Tag == "!!merge" || key.Value == "<<" || seen[identity] {
				return true
			}
			seen[identity] = true
		}
	}
	for _, child := range node.Content {
		if nativeForbiddenYAML(child) {
			return true
		}
	}
	return false
}

func validateNativeDocument(root *yaml.Node) error {
	fields, err := nativeObject(root, "project_guidance_version scope sources_consulted architecture implementation_patterns test_runtime_constraints limitations_and_unknowns unclassified_sections")
	if err != nil {
		return err
	}
	var version int
	if fields["project_guidance_version"].Kind != yaml.ScalarNode || fields["project_guidance_version"].Tag != "!!int" || fields["project_guidance_version"].Decode(&version) != nil || version != 1 || nativeText(fields["scope"]) != nil || nativeTexts(fields["sources_consulted"]) != nil || nativeItems(fields["architecture"]) != nil || nativeItems(fields["implementation_patterns"]) != nil || nativeItems(fields["test_runtime_constraints"]) != nil || nativeTexts(fields["limitations_and_unknowns"]) != nil || nativeSections(fields["unclassified_sections"]) != nil {
		return errors.New("invalid native project guidance field")
	}
	if len(fields["sources_consulted"].Content) > nativeGuidanceEntryLimit || len(fields["architecture"].Content)+len(fields["implementation_patterns"].Content)+len(fields["test_runtime_constraints"].Content)+len(fields["limitations_and_unknowns"].Content)+len(fields["unclassified_sections"].Content) > nativeGuidanceEntryLimit {
		return errors.New("native project guidance resource limit exceeded")
	}
	return nil
}

func nativeObject(node *yaml.Node, specification string) (map[string]*yaml.Node, error) {
	if node.Kind != yaml.MappingNode {
		return nil, errors.New("expected mapping")
	}
	allowed, values := map[string]bool{}, map[string]*yaml.Node{}
	for _, field := range strings.Fields(specification) {
		optional := strings.HasSuffix(field, "?")
		allowed[strings.TrimSuffix(field, "?")] = optional
	}
	for i := 0; i < len(node.Content); i += 2 {
		key := node.Content[i]
		if key.Kind != yaml.ScalarNode || key.Tag != "!!str" {
			return nil, errors.New("expected string field name")
		}
		if _, ok := allowed[key.Value]; !ok {
			return nil, errors.New("unknown field")
		}
		values[key.Value] = node.Content[i+1]
	}
	for field, optional := range allowed {
		if !optional && values[field] == nil {
			return nil, errors.New("missing field")
		}
	}
	return values, nil
}

func nativeText(node *yaml.Node) error {
	if node == nil || node.Kind != yaml.ScalarNode || node.Tag != "!!str" || strings.TrimSpace(node.Value) == "" {
		return errors.New("expected nonblank string")
	}
	return nil
}

func nativeTexts(node *yaml.Node) error {
	if node == nil || node.Kind != yaml.SequenceNode {
		return errors.New("expected string list")
	}
	for _, value := range node.Content {
		if err := nativeText(value); err != nil {
			return err
		}
	}
	return nil
}

func nativeItems(node *yaml.Node) error {
	if node == nil || node.Kind != yaml.SequenceNode {
		return errors.New("expected guidance-item list")
	}
	for _, value := range node.Content {
		fields, err := nativeObject(value, "statement rationale? source_refs")
		if err != nil || nativeText(fields["statement"]) != nil || fields["rationale"] != nil && nativeText(fields["rationale"]) != nil || nativeTexts(fields["source_refs"]) != nil {
			return errors.New("invalid guidance item")
		}
	}
	return nil
}

func nativeSections(node *yaml.Node) error {
	if node == nil || node.Kind != yaml.SequenceNode {
		return errors.New("expected unclassified-section list")
	}
	for _, value := range node.Content {
		fields, err := nativeObject(value, "heading? exact_text")
		if err != nil || fields["heading"] != nil && nativeText(fields["heading"]) != nil || nativeText(fields["exact_text"]) != nil {
			return errors.New("invalid unclassified section")
		}
	}
	return nil
}

func nativeContractFailure() *Diagnostic {
	return &Diagnostic{"contract", "contract_parse_failed", "selected project guidance violates the cr-native v1 contract"}
}
func nativeSourceFailure(message string) *Diagnostic {
	return &Diagnostic{"source_parse", "source_parse_failed", message}
}
