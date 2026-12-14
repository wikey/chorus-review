package review

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	productschema "github.com/wikey/chorus-review/schemas"
)

func Test051RetiredSchemaFamiliesAbsent(t *testing.T) {
	for _, name := range []string{
		"review-response-v1.schema.json", "raw-finding-ballot-response-v2.schema.json",
		"problem-counsel-v1.schema.json", "semantic-framing-questions-v1.schema.json",
		"framed-option-candidates-v2.schema.json", "framed-option-evaluations-v2.schema.json",
	} {
		public, err := os.ReadFile(filepath.Join("../../schemas", name))
		if err != nil {
			t.Fatal(err)
		}
		embedded, err := productschema.Read(name)
		if err != nil || !bytes.Equal(public, embedded) {
			t.Fatalf("native schema %s differs from embedded bytes: %v", name, err)
		}
	}
	for _, name := range []string{
		"framing-answer-packet-v2.schema.json",
		"framing-questions-facts-v3.schema.json",
		"framing-questions-outcome-v2.schema.json",
		"framing-questions-response-v2.schema.json",
		"options-frame-content-v1.schema.json",
		"options-input-brief-v2.schema.json",
		"options-input-outcome-v2.schema.json",
		"options-input-response-v2.schema.json",
		"portfolio-work-v1.schema.json",
		"remediation-portfolio-brief-v2.schema.json",
		"remediation-portfolio-outcome-v2.schema.json",
		"remediation-portfolio-response-v2.schema.json",
		"remediation-portfolio-v2.schema.json",
		"role-portfolio-payload-v1.schema.json",
		"role-remediation-portfolio-v2.schema.json",
		"single-framing-authority-response-v2.schema.json",
		"single-framing-proposal-response-v1.schema.json",
		"single-framing-recommendation-v2.schema.json",
		"unit-factor-diagnostic-v1.schema.json",
		"unit-factor-normalized-v2.schema.json",
		"unit-factor-package-v2.schema.json",
		"unit-factor-package-v3.schema.json",
		"unit-factor-payload-v1.schema.json",
		"unit-factor-payload-v2.schema.json",
		"unit-factor-result-v2.schema.json",
		"unit-factor-result-v3.schema.json",
		"unit-factor-shared-context-v2.schema.json",
		"unit-factor-wave-v2.schema.json",
		"unit-factor-wave-v3.schema.json",
		"generation/role-portfolio-payload-v1.shared.schema.json",
		"generation/single-framing-proposal-response-v1.shared.schema.json",
		"generation/unit-factor-payload-v1.shared.schema.json",
		"generation/unit-factor-payload-v2.shared.schema.json",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := os.ReadFile(filepath.Join("../../schemas", name)); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("retired schema remains in source or failed for another reason: %v", err)
			}
			if _, err := productschema.Read(name); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("retired schema remains embedded or failed for another reason: %v", err)
			}
		})
	}
}
