package configassets

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func Test051RetiredPromptAssetsAbsent(t *testing.T) {
	root := productRoot(t)
	source := loadMapFS(t, filepath.Join(root, "config/review-semantics-source"))
	baseline, err := os.ReadFile(filepath.Join(root, "config/review-semantics-baseline-797397a.json"))
	if err != nil {
		t.Fatal(err)
	}
	trees, err := Generate(source, baseline)
	if err != nil {
		t.Fatalf("native canonical source: %v", err)
	}
	for _, stem := range []string{"framing-problem-counsel-v1", "framing-question-generation-v1", "framing-semantic-questions-display-v1"} {
		name := "prompts/" + stem + ".md"
		for _, files := range [][]File{trees.Editable, trees.Managed} {
			if !bytes.Equal(outputBytes(t, files, name), source[name].Data) {
				t.Fatalf("native prompt changed: %s", stem)
			}
		}
	}
	for _, stem := range []string{"framing-counsel-v3", "framing-questions-display-v3", "framing-single-proposal-v3", "framing-unit-factor-v3", "framing-unit-factor-compact-v4", "remediation-portfolio-display-v3", "options-input-display-v3"} {
		t.Run(stem, func(t *testing.T) {
			name := "prompts/" + stem + ".md"
			t.Run("physical", func(t *testing.T) {
				for _, prefix := range []string{"config/review-semantics-source", "packaging/assets/user-config-seed", "packaging/assets/managed-fixture"} {
					if _, err := os.ReadFile(filepath.Join(root, prefix, name)); !errors.Is(err, fs.ErrNotExist) {
						t.Errorf("retired prompt remains or failed for another reason: %s: %v", prefix+"/"+name, err)
					}
				}
			})
			t.Run("reintroduced_source", func(t *testing.T) {
				candidate := cloneMapFS(source)
				candidate[name] = &fstest.MapFile{Data: []byte("retired source reintroduced\n")}
				got, err := Generate(candidate, baseline)
				if err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "expected absent") || len(got.Editable) != 0 || len(got.Managed) != 0 {
					t.Fatalf("retired source did not reach closed-delta refusal: %v", err)
				}
			})
		})
	}
}
