package run

import "github.com/wikey/chorus-review/internal/store"

// A live attempt keeps its assignment unfinished. Otherwise the last recorded
// closure supplies the current outcome, including an interrupted closure.
func optionsRecordedAttemptV8(log ReducedRunLog, assignment store.ContentRef, step string) (ReducedLogAttempt, bool) {
	var last ReducedLogAttempt
	found := false
	for _, attempt := range log.Attempts {
		if attempt.Assignment != assignment || attempt.Step != step {
			continue
		}
		if attempt.Status == "running" {
			return attempt, true
		}
		if !found || attempt.ClosedSequence > last.ClosedSequence {
			last, found = attempt, true
		}
	}
	return last, found
}
