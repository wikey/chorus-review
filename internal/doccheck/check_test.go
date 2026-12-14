package doccheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckValidLinksAnchorsAndDeferredSurface(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "README.md", "# Home\n\n[Guide](docs/guide.md#hello-world-1)\n")
	writeFile(t, root, "docs/guide.md", "# Hello, World!\n\n# Hello World\n\n[Home](../README.md#home)\n")
	manifest := writeManifest(t, root, `version: 1
aggregate_max_lines: 20
current_baseline_paths:
  - README.md
  - docs/guide.md
surfaces:
  - path: README.md
    max_lines: 10
  - path: docs/guide.md
    max_lines: 10
  - path: docs/quickstart.md
    max_lines: 5
`)

	result, err := Check(root, manifest)
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if result.CheckedPages != 2 || result.TotalLines != 8 {
		t.Fatalf("Check() result = %+v", result)
	}
}

func TestCheckRejectsMissingDestination(t *testing.T) {
	root, manifest := onePageFixture(t, "[missing](docs/missing.md)\n", 5, 10)
	assertCheckError(t, root, manifest, "destination does not exist")
}

func TestCheckRejectsMissingAnchor(t *testing.T) {
	root, manifest := onePageFixture(t, "# Present\n\n[missing](#absent)\n", 5, 10)
	assertCheckError(t, root, manifest, "anchor does not exist")
}

func TestCheckRejectsAbsentCurrentManifestPath(t *testing.T) {
	root := t.TempDir()
	manifest := writeManifest(t, root, `version: 1
aggregate_max_lines: 10
current_baseline_paths: [docs/missing.md]
surfaces:
  - path: docs/missing.md
    max_lines: 5
`)
	assertCheckError(t, root, manifest, "required surface does not exist")
}

func TestCheckRejectsPerPageOverflow(t *testing.T) {
	root, manifest := onePageFixture(t, "one\ntwo\nthree\n", 2, 10)
	assertCheckError(t, root, manifest, "exceeds maximum: 3 > 2")
}

func TestCheckRejectsAggregateOverflow(t *testing.T) {
	root, manifest := onePageFixture(t, "one\ntwo\nthree\n", 5, 2)
	assertCheckError(t, root, manifest, "aggregate line count exceeds maximum: 3 > 2")
}

func TestCheckRejectsMalformedManifest(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "README.md", "# Home\n")
	manifest := writeManifest(t, root, `version: 1
aggregate_max_lines: 10
unknown_field: true
current_baseline_paths: [README.md]
surfaces:
  - path: README.md
    max_lines: 5
`)
	assertCheckError(t, root, manifest, "unknown_field")
}

func TestCheckRequiredAndForbiddenFragments(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "README.md", "# Home\n\ncurrent behavior\n")
	manifest := writeManifest(t, root, `version: 1
aggregate_max_lines: 10
forbidden_fragments: [retired behavior]
current_baseline_paths: [README.md]
surfaces:
  - path: README.md
    max_lines: 5
    required_fragments: [current behavior]
`)
	if _, err := Check(root, manifest); err != nil {
		t.Fatalf("Check() error = %v", err)
	}

	writeFile(t, root, "README.md", "# Home\n\nretired behavior\n")
	_, err := Check(root, manifest)
	if err == nil || !strings.Contains(err.Error(), `required fragment "current behavior" is missing`) || !strings.Contains(err.Error(), `forbidden fragment "retired behavior" is present`) {
		t.Fatalf("Check() error = %v", err)
	}
}

func TestCheckRejectsInvalidFragments(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "README.md", "# Home\n")
	tests := []struct {
		name     string
		manifest string
		want     string
	}{
		{name: "empty required", manifest: "    required_fragments: ['']\n", want: "required_fragments must not contain an empty value"},
		{name: "duplicate required", manifest: "    required_fragments: [present, present]\n", want: `required_fragments value "present" is duplicated`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manifest := writeManifest(t, root, `version: 1
aggregate_max_lines: 10
current_baseline_paths: [README.md]
surfaces:
  - path: README.md
    max_lines: 5
`+test.manifest)
			assertCheckError(t, root, manifest, test.want)
		})
	}
}

func TestCheckRejectsDuplicateForbiddenFragment(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "README.md", "# Home\n")
	manifest := writeManifest(t, root, `version: 1
aggregate_max_lines: 10
forbidden_fragments: [retired, retired]
current_baseline_paths: [README.md]
surfaces:
  - path: README.md
    max_lines: 5
`)
	assertCheckError(t, root, manifest, `forbidden_fragments value "retired" is duplicated`)
}

func TestCheckAllowsAbsentDeferredQuickstart(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "README.md", "# Home\n")
	manifest := writeManifest(t, root, `version: 1
aggregate_max_lines: 10
current_baseline_paths: [README.md]
surfaces:
  - path: README.md
    max_lines: 5
  - path: docs/quickstart.md
    max_lines: 5
`)
	if _, err := Check(root, manifest); err != nil {
		t.Fatalf("Check() error = %v", err)
	}
}

func TestCheckRejectsEscapingSurfacePath(t *testing.T) {
	root := t.TempDir()
	manifest := writeManifest(t, root, `version: 1
aggregate_max_lines: 10
current_baseline_paths: [../outside.md]
surfaces:
  - path: ../outside.md
    max_lines: 5
`)
	assertCheckError(t, root, manifest, "repository-relative")
}

func TestRepositoryManifestBudgets(t *testing.T) {
	cfg, err := loadManifest(filepath.Join("..", "..", "config", "documentation-surfaces.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Surfaces) != 12 || len(cfg.CurrentBaselinePaths) != 11 {
		t.Fatalf("surface counts = %d total, %d current", len(cfg.Surfaces), len(cfg.CurrentBaselinePaths))
	}
	current := map[string]bool{}
	for _, name := range cfg.CurrentBaselinePaths {
		current[name] = true
	}
	total, currentTotal := 0, 0
	surfaces := map[string]int{}
	for _, page := range cfg.Surfaces {
		surfaces[page.Path] = page.MaxLines
		total += page.MaxLines
		if current[page.Path] {
			currentTotal += page.MaxLines
		}
	}
	if _, exists := surfaces["docs/documentation-style-guide.md"]; current["docs/documentation-style-guide.md"] || exists {
		t.Fatal("removed documentation style guide returned to the manifest")
	}
	const agentInstructions = "docs/agent-operating-instructions.md"
	if !current[agentInstructions] || surfaces[agentInstructions] != 110 {
		t.Fatal("agent instructions must be a current surface with a 110-line budget")
	}
	quickstartMax := surfaces["docs/quickstart.md"]
	if total != 3500 || currentTotal > 3450 || quickstartMax != 50 || cfg.AggregateMaxLines != 3500 {
		t.Fatalf("budgets = total %d, current %d, quickstart %d, aggregate %d", total, currentTotal, quickstartMax, cfg.AggregateMaxLines)
	}
}

func onePageFixture(t *testing.T, content string, pageMax, aggregateMax int) (string, string) {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, "README.md", content)
	manifest := writeManifest(t, root, `version: 1
aggregate_max_lines: `+itoa(aggregateMax)+`
current_baseline_paths: [README.md]
surfaces:
  - path: README.md
    max_lines: `+itoa(pageMax)+`
`)
	return root, manifest
}

func assertCheckError(t *testing.T, root, manifest, want string) {
	t.Helper()
	_, err := Check(root, manifest)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Check() error = %v, want substring %q", err, want)
	}
}

func writeManifest(t *testing.T, root, content string) string {
	t.Helper()
	writeFile(t, root, "manifest.yaml", content)
	return filepath.Join(root, "manifest.yaml")
}

func writeFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for value > 0 {
		i--
		digits[i] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[i:])
}
