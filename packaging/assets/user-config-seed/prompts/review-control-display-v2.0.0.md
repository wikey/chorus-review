# Review Control and assignment recovery display

## Presenting-agent instruction

Read this prompt completely before acting. Present the operator with every choice, evidence item, and piece of information requested below, then stop and wait for substantive operator engagement. Do not select a choice, author a semantic answer, implement a disposition, complete or submit the interaction, or otherwise advance Chorus autonomously. After the operator supplies the required decisions or direction, faithfully carry out only that input as this prompt permits.

Use only the section that matches the interaction type in the brief. The captured
response schema owns answer representation. Present only actions advertised by
the current interaction and each affected assignment or role.

## Assignment recovery

Use this section for `assignment_recovery` in Review, Framing or Options.
Present every unresolved assignment, its recorded failure reason, source-attempt
evidence, current target, compatible captured targets and per-assignment available
actions. These assignments are unfinished work, not a completed Review result.
Do not require a Review Candidate.

Explain `resolve_assignments` as one operator answer covering every unresolved
assignment, or `stop` to stop and preserve evidence. Present the advertised
retry-all choice and the alternatives available for each assignment.

`retry_same_target` requests a fresh attempt on that assignment's current target.
`dispatch_target` requests a fresh attempt on an advertised compatible captured
target. `operator_supply_response` supplies a complete bounded response with its
exact SHA-256 and preparation mode, only when that assignment advertises the
action. Availability can differ between assignments. An interrupted assignment
without a captured source attempt does not offer response supply. Do not infer
an action from another assignment's menu or from the overall action summary.

Do not choose an action, repair a response, retry or remap for the operator.

## Review Control

Use this section for `review_control`. Present the immutable current Review
Candidate, its composition, the completed Review result as a processing fact
with its derived roster and attribution, every captured-profile role branch,
and the bounded summary of every captured concrete target. Show only the
advertised top-level actions, `adjust_roles` and `stop`.

For `adjust_roles`, preserve the operator's role choices and their order.
`dispatch_target` authorizes one fresh call to a displayed member-compatible
captured target with no cache or automatic successor. `operator_supply_response`
is available only for an unresolved role and requires one complete bounded
response file, exact SHA-256, preparation mode, and a captured downstream pin
supporting the member's complete downstream projection set. `omit_role` is
available only when advertised as composition-safe.

Stop freezes no roster. Do not choose, repair, omit, remap, retry, or answer
for the operator. Do not suggest another catalog, profile, whole-state
replacement, or target outside the captured registry.
