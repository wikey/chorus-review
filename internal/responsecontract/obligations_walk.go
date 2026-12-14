package responsecontract

import (
	"encoding/json"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

func (w *obligationWalker) conjuncts(node any, path string, stack, followed map[string]bool) []schemaObject {
	if allowed, ok := node.(bool); ok {
		if !allowed {
			w.add(path, "schema traversal is ambiguous")
		}
		return nil
	}
	value, ok := node.(schemaObject)
	if !ok {
		w.add(path, "schema traversal is ambiguous")
		return nil
	}
	out := []schemaObject{value}
	if raw, exists := value["$ref"]; exists {
		ref, ok := raw.(string)
		if !ok || !strings.HasPrefix(ref, "#/") {
			w.add(path, "schema reference is external")
			return out
		}
		if stack[ref] {
			w.add(path, "schema reference cycle")
			return out
		}
		target, ok := resolveSchemaPointer(w.root, ref)
		if !ok {
			w.add(path, "schema reference is unresolved")
			return out
		}
		next := copyRefs(stack)
		next[ref], followed[ref] = true, true
		out = append(out, w.conjuncts(target, path, next, followed)...)
	}
	if raw, exists := value["allOf"]; exists {
		items, ok := raw.([]any)
		if !ok {
			w.add(path, "schema traversal is ambiguous")
		} else {
			for _, item := range items {
				out = append(out, w.conjuncts(item, path, copyRefs(stack), followed)...)
			}
		}
	}
	return out
}
func (w *obligationWalker) requirePropertyDescription(node any, path string) {
	value, ok := node.(schemaObject)
	if !ok {
		return
	}
	if len(value) == 1 {
		if _, pure := value["$ref"]; pure {
			return
		}
	}
	w.requireDescription(value, path, "declared property")
}
func (w *obligationWalker) requireDescription(value schemaObject, path, owner string) {
	raw, ok := value["description"]
	if !ok {
		w.add(path, owner+" description is absent")
		return
	}
	text, ok := raw.(string)
	if !ok {
		w.add(path, owner+" description is not a string")
	} else if strings.TrimSpace(text) == "" {
		w.add(path, owner+" description is whitespace-only")
	}
}
func (w *obligationWalker) effectiveDescription(nodes []any, path string, stack map[string]bool) string {
	texts := map[string]bool{}
	var collect func(any)
	collect = func(node any) {
		value, ok := node.(schemaObject)
		if !ok {
			return
		}
		if text, ok := value["description"].(string); ok && strings.TrimSpace(text) != "" {
			texts[text] = true
			return
		}
		if ref, ok := value["$ref"].(string); ok && strings.HasPrefix(ref, "#/") && !stack[ref] {
			if target, found := resolveSchemaPointer(w.root, ref); found {
				stack[ref] = true
				collect(target)
				delete(stack, ref)
			}
		}
		if all, ok := value["allOf"].([]any); ok {
			for _, item := range all {
				collect(item)
			}
		}
	}
	for _, node := range nodes {
		collect(node)
	}
	if len(texts) > 1 {
		w.add(path, "effective required property descriptions conflict")
		return ""
	}
	for text := range texts {
		return text
	}
	return ""
}

func (w *obligationWalker) unsupported(value schemaObject, path string) {
	for _, keyword := range []string{"$dynamicRef", "$recursiveRef", "if", "then", "else", "prefixItems", "dependentSchemas", "dependentRequired", "patternProperties", "not", "contains", "propertyNames", "unevaluatedProperties"} {
		if _, ok := value[keyword]; ok {
			w.add(path, "schema construct is unsupported")
		}
	}
}
func propertyPath(parent, name string) string {
	data, _ := json.Marshal(name)
	return parent + "[" + string(data) + "]"
}
func copyProperties(in propertySet) propertySet {
	out := propertySet{}
	for key, value := range in {
		out[key] = value
	}
	return out
}
func copyRefs(in map[string]bool) map[string]bool {
	out := map[string]bool{}
	for key, value := range in {
		out[key] = value
	}
	return out
}
func sortedPropertyNames(in propertySet) []string {
	out := make([]string, 0, len(in))
	for key := range in {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}
func singleLineDescription(text string) bool {
	if !utf8.ValidString(text) {
		return false
	}
	for _, r := range text {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return false
		}
	}
	return true
}
func resolveSchemaPointer(root schemaObject, ref string) (any, bool) {
	var current any = root
	for _, token := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		token = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
		object, ok := current.(schemaObject)
		if !ok {
			return nil, false
		}
		current, ok = object[token]
		if !ok {
			return nil, false
		}
	}
	return current, true
}
