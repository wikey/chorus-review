package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/progress"
)

func TestProgressFlagsPreserveCommandBoundary(t *testing.T) {
	for _, argv := range [][]string{
		{"sing", "--quiet"},
		{"sing", "--quiet", "--run", "./not-open", "--profile", "aria"},
		{"sing", "--quiet", "--profile", "aria", "--focus", "design-review", "--review-bundle", "relative"},
		{"sing", "-quiet", "--run", "./not-open"},
		{"sing", "--quiet=anything", "--run", "./not-open"},
		{"sing", "--quiet", "--run", "./not-open", "--quiet"},
		{"cue", "--quiet", "./not-open", "--answer", "./not-read"},
		{"cue", "./not-open", "-quiet", "--answer", "./not-read"},
		{"cue", "./not-open", "--quiet=false", "--answer", "./not-read"},
		{"cue", "./not-open", "--quiet", "--answer", "./not-read", "--quiet"},
		{"cue", "./not-open", "--quiet"},
		{"listen", "--quiet", "./not-open"},
	} {
		argv := argv
		t.Run(strings.Join(argv, " "), func(t *testing.T) {
			var out, diag bytes.Buffer
			h := Handler{
				openProgress: func() progress.Sink { t.Fatal("invalid usage acquired a progress endpoint"); return nil },
				ExecutablePath: func() (string, error) {
					t.Fatal("invalid usage reached the initial service setup")
					return "", nil
				},
			}
			if code := h.Run(t.Context(), argv, &out, &diag); code != 2 || out.Len() != 0 || diag.Len() == 0 {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, out.String(), diag.String())
			}
		})
	}
	t.Run("quiet never acquires even on valid continuation", func(t *testing.T) {
		var out, diag bytes.Buffer
		h := Handler{openProgress: func() progress.Sink { t.Fatal("quiet acquired a progress endpoint"); return nil }}
		code := h.Run(t.Context(), []string{"sing", "--quiet", "--run", t.TempDir() + "/missing"}, &out, &diag)
		if code != 1 || !strings.HasPrefix(diag.String(), "sing: ") {
			t.Fatalf("quiet suppressed the existing service error: exit=%d stderr=%q", code, diag.String())
		}
	})
}
