// Package progress renders typed, already-admitted observations. It cannot
// authorize work and does not own any run state, decision, or diagnostics.
package progress

import (
	"fmt"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	MaxRoster = 12
	MaxFrame  = 512 // bytes, including LF
	maxLabel  = 160 // leaves space for two labels and fixed copy in one frame
)

// Sink owns an explicitly qualified progress endpoint. TryFrame makes one
// bounded nonblocking attempt, returning false on refusal, short write or error.
// The session never retries it. Close releases only this private capability.
type Sink interface {
	TryFrame(string) bool
	Close()
}

type Family uint8

const (
	Review Family = iota + 1
	RawBallots
	Questions
	ProblemCounsel
	OptionsGeneration
	OptionsEvaluation
)

func (f Family) label() string {
	switch f {
	case Review:
		return "Review"
	case RawBallots:
		return "Framing · Raw ballots"
	case Questions:
		return "Framing · Questions"
	case ProblemCounsel:
		return "Framing · Problem Counsel"
	case OptionsGeneration:
		return "Options · Generation"
	case OptionsEvaluation:
		return "Options · Evaluation"
	}
	return ""
}

func (f Family) isOptions() bool { return f == OptionsGeneration || f == OptionsEvaluation }

type Mode uint8

const (
	Ordinary Mode = iota
	Fallback
	Retry
	Remap
)

func (m Mode) label() string {
	switch m {
	case Fallback:
		return " · Configured fallback"
	case Retry:
		return " · Retry authorized"
	case Remap:
		return " · Remap authorized"
	}
	return ""
}

type Outcome uint8

const (
	Accepted Outcome = iota + 1
	NotAdmitted
	Interrupted
)

func (o Outcome) label(f Family) string {
	switch o {
	case Accepted:
		switch f {
		case RawBallots:
			return "ballot accepted"
		case ProblemCounsel:
			return "counsel accepted"
		case OptionsEvaluation:
			return "evaluation accepted"
		default:
			return "response accepted"
		}
	case NotAdmitted:
		return "no response admitted"
	case Interrupted:
		return "interrupted"
	}
	return ""
}

type Orientation struct{ Focus, Profile string }

type Member struct {
	Role, Target string
	Mode         Mode // used on the roster only when the admitted batch mixes modes
}

// PlannedWave contains only the first min(RosterSize, MaxRoster) members of
// the admitted roster in configured order. It is not the execution plan.
type PlannedWave struct {
	Cohort                string
	Family                Family
	Mode                  Mode
	Calls, RosterSize     int
	OpenProblems, Members int
	Roster                [MaxRoster]Member
	Batch                 bool
}

// SettledAttempt refers to the exact producer-side association, not an
// observation of runtime completion at a provider. Identities are never shown.
type SettledAttempt struct {
	Cohort, Assignment, Attempt string
	Problem                     string
	ProblemOrdinal, Denominator int
	Role                        string
	Outcome                     Outcome
}

type Kind uint8

const (
	Saved Kind = iota + 1
	Omitted
	OperatorSupplied
	ReviewComplete
	OptionsInput
	BriefReady
	Waiting
	NoBuild
	RunComplete
)

type Decision uint8

const (
	ReviewControl Decision = iota + 1
	AssignmentRecovery
	OnwardOverlap
	FramingInput
	FramingQuestions
	ProblemPortfolio
	OptionsDecision
	OptionChoice
	ImplementationReport
)

func (d Decision) label() string {
	switch d {
	case ReviewControl:
		return "Review control"
	case AssignmentRecovery:
		return "Assignment recovery"
	case OnwardOverlap:
		return "Onward overlap"
	case FramingInput:
		return "Framing input"
	case FramingQuestions:
		return "Framing questions"
	case ProblemPortfolio:
		return "Problem portfolio"
	case OptionsDecision:
		return "Options input"
	case OptionChoice:
		return "Option choice"
	case ImplementationReport:
		return "Implementation Report"
	}
	return ""
}

// Milestone is a closed presentation vocabulary. In particular, a completion
// is an admitted stage fact, not an approval, and command success requires the
// caller's already successful report boundary.
type Milestone struct {
	Kind                     Kind
	Accepted, Total, Omitted int
	Open, Bound              int
	Role                     string
	Decision                 Decision
}

type cohort struct {
	family Family
	total  int
	seen   int
}

type attemptKey struct{ assignment, attempt string }

// Session owns one invocation's ephemeral display counters and sink. Call
// methods only outside producer locks, after the appropriate admitted boundary.
// Independent offers may be displayed in mutex order. A nil session is inert.
type Session struct {
	mu          sync.Mutex
	sink        Sink
	cohorts     map[string]cohort
	attempts    map[attemptKey]struct{}
	emitted     bool
	oriented    bool
	complete    bool
	gapAtSettle string
}

func New(sink Sink) *Session {
	if sink == nil {
		return nil
	}
	return &Session{sink: sink, cohorts: make(map[string]cohort), attempts: make(map[attemptKey]struct{})}
}

func (s *Session) Orient(f Orientation) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sink == nil || s.emitted {
		return
	}
	if line := joinLabel(safeLabel(f.Focus), safeLabel(f.Profile), " · "); line != "" {
		s.oriented = s.line(line)
	}
}

func (s *Session) Plan(p PlannedWave) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	name := p.Family.label()
	if s.sink == nil || name == "" || !validID(p.Cohort) || p.Calls <= 0 || p.RosterSize < 0 {
		return
	}
	if _, seen := s.cohorts[p.Cohort]; seen {
		return
	}
	s.cohorts[p.Cohort] = cohort{family: p.Family, total: p.Calls}
	name += p.Mode.label()
	if p.Batch {
		name += " · Batch"
	}
	if p.Family.isOptions() && p.OpenProblems > 0 && p.Members > 0 {
		name += fmt.Sprintf(" · %d open %s × %d %s", p.OpenProblems, noun(p.OpenProblems, "Problem", "Problems"), p.Members, noun(p.Members, "member", "members"))
	}
	if s.oriented && p.Family == Review {
		s.gapAtSettle = p.Cohort
	} else {
		s.gapAtSettle = ""
	}
	s.oriented = false
	s.block(fmt.Sprintf("%s · %d %s planned", name, p.Calls, noun(p.Calls, "call", "calls")))
	for i := range min(p.RosterSize, MaxRoster) {
		if s.sink == nil {
			return
		}
		m := p.Roster[i]
		role := safeLabel(m.Role)
		if role == "" {
			role = fmt.Sprintf("Member %d", i+1)
		}
		mode := ""
		if m.Mode != p.Mode {
			mode = m.Mode.label()
		}
		s.line("  " + joinLabel(role, safeLabel(m.Target), " — ") + mode)
	}
	if omitted := p.RosterSize - MaxRoster; omitted > 0 {
		s.line(fmt.Sprintf("  +%d roster %s not shown", omitted, noun(omitted, "entry", "entries")))
	}
}

func (s *Session) Settle(f SettledAttempt) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sink == nil || !validID(f.Cohort) || !validID(f.Assignment) || !validID(f.Attempt) {
		return
	}
	c, ok := s.cohorts[f.Cohort]
	if !ok || c.total != f.Denominator || c.seen >= c.total {
		return
	}
	outcome := f.Outcome.label(c.family)
	if outcome == "" || (c.family.isOptions() && f.Problem == "") {
		return
	}
	key := attemptKey{f.Assignment, f.Attempt}
	if _, seen := s.attempts[key]; seen {
		return
	}
	s.attempts[key] = struct{}{}
	c.seen++
	s.cohorts[f.Cohort] = c
	label := fmt.Sprintf("%d/%d settled", c.seen, c.total)
	// Captured continuations can carry the exact Problem without an
	// available portfolio ordinal. Never print the opaque identity as copy.
	if c.family.isOptions() && f.ProblemOrdinal > 0 {
		label += fmt.Sprintf(" · Problem %d", f.ProblemOrdinal)
	}
	label = joinLabel(label, safeLabel(f.Role), " · ") + " — " + outcome
	if s.gapAtSettle == f.Cohort {
		s.gapAtSettle = ""
		s.block(label)
	} else {
		s.line(label)
	}
}

func (s *Session) Mark(m Milestone) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sink == nil {
		return
	}
	switch m.Kind {
	case Saved:
		if m.Total > 0 {
			s.line(fmt.Sprintf("Using saved Review responses · %d %s", m.Total, noun(m.Total, "role", "roles")))
		}
	case Omitted, OperatorSupplied:
		if role := safeLabel(m.Role); role != "" {
			if m.Kind == Omitted {
				s.line("Review role omitted · " + role)
			} else {
				s.line("Review response accepted · " + role + " · supplied by you")
			}
		}
	case ReviewComplete:
		if s.complete || m.Total < 0 || m.Accepted < 0 || m.Accepted > m.Total || m.Omitted < 0 || m.Omitted > m.Total-m.Accepted {
			return
		}
		s.complete = true
		if m.Omitted > 0 {
			s.block(fmt.Sprintf("Review complete · %d %s accepted · %d %s omitted", m.Accepted, noun(m.Accepted, "response", "responses"), m.Omitted, noun(m.Omitted, "role", "roles")))
		} else {
			s.block(fmt.Sprintf("Review complete · responses accepted for %d of %d %s", m.Accepted, m.Total, noun(m.Total, "role", "roles")))
		}
	case OptionsInput:
		if m.Open < 0 || m.Bound < 0 || (m.Open == 0 && m.Bound == 0) {
			return
		}
		if m.Open == 0 {
			s.line(fmt.Sprintf("Options input recorded · %d %s bound by your %s", m.Bound, noun(m.Bound, "Problem", "Problems"), noun(m.Bound, "answer", "answers")))
		} else {
			s.line(fmt.Sprintf("Options input recorded · %d open %s · %d bound by your %s", m.Open, noun(m.Open, "Problem", "Problems"), m.Bound, noun(m.Bound, "answer", "answers")))
		}
	case BriefReady:
		s.line("Planning brief ready")
	case Waiting:
		s.line(joinLabel("Waiting for your decision", m.Decision.label(), " · "))
	case NoBuild:
		s.line("No build work selected · run complete")
	case RunComplete:
		s.line("Run complete")
	}
}

func (s *Session) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.close()
}

func (s *Session) close() {
	if s.sink != nil {
		s.sink.Close()
		s.sink, s.attempts, s.cohorts = nil, nil, nil
	}
}

func (s *Session) block(text string) {
	if s.emitted {
		s.line("")
	}
	s.line(text)
}

func (s *Session) line(text string) bool {
	if s.sink == nil || len(text) >= MaxFrame {
		return false
	}
	if !s.sink.TryFrame(text + "\n") {
		s.close()
		return false
	}
	s.emitted = true
	return true
}

func validID(id string) bool { return len(id) > 0 && len(id) <= MaxFrame }

func noun(count int, singular, plural string) string {
	if count == 1 {
		return singular
	}
	return plural
}

func joinLabel(a, b, sep string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + sep + b
}

func safeLabel(text string) string {
	truncated := len(text) > MaxFrame
	text = text[:min(len(text), MaxFrame)]
	var out strings.Builder
	for len(text) > 0 {
		if !utf8.FullRuneInString(text) {
			truncated = true
			break
		}
		r, n := utf8.DecodeRuneInString(text)
		text = text[n:]
		switch {
		case unicode.IsSpace(r):
			r = ' '
		case !unicode.IsPrint(r):
			r = '�'
		case strings.ContainsRune("#*_`~|[]<>", r):
			// Keep the printable glyph recognizable without markup syntax.
			r += '！' - '!'
		}
		if out.Len()+utf8.RuneLen(r) > maxLabel-len("…") {
			truncated = true
			break
		}
		out.WriteRune(r)
	}
	label := strings.TrimSpace(out.String())
	if truncated {
		label += "…"
	}
	return label
}
