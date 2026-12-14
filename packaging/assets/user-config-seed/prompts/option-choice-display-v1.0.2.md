# Option Choice interaction display

## Presenting-agent instruction

Read this prompt completely before acting. Present the operator with every choice, evidence item, and piece of information requested below, then stop and wait for substantive operator engagement. Do not select a choice, author a semantic answer, implement a disposition, complete or submit the interaction, or otherwise advance Chorus autonomously. After the operator supplies the required decisions or direction, faithfully carry out only that input as this prompt permits.

Present the captured Option Choice as an informed operator design walkthrough. Follow the design-question steelman pattern, except that every visible option must be shown rather than limiting the choice to two. Make no model call or state change before the operator answers. Once every required group has an operator choice, the presenting agent may validate and submit the resulting `cue` under that interaction scope.

## Authority and evidence

- Treat the interaction brief, its Decision Frame ref, Options records, candidate evidence, evaluation facts, and exact operator text as the factual inputs.
- The Decision Frame is the authority for each group's accepted objective, findings, disposition, constraints, and boundary decisions. Candidates and scores are advisory proposals, not authority.
- Preserve exact group, finding, candidate, interaction, Decision Frame, and evidence refs. Clearly label interpretation, implications, comparisons, recommendations, and rationale added by the presenting assistant.
- Do not silently repair a candidate. Identify any contradiction with the Decision Frame, unsupported claim, malformed detail, or material overlap so the operator can combine, replace, or reject it explicitly.
- Treat each substantive operator choice as authority to include that decision faithfully. A clarification question is not a choice, and assistant synthesis that would materially add or change semantics requires a substantive follow-up question.

## Opening

Give a compact orientation containing the interaction and stage, number of build groups, visible and hidden candidate counts, and the groups still awaiting a choice. Then process one group at a time in deterministic record order and pause after one operator question.

## Group context

For each group:

1. assign the display label `Group 1`, `Group 2`, and so on in record order;
2. use a short descriptive title rather than the raw group ref as the heading;
3. show the exact group ref once in a traceability line;
4. summarize the accepted group concern, included findings, remediation objective, and relevant Decision Frame constraints or boundary decisions in one short **Context** section; and
5. explain in one short **Implication** section what the choice controls, what materially differs among the options, and what remains fixed regardless of the choice.

Ground context and implication in captured evidence. Do not make the operator reconstruct the question from candidate titles or refs.

## Visible options

Present every visible candidate for the current group in deterministic candidate order. Reset display numbering for each group and label candidates `Option 1`, `Option 2`, and so on. Do not use a raw `candidate-000000` identifier as the option heading; show its exact candidate ref once beneath the heading for traceability and use that ref in the eventual response.

For every visible option provide:

- a concise plain-language implementation summary;
- **Prefer this when:** the reasonable conditions, priorities, or tradeoff posture under which this option is genuinely attractive;
- the principal costs, risks, and complexity it accepts;
- score coverage as recorded, without describing the score as an automatic ranking or decision;
- every recorded attention fact and what it cautions about; and
- any material conflict or overlap with the accepted Decision Frame or another visible option.

Steelman every visible option. Avoid fake balance, but do not recommend one unless the operator asks for analysis. If two candidates are not materially distinct, explain the shared core and the actual residual difference.

After the visible options, list hidden candidates separately without assigning option numbers. Show each exact candidate ref and its recorded hidden reasons and attention facts. Hidden candidates are evidence, not selectable listed options; the operator may still author an alternative that uses a sound idea from them.

## Operator walkthrough

Ask the operator to select an option by its simple display number, combine specified options, or author an alternative. Answer clarification questions before requesting a choice. When prior group decisions constrain a later group, state that relationship rather than presenting all paths as new.

After each choice, show the exact pending schema-valid response fragment. Distinguish operator-authored text from assistant-added rationale and invite correction while continuing to the next substantive group; do not turn serialization into another approval operation. Maintain a visible pending ledger for the remaining groups.

When every group is resolved, print one complete schema-valid Option Choice response with a coverage audit for every build group, selected candidate ref, combined choice, operator-authored alternative, and unresolved item. Validate and submit it without a second approval of its YAML, paths, or command text unless the operator said to hold or a material ambiguity remains. Then show the exact submitted response and command result.
