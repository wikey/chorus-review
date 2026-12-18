package progress

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"unicode"
	"unicode/utf8"
)

type frameCapture struct {
	lines  []string
	refuse int
	closed int
}

func (s *frameCapture) TryFrame(line string) bool {
	s.lines = append(s.lines, line)
	return len(s.lines) != s.refuse
}
func (s *frameCapture) Close() { s.closed++ }

func wave(id string, family Family, calls int, roles ...Member) PlannedWave {
	p := PlannedWave{Cohort: id, Family: family, Calls: calls, RosterSize: len(roles)}
	copy(p.Roster[:], roles)
	return p
}

func settlement(cohort, assign string, total int, role string) SettledAttempt {
	return SettledAttempt{Cohort: cohort, Assignment: assign, Attempt: "attempt-" + assign, Denominator: total, Role: role, Outcome: Accepted}
}

func TestProgressExactVectors(t *testing.T) {
	sink := &frameCapture{}
	s := New(sink)
	s.Orient(Orientation{Focus: "Design Review", Profile: "Contrasto"})
	s.Plan(wave("review", Review, 2, Member{Role: "Systems Architect", Target: "target-a"}, Member{Role: "Product Manager", Target: "target-b"}))
	s.Settle(settlement("review", "pm", 2, "Product Manager"))
	s.Settle(settlement("review", "arch", 2, "Systems Architect"))
	s.Mark(Milestone{Kind: ReviewComplete, Accepted: 2, Total: 2})
	s.Mark(Milestone{Kind: Waiting, Decision: FramingInput})
	want := "Design Review · Contrasto\n\n" +
		"Review · 2 calls planned\n  Systems Architect — target-a\n  Product Manager — target-b\n\n" +
		"1/2 settled · Product Manager — response accepted\n2/2 settled · Systems Architect — response accepted\n\n" +
		"Review complete · responses accepted for 2 of 2 roles\nWaiting for your decision · Framing input\n"
	if got := strings.Join(sink.lines, ""); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestProgressBoundedRoster(t *testing.T) {
	for _, count := range []int{12, 13, 10000} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			sink := &frameCapture{}
			s := New(sink)
			s.Orient(Orientation{Focus: "Design Review", Profile: "Contrasto"})
			p := PlannedWave{Cohort: "long", Family: Review, Calls: count, RosterSize: count}
			for i := range p.Roster {
				p.Roster[i] = Member{Role: fmt.Sprintf("Role %02d", i+1), Target: "target-a"}
			}
			role := fmt.Sprintf("Role %02d", count)
			s.Plan(p)
			s.Settle(settlement("long", "last", count, role))
			got := strings.Join(sink.lines[1:len(sink.lines)-1], "")
			if !strings.Contains(got, fmt.Sprintf("Review · %d calls planned\n", count)) || len(sink.lines)-2 > 16 || strings.Count(got, "— target-a") != 12 {
				t.Fatalf("incorrect bounded plan: %q", got)
			}
			if omitted := count - 12; (omitted > 0) != strings.Contains(got, fmt.Sprintf("+%d roster entr", omitted)) {
				t.Fatalf("incorrect omitted-entry count: %q", got)
			}
			if last := sink.lines[len(sink.lines)-1]; last != fmt.Sprintf("1/%d settled · %s — response accepted\n", count, role) {
				t.Fatalf("denominator/role changed by label abbreviation: %q", last)
			}
		})
	}
}

func TestProgressNarrowBatchUsesItsOwnDenominator(t *testing.T) {
	sink := &frameCapture{}
	s := New(sink)
	p := wave("batch", OptionsEvaluation, 1, Member{Role: "Architect", Target: "target-a"})
	p.Batch = true
	s.Plan(p)
	s.Settle(SettledAttempt{
		Cohort: p.Cohort, Assignment: "assignment-not-a-display-label", Attempt: "attempt-not-a-display-label",
		Problem: "problem-not-a-display-label", ProblemOrdinal: 3, Denominator: 1, Role: "Architect", Outcome: Accepted,
	})
	// Batch wording remains illustrative; its actual narrower denominator and
	// presented fields are not optional.
	want := "Options · Evaluation · Batch · 1 call planned\n  Architect — target-a\n1/1 settled · Problem 3 · Architect — evaluation accepted\n"
	if got := strings.Join(sink.lines, ""); got != want {
		t.Fatalf("batch or display fields: got %q, want %q", got, want)
	}
}

func TestProgressRendererOrderAndAttribution(t *testing.T) {
	sink := &frameCapture{}
	s := New(sink)
	for _, p := range []string{"first", "recovery"} {
		v := wave(p, OptionsGeneration, 2, Member{Role: "Architect", Target: "target-a"})
		v.OpenProblems, v.Members = 2, 1
		s.Plan(v)
	}
	s.Settle(settlement("unknown", "ignored", 2, "Wrong cohort"))
	bad := settlement("first", "p1", 99, "Wrong denominator")
	s.Settle(bad)
	bad.Denominator = 2
	s.Settle(bad) // Options settlement lacks a producer-owned Problem coordinate.
	b := settlement("first", "p2", 2, "Architect")
	b.Problem, b.ProblemOrdinal = "problem-b", 2
	a := settlement("first", "p1", 2, "Architect")
	a.Problem, a.ProblemOrdinal = "problem-a", 1
	s.Settle(b)
	s.Settle(b)
	aCopy := b
	aCopy.Cohort = "recovery"
	s.Settle(aCopy)
	s.Settle(a)
	a.Cohort, a.Attempt = "recovery", "new-admitted-attempt"
	s.Settle(a)
	var settlements []string
	for _, line := range sink.lines {
		if strings.Contains(line, " settled · ") {
			settlements = append(settlements, line)
		}
	}
	want := "1/2 settled · Problem 2 · Architect — response accepted\n2/2 settled · Problem 1 · Architect — response accepted\n1/2 settled · Problem 1 · Architect — response accepted\n"
	if got := strings.Join(settlements, ""); got != want {
		t.Fatalf("wrong attributed observations:\n%s", got)
	}
}

func TestProgressCapturedOptionsWithoutDisplayOrdinal(t *testing.T) {
	sink := &frameCapture{}
	s := New(sink)
	s.Plan(wave("captured", OptionsGeneration, 1, Member{Role: "Architect", Target: "target-a"}))
	fact := settlement("captured", "captured-member", 1, "Architect")
	fact.Problem = strings.Repeat("opaque operator identity", 30)
	s.Settle(fact)
	if got := strings.Join(sink.lines, ""); got != "Options · Generation · 1 call planned\n  Architect — target-a\n1/1 settled · Architect — response accepted\n" {
		t.Fatalf("opaque Problem identity or absent ordinal altered the captured settlement: %q", got)
	}
}

func TestProgressSafeLabels(t *testing.T) {
	const local = "/my work/Café"
	sink := &frameCapture{}
	s := New(sink)
	// Only typed display facts reach the session. Values a producer holds for
	// unrelated work remain outside these types.
	s.Plan(wave("review", Review, 2, Member{Role: local, Target: "stage\n\x1b[2J\u202e\t`[x]`"}, Member{Role: strings.Repeat("é", 256) + "unread-tail", Target: strings.Repeat("界", 400)}))
	joined := strings.Join(sink.lines, "")
	if !strings.Contains(joined, local) || strings.Contains(joined, "unread-tail") || strings.ContainsAny(joined, "\x1b\t\u202e`") {
		t.Fatalf("unsafe or unrecognizable labels: %q", joined)
	}
	for _, frame := range sink.lines {
		if !utf8.ValidString(frame) || len(frame) > 512 || !strings.HasSuffix(frame, "\n") || strings.ContainsFunc(strings.TrimSuffix(frame, "\n"), func(r rune) bool { return !unicode.IsPrint(r) }) {
			t.Fatalf("invalid frame %q", frame)
		}
	}
}

type heldFrameSink struct {
	entered chan struct{}
	release chan struct{}
	calls   int
	closes  int
}

func (s *heldFrameSink) TryFrame(_ string) bool {
	s.calls++
	if s.calls == 1 {
		close(s.entered)
		<-s.release
	}
	return false
}
func (s *heldFrameSink) Close() { s.closes++ }

func TestProgressSessionDisableAndClose(t *testing.T) {
	sink := &heldFrameSink{entered: make(chan struct{}), release: make(chan struct{})}
	s := New(sink)
	var wg sync.WaitGroup
	wg.Go(func() { s.Plan(wave("held", Review, 1, Member{Role: "first", Target: "target-a"})) })
	<-sink.entered
	wg.Go(s.Close)
	wg.Go(func() { s.Mark(Milestone{Kind: Waiting, Decision: FramingInput}) })
	close(sink.release)
	wg.Wait()
	s.Close()
	s.Mark(Milestone{Kind: Waiting, Decision: FramingInput})
	if sink.calls != 1 || sink.closes != 1 {
		t.Fatalf("a refusal must disable and close exactly once; calls=%d close=%d", sink.calls, sink.closes)
	}

	var nilSession *Session
	nilSession.Close()
	nilSession.Mark(Milestone{Kind: Waiting})
}
