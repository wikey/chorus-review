package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/store"
)

// recoveryFailureLinksForLogV2 consumes only the local failed-call decisions
// made by the stage and the already admitted v2 attempt/assignment identities.
// It runs before the stage's legacy presentation publication; an invalid link
// cannot publish a partial recovery presentation.
func recoveryFailureLinksForLogV2(writer *store.RunWriter, reader *store.Store, runDir, step string, failures []assignmentRecoveryFailure) ([]recoveryFailureLinkV1, store.ContentRef, error) {
	if len(failures) == 0 || len(failures) > 64 {
		return nil, store.ContentRef{}, errors.New("recovery presentation requires 1..64 failed calls")
	}
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return nil, store.ContentRef{}, err
	}
	links := make([]recoveryFailureLinkV1, 0, len(failures))
	wave := failures[0].WaveRef
	seen := map[int]bool{}
	for _, failure := range failures {
		if !admittedRecoveryReason(failure.Reason) || failure.WaveRef != wave || failure.Assignment.StepRef != step {
			return nil, store.ContentRef{}, errors.New("recovery failure differs from the selected wave or stage")
		}
		index := -1
		for n, assignment := range producer.state.AssignmentExecution.Assignments {
			if assignment.AssignmentArtifactRef == failure.AssignmentContent {
				index = n
				break
			}
		}
		if index < 0 || seen[index] {
			return nil, store.ContentRef{}, errors.New("recovery has an unknown or duplicate assignment")
		}
		seen[index] = true
		last := 0
		for _, attempt := range producer.state.Attempts {
			if attempt.Step == step && attempt.Assignment == failure.AssignmentContent && attempt.Wave == wave && attempt.Status == "complete" && attempt.Target == failure.CurrentTarget && attempt.ClosedSequence > last {
				last = attempt.ClosedSequence
			}
		}
		if last == 0 {
			return nil, store.ContentRef{}, fmt.Errorf("recovery assignment %d lacks its closed wave attempt", index)
		}
		links = append(links, recoveryFailureLinkV1{AssignmentIndex: index, AttemptSequence: last, Reason: failure.Reason})
	}
	return links, wave, nil
}
