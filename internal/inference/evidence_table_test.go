package inference

import "testing"

// The normative outcome table (spec 031 data-model §1), including the
// amended-precedence cell: a launched client that reaches its time limit
// with no marker and no record resolves time_limit_exceeded, never the
// fallback-trigger wiring_failure (FR-003).
func TestResolveOutcomeNormativeTable(t *testing.T) {
	cases := []struct {
		name string
		in   ResolutionInput
		want string
	}{
		{"launch_refused", ResolutionInput{LaunchRefused: true}, OutcomeLaunchRefused},
		{"launch_refused_outranks_all", ResolutionInput{LaunchRefused: true, TimeLimitExceeded: true, RecordState: RecordAbsent}, OutcomeLaunchRefused},
		{"marker_absent_timeout_is_time_limit", ResolutionInput{MarkerPresent: false, RecordState: RecordAbsent, TimeLimitExceeded: true}, OutcomeTimeLimitExceeded},
		{"marker_present_timeout", ResolutionInput{MarkerPresent: true, RecordState: RecordAbsent, TimeLimitExceeded: true}, OutcomeTimeLimitExceeded},
		{"timeout_with_incomplete_record", ResolutionInput{MarkerPresent: true, RecordState: RecordIncomplete, TimeLimitExceeded: true}, OutcomeTimeLimitExceeded},
		{"timeout_with_valid_record_is_not_timeout", ResolutionInput{MarkerPresent: true, RecordState: RecordValid, TimeLimitExceeded: true, Admission: AdmissionAccepted}, OutcomeAccepted},
		{"wiring_failure", ResolutionInput{MarkerPresent: false, RecordState: RecordAbsent}, OutcomeWiringFailure},
		{"no_submission", ResolutionInput{MarkerPresent: true, RecordState: RecordAbsent}, OutcomeNoSubmission},
		{"incomplete_record", ResolutionInput{MarkerPresent: true, RecordState: RecordIncomplete}, OutcomeIncompleteRecord},
		{"duplicate_submission", ResolutionInput{MarkerPresent: true, RecordState: RecordValid, DuplicateCount: 1, Admission: AdmissionAccepted}, OutcomeDuplicate},
		{"schema_invalid", ResolutionInput{MarkerPresent: true, RecordState: RecordValid, Admission: AdmissionSchemaInvalid}, OutcomeSchemaInvalid},
		{"process_failure", ResolutionInput{MarkerPresent: true, RecordState: RecordValid, AbnormalExit: true, Admission: ""}, OutcomeProcessFailure},
		{"accepted_despite_abnormal_exit", ResolutionInput{MarkerPresent: true, RecordState: RecordValid, AbnormalExit: true, Admission: AdmissionAccepted}, OutcomeAccepted},
	}
	// Trigger membership: exactly two outcomes may auto-advance.
	trigger := map[string]bool{OutcomeLaunchRefused: true, OutcomeWiringFailure: true}
	covered := map[string]bool{}
	for _, tc := range cases {
		got := ResolveOutcome(tc.in)
		if got != tc.want {
			t.Fatalf("%s: outcome=%q want %q", tc.name, got, tc.want)
		}
		if trigger[got] && tc.in.RecordState != "" && tc.in.RecordState != RecordAbsent {
			t.Fatalf("%s: trigger outcome with a record present", tc.name)
		}
		covered[tc.want] = true
	}
	// Exhaustiveness against the authoritative catalog: every normative
	// outcome must appear as an expected row, and every expectation must name
	// a cataloged outcome, so a future outcome cannot join the resolver
	// silently (SC-003).
	catalog := map[string]bool{}
	for _, outcome := range NormativeOutcomes {
		catalog[outcome] = true
		if !covered[outcome] {
			t.Fatalf("normative outcome %q has no table row", outcome)
		}
	}
	for outcome := range covered {
		if !catalog[outcome] {
			t.Fatalf("table row expects uncataloged outcome %q", outcome)
		}
	}
	if len(NormativeOutcomes) != 9 {
		t.Fatalf("outcome catalog changed size (%d); extend the table and the run-level action matrix first", len(NormativeOutcomes))
	}
}

// F1 regression (IFR-001): Observation never stamps the trigger field — the
// run layer populates it on initial Review dispatch only, so deliberation
// evidence built from the same seam stays empty.
func TestObservationDoesNotStampPreInferenceFailure(t *testing.T) {
	for _, outcome := range []string{OutcomeLaunchRefused, OutcomeWiringFailure} {
		observation := Observation(SeamTarget{TargetRef: "target", Model: "model", ExecutorKind: "mcp_stdio"}, AdmittedSubmission{}, AttemptEvidence{Outcome: outcome})
		if observation.PreInferenceFailure != "" {
			t.Fatalf("observation for %q carries trigger evidence %q; only the Review path may set it", outcome, observation.PreInferenceFailure)
		}
		if observation.CallCount != 0 {
			t.Fatalf("pre-inference outcome %q must record zero calls", outcome)
		}
	}
}
