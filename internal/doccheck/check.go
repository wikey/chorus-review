// Package doccheck validates repository-local Markdown links, anchors,
// manifest-backed page sizes, and exact required or forbidden fragments.
package doccheck

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
)

type surface struct {
	Path              string   `yaml:"path"`
	MaxLines          int      `yaml:"max_lines"`
	RequiredFragments []string `yaml:"required_fragments,omitempty"`
}

type manifest struct {
	Version              int       `yaml:"version"`
	AggregateMaxLines    int       `yaml:"aggregate_max_lines"`
	CurrentBaselinePaths []string  `yaml:"current_baseline_paths"`
	ForbiddenFragments   []string  `yaml:"forbidden_fragments,omitempty"`
	Surfaces             []surface `yaml:"surfaces"`
}

// Result reports the mechanical size facts for files that were present.
type Result struct {
	CheckedPages int
	TotalLines   int
}

var markdownLink = regexp.MustCompile(`!?\[[^]]*\]\(([^)]*)\)`)

// Check validates the documentation manifest relative to root.
func Check(root, manifestPath string) (Result, error) {
	root, err := canonicalRoot(root)
	if err != nil {
		return Result{}, err
	}
	if !filepath.IsAbs(manifestPath) {
		manifestPath = filepath.Join(root, manifestPath)
	}
	cfg, err := loadManifest(manifestPath)
	if err != nil {
		return Result{}, fmt.Errorf("load manifest: %w", err)
	}
	if err := validateManifest(cfg); err != nil {
		return Result{}, err
	}

	current := make(map[string]bool, len(cfg.CurrentBaselinePaths))
	for _, name := range cfg.CurrentBaselinePaths {
		current[name] = true
	}

	var result Result
	var problems []string
	for _, page := range cfg.Surfaces {
		path, pathErr := repositoryPath(root, page.Path)
		if pathErr != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", page.Path, pathErr))
			continue
		}
		data, readErr := os.ReadFile(path)
		if errors.Is(readErr, os.ErrNotExist) && !current[page.Path] {
			continue
		}
		if errors.Is(readErr, os.ErrNotExist) {
			problems = append(problems, page.Path+": required surface does not exist")
			continue
		}
		if readErr != nil {
			problems = append(problems, fmt.Sprintf("%s: read: %v", page.Path, readErr))
			continue
		}
		lines := lineCount(data)
		result.CheckedPages++
		result.TotalLines += lines
		if lines > page.MaxLines {
			problems = append(problems, fmt.Sprintf("%s: line count exceeds maximum: %d > %d", page.Path, lines, page.MaxLines))
		}
		for _, fragment := range page.RequiredFragments {
			if !bytes.Contains(data, []byte(fragment)) {
				problems = append(problems, fmt.Sprintf("%s: required fragment %q is missing", page.Path, fragment))
			}
		}
		for _, fragment := range cfg.ForbiddenFragments {
			if bytes.Contains(data, []byte(fragment)) {
				problems = append(problems, fmt.Sprintf("%s: forbidden fragment %q is present", page.Path, fragment))
			}
		}
		problems = append(problems, checkLinks(root, page.Path, data)...)
	}
	if result.TotalLines > cfg.AggregateMaxLines {
		problems = append(problems, fmt.Sprintf("aggregate line count exceeds maximum: %d > %d", result.TotalLines, cfg.AggregateMaxLines))
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return result, errors.New(strings.Join(problems, "\n"))
	}
	return result, nil
}

func loadManifest(path string) (manifest, error) {
	file, err := os.Open(path)
	if err != nil {
		return manifest{}, err
	}
	defer file.Close()
	var cfg manifest
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		return manifest{}, err
	}
	var extra any
	if err := decoder.Decode(&extra); err == nil {
		return manifest{}, errors.New("manifest contains multiple YAML documents")
	} else if !errors.Is(err, io.EOF) {
		return manifest{}, err
	}
	return cfg, nil
}

func validateManifest(cfg manifest) error {
	if cfg.Version != 1 {
		return fmt.Errorf("manifest version must be 1")
	}
	if cfg.AggregateMaxLines < 1 {
		return fmt.Errorf("aggregate_max_lines must be positive")
	}
	declared := make(map[string]bool, len(cfg.Surfaces))
	for _, page := range cfg.Surfaces {
		if err := validRelativePath(page.Path); err != nil {
			return fmt.Errorf("surface %q: %w", page.Path, err)
		}
		if declared[page.Path] {
			return fmt.Errorf("surface %q is duplicated", page.Path)
		}
		if page.MaxLines < 1 {
			return fmt.Errorf("surface %q max_lines must be positive", page.Path)
		}
		if err := validateFragments("required_fragments", page.RequiredFragments); err != nil {
			return fmt.Errorf("surface %q: %w", page.Path, err)
		}
		declared[page.Path] = true
	}
	if err := validateFragments("forbidden_fragments", cfg.ForbiddenFragments); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, name := range cfg.CurrentBaselinePaths {
		if seen[name] {
			return fmt.Errorf("current baseline path %q is duplicated", name)
		}
		if !declared[name] {
			return fmt.Errorf("current baseline path %q is not a declared surface", name)
		}
		seen[name] = true
	}
	return nil
}

func validateFragments(field string, fragments []string) error {
	seen := make(map[string]bool, len(fragments))
	for _, fragment := range fragments {
		if fragment == "" {
			return fmt.Errorf("%s must not contain an empty value", field)
		}
		if seen[fragment] {
			return fmt.Errorf("%s value %q is duplicated", field, fragment)
		}
		seen[fragment] = true
	}
	return nil
}

func checkLinks(root, source string, data []byte) []string {
	var problems []string
	inFence := false
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for _, match := range markdownLink.FindAllStringSubmatch(line, -1) {
			destination := linkDestination(match[1])
			if destination == "" {
				continue
			}
			if err := checkDestination(root, source, destination); err != nil {
				problems = append(problems, fmt.Sprintf("%s: %v", source, err))
			}
		}
	}
	if err := scanner.Err(); err != nil {
		problems = append(problems, fmt.Sprintf("%s: scan: %v", source, err))
	}
	return problems
}

func linkDestination(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "<") {
		if end := strings.IndexByte(raw, '>'); end > 0 {
			return raw[1:end]
		}
	}
	if fields := strings.Fields(raw); len(fields) > 0 {
		return fields[0]
	}
	return ""
}

func checkDestination(root, source, destination string) error {
	parsed, err := url.Parse(destination)
	if err != nil {
		return fmt.Errorf("invalid local destination %q: %w", destination, err)
	}
	if parsed.Scheme != "" || parsed.Host != "" || strings.HasPrefix(destination, "//") {
		return nil
	}
	name, err := url.PathUnescape(parsed.Path)
	if err != nil {
		return fmt.Errorf("invalid local destination %q: %w", destination, err)
	}
	if name == "" {
		name = source
	} else {
		if filepath.IsAbs(filepath.FromSlash(name)) {
			return fmt.Errorf("local destination %q: path must be repository-relative", destination)
		}
		name = filepath.ToSlash(filepath.Clean(filepath.Join(filepath.Dir(source), filepath.FromSlash(name))))
	}
	path, err := repositoryPath(root, name)
	if err != nil {
		return fmt.Errorf("local destination %q: %w", destination, err)
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("local destination %q: destination does not exist", destination)
	}
	if err != nil {
		return fmt.Errorf("local destination %q: %w", destination, err)
	}
	if parsed.Fragment == "" {
		return nil
	}
	if info.IsDir() {
		return fmt.Errorf("local destination %q: directory has no Markdown anchor", destination)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("local destination %q: %w", destination, err)
	}
	anchor := strings.ToLower(parsed.Fragment)
	if !headingAnchors(data)[anchor] {
		return fmt.Errorf("local destination %q: anchor does not exist", destination)
	}
	return nil
}

func headingAnchors(data []byte) map[string]bool {
	anchors := map[string]bool{}
	duplicates := map[string]int{}
	inFence := false
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		marks := 0
		for marks < len(line) && marks < 6 && line[marks] == '#' {
			marks++
		}
		if marks == 0 || marks >= len(line) || !unicode.IsSpace(rune(line[marks])) {
			continue
		}
		title := strings.TrimSpace(line[marks:])
		title = strings.TrimSpace(strings.TrimRight(title, "#"))
		base := normalizeAnchor(title)
		anchor := base
		if count := duplicates[base]; count > 0 {
			anchor = fmt.Sprintf("%s-%d", base, count)
		}
		duplicates[base]++
		anchors[anchor] = true
	}
	return anchors
}

func normalizeAnchor(title string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(title) {
		switch {
		case unicode.IsLetter(r), unicode.IsNumber(r), r == '-', r == '_':
			out.WriteRune(r)
		case unicode.IsSpace(r):
			out.WriteByte('-')
		}
	}
	return out.String()
}

func canonicalRoot(root string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(root)
}

func repositoryPath(root, name string) (string, error) {
	if err := validRelativePath(name); err != nil {
		return "", err
	}
	path := filepath.Join(root, filepath.FromSlash(name))
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		relative, relErr := filepath.Rel(root, resolved)
		if relErr != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return "", errors.New("path resolves outside repository")
		}
		path = resolved
	}
	return path, nil
}

func validRelativePath(name string) error {
	if name == "" || filepath.IsAbs(name) {
		return errors.New("path must be repository-relative")
	}
	clean := filepath.Clean(filepath.FromSlash(name))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return errors.New("path must be repository-relative")
	}
	return nil
}

func lineCount(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	count := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		count++
	}
	return count
}
