package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go.yaml.in/yaml/v3"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/wikey/chorus-review/internal/store"
)

const MaxConfigurationInputBytes = 16_777_216

var (
	ErrConfigurationPathRejected    = errors.New("configuration path rejected")
	ErrConfigurationInputOpen       = errors.New("configuration input open failed")
	ErrConfigurationInputNonRegular = errors.New("configuration input is not regular")
	ErrConfigurationInputOversized  = errors.New("configuration input is oversized")
	ErrConfigurationInputRead       = errors.New("configuration input read failed")
)

type captureKind string

const (
	captureRootConfiguration captureKind = "root_configuration"
	captureProfileCatalog    captureKind = "profile_catalog"
	captureFocusCatalog      captureKind = "focus_catalog"
	capturePromptCatalog     captureKind = "prompt_catalog"
	capturePrompt            captureKind = "prompt"
	captureTargetCatalog     captureKind = "target_catalog"
	captureReviewBundle      captureKind = "review_bundle"
	capturePresentedSource   captureKind = "presented_source"
)

type captureFile interface {
	io.Reader
	Stat() (os.FileInfo, error)
	Close() error
}

type captureEntry struct {
	bytes []byte
	ref   store.ContentRef
	err   error
}

type captureLedger struct {
	open                  func(string) (captureFile, error)
	entries               map[string]captureEntry
	v3SelectedPromptPaths map[string]bool // only paths whose physical root was checked as selected v3 prompts
}

func newCaptureLedger(open func(string) (captureFile, error)) *captureLedger {
	return &captureLedger{open: open, entries: map[string]captureEntry{}, v3SelectedPromptPaths: map[string]bool{}}
}

func defaultCaptureOpen(name string) (captureFile, error) {
	return os.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}

func captureCeiling(kind captureKind) int64 {
	if kind == capturePresentedSource {
		return MaxPresentedSourceBytes
	}
	switch kind {
	case captureRootConfiguration, captureProfileCatalog, captureFocusCatalog, capturePromptCatalog, capturePrompt, captureTargetCatalog, captureReviewBundle:
		return MaxConfigurationInputBytes
	case captureGoalMappingDefinition:
		return MaxGoalMappingDefinitionBytes
	default:
		return 0
	}
}

func (l *captureLedger) capture(name, configuredRoot string, kind captureKind) ([]byte, store.ContentRef, error) {
	limit := captureCeiling(kind)
	if limit <= 0 {
		return nil, store.ContentRef{}, errors.New("unknown configuration capture kind")
	}
	return l.captureWithLimit(name, configuredRoot, kind, limit, false)
}

// The selected-source caller supplies its remaining allowance (possibly zero).
// An intake excess is final for that selection, not a path-wide capture fault.
func (l *captureLedger) captureWithLimit(name, configuredRoot string, kind captureKind, limit int64, intake bool) ([]byte, store.ContentRef, error) {
	if l == nil || l.open == nil {
		return nil, store.ContentRef{}, errors.New("configuration capture ledger is unavailable")
	}
	if !filepath.IsAbs(name) {
		return nil, store.ContentRef{}, fmt.Errorf("%w: input path must be absolute", ErrConfigurationPathRejected)
	}
	key := filepath.Clean(name)
	if configuredRoot != "" {
		if !cleanAbsolutePath(configuredRoot) {
			return nil, store.ContentRef{}, fmt.Errorf("%w: configuration root must be clean and absolute", ErrConfigurationPathRejected)
		}
		relative, err := filepath.Rel(configuredRoot, key)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
			return nil, store.ContentRef{}, fmt.Errorf("%w: input escapes configuration root", ErrConfigurationPathRejected)
		}
	}
	if entry, ok := l.entries[key]; ok {
		if entry.err != nil {
			return nil, store.ContentRef{}, entry.err
		}
		if int64(len(entry.bytes)) > limit {
			return nil, store.ContentRef{}, fmt.Errorf("%w: %s exceeds %d bytes", ErrConfigurationInputOversized, kind, limit)
		}
		return append([]byte{}, entry.bytes...), entry.ref, nil
	}
	file, err := l.open(key)
	if err != nil {
		err = fmt.Errorf("%w: %w", ErrConfigurationInputOpen, err)
		l.entries[key] = captureEntry{err: err}
		return nil, store.ContentRef{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		err = fmt.Errorf("%w: %w", ErrConfigurationInputRead, err)
		l.entries[key] = captureEntry{err: err}
		return nil, store.ContentRef{}, err
	}
	if !info.Mode().IsRegular() {
		err = fmt.Errorf("%w: %s", ErrConfigurationInputNonRegular, kind)
		l.entries[key] = captureEntry{err: err}
		return nil, store.ContentRef{}, err
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if intake && int64(len(data)) > limit {
		return nil, store.ContentRef{}, fmt.Errorf("%w: %s exceeds %d bytes", ErrConfigurationInputOversized, kind, limit)
	}
	if err != nil {
		err = fmt.Errorf("%w: %w", ErrConfigurationInputRead, err)
		l.entries[key] = captureEntry{err: err}
		return nil, store.ContentRef{}, err
	}
	if int64(len(data)) > limit {
		err = fmt.Errorf("%w: %s exceeds %d bytes", ErrConfigurationInputOversized, kind, limit)
		l.entries[key] = captureEntry{err: err}
		return nil, store.ContentRef{}, err
	}
	ref := contentRefForBytes(data)
	l.entries[key] = captureEntry{bytes: append([]byte{}, data...), ref: ref}
	return append([]byte{}, data...), ref, nil
}

func contentRefForBytes(data []byte) store.ContentRef {
	sum := sha256.Sum256(data)
	return store.ContentRef{BlobRef: "sha256:" + hex.EncodeToString(sum[:]), ByteLength: int64(len(data))}
}

type preparationDependencies struct {
	userConfigDir func() (string, error)
	openFile      func(string) (captureFile, error)
}

func discoverUserConfiguration(userConfigDir func() (string, error)) (string, string, error) {
	if userConfigDir == nil {
		return "", "", errors.New("user configuration directory discovery is unavailable")
	}
	root, err := userConfigDir()
	if err != nil {
		return "", "", err
	}
	if !filepath.IsAbs(root) {
		return "", "", errors.New("user configuration directory must be absolute")
	}
	root = filepath.Clean(root)
	configurationRoot := filepath.Join(root, "chorus-review")
	return configurationRoot, filepath.Join(configurationRoot, "config.yaml"), nil
}

func resolveConfigurationPath(root, relative string) (string, error) {
	if !cleanAbsolutePath(root) {
		return "", errors.New("configuration root must be clean and absolute")
	}
	if !canonicalRelativePath(relative) {
		return "", errors.New("configured path must be canonical and relative")
	}
	return filepath.Join(root, filepath.FromSlash(relative)), nil
}

type PreparationErrorClass string

const (
	PreparationDiscoveryFailed    PreparationErrorClass = "configuration_discovery_failed"
	PreparationPathRejected       PreparationErrorClass = "configuration_path_rejected"
	PreparationOpenFailed         PreparationErrorClass = "configuration_open_failed"
	PreparationNonRegular         PreparationErrorClass = "configuration_non_regular"
	PreparationOversized          PreparationErrorClass = "configuration_oversized"
	PreparationReadFailed         PreparationErrorClass = "configuration_read_failed"
	PreparationDecodeFailed       PreparationErrorClass = "configuration_decode_failed"
	PreparationSelectionFailed    PreparationErrorClass = "configuration_selection_failed"
	PreparationPromptFailed       PreparationErrorClass = "prompt_resolution_failed"
	PreparationTargetFailed       PreparationErrorClass = "target_resolution_failed"
	PreparationProjectionFailed   PreparationErrorClass = "target_projection_failed"
	PreparationUnconfiguredTarget PreparationErrorClass = "unconfigured_target_catalog"
)

type PreparationError struct {
	Class            PreparationErrorClass
	InputKind        ConfigurationInputKind
	OriginClass      ConfigurationOriginClass
	Reference        string
	AbsolutePath     string
	BundleMemberPath string
	ProfileID        string
	FocusID          string
	TargetSource     TargetCatalogSource
	SafeDetail       string
	Cause            error
}

func (e *PreparationError) Error() string {
	if e == nil {
		return "<nil>"
	}
	parts := []string{string(e.Class)}
	for _, field := range []struct{ name, value string }{
		{"input_kind", string(e.InputKind)},
		{"source_class", string(e.OriginClass)},
		{"reference", e.Reference},
		{"absolute_path", e.AbsolutePath},
		{"bundle_member_path", e.BundleMemberPath},
		{"profile_id", e.ProfileID},
		{"focus_id", e.FocusID},
		{"target_catalog_source", string(e.TargetSource)},
		{"detail", e.SafeDetail},
	} {
		if field.value != "" {
			parts = append(parts, field.name+"="+strconv.Quote(field.value))
		}
	}
	return strings.Join(parts, " ")
}

func (e *PreparationError) Unwrap() error { return e.Cause }

func preparationCaptureError(kind ConfigurationInputKind, class ConfigurationOriginClass, reference, absolute, member string, err error) error {
	errorClass := PreparationReadFailed
	switch {
	case errors.Is(err, ErrConfigurationPathRejected):
		errorClass = PreparationPathRejected
	case errors.Is(err, ErrConfigurationInputNonRegular):
		errorClass = PreparationNonRegular
	case errors.Is(err, ErrConfigurationInputOversized):
		errorClass = PreparationOversized
	case errors.Is(err, ErrConfigurationInputOpen):
		errorClass = PreparationOpenFailed
	}
	return &PreparationError{Class: errorClass, InputKind: kind, OriginClass: class, Reference: reference, AbsolutePath: absolute, BundleMemberPath: member, Cause: err}
}

func preparationDecodeError(kind ConfigurationInputKind, class ConfigurationOriginClass, reference, absolute, member string, err error) error {
	detail := ""
	if strings.Contains(err.Error(), "max_parallel_calls") {
		detail = err.Error()
	}
	return &PreparationError{Class: PreparationDecodeFailed, InputKind: kind, OriginClass: class, Reference: reference, AbsolutePath: absolute, BundleMemberPath: member, SafeDetail: detail, Cause: err}
}

type SemanticSourceClass string

const (
	SemanticSourceUser           SemanticSourceClass = "user"
	SemanticSourceManagedFixture SemanticSourceClass = "managed_fixture"
)

func (s SemanticSourceClass) valid() bool {
	return s == SemanticSourceUser || s == SemanticSourceManagedFixture
}

func (s SemanticSourceClass) validateIdentity(kind, value string) error {
	if !s.valid() {
		return fmt.Errorf("invalid semantic source class %q", s)
	}
	if value == "" {
		return fmt.Errorf("%s identity must be nonempty", kind)
	}
	hasSuffix := strings.HasSuffix(value, "-fixture")
	if s == SemanticSourceUser && hasSuffix {
		return fmt.Errorf("%s identity %q uses reserved -fixture suffix", kind, value)
	}
	if s == SemanticSourceManagedFixture && !hasSuffix {
		return fmt.Errorf("managed %s identity %q must end in -fixture", kind, value)
	}
	return nil
}

type RootConfigurationV1 struct {
	ConfigurationVersion int                         `yaml:"configuration_version" json:"configuration_version"`
	ProfilesCatalog      string                      `yaml:"profiles_catalog" json:"profiles_catalog"`
	FocusesCatalog       string                      `yaml:"focuses_catalog" json:"focuses_catalog"`
	PromptsCatalog       string                      `yaml:"prompts_catalog" json:"prompts_catalog"`
	TargetCatalog        string                      `yaml:"target_catalog" json:"target_catalog"`
	StorageRoot          string                      `yaml:"storage_root" json:"storage_root"`
	GoalAdapters         []GoalAdapterRegistrationV1 `yaml:"goal_adapters,omitempty" json:"goal_adapters,omitempty"`
}

func DecodeRootConfigurationV1(data []byte) (RootConfigurationV1, error) {
	var value RootConfigurationV1
	if err := decodeStrictYAML(data, &value); err != nil {
		return value, err
	}
	if value.ConfigurationVersion != 1 {
		return value, errors.New("invalid root configuration v1 identity")
	}
	for name, candidate := range map[string]string{
		"profiles_catalog": value.ProfilesCatalog,
		"focuses_catalog":  value.FocusesCatalog,
		"prompts_catalog":  value.PromptsCatalog,
		"target_catalog":   value.TargetCatalog,
	} {
		if !canonicalRelativePath(candidate) {
			return value, fmt.Errorf("%s must be a canonical relative path", name)
		}
	}
	if !cleanAbsolutePath(value.StorageRoot) {
		return value, errors.New("storage_root must be a clean absolute path")
	}
	if err := validateGoalAdapterRegistrations(value.GoalAdapters); err != nil {
		return value, err
	}
	return value, nil
}

type PromptCatalogEntry struct {
	PromptID      string `yaml:"prompt_id" json:"prompt_id"`
	PromptVersion string `yaml:"prompt_version" json:"prompt_version"`
	File          string `yaml:"file" json:"file"`
}

type PromptCatalogV1 struct {
	PromptCatalogVersion int                  `yaml:"prompt_catalog_version" json:"prompt_catalog_version"`
	Prompts              []PromptCatalogEntry `yaml:"prompts" json:"prompts"`
}

func EncodePromptPair(ref PromptRef) string {
	data, _ := json.Marshal([2]string{ref.PromptID, ref.PromptVersion})
	return string(data)
}

func DecodePromptPair(encoded string) (PromptRef, error) {
	var pair []string
	if err := json.Unmarshal([]byte(encoded), &pair); err != nil {
		return PromptRef{}, fmt.Errorf("invalid canonical prompt pair: %w", err)
	}
	if len(pair) != 2 || pair[0] == "" || pair[1] == "" {
		return PromptRef{}, errors.New("canonical prompt pair must be a two-string array with nonempty values")
	}
	ref := PromptRef{PromptID: pair[0], PromptVersion: pair[1]}
	if EncodePromptPair(ref) != encoded {
		return PromptRef{}, errors.New("prompt pair is not in canonical compact JSON form")
	}
	return ref, nil
}

type ProfileCatalogV2 struct {
	CatalogVersion int       `json:"catalog_version"`
	Profiles       []Profile `json:"profiles"`
}

type FocusCatalogV1 struct {
	CatalogVersion int     `yaml:"catalog_version" json:"catalog_version"`
	Focuses        []Focus `yaml:"focuses" json:"focuses"`
}

func decodeStrictYAML(data []byte, out any) error {
	_, err := decodeStrictYAMLWithNode(data, out)
	return err
}

func decodeStrictYAMLWithNode(data []byte, out any) (*yaml.Node, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var node yaml.Node
	if err := decoder.Decode(&node); err != nil {
		return nil, err
	}
	if len(node.Content) == 0 {
		return nil, errors.New("empty YAML document")
	}
	if err := validateStrictYAMLNode(&node); err != nil {
		return nil, err
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, errors.New("multiple YAML documents are not allowed")
		}
		return nil, err
	}
	strict := yaml.NewDecoder(bytes.NewReader(data))
	strict.KnownFields(true)
	if err := strict.Decode(out); err != nil {
		return nil, err
	}
	return &node, nil
}

func validateStrictYAMLNode(node *yaml.Node) error {
	if node.Kind == yaml.AliasNode || node.Anchor != "" || node.Tag == "!!merge" {
		return errors.New("YAML aliases, anchors, and merge keys are not allowed")
	}
	if node.Kind == yaml.MappingNode {
		for index := 0; index+1 < len(node.Content); index += 2 {
			if node.Content[index].Value == "<<" {
				return errors.New("YAML aliases, anchors, and merge keys are not allowed")
			}
		}
	}
	if node.Tag != "" && !standardYAMLTag(node.Tag) {
		return fmt.Errorf("unsupported YAML tag %q", node.Tag)
	}
	for _, child := range node.Content {
		if err := validateStrictYAMLNode(child); err != nil {
			return err
		}
	}
	return nil
}

func standardYAMLTag(tag string) bool {
	switch tag {
	case "!!str", "!!int", "!!bool", "!!float", "!!null", "!!map", "!!seq", "!!timestamp":
		return true
	default:
		return false
	}
}

func mappingValue(content []*yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(content); i += 2 {
		if content[i].Value == key {
			return content[i+1]
		}
	}
	return nil
}

func yamlTokenClass(node *yaml.Node) string {
	if node == nil {
		return "missing"
	}
	if node.ShortTag() == "!!null" {
		return "null"
	}
	if node.Kind != yaml.ScalarNode {
		return "non-scalar token"
	}
	if node.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) != 0 && integerTokenRE.MatchString(node.Value) {
		return "quoted numeric token"
	}
	switch node.ShortTag() {
	case "!!float":
		return "fractional token"
	case "!!str":
		return "string token"
	default:
		return strings.TrimPrefix(node.ShortTag(), "!!") + " token"
	}
}

var integerTokenRE = regexp.MustCompile(`^[+-]?(?:0[xX][0-9a-fA-F]+|0[oO][0-7]+|0[bB][01]+|[0-9]+)$`)
var capacityKeyRE = regexp.MustCompile(`(?:max_parallel_calls|"max_parallel_calls"|'max_parallel_calls')\s*:`)

func capacityError(profileID, class, value string) error {
	return fmt.Errorf("profile %q field max_parallel_calls rejects %q (%s); accepted domain is a non-negative Go int from 0 through %d", profileID, value, class, int(^uint(0)>>1))
}

var uriScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

func canonicalRelativePath(value string) bool {
	if value == "" || !utf8.ValidString(value) || path.IsAbs(value) || path.Clean(value) != value || value == "." || strings.Contains(value, `\`) || strings.ContainsAny(value, "*?[") || uriScheme.MatchString(value) {
		return false
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	for _, component := range strings.Split(value, "/") {
		if component == "" || component == "." || component == ".." {
			return false
		}
	}
	return true
}

func cleanAbsoluteMemberPath(value string) bool {
	if !filepath.IsAbs(value) || filepath.Clean(value) != value || !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}
