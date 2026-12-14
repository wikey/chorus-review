package installconfig

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
	"go.yaml.in/yaml/v3"
)

type Input struct {
	Session         *bundle.Session
	SeedBinding     bundle.UserConfigurationSeedBinding
	DestinationRoot string
	StorageRoot     string
}

type Result struct {
	Entries []Entry
}

type Entry struct {
	DestinationPath      string
	Status               Status
	ContentRef           store.ContentRef
	ObservedType         *ObservedType
	PublicationCompleted *bool
}

type Status string

const (
	StatusCreated     Status = "created"
	StatusPreserved   Status = "preserved"
	StatusConflict    Status = "conflict"
	StatusFailed      Status = "failed"
	StatusUnattempted Status = "unattempted"
)

type ObservedType string

const (
	ObservedRegular   ObservedType = "regular"
	ObservedSymlink   ObservedType = "symlink"
	ObservedDirectory ObservedType = "directory"
	ObservedSpecial   ObservedType = "special"
)

type InputErrorClass string

const (
	InvalidContext         InputErrorClass = "invalid_context"
	InvalidSeedBinding     InputErrorClass = "invalid_seed_binding"
	InvalidDestinationRoot InputErrorClass = "invalid_destination_root"
	InvalidStorageRoot     InputErrorClass = "invalid_storage_root"
	UnsupportedPlatform    InputErrorClass = "unsupported_platform"
)

type InputError struct {
	Class InputErrorClass
	Cause error
}

func (e *InputError) Error() string {
	if e == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%s: %v", e.Class, e.Cause)
}

func (e *InputError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

type OperationError struct {
	DestinationPath string
	Cause           error
}

func (e *OperationError) Error() string {
	if e == nil {
		return "<nil>"
	}
	return fmt.Sprintf("materialize %s: %v", e.DestinationPath, e.Cause)
}

func (e *OperationError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

type plannedFile struct {
	destinationPath string
	content         []byte
}

type materializationPlan struct {
	files  []plannedFile
	result Result
}

func Materialize(ctx context.Context, input Input) (Result, error) {
	return materialize(ctx, input, platformSupported())
}

func materialize(ctx context.Context, input Input, platformSupported bool) (Result, error) {
	if ctx == nil {
		return Result{}, inputError(InvalidContext, errors.New("context is nil"))
	}
	if err := validateSeedBinding(input); err != nil {
		return Result{}, inputError(InvalidSeedBinding, err)
	}
	if !cleanAbsolutePath(input.DestinationRoot) {
		return Result{}, inputError(InvalidDestinationRoot, errors.New("destination root must be a clean absolute path"))
	}
	if !cleanAbsolutePath(input.StorageRoot) {
		return Result{}, inputError(InvalidStorageRoot, errors.New("storage root must be a clean absolute path"))
	}
	if !platformSupported {
		return Result{}, inputError(UnsupportedPlatform, fmt.Errorf("operating system %q is unsupported", runtime.GOOS))
	}
	plan, err := prepareInventory(input)
	if err != nil {
		return Result{}, inputError(InvalidSeedBinding, err)
	}
	if err := ctx.Err(); err != nil {
		return operationFailure(plan.result, 0, false, err)
	}
	return publishPlatform(ctx, input, plan)
}

func validateSeedBinding(input Input) error {
	if input.Session == nil {
		return errors.New("session is nil")
	}
	fresh := input.Session.UserConfigurationSeedBinding()
	if input.SeedBinding.ManifestSHA256 == "" || input.SeedBinding.ManifestSHA256 != fresh.ManifestSHA256 || !slices.Equal(input.SeedBinding.Members, fresh.Members) {
		return errors.New("seed binding does not equal the verified session binding")
	}
	manifestSum := sha256.Sum256(input.Session.ManifestBytes)
	if fmt.Sprintf("%x", manifestSum) != fresh.ManifestSHA256 {
		return errors.New("session manifest digest does not match the seed binding")
	}
	manifest, err := bundle.DecodeManifest(input.Session.ManifestBytes)
	if err != nil {
		return fmt.Errorf("decode session manifest: %w", err)
	}
	names := manifest.InstalledAssets.UserConfigurationSeed.Members
	if len(names) != len(fresh.Members) {
		return errors.New("decoded seed inventory does not match the session binding")
	}
	manifestMembers := make(map[string]bundle.Member, len(manifest.Members))
	for _, member := range manifest.Members {
		manifestMembers[member.Path] = member
	}
	for index, name := range names {
		privateMember, ok := input.Session.Member(name)
		if !ok || name != fresh.Members[index].Path || privateMember != fresh.Members[index] || manifestMembers[name] != fresh.Members[index] {
			return fmt.Errorf("seed member %q does not match decoded and private session custody", name)
		}
	}
	return nil
}

func prepareInventory(input Input) (materializationPlan, error) {
	files := make([]plannedFile, 0, len(input.SeedBinding.Members))
	seen := make(map[string]bool, len(input.SeedBinding.Members))
	for _, member := range input.SeedBinding.Members {
		destination, render, err := seedDestination(member.Path)
		if err != nil {
			return materializationPlan{}, err
		}
		if seen[destination] {
			return materializationPlan{}, fmt.Errorf("duplicate seed destination %q", destination)
		}
		data, err := input.Session.ReadMember(member.Path)
		if err != nil {
			return materializationPlan{}, fmt.Errorf("read seed member %q: %w", member.Path, err)
		}
		if render {
			data, err = renderRootConfiguration(data, input.StorageRoot)
			if err != nil {
				return materializationPlan{}, fmt.Errorf("render root configuration: %w", err)
			}
		}
		seen[destination] = true
		files = append(files, plannedFile{destinationPath: destination, content: append([]byte{}, data...)})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].destinationPath < files[j].destinationPath })
	result := Result{Entries: make([]Entry, len(files))}
	for index, file := range files {
		result.Entries[index] = Entry{DestinationPath: file.destinationPath, Status: StatusUnattempted, ContentRef: contentRef(file.content)}
	}
	return materializationPlan{files: files, result: result}, nil
}

func seedDestination(source string) (destination string, render bool, err error) {
	const configPrefix = "share/chorus-review/config/user-config-seed/"
	const promptPrefix = "share/chorus-review/prompts/user-config-seed/"
	if name, ok := strings.CutPrefix(source, promptPrefix); ok {
		if name == "" || path.Base(name) != name || !strings.HasSuffix(name, ".md") {
			return "", false, fmt.Errorf("invalid seed prompt path %q", source)
		}
		return path.Join("prompts", name), false, nil
	}
	name, ok := strings.CutPrefix(source, configPrefix)
	if !ok || path.Base(name) != name {
		return "", false, fmt.Errorf("invalid seed source path %q", source)
	}
	switch name {
	case "config-template.yaml":
		return "config.yaml", true, nil
	case "profiles.yaml", "focuses.yaml", "prompts.yaml", "target-catalog.yaml":
		return name, false, nil
	default:
		return "", false, fmt.Errorf("unknown seed configuration member %q", source)
	}
}

func renderRootConfiguration(template []byte, storageRoot string) ([]byte, error) {
	value, err := catalog.DecodeRootConfigurationV1(template)
	if err != nil {
		return nil, err
	}
	want := catalog.RootConfigurationV1{
		ConfigurationVersion: 1,
		ProfilesCatalog:      "profiles.yaml",
		FocusesCatalog:       "focuses.yaml",
		PromptsCatalog:       "prompts.yaml",
		TargetCatalog:        "target-catalog.yaml",
		StorageRoot:          "/absolute/path/to/chorus-review-runs",
	}
	if !reflect.DeepEqual(value, want) {
		return nil, errors.New("root configuration template fields changed")
	}
	value.StorageRoot = storageRoot
	return yaml.Marshal(value)
}

func contentRef(data []byte) store.ContentRef {
	sum := sha256.Sum256(data)
	return store.ContentRef{BlobRef: fmt.Sprintf("sha256:%x", sum), ByteLength: int64(len(data))}
}

func cleanAbsolutePath(value string) bool {
	return filepath.IsAbs(value) && filepath.Clean(value) == value
}

func inputError(class InputErrorClass, cause error) *InputError {
	if cause == nil {
		cause = errors.New("input validation failed")
	}
	return &InputError{Class: class, Cause: cause}
}

func markCreated(entry *Entry) {
	entry.Status = StatusCreated
	entry.ObservedType = nil
	entry.PublicationCompleted = nil
}

func markObserved(entry *Entry, status Status, observed ObservedType) {
	entry.Status = status
	entry.ObservedType = &observed
	entry.PublicationCompleted = nil
}

func operationFailure(result Result, index int, publicationCompleted bool, cause error) (Result, error) {
	if cause == nil {
		cause = errors.New("materialization operation failed")
	}
	entry := &result.Entries[index]
	entry.Status = StatusFailed
	entry.ObservedType = nil
	entry.PublicationCompleted = &publicationCompleted
	return result, &OperationError{DestinationPath: entry.DestinationPath, Cause: cause}
}
