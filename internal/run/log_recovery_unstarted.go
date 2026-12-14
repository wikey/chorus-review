package run

import (
	"errors"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

// resumeUnstartedRecoveryDispatch only resets a captured recovery call whose
// *entire* admitted prefix has no attempt_started for its assignment. The
// producer writes call_authorized before attempt_started and both before any
// provider process is launched; a started call belongs to interruption
// recording instead and is never automatically retried here.
func resumeUnstartedRecoveryDispatch(writer *store.RunWriter, reader *store.Store, runDir string) error {
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return err
	}
	state := producer.state
	for index, row := range state.AssignmentExecution.Assignments {
		if row.Status != "running" || len(row.AttemptRefs) != 0 {
			continue
		}
		var wave store.ContentRef
		matches := 0
		for _, call := range state.Calls {
			if call.Assignment == row.AssignmentArtifactRef {
				wave = call.Wave
				matches++
			}
		}
		if matches != 1 {
			continue
		}
		admittedRecovery := false
		for _, interaction := range state.Interactions {
			if interaction.Recovery != nil && interaction.Answer != nil && interaction.Capture != nil {
				for _, failure := range interaction.Recovery.Failures {
					prior := state.AssignmentExecution.Assignments[failure.AssignmentIndex]
					if prior.SupersededBy != nil && *prior.SupersededBy == row.AssignmentRef {
						admittedRecovery = true
						break
					}
				}
			}
		}
		if !admittedRecovery {
			continue
		}
		started := false
		for _, attempt := range state.Attempts {
			if attempt.Assignment == row.AssignmentArtifactRef {
				started = true
				break
			}
		}
		if started {
			continue
		}
		foundWave := false
		for _, recorded := range state.AssignmentExecution.Waves {
			if recorded.ArtifactRef == wave && recorded.Status == "authorized" {
				foundWave = true
				break
			}
		}
		if !foundWave {
			return errors.New("unstarted recovery call lacks an authorized captured wave")
		}
		row.Status = "authorized"
		if err = emitAssignmentRowRunLogV2(writer, reader, runDir, time.Now().UTC(), index, row); err != nil {
			return err
		}
		state = producer.state
	}
	return nil
}
