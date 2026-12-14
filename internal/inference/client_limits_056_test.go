package inference

import (
	"errors"
	"fmt"
	"testing"
)

func Test056ClientLimitAdmission(t *testing.T) {
	base := Limits{TimeoutMS: 1, TermGraceMS: 0, MaxStdoutBytes: 1, MaxStderrBytes: 1}
	all := ClientLimitPresence{Timeout: true, TermGrace: true, Stdout: true, Stderr: true}
	maxInt := int(^uint(0) >> 1)
	for _, tc := range []struct {
		field, unit string
		min, max    int
		set         func(*Limits, int)
	}{
		{"timeout_ms", "ms", 1, 3600000, func(l *Limits, v int) { l.TimeoutMS = v }},
		{"term_grace_ms", "ms", 0, 30000, func(l *Limits, v int) { l.TermGraceMS = v }},
		{"max_stdout_bytes", "bytes", 1, 16777216, func(l *Limits, v int) { l.MaxStdoutBytes = v }},
		{"max_stderr_bytes", "bytes", 1, 4194304, func(l *Limits, v int) { l.MaxStderrBytes = v }},
	} {
		for _, v := range []int{tc.min - 1, tc.min, tc.min + 1, tc.max - 1, tc.max, tc.max + 1, -maxInt - 1, maxInt} {
			t.Run(fmt.Sprintf("%s/%d", tc.field, v), func(t *testing.T) {
				l := base
				tc.set(&l, v)
				before := l
				err := AdmitClientLimits(l, all)
				if l != before {
					t.Fatalf("limits changed: before=%+v after=%+v", before, l)
				}
				inRange := v >= tc.min && v <= tc.max
				if inRange && err != nil {
					t.Fatalf("valid value refused: %v", err)
				}
				if !inRange {
					var limitErr *ClientLimitError
					if !errors.As(err, &limitErr) || limitErr.Field != tc.field || limitErr.Value != v || limitErr.Min != tc.min || limitErr.Max != tc.max || limitErr.Unit != tc.unit {
						t.Fatalf("incorrect fixed metadata: %v", err)
					}
					want := fmt.Sprintf("%s is %d; supported range is %d–%d %s", tc.field, v, tc.min, tc.max, tc.unit)
					if err.Error() != want {
						t.Fatalf("unexpected diagnostic: %q", err.Error())
					}
				}
			})
		}
	}
	if err := AdmitClientLimits(Limits{}, ClientLimitPresence{}); err != nil {
		t.Fatalf("omitted fields checked: %v", err)
	}
	// A structurally valid standalone profile remains outside catalog policy.
	controls := map[string]any{}
	profile := LaunchProfile{ClientRef: "sentinel", WiringKind: WiringInProcessFixture, ClientDeclaredControls: &controls, Limits: Limits{TimeoutMS: 3600001, TermGraceMS: 0, MaxStdoutBytes: 1, MaxStderrBytes: 1}, SubmissionWiring: map[string]any{}, ClientOptions: map[string]string{}}
	if _, err := ValidateProfilesV2([]LaunchProfile{profile}); err != nil {
		t.Fatalf("standalone structural validator changed: %v", err)
	}
	registration := []byte(`registration_schema: chorus-review.client-launch-profile.v2
profiles:
  - client_ref: sentinel
    wiring_kind: in_process_fixture
    client_declared_controls: {}
    submission_wiring: {}
    limits: {timeout_ms: 3600001, term_grace_ms: 0, max_stdout_bytes: 1, max_stderr_bytes: 1}
    client_options: {}
`)
	if _, err := DecodeRegistrationV2(registration); err != nil {
		t.Fatalf("standalone registration changed: %v", err)
	}
}
