package run

import (
	"testing"

	"github.com/wikey/chorus-review/internal/store"
	terminaldomain "github.com/wikey/chorus-review/internal/terminal"
)

func TestTerminalSelectorRequiresCurrentClosedPublishedOwner(t *testing.T) {
	ref := store.ContentRef{BlobRef: "actual-result", ByteLength: 13}
	intent := stageTerminalIntent{Command: "sing", StageRef: "framing", StepRef: "framing_input", Response: terminaldomain.TerminalResponse{TerminalResponseSchema: terminaldomain.TerminalResponseSchema}, EventRefs: []store.ContentRef{ref}}
	description := OperationDescription{ID: "terminal", StageRef: intent.StageRef, StepRef: intent.StepRef, Kind: StepKindTerminal, Terminal: preparedTerminalBinding{Intent: intent}}
	position := terminalPosition{RunStatus: "running", Intent: intent, Owner: &ReducedLogStep{Stage: "framing", Status: "closed", Result: &ref, Outputs: []ArtifactRef{{"admitted", ref}}}}
	action, err := nextStageAction(description, stagePosition{Terminal: &position}, nil)
	if err != nil || action.Terminal.Return {
		t.Fatal("actual closed terminal", action, err)
	}
	for _, fault := range []string{"open", "foreign-stage", "missing-result", "unpublished", "foreign-intent", "pending"} {
		t.Run(fault, func(t *testing.T) {
			p := position
			owner := *position.Owner
			p.Owner = &owner
			p.Intent.EventRefs = append([]store.ContentRef{}, position.Intent.EventRefs...)
			switch fault {
			case "open":
				p.Owner.Status = "open"
			case "foreign-stage":
				p.Owner.Stage = "options"
			case "missing-result":
				p.Owner.Result = nil
			case "unpublished":
				p.Owner.Outputs = nil
			case "foreign-intent":
				p.Intent.EventRefs = []store.ContentRef{{BlobRef: "copied", ByteLength: 6}}
			case "pending":
				p.Pending = true
			}
			if _, err := selectTerminalAction(description, p); err == nil {
				t.Fatal("invalid terminal selection accepted")
			}
		})
	}
	position.RunStatus = "terminal"
	position.Terminal = &ArtifactRef{terminaldomain.TerminalResponseSchema, ref}
	position.Owner = nil
	action, err = nextStageAction(description, stagePosition{Terminal: &position}, nil)
	if err != nil || !action.Terminal.Return {
		t.Fatal("existing terminal required obsolete owner reconstruction", action, err)
	}
	if _, err := nextStageAction(description, stagePosition{Terminal: &position, Wave: &wavePosition{}}, nil); err == nil {
		t.Fatal("mixed kinds accepted")
	}
}
