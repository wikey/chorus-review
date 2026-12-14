package responsecontract

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type ExtractOptions struct {
	LineProjection, RequireClosedAnchors bool
}
type Obligation struct {
	Path, Description string
	Conditions        []string
}
type ObligationIssue struct{ Schema, Path, Reason string }

func (i ObligationIssue) String() string {
	return fmt.Sprintf("%s: %s: %s", i.Schema, i.Path, i.Reason)
}

type schemaObject = map[string]any
type propertySet = map[string][]any
type obligationWalker struct {
	identity string
	root     schemaObject
	options  ExtractOptions
	out      []Obligation
	issues   []ObligationIssue
	closed   []string
}

// ExtractObligations returns required occurrences and closed mechanical
// coverage diagnostics; it neither validates responses nor judges semantics.
func ExtractObligations(identity string, data []byte, options ExtractOptions) ([]Obligation, []ObligationIssue) {
	var root schemaObject
	if json.Unmarshal(data, &root) != nil {
		return nil, []ObligationIssue{{identity, "$", "schema traversal is ambiguous"}}
	}
	w := obligationWalker{identity: identity, root: root, options: options}
	w.walk(root, "$", nil, nil, map[string]bool{})
	if options.RequireClosedAnchors {
		for _, path := range w.closed {
			found := false
			for _, item := range w.out {
				if item.Path != path && (path == "$" || strings.HasPrefix(item.Path, path)) {
					found = true
					break
				}
			}
			if !found {
				w.add(path, "closed Options object has no rendered required-property anchor")
			}
		}
	}
	sort.Slice(w.out, func(i, j int) bool { return w.out[i].Path < w.out[j].Path })
	for i := 1; i < len(w.out); i++ {
		if w.out[i-1].Path == w.out[i].Path {
			w.add(w.out[i].Path, "normalized required path is duplicated")
		}
	}
	seen, unique := map[string]bool{}, []ObligationIssue{}
	for _, issue := range w.issues {
		if key := issue.String(); !seen[key] {
			seen[key], unique = true, append(unique, issue)
		}
	}
	sort.Slice(unique, func(i, j int) bool {
		if unique[i].Schema != unique[j].Schema {
			return unique[i].Schema < unique[j].Schema
		}
		if unique[i].Path != unique[j].Path {
			return unique[i].Path < unique[j].Path
		}
		return unique[i].Reason < unique[j].Reason
	})
	return w.out, unique
}
func (w *obligationWalker) add(path, reason string) {
	w.issues = append(w.issues, ObligationIssue{w.identity, path, reason})
}

func (w *obligationWalker) walk(node any, path string, conditions []string, inherited propertySet, stack map[string]bool) {
	followed := copyRefs(stack)
	fragments := w.conjuncts(node, path, stack, followed)
	stack = followed
	if len(fragments) == 0 {
		return
	}
	properties, required := propertySet{}, map[string]bool{}
	for _, fragment := range fragments {
		w.unsupported(fragment, path)
		if raw, exists := fragment["additionalProperties"]; exists {
			closed, ok := raw.(bool)
			if !ok {
				w.add(path, "schema construct is unsupported")
			} else if !closed {
				w.closed = append(w.closed, path)
				w.requireDescription(fragment, path, "closed object")
			}
		}
		if raw, exists := fragment["properties"]; exists {
			props, ok := raw.(schemaObject)
			if !ok {
				w.add(path, "property declaration is malformed")
			} else {
				for name, definition := range props {
					properties[name] = append(properties[name], definition)
					w.requirePropertyDescription(definition, propertyPath(path, name))
				}
			}
		}
		if raw, exists := fragment["required"]; exists {
			list, ok := raw.([]any)
			if !ok {
				w.add(path, "required declaration is malformed")
				continue
			}
			for _, item := range list {
				name, ok := item.(string)
				if !ok || name == "" {
					w.add(path, "required declaration is malformed")
				} else {
					required[name] = true
				}
			}
		}
	}
	all := copyProperties(inherited)
	for name, definitions := range properties {
		all[name] = definitions
	}
	for _, name := range sortedPropertyNames(all) {
		definitions, needed := all[name], required[name]
		childPath := propertyPath(path, name)
		if needed {
			text := w.effectiveDescription(definitions, childPath, map[string]bool{})
			if text == "" {
				w.add(childPath, "effective required property description is absent")
			} else {
				if w.options.LineProjection && !singleLineDescription(text) {
					w.add(childPath, "projected description is not a single line")
				}
				w.out = append(w.out, Obligation{childPath, text, append([]string{}, conditions...)})
			}
		}
		childConditions := append([]string{}, conditions...)
		if !needed {
			childConditions = append(childConditions, childPath+" is present")
		}
		w.walk(schemaObject{"allOf": definitions}, childPath, childConditions, nil, copyRefs(stack))
	}
	for name := range required {
		if _, ok := all[name]; !ok {
			w.add(propertyPath(path, name), "required property is undeclared")
		}
	}
	for _, fragment := range fragments {
		if items, ok := fragment["items"]; ok {
			w.walk(items, path+"[*]", conditions, nil, copyRefs(stack))
		}
		for _, keyword := range []string{"anyOf", "oneOf"} {
			raw, exists := fragment[keyword]
			if !exists {
				continue
			}
			branches, ok := raw.([]any)
			if !ok {
				w.add(path, "schema traversal is ambiguous")
				continue
			}
			for index, branch := range branches {
				branchPath := fmt.Sprintf("%s::%s[%d]", path, keyword, index)
				branchConditions := append(append([]string{}, conditions...), branchPath+" applies")
				w.walk(branch, branchPath, branchConditions, all, copyRefs(stack))
			}
		}
	}
}
