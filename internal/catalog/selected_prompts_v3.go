package catalog

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/wikey/chorus-review/internal/store"
)

// compileSelectedPromptsV3 captures exactly the active kinds, indexed by raw
// prompt ID. Extra valid catalog entries remain inert. Captured bytes and
// origin positions are never recovered by reopening these files later.
func compileSelectedPromptsV3(ledger *captureLedger, session *InstalledSession, configurationRoot string, source SemanticSourceClass, promptCatalogRef store.ContentRef, promptCatalog PromptCatalogV2, profile ProfileV3, focus FocusV2) ([]CompiledPromptV3, []preparationRawInput, error) {
	entries := make(map[string]promptEntryV2, len(promptCatalog.Prompts))
	for _, entry := range promptCatalog.Prompts {
		if _, exists := entries[entry.PromptID]; exists {
			return nil, nil, &PreparationError{Class: PreparationPromptFailed, InputKind: ConfigurationInputPrompt, Reference: entry.PromptID, SafeDetail: "duplicate raw prompt ID"}
		}
		entries[entry.PromptID] = entry
	}
	bindings, err := EnabledPromptBindingsV3(profile, focus)
	if err != nil {
		return nil, nil, &PreparationError{Class: PreparationPromptFailed, InputKind: ConfigurationInputPrompt, SafeDetail: err.Error(), Cause: err}
	}
	prompts := make([]CompiledPromptV3, 0, len(bindings))
	inputs := make([]preparationRawInput, 0, len(bindings))
	for _, binding := range bindings {
		entry, ok := entries[binding.PromptID]
		if !ok {
			return nil, nil, &PreparationError{Class: PreparationPromptFailed, InputKind: ConfigurationInputPrompt, Reference: binding.PromptID, SafeDetail: "enabled raw prompt ID was not found"}
		}
		var raw preparationRawInput
		if source == SemanticSourceUser {
			// A lexical relative path can still point outside the selected
			// configuration root through a symlink. Only selected v3 prompts
			// acquire this physical-path constraint; unselected catalog entries
			// and historical capture readers retain their own admission rules.
			selectedPath, pathErr := resolveConfigurationPath(configurationRoot, entry.File)
			if pathErr != nil {
				return nil, nil, &PreparationError{Class: PreparationPathRejected, InputKind: ConfigurationInputPrompt, Reference: binding.PromptID, SafeDetail: "selected prompt path is not canonical", Cause: pathErr}
			}
			// Only a path previously checked as a selected v3 prompt may skip
			// this physical check after deletion. A shared ledger entry for a
			// Review bundle or another source is not prompt-path admission.
			if ledger == nil {
				return nil, nil, &PreparationError{Class: PreparationPromptFailed, InputKind: ConfigurationInputPrompt, Reference: binding.PromptID, SafeDetail: "selected prompt capture ledger is unavailable"}
			}
			selectedKey := filepath.Clean(selectedPath)
			if !ledger.v3SelectedPromptPaths[selectedKey] {
				// Open and read through one confined descriptor: checking a
				// pathname and then opening it again would permit a symlink swap
				// between the check and the captured bytes. Nonblocking open
				// preserves the existing nonregular-file refusal boundary.
				safeBytes, safeErr := func() ([]byte, error) {
					root, openErr := os.OpenRoot(configurationRoot)
					if openErr != nil {
						return nil, openErr
					}
					defer root.Close()
					file, openErr := root.OpenFile(entry.File, os.O_RDONLY|syscall.O_NONBLOCK, 0)
					if openErr != nil {
						return nil, openErr
					}
					defer file.Close()
					info, statErr := file.Stat()
					if statErr != nil || !info.Mode().IsRegular() {
						return nil, errors.Join(ErrConfigurationInputNonRegular, statErr)
					}
					data, readErr := io.ReadAll(io.LimitReader(file, captureCeiling(capturePrompt)+1))
					if readErr != nil {
						return nil, errors.Join(ErrConfigurationInputRead, readErr)
					}
					return data, nil
				}()
				if safeErr != nil {
					class := PreparationPathRejected
					if errors.Is(safeErr, ErrConfigurationInputNonRegular) {
						class = PreparationNonRegular
					} else if errors.Is(safeErr, ErrConfigurationInputRead) {
						class = PreparationReadFailed
					}
					return nil, nil, &PreparationError{Class: class, InputKind: ConfigurationInputPrompt, Reference: binding.PromptID, SafeDetail: "selected prompt cannot be opened within configuration root", Cause: safeErr}
				}
				if int64(len(safeBytes)) > captureCeiling(capturePrompt) {
					return nil, nil, &PreparationError{Class: PreparationOversized, InputKind: ConfigurationInputPrompt, Reference: binding.PromptID, SafeDetail: "selected prompt exceeds configuration input limit"}
				}
				if prior, captured := ledger.entries[selectedKey]; captured {
					if prior.err != nil || !bytes.Equal(prior.bytes, safeBytes) {
						return nil, nil, &PreparationError{Class: PreparationPromptFailed, InputKind: ConfigurationInputPrompt, Reference: binding.PromptID, SafeDetail: "selected prompt differs from earlier captured input", Cause: prior.err}
					}
				} else {
					ledger.entries[selectedKey] = captureEntry{bytes: append([]byte{}, safeBytes...), ref: contentRefForBytes(safeBytes)}
				}
				ledger.v3SelectedPromptPaths[selectedKey] = true
			}
			raw, err = captureUserPreparationInput(ledger, configurationRoot, entry.File, ConfigurationInputPrompt, capturePrompt)
		} else {
			member := path.Clean(path.Join(managedMemberRoot, entry.File))
			if !strings.HasPrefix(member, managedMemberRoot+"/prompts/managed-fixture/") {
				return nil, nil, &PreparationError{Class: PreparationPathRejected, InputKind: ConfigurationInputPrompt, OriginClass: OriginClassManagedFixture, Reference: binding.PromptID, BundleMemberPath: member}
			}
			raw, err = readManagedPreparationInput(session, ConfigurationInputPrompt, OriginClassManagedFixture, member)
		}
		if err != nil {
			return nil, nil, &PreparationError{Class: PreparationPromptFailed, InputKind: ConfigurationInputPrompt, Reference: binding.PromptID, SafeDetail: "selected prompt cannot be captured", Cause: err}
		}
		if len(raw.bytes) == 0 {
			return nil, nil, &PreparationError{Class: PreparationPromptFailed, InputKind: ConfigurationInputPrompt, OriginClass: raw.class, Reference: binding.PromptID, AbsolutePath: raw.absolutePath, BundleMemberPath: raw.memberPath, SafeDetail: "selected prompt content is empty"}
		}
		prompts = append(prompts, CompiledPromptV3{PromptKind: binding.Kind, PromptID: binding.PromptID, SourceClass: source, PromptCatalogRef: promptCatalogRef, Content: raw.ref, Bytes: append([]byte{}, raw.bytes...)})
		inputs = append(inputs, raw)
	}
	return prompts, inputs, nil
}
