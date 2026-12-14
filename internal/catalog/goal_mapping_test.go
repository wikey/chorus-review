package catalog

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// Independent, exact-byte admission examples for feature 054. These are not
// generated from constructors or from the packaged example files; the
// packaged example files are additionally admitted in the test below.
const test054DesignMapping = `goal_mapping_version: 1
adapter_id: superpowers-design
goals:
  select: section_items
  heading: '## Goals'
  match: '^[-*+][ \t]+(?P<statement>.*)$'
non_goals:
  select: section_items
  heading: '## Non-Goals'
  match: '^[-*+][ \t]+(?P<statement>.*)$'
`

const test054PlanMapping = `goal_mapping_version: 1
adapter_id: superpowers-plan
goals:
  select: field
  match: '^[ \t]*\*\*Goal:\*\*[ \t]*(?P<statement>.*)$'
non_goals:
  select: section_items
  heading: '## Non-Goals'
  match: '^[-*+][ \t]+(?P<statement>.*)$'
`

func Test054MappingAdmissionBounds(t *testing.T) {
	t.Run("both example definitions are admitted", func(t *testing.T) {
		design, err := DecodeGoalMappingV1([]byte(test054DesignMapping))
		if err != nil {
			t.Fatalf("design definition refused: %v", err)
		}
		if design.AdapterID != "superpowers-design" || design.Version != 1 {
			t.Fatalf("design identity: %+v", design)
		}
		if design.Goals.Selector != GoalMappingSelectorSectionItems || design.Goals.Heading != "## Goals" || design.Goals.CapturesRef || design.Goals.CapturesPriority {
			t.Fatalf("design goal rule shape: %+v", design.Goals)
		}
		if design.NonGoals == nil || design.NonGoals.Selector != GoalMappingSelectorSectionItems || design.NonGoals.Heading != "## Non-Goals" {
			t.Fatalf("design non-goal rule shape: %+v", design.NonGoals)
		}
		if design.DefinitionRef != contentRefForBytes([]byte(test054DesignMapping)) || !strings.EqualFold(string(design.DefinitionRef.BlobRef), design.DefinitionRef.BlobRef) || !equalBytes(design.DefinitionBytes, []byte(test054DesignMapping)) {
			t.Fatalf("design definition bytes/ref detached: %+v", design.DefinitionRef)
		}
		plan, err := DecodeGoalMappingV1([]byte(test054PlanMapping))
		if err != nil {
			t.Fatalf("plan definition refused: %v", err)
		}
		if plan.AdapterID != "superpowers-plan" || plan.Goals.Selector != GoalMappingSelectorField || plan.Goals.Heading != "" || plan.NonGoals == nil || plan.NonGoals.Heading != "## Non-Goals" {
			t.Fatalf("plan definition shape: %+v", plan)
		}
		for _, name := range []string{"superpowers-design.yaml", "superpowers-plan.yaml"} {
			data, err := os.ReadFile(filepath.Join("..", "..", "config", "examples", "goal-mappings", name))
			if err != nil {
				t.Fatalf("example %s missing: %v", name, err)
			}
			compiled, err := DecodeGoalMappingV1(data)
			if err != nil {
				t.Fatalf("example %s refused: %v", name, err)
			}
			if !strings.HasPrefix(compiled.AdapterID, "superpowers-") || compiled.DefinitionRef != contentRefForBytes(data) {
				t.Fatalf("example %s admitted loosely: %+v", name, compiled)
			}
		}
	})

	t.Run("registration and definition refusals name their stage", func(t *testing.T) {
		refused := map[string]string{
			"wrong version":                 strings.Replace(test054DesignMapping, "goal_mapping_version: 1", "goal_mapping_version: 2", 1),
			"version as string":             strings.Replace(test054DesignMapping, "goal_mapping_version: 1", "goal_mapping_version: '1'", 1),
			"missing version":               strings.Replace(test054DesignMapping, "goal_mapping_version: 1\n", "", 1),
			"invalid identity":              strings.Replace(test054DesignMapping, "superpowers-design", "Superpowers_Design", 1),
			"empty identity":                strings.Replace(test054DesignMapping, "adapter_id: superpowers-design", `adapter_id: ""`, 1),
			"identity with space":           strings.Replace(test054DesignMapping, "superpowers-design", "super powers design", 1),
			"unknown root field":            strings.Replace(test054DesignMapping, "goal_mapping_version: 1\n", "goal_mapping_version: 1\nunrelated: value\n", 1),
			"duplicate root field":          strings.Replace(test054DesignMapping, "adapter_id: superpowers-design", "adapter_id: superpowers-design\nadapter_id: other", 1),
			"unknown rule field":            strings.Replace(test054DesignMapping, "match: '^[-*+][ \\t]+(?P<statement>.*)$'", "match: '^[-*+][ \\t]+(?P<statement>.*)$'\n    extra: value", 1),
			"anchor and alias":              "goal_mapping_version: &v 1\nadapter_id: *v",
			"merge key":                     "x: &a {goal_mapping_version: 1}\ngoals: {select: field}\n<<: *a",
			"custom tag":                    strings.Replace(test054DesignMapping, "adapter_id: superpowers-design", "adapter_id: !!python/str superpowers-design", 1),
			"local custom tag":              strings.Replace(test054DesignMapping, "adapter_id: superpowers-design", "adapter_id: !Custom superpowers-design", 1),
			"multiple documents":            test054DesignMapping + "---\ngoal_mapping_version: 1",
			"missing goals":                 strings.Replace(test054DesignMapping, "goals:\n  select: section_items\n  heading: '## Goals'\n  match: '^[-*+][ \\t]+(?P<statement>.*)$'\n", "", 1),
			"heading on field":              strings.Replace(test054PlanMapping, "select: field\n", "select: field\n  heading: '## Goals'\n", 1),
			"empty heading on field":        strings.Replace(test054PlanMapping, "select: field\n", "select: field\n  heading: ''\n", 1),
			"null heading on field":         strings.Replace(test054PlanMapping, "select: field\n", "select: field\n  heading: null\n", 1),
			"section items without heading": strings.Replace(test054DesignMapping, "heading: '## Goals'\n", "", 1),
			"null heading on section items": strings.Replace(test054DesignMapping, "heading: '## Goals'", "heading: null", 1),
			"level three heading":           strings.Replace(test054DesignMapping, "heading: '## Goals'", "heading: '### Goals'", 1),
			"heading without space":         strings.Replace(test054DesignMapping, "heading: '## Goals'", "heading: '##Goals'", 1),
			"heading not a string":          strings.Replace(test054DesignMapping, "heading: '## Goals'", "heading: [## Goals]", 1),
			"unknown selector":              strings.Replace(test054PlanMapping, "select: field", "select: lines", 1),
			"missing statement capture":     strings.Replace(test054PlanMapping, `(?P<statement>.*)`, "(.*)", 1),
			"unnamed capture group":         strings.Replace(test054PlanMapping, `(?P<statement>.*)`, "(.*)", 1),
			"other named capture":           strings.Replace(test054PlanMapping, `(?P<statement>.*)`, `(?P<statement>(?P<title>.*))`, 1),
			"duplicate statement capture":   strings.Replace(test054DesignMapping, `^[-*+][ \t]+(?P<statement>.*)$`, `^[-*+][ \t]+(?P<statement>(?P<statement>.*))$`, 1),
			"priority capture on non-goals": strings.Replace(test054DesignMapping, "heading: '## Non-Goals'\n  match: '^[-*+][ \\t]+(?P<statement>.*)$'", "heading: '## Non-Goals'\n  match: '^[-*+][ \\t]+(?P<statement>(?P<priority>.*))$'", 1),
			"pattern does not compile":      strings.Replace(test054PlanMapping, `(?P<statement>.*)`, `(?P<statement>(.*)`, 1),
			"pattern beyond 1024 bytes":     strings.Replace(test054DesignMapping, `^[-*+][ \t]+(?P<statement>.*)$`, `^[-*+][ \t]+(?P<statement>`+strings.Repeat("a", 996)+`?)$`, 1),
		}
		for name, data := range refused {
			if _, err := DecodeGoalMappingV1([]byte(data)); err == nil {
				t.Fatalf("%s admitted", name)
			}
		}
		// Refusals stay descriptive about their stage without naming a file:
		// the two rule stages report through their fixed prefixes.
		if _, err := DecodeGoalMappingV1([]byte(refused["missing goals"])); err == nil || !strings.Contains(err.Error(), "goal rule") {
			t.Fatalf("missing goals refusal lost its stage: %v", err)
		}
		if _, err := DecodeGoalMappingV1([]byte(refused["priority capture on non-goals"])); err == nil || !strings.Contains(err.Error(), "non-goal rule") {
			t.Fatalf("non-goal refusal lost its stage: %v", err)
		}
	})

	t.Run("admitted optional and bounded forms", func(t *testing.T) {
		admitted := map[string]string{
			"omitted non_goals":         strings.Replace(test054PlanMapping, "non_goals:\n  select: section_items\n  heading: '## Non-Goals'\n  match: '^[-*+][ \\t]+(?P<statement>.*)$'\n", "", 1),
			"null non_goals":            strings.Replace(test054PlanMapping, "non_goals:\n  select: section_items\n  heading: '## Non-Goals'\n  match: '^[-*+][ \\t]+(?P<statement>.*)$'\n", "non_goals: null\n", 1),
			"ref capture":               strings.Replace(test054PlanMapping, `(?P<statement>.*)`, `(?P<statement>(?P<ref>G-[0-9]+) .*)`, 1),
			"priority capture on goals": strings.Replace(test054PlanMapping, `(?P<statement>.*)`, `(?P<statement>(?P<priority>[^ ]+) .*)`, 1),
			"ref and priority captures": strings.Replace(test054PlanMapping, `(?P<statement>.*)`, `(?P<statement>(?P<ref>G-[0-9]+) (?P<priority>[^ ]+) .*)`, 1),
			"padded heading":            strings.Replace(test054DesignMapping, "heading: '## Goals'", "heading: '  ## Goals  '", 1),
			"exactly 1024-byte pattern": strings.Replace(test054DesignMapping, `^[-*+][ \t]+(?P<statement>.*)$`, `^[-*+][ \t]+(?P<statement>`+strings.Repeat("a", 995)+`?)$`, 1),
		}
		for name, data := range admitted {
			compiled, err := DecodeGoalMappingV1([]byte(data))
			if err != nil {
				t.Fatalf("%s refused: %v", name, err)
			}
			switch name {
			case "omitted non_goals", "null non_goals":
				if compiled.NonGoals != nil {
					t.Fatalf("%s produced a non-goal rule: %+v", name, compiled.NonGoals)
				}
			case "ref capture":
				if !compiled.Goals.CapturesRef || compiled.Goals.CapturesPriority {
					t.Fatalf("ref capture flags wrong: %+v", compiled.Goals)
				}
			case "priority capture on goals":
				if compiled.Goals.CapturesRef || !compiled.Goals.CapturesPriority {
					t.Fatalf("priority capture flags wrong: %+v", compiled.Goals)
				}
			case "ref and priority captures":
				if !compiled.Goals.CapturesRef || !compiled.Goals.CapturesPriority {
					t.Fatalf("combined capture flags wrong: %+v", compiled.Goals)
				}
			case "padded heading":
				if compiled.Goals.Heading != "## Goals" {
					t.Fatalf("padded heading not trimmed for comparison: %q", compiled.Goals.Heading)
				}
			}
		}
	})

	t.Run("pattern UTF-8 bound is checked before parse", func(t *testing.T) {
		if _, _, err := checkGoalMappingPattern(string([]byte{0xff, 'a'}), false); err == nil || !strings.Contains(err.Error(), "UTF-8") {
			t.Fatalf("invalid UTF-8 pattern refused for the wrong reason: %v", err)
		}
		if _, _, err := checkGoalMappingPattern("(?P<statement>"+strings.Repeat("a", 1_010)+")", false); err == nil || !strings.Contains(err.Error(), "1024") {
			t.Fatalf("oversized pattern refused for the wrong reason: %v", err)
		}
	})

	t.Run("counted repetition is refused before compilation", func(t *testing.T) {
		refused := map[string]string{
			"bounded repeat":   strings.Replace(test054PlanMapping, `(?P<statement>.*)`, `(?P<statement>a{2})`, 1),
			"open repeat":      strings.Replace(test054PlanMapping, `(?P<statement>.*)`, `(?P<statement>a{2,})`, 1),
			"range repeat":     strings.Replace(test054PlanMapping, `(?P<statement>.*)`, `(?P<statement>a{2,5})`, 1),
			"single repeat":    strings.Replace(test054PlanMapping, `(?P<statement>.*)`, `(?P<statement>a{1})`, 1),
			"huge repeat":      strings.Replace(test054PlanMapping, `(?P<statement>.*)`, `(?P<statement>(?:a){1000000000})`, 1),
			"huge open repeat": strings.Replace(test054PlanMapping, `(?P<statement>.*)`, `(?P<statement>(?:a){1000000000,})`, 1),
		}
		for name, data := range refused {
			_, err := DecodeGoalMappingV1([]byte(data))
			if err == nil {
				t.Fatalf("%s admitted", name)
			}
			// Every counted-repetition form is refused before compilation, at
			// the pattern check or at parse for counts beyond the parser's own
			// bound, never by a compiled-expression explosion.
			if !strings.Contains(err.Error(), "counted repetition") && !strings.Contains(err.Error(), "does not parse") {
				t.Fatalf("%s refused after compilation: %v", name, err)
			}
		}
		for name, data := range map[string]string{
			"star":     strings.Replace(test054PlanMapping, `(?P<statement>.*)`, `(?P<statement>a*)`, 1),
			"plus":     strings.Replace(test054PlanMapping, `(?P<statement>.*)`, `(?P<statement>a+)`, 1),
			"question": strings.Replace(test054PlanMapping, `(?P<statement>.*)`, `(?P<statement>a?)`, 1),
		} {
			if _, err := DecodeGoalMappingV1([]byte(data)); err != nil {
				t.Fatalf("%s refused: %v", name, err)
			}
		}
	})

	t.Run("capture stops at the exact definition byte bound", func(t *testing.T) {
		base := []byte(test054PlanMapping)
		padding := 65_536 - len(base) - 2
		if padding < 0 {
			t.Fatalf("example already exceeds the definition bound")
		}
		atLimit := append(append([]byte{}, base...), append([]byte("# "), strings.Repeat("a", padding)...)...)
		if len(atLimit) != MaxGoalMappingDefinitionBytes {
			t.Fatalf("boundary construction is %d bytes", len(atLimit))
		}
		overLimit := append(append([]byte{}, atLimit...), 'a')
		ledger := newCaptureLedger(defaultCaptureOpen)
		dir := t.TempDir()
		atPath := filepath.Join(dir, "at-limit.yaml")
		overPath := filepath.Join(dir, "over-limit.yaml")
		if err := os.WriteFile(atPath, atLimit, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(overPath, overLimit, 0o600); err != nil {
			t.Fatal(err)
		}
		data, ref, err := captureGoalMapping(ledger, atPath)
		if err != nil || len(data) != MaxGoalMappingDefinitionBytes || ref != contentRefForBytes(atLimit) {
			t.Fatalf("65,536-byte definition refused at capture: %v", err)
		}
		if _, err := DecodeGoalMappingV1(data); err != nil {
			t.Fatalf("65,536-byte definition refused at decode: %v", err)
		}
		if _, _, err := captureGoalMapping(ledger, overPath); err == nil {
			t.Fatal("65,537-byte definition admitted")
		} else if !errors.Is(err, ErrConfigurationInputOversized) {
			t.Fatalf("65,537-byte read did not stop at the capture boundary: %v", err)
		}
		// The read stop happens before YAML decode: an oversized definition
		// that is also invalid YAML is still refused by the byte bound.
		invalid := append([]byte("x: [unclosed"), strings.Repeat("b", 65_530)...)
		invalidPath := filepath.Join(dir, "invalid-over.yaml")
		if err := os.WriteFile(invalidPath, invalid, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := captureGoalMapping(ledger, invalidPath); err == nil || !errors.Is(err, ErrConfigurationInputOversized) {
			t.Fatalf("oversized invalid YAML did not stop at the read boundary: %v", err)
		}
	})

	t.Run("admitted rules are consumed after the opener is replaced", func(t *testing.T) {
		ledger := newCaptureLedger(defaultCaptureOpen)
		path := filepath.Join(t.TempDir(), "mapping.yaml")
		if err := os.WriteFile(path, []byte(test054PlanMapping), 0o600); err != nil {
			t.Fatal(err)
		}
		data, ref, err := captureGoalMapping(ledger, path)
		if err != nil {
			t.Fatal(err)
		}
		opens := 0
		ledger.open = func(string) (captureFile, error) { opens++; return nil, errors.New("spy refusal") }
		again, refAgain, err := captureGoalMapping(ledger, path)
		if err != nil || !equalBytes(again, data) || refAgain != ref || opens != 0 {
			t.Fatalf("captured definition was reopened: %v opens=%d", err, opens)
		}
		if err := os.WriteFile(path, []byte(test054DesignMapping), 0o600); err != nil {
			t.Fatal(err)
		}
		cached, _, err := captureGoalMapping(ledger, path)
		if err != nil || !equalBytes(cached, data) {
			t.Fatalf("captured definition changed on pathname replacement: %v", err)
		}
		compiled, err := DecodeGoalMappingV1(cached)
		if err != nil || compiled.AdapterID != "superpowers-plan" {
			t.Fatalf("captured definition no longer decodes: %+v %v", compiled, err)
		}
	})
}

func Test054MappingDiagnostics(t *testing.T) {
	const identity = "superpowers-plan"
	const source = "plan"
	fixed := len(identity) + len(" [") + len(source) + len("]") + len(": ")
	if fixed != 25 {
		t.Fatalf("fixed framing changed: %d", fixed)
	}
	at511 := FormatGoalMappingDiagnostic(identity, source, strings.Repeat("a", 511-fixed))
	if len(at511) != 511 || strings.Contains(at511, "…[truncated]") {
		t.Fatalf("511-byte message malformed: len=%d", len(at511))
	}
	if at511 != identity+" ["+source+"]: "+strings.Repeat("a", 511-fixed) {
		t.Fatalf("511-byte message content changed: %q", at511)
	}
	at512 := FormatGoalMappingDiagnostic(identity, source, strings.Repeat("a", 512-fixed))
	if len(at512) != 512 || strings.Contains(at512, "…[truncated]") {
		t.Fatalf("512-byte message malformed: len=%d", len(at512))
	}
	at513 := FormatGoalMappingDiagnostic(identity, source, strings.Repeat("a", 513-fixed))
	if len(at513) > 512 || !strings.HasSuffix(at513, "…[truncated]") || !utf8.ValidString(at513) {
		t.Fatalf("513-byte message not bounded and marked: len=%d", len(at513))
	}
	if !strings.HasPrefix(at513, identity) {
		t.Fatalf("truncated message lost its identity prefix: %q", at513)
	}

	t.Run("complete identity first, abbreviated source second", func(t *testing.T) {
		longIdentity := "g" + strings.Repeat("o", 62) + "al"
		sourceRef := "HEAD-HEAD-HEAD-HEAD-HEAD-HEAD-HEAD-HEAD-HEAD-HEAD-HEAD-HEAD" + strings.Repeat("m", 300) + "TAIL-TAIL-TAIL-TAIL"
		reason := strings.Repeat("r", 500)
		message := FormatGoalMappingDiagnostic(longIdentity, sourceRef, reason)
		if !strings.HasPrefix(message, longIdentity) {
			t.Fatalf("identity not complete and first: %q", message)
		}
		if !strings.Contains(message, "…") || !strings.Contains(message, "HEAD-HEAD") || !strings.Contains(message, "TAIL-TAIL") {
			t.Fatalf("source not clearly abbreviated: %q", message)
		}
		if !strings.HasSuffix(message, "…[truncated]") || len(message) > MaxGoalMappingDiagnosticBytes || !utf8.ValidString(message) {
			t.Fatalf("message not bounded and marked: len=%d", len(message))
		}
	})

	t.Run("multibyte boundaries never split a rune", func(t *testing.T) {
		exact := FormatGoalMappingDiagnostic(identity, source, strings.Repeat("a", 512-fixed-2)+"é")
		if len(exact) != 512 || !utf8.ValidString(exact) {
			t.Fatalf("multibyte exact-fit message malformed: len=%d", len(exact))
		}
		overrun := FormatGoalMappingDiagnostic(identity, source, strings.Repeat("a", 512-fixed)+"éx")
		if !utf8.ValidString(overrun) || !strings.HasSuffix(overrun, "…[truncated]") {
			t.Fatalf("multibyte overrun message malformed: %q", overrun)
		}
	})

	t.Run("invalid input sequences are replaced, not copied", func(t *testing.T) {
		message := FormatGoalMappingDiagnostic(identity, source, strings.Repeat(string([]byte{0xff, 0xfe}), 400))
		if !utf8.ValidString(message) {
			t.Fatalf("message is not valid UTF-8: %q", message)
		}
		if !strings.Contains(message, "…[truncated]") || len(message) > MaxGoalMappingDiagnosticBytes {
			t.Fatalf("invalid-sequence message not bounded and marked: %q", message)
		}
	})

	t.Run("formatting allocation stays bounded", func(t *testing.T) {
		fitting := testing.AllocsPerRun(50, func() { FormatGoalMappingDiagnostic(identity, source, strings.Repeat("a", 511-fixed)) })
		if fitting > 4 {
			t.Fatalf("fitting format allocates too much: %v", fitting)
		}
		truncating := testing.AllocsPerRun(50, func() { FormatGoalMappingDiagnostic(identity, strings.Repeat("s", 400), strings.Repeat("r", 400)) })
		if truncating > 4 {
			t.Fatalf("truncating format allocates too much: %v", truncating)
		}
	})
}

func equalBytes(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

// test054RootConfigBase is the root configuration prefix before the storage
// root; the goal_adapters section follows the storage root.
const test054RootConfigBase = `configuration_version: 1
profiles_catalog: profiles.yaml
focuses_catalog: focuses.yaml
prompts_catalog: prompts.yaml
target_catalog: target-catalog.yaml
storage_root: `

const test054DefaultAdapters = `goal_adapters:
  - {adapter_id: superpowers-plan, file: goal-mappings/selected.yaml}
  - {adapter_id: unselected, file: goal-mappings/unselected.yaml}
`

// test054SelectionTree builds one complete independent ID-only user
// configuration tree around a goal_adapters registration list and returns an
// opener that counts opens by path.
func test054SelectionTree(t *testing.T, goalAdapters string) (configHome, root, bundle, selected string, opener func(string) (captureFile, error), openCount func(string) int) {
	t.Helper()
	configHome = t.TempDir()
	root = filepath.Join(configHome, "chorus-review")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	storage := filepath.Join(t.TempDir(), "must-remain-absent")
	bundle = filepath.Join(t.TempDir(), "review-bundle.yaml")
	writePreparationFile(t, bundle, []byte("review_bundle_version: 1\nsource_base_dir: /presented\nsources:\n  - {source_ref: plan, artifact_role: plan, blob_ref: sha256:presented}\ngoal_contract: {type: superpowers-plan, source_ref: plan}\n"))
	writePreparationFile(t, filepath.Join(root, "config.yaml"), []byte(test054RootConfigBase+storage+"\n"+goalAdapters))
	profile := strings.Replace(reviewOnlyProfileV3, "reviewer-primary", "generalist-primary", 1)
	writePreparationFile(t, filepath.Join(root, "profiles.yaml"), []byte(profile))
	writePreparationFile(t, filepath.Join(root, "focuses.yaml"), []byte(reviewOnlyFocusV2))
	writePreparationFile(t, filepath.Join(root, "prompts.yaml"), []byte(reviewOnlyPromptsV2))
	writePreparationFile(t, filepath.Join(root, "target-catalog.yaml"), controlledCatalogV4("/credential-looking/SECRET-client"))
	for _, name := range []string{"persona", "review", "control", "focus"} {
		file := filepath.Join(root, "prompts", name+".md")
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		writePreparationFile(t, file, []byte("selected:"+name))
	}
	if err := os.MkdirAll(filepath.Join(root, "goal-mappings"), 0o700); err != nil {
		t.Fatal(err)
	}
	selected = filepath.Join(root, "goal-mappings", "selected.yaml")
	writePreparationFile(t, selected, []byte(test054PlanMapping))
	writePreparationFile(t, filepath.Join(root, "goal-mappings", "unselected.yaml"), []byte(test054DesignMapping))
	opens := map[string]int{}
	opener = func(name string) (captureFile, error) {
		opens[name]++
		return defaultCaptureOpen(name)
	}
	openCount = func(name string) int { return opens[name] }
	return configHome, root, bundle, selected, opener, openCount
}

func test054Prepare(t *testing.T, configHome, bundle string, opener func(string) (captureFile, error)) (PreparedConfigurationV3, error) {
	t.Helper()
	selection := InitialSelection{ProfileID: "custom", FocusID: "custom", ReviewBundlePath: bundle}
	deps := preparationDependencies{userConfigDir: func() (string, error) { return configHome, nil }, openFile: opener}
	return prepareInitialV3WithDependencies(selection, func() (*InstalledSession, error) { return preparationSession(t, nil), nil }, deps)
}

func Test054GoalAdapterSelection(t *testing.T) {
	t.Run("one selected definition is captured and zero unselected files open", func(t *testing.T) {
		configHome, root, bundle, selected, opener, openCount := test054SelectionTree(t, test054DefaultAdapters)
		prepared, err := test054Prepare(t, configHome, bundle, opener)
		if err != nil {
			t.Fatalf("selection preparation failed: %v", err)
		}
		if prepared.GoalAdapter == nil || prepared.GoalAdapter.AdapterID != "superpowers-plan" || prepared.GoalAdapter.Goals.Selector != GoalMappingSelectorField || prepared.GoalAdapter.NonGoals == nil {
			t.Fatalf("resolved adapter shape: %+v", prepared.GoalAdapter)
		}
		if !equalBytes(prepared.GoalAdapter.DefinitionBytes, []byte(test054PlanMapping)) {
			t.Fatal("resolved adapter lost its captured definition bytes")
		}
		if openCount(selected) != 1 {
			t.Fatalf("selected definition opened %d times, want exactly one", openCount(selected))
		}
		if count := openCount(filepath.Join(root, "goal-mappings", "unselected.yaml")); count != 0 {
			t.Fatalf("unselected definition opened %d times", count)
		}
		if len(prepared.CapturedInputs) != 10 {
			t.Fatalf("captured input count changed: %d", len(prepared.CapturedInputs))
		}
		// A failing replacement opener proves later preparation consumers
		// never re-open the admitted definition: materialization only reads
		// Review Bundle sources, and the prepared value is already compiled.
		if _, err := prepared.MaterializeSources(); err != nil {
			t.Fatalf("materialization reopened the definition: %v", err)
		}
		if cached, _, err := captureGoalMapping(prepared.ledger, selected); err != nil || !equalBytes(cached, []byte(test054PlanMapping)) {
			t.Fatalf("admitted definition was not consumed from capture: %v", err)
		}
	})

	t.Run("root registration shape is checked globally", func(t *testing.T) {
		entry := "  - {adapter_id: mapping-%d, file: goal-mappings/mapping-%d.yaml}\n"
		atLimit := test054RootConfigBase + "/tmp/unused-storage\ngoal_adapters:\n"
		for i := 0; i < MaxGoalMappingRegistrations; i++ {
			atLimit += fmt.Sprintf(entry, i, i)
		}
		if _, err := DecodeRootConfigurationV1([]byte(atLimit)); err != nil {
			t.Fatalf("32 registrations refused: %v", err)
		}
		overLimit := atLimit + fmt.Sprintf(entry, MaxGoalMappingRegistrations, MaxGoalMappingRegistrations)
		if _, err := DecodeRootConfigurationV1([]byte(overLimit)); err == nil || !strings.Contains(err.Error(), "32 registrations") {
			t.Fatalf("33 registrations admitted or misnamed: %v", err)
		}
		prefix := test054RootConfigBase + "/tmp/unused-storage\n"
		refused := map[string]string{
			"duplicate identity":     prefix + "goal_adapters:\n  - {adapter_id: a, file: a.yaml}\n  - {adapter_id: a, file: b.yaml}\n",
			"built-in collision":     prefix + "goal_adapters:\n  - {adapter_id: speckit, file: a.yaml}\n",
			"invalid identity":       prefix + "goal_adapters:\n  - {adapter_id: Bad_ID, file: a.yaml}\n",
			"empty identity":         prefix + "goal_adapters:\n  - {adapter_id: '', file: a.yaml}\n",
			"identity with space":    prefix + "goal_adapters:\n  - {adapter_id: 'a b', file: a.yaml}\n",
			"missing file field":     prefix + "goal_adapters:\n  - {adapter_id: a}\n",
			"empty file field":       prefix + "goal_adapters:\n  - {adapter_id: a, file: ''}\n",
			"unknown entry field":    prefix + "goal_adapters:\n  - {adapter_id: a, file: a.yaml, extra: value}\n",
			"non-scalar entry field": prefix + "goal_adapters:\n  - {adapter_id: [a], file: a.yaml}\n",
		}
		for name, data := range refused {
			if _, err := DecodeRootConfigurationV1([]byte(data)); err == nil {
				t.Fatalf("%s admitted", name)
			}
		}
		ordinary := prefix + "goal_adapters:\n  - {adapter_id: superpowers, file: superpowers.yaml}\n"
		if _, err := DecodeRootConfigurationV1([]byte(ordinary)); err != nil {
			t.Fatalf("superpowers registration refused as an ordinary registration: %v", err)
		}
		if _, err := DecodeRootConfigurationV1([]byte(prefix)); err != nil {
			t.Fatalf("absent goal_adapters refused: %v", err)
		}
	})

	t.Run("binding admission is syntactic and source-bound", func(t *testing.T) {
		base := "review_bundle_version: 1\nsource_base_dir: /presented\nsources:\n  - {source_ref: plan, artifact_role: plan, blob_ref: sha256:presented}\n"
		if _, err := DecodeReviewBundleV1([]byte(base + "goal_contract: {type: Invalid, source_ref: plan}\n")); err == nil {
			t.Fatal("invalid binding identity admitted")
		}
		if _, err := DecodeReviewBundleV1([]byte(base + "goal_contract: {type: speckit, source_ref: plan}\n")); err != nil {
			t.Fatalf("built-in binding refused: %v", err)
		}
		// An unregistered but syntactic identity decodes; it is refused at
		// preparation without substitution, never here.
		if _, err := DecodeReviewBundleV1([]byte(base + "goal_contract: {type: superpowers, source_ref: plan}\n")); err != nil {
			t.Fatalf("syntactic unregistered binding refused at decode: %v", err)
		}
		if _, err := DecodeReviewBundleV1([]byte(base + "goal_contract: {type: superpowers-plan, source_ref: absent}\n")); err == nil {
			t.Fatal("binding to an unpresented source admitted")
		}
	})

	t.Run("unregistered identity fails preparation without substitution", func(t *testing.T) {
		configHome, _, bundle, _, opener, openCount := test054SelectionTree(t, test054DefaultAdapters)
		bundlePath := filepath.Join(filepath.Dir(bundle), "unregistered-bundle.yaml")
		writePreparationFile(t, bundlePath, []byte("review_bundle_version: 1\nsource_base_dir: /presented\nsources:\n  - {source_ref: plan, artifact_role: plan, blob_ref: sha256:presented}\ngoal_contract: {type: superpowers, source_ref: plan}\n"))
		_, err := test054Prepare(t, configHome, bundlePath, opener)
		if err == nil {
			t.Fatal("unregistered identity admitted with substitution")
		}
		var prep *PreparationError
		if !errors.As(err, &prep) || prep.Class != PreparationSelectionFailed || prep.Reference != "superpowers" {
			t.Fatalf("unregistered identity refusal lost its registration reference: %v", err)
		}
		if openCount(filepath.Join(configHome, "chorus-review", "goal-mappings", "selected.yaml")) != 0 {
			t.Fatal("unregistered identity opened a definition")
		}
	})

	t.Run("selected-path failures stay local to the binding", func(t *testing.T) {
		for name, file := range map[string]string{
			"escaping path":        "../outside.yaml",
			"absolute path":        "/etc/passwd",
			"missing definition":   "goal-mappings/missing.yaml",
			"non-canonical path":   "goal-mappings//selected.yaml",
			"directory definition": "goal-mappings",
		} {
			configHome, root, bundle, selected, opener, openCount := test054SelectionTree(t, test054DefaultAdapters)
			data, err := os.ReadFile(filepath.Join(root, "config.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			writePreparationFile(t, filepath.Join(root, "config.yaml"), bytes.Replace(data, []byte("goal-mappings/selected.yaml"), []byte(file), 1))
			_, err = test054Prepare(t, configHome, bundle, opener)
			if err == nil {
				t.Fatalf("%s admitted", name)
			}
			var prep *PreparationError
			if !errors.As(err, &prep) || prep.Reference != "superpowers-plan" {
				t.Fatalf("%s refusal lost its registration reference: %v", name, err)
			}
			if openCount(selected) != 0 {
				t.Fatalf("%s opened the local definition", name)
			}
		}
	})

	t.Run("definition identity must match the selected registration", func(t *testing.T) {
		configHome, root, bundle, _, opener, _ := test054SelectionTree(t, test054DefaultAdapters)
		writePreparationFile(t, filepath.Join(root, "goal-mappings", "selected.yaml"), []byte(test054DesignMapping))
		_, err := test054Prepare(t, configHome, bundle, opener)
		if err == nil {
			t.Fatal("mismatched definition identity admitted")
		}
		var prep *PreparationError
		if !errors.As(err, &prep) || prep.Reference != "superpowers-plan" {
			t.Fatalf("identity mismatch refusal lost its registration reference: %v", err)
		}
	})

	t.Run("required omission blocks and built-in and optional selection resolve", func(t *testing.T) {
		configHome, root, bundle, selected, opener, openCount := test054SelectionTree(t, test054DefaultAdapters)
		// Optional omission: no goal binding at all.
		noBinding := filepath.Join(filepath.Dir(bundle), "no-binding.yaml")
		writePreparationFile(t, noBinding, []byte("review_bundle_version: 1\nsource_base_dir: /presented\nsources:\n  - {source_ref: plan, artifact_role: plan, blob_ref: sha256:presented}\n"))
		prepared, err := test054Prepare(t, configHome, noBinding, opener)
		if err != nil || prepared.GoalAdapter != nil {
			t.Fatalf("optional omission resolved an adapter: %v", err)
		}
		// Built-in selection opens no local file.
		speckit := filepath.Join(filepath.Dir(bundle), "speckit-bundle.yaml")
		writePreparationFile(t, speckit, []byte("review_bundle_version: 1\nsource_base_dir: /presented\nsources:\n  - {source_ref: plan, artifact_role: plan, blob_ref: sha256:presented}\ngoal_contract: {type: speckit, source_ref: plan}\n"))
		prepared, err = test054Prepare(t, configHome, speckit, opener)
		if err != nil || prepared.GoalAdapter != nil {
			t.Fatalf("built-in selection resolved a local adapter: %v", err)
		}
		if openCount(selected) != 0 {
			t.Fatal("built-in selection opened a local definition")
		}
		// Required omission blocks preparation with the retained refusal.
		profileData, err := os.ReadFile(filepath.Join(root, "profiles.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		writePreparationFile(t, filepath.Join(root, "profiles.yaml"), bytes.Replace(profileData, []byte("goal_contract: optional"), []byte("goal_contract: required"), 1))
		if _, err := test054Prepare(t, configHome, noBinding, opener); err == nil || !strings.Contains(err.Error(), "missing plan support") {
			t.Fatalf("required omission did not block: %v", err)
		}
		writePreparationFile(t, filepath.Join(root, "profiles.yaml"), profileData)
	})
}
