package request

import "github.com/wikey/chorus-review/internal/deliberate"

type CounselTaskInput struct {
	Findings        []deliberate.FramingFinding                 `json:"findings"`
	OwnBallot       *SemanticQuestionsBallotInput               `json:"own_ballot"`
	QuestionContext *CounselSemanticContext                     `json:"question_context,omitempty"`
	PriorityLimits  map[string]int                              `json:"priority_limits"`
	SupportAliases  map[string]deliberate.CounselSourceLocation `json:"support_aliases"`
}

// CounselTaskInput is role-local: each Counsel role receives only its own
// admitted original ballot in OwnBallot. Peer ballots never enter the task or
// its alias inventory.

// CounselSemanticContext carries presented questions and verbatim operator answers.
// Original ballots remain separate from the generator's question restatements.
type CounselSemanticContext struct {
	Questions []CounselSemanticQuestion       `json:"questions"`
	Answers   []deliberate.SemanticTextAnswer `json:"answers"`
}

// CounselSemanticQuestion omits generated role positions from active Counsel evidence.
type CounselSemanticQuestion struct {
	QuestionRef     string                                  `json:"question_ref"`
	Text            string                                  `json:"text"`
	Premise         string                                  `json:"premise"`
	AskingNowReason string                                  `json:"asking_now_reason"`
	FindingRefs     []string                                `json:"finding_refs"`
	SupportRefs     []deliberate.CounselSourceLocation      `json:"support_refs"`
	OfferedOutcomes []deliberate.SemanticQuestionOutcome    `json:"offered_outcomes"`
	Dependencies    []deliberate.SemanticQuestionDependency `json:"dependencies"`
}
