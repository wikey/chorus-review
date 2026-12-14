package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/catalog"
)

func builtinForwardOperatorDescriptionsV8() []OperationDescription {
	return []OperationDescription{
		framingInputOperationDescription(),
		semanticAnswersOperationDescription(),
		problemPortfolioOperationDescription(),
		optionsInputOperationDescription(),
		optionChoiceOperationDescription(),
		implementationReportOperationDescription(),
	}
}

func builtinOperatorDescriptionsV8() []OperationDescription {
	return append([]OperationDescription{reviewDecisionOperationDescription()}, builtinForwardOperatorDescriptionsV8()...)
}

func builtinRunStageGraphV8(resolution ConfigurationResolutionV8) (StageGraph, error) {
	var graph StageGraph
	var err error
	downstream := resolution.EffectiveProfile.FramingStrategy != ""
	if downstream {
		graph, err = builtinDownstreamStageGraph(resolution)
		if err != nil {
			return graph, err
		}
		for i := range graph.Operations {
			if graph.Operations[i].ID == "framing-input" {
				graph.Operations[i].StartInputs = builtinStageInputsV8{StepRef: "framing_input"}
				graph.Operations[i].PlanBeforeStart = true
			}
		}
	} else if resolution.EffectiveProfile.OptionsMaxParallelCalls != nil {
		return graph, errors.New("run graph lacks captured Framing for enabled Options")
	}
	calls, decision := reviewCallsOperationDescription(), reviewDecisionOperationDescription()
	calls.Configuration, decision.Configuration = &resolution, &resolution
	graph.Entry = calls.ID
	graph.Operations = append([]OperationDescription{calls, decision}, graph.Operations...)
	terminal := func(id string) string {
		graph.Operations = append(graph.Operations, OperationDescription{ID: id, StageRef: "review", StepRef: "review", Kind: StepKindTerminal, Configuration: &resolution, Terminal: builtinTerminalBindingV8{Endpoint: id, StageRef: "review", StepRef: "review"}})
		return id
	}
	stop := terminal("review-stop")
	approved := "framing-input"
	if !downstream {
		approved = terminal("review-only-completion")
	}
	graph.Edges = append(graph.Edges, stageGraphEdge{From: calls.ID, Outcome: "decision_ready", To: decision.ID}, stageGraphEdge{From: decision.ID, Outcome: "adjust_roles", To: calls.ID}, stageGraphEdge{From: decision.ID, Outcome: "approve_review", To: approved}, stageGraphEdge{From: decision.ID, Outcome: "stop", To: stop})
	return graph, graph.validateDeclarations()
}

func builtinDownstreamStageGraph(resolution ConfigurationResolutionV8) (StageGraph, error) {
	profile := resolution.EffectiveProfile
	if profile.FramingStrategy != "component_preserving_chorus" || profile.FramingMaxParallelCalls == nil || profile.QuestionMaxImmediate == nil || *profile.QuestionMaxImmediate < 0 {
		return StageGraph{}, errors.New("downstream graph lacks its captured Framing policy")
	}
	framing := framingInputOperationDescription()
	ballots := rawBallotOperationDescription()
	questions := semanticQuestionOperationDescription()
	answers := semanticAnswersOperationDescription()
	counsel := counselOperationDescription()
	problem := problemPortfolioOperationDescription()
	input := optionsInputOperationDescription()
	generation := optionsGenerationOperationDescription()
	evaluation := optionsEvaluationOperationDescription()
	choice := optionChoiceOperationDescription()
	report := implementationReportOperationDescription()
	cross := false
	for _, prompt := range resolution.PromptBindings {
		cross = cross || prompt.PromptKind == catalog.PromptKindOptionEvaluation
	}
	choice.Operator = optionChoiceRecordedBindingV8{CrossScored: cross}
	graph := StageGraph{Entry: framing.ID, Operations: []OperationDescription{framing, ballots, questions, answers, counsel, problem, input, generation, evaluation, choice, report}}
	for i := range graph.Operations {
		graph.Operations[i].Configuration = &resolution
		if graph.Operations[i].ID != framing.ID && graph.Operations[i].ID != answers.ID {
			graph.Operations[i].StartInputs = builtinStageInputsV8{StepRef: graph.Operations[i].StepRef, CrossScored: cross}
		}
	}
	terminal := func(id, stage, step string) string {
		graph.Operations = append(graph.Operations, OperationDescription{ID: id, StageRef: stage, StepRef: step, Kind: StepKindTerminal, Configuration: &resolution, Terminal: builtinTerminalBindingV8{Endpoint: id, StageRef: stage, StepRef: step}})
		return id
	}
	frameStop := terminal("framing-input-stop", "framing", "framing_input")
	questionStop := terminal("questions-answer-stop", "framing", "framing_questions")
	problemStop := terminal("problem-authoring-stop", "framing", "framing_portfolio")
	problemEmpty := terminal("problem-no-build", "framing", "framing_portfolio")
	framingComplete := terminal("framing-only-completion", "framing", "framing_portfolio")
	inputStop := terminal("options-input-stop", "options", "options_input")
	inputEmpty := terminal("options-input-no-build", "options", "options_input")
	choiceStop := terminal("option-choice-stop", "options", "option_choice")
	reportTerminal := terminal("implementation-report-terminal", "implementation", "implementation_report")
	add := func(from, outcome, to string) {
		graph.Edges = append(graph.Edges, stageGraphEdge{from, outcome, to})
	}
	add(framing.ID, "completed", ballots.ID)
	add(framing.ID, "stopped", frameStop)
	if *profile.QuestionMaxImmediate == 0 {
		add(ballots.ID, "completed", counsel.ID)
	} else {
		add(ballots.ID, "completed", questions.ID)
	}
	add(questions.ID, "empty", counsel.ID)
	add(questions.ID, "nonempty", answers.ID)
	add(answers.ID, "completed", counsel.ID)
	add(answers.ID, "stopped", questionStop)
	add(counsel.ID, "completed", problem.ID)
	add(problem.ID, "no_build", problemEmpty)
	add(problem.ID, "stopped", problemStop)
	if profile.OptionsMaxParallelCalls == nil {
		add(problem.ID, "completed", framingComplete)
	} else {
		add(problem.ID, "completed", input.ID)
	}
	add(input.ID, "completed", generation.ID)
	add(input.ID, "no_build", inputEmpty)
	add(input.ID, "stopped", inputStop)
	if cross {
		add(generation.ID, "completed", evaluation.ID)
	} else {
		add(generation.ID, "completed", choice.ID)
	}
	add(evaluation.ID, "completed", choice.ID)
	add(choice.ID, "completed", report.ID)
	add(choice.ID, "stopped", choiceStop)
	add(report.ID, "completed", reportTerminal)
	add(report.ID, "stopped", reportTerminal)
	return graph, graph.validateDeclarations()
}
