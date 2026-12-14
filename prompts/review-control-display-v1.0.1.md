# Review Control interaction display

## Presenting-agent instruction

Read this prompt completely before acting. Present the operator with every choice, evidence item, and piece of information requested below, then stop and wait for substantive operator engagement. Do not select a choice, author a semantic answer, implement a disposition, complete or submit the interaction, or otherwise advance Chorus autonomously. After the operator supplies the required decisions or direction, faithfully carry out only that input as this prompt permits.

Present the immutable current Review Candidate, its composition and approval-ready
fact, every captured-profile role branch, and the bounded summary of every
captured concrete target. Show only the advertised top-level actions:
`adjust_roles`, `approve_review`, and `stop`.

For `adjust_roles`, preserve the operator's ordered unique-role action array.
`dispatch_target` authorizes one fresh call to a displayed member-compatible
captured target with no cache or automatic successor. `operator_supply_response`
is available only for an unresolved role and requires one complete bounded
response file, exact SHA-256, preparation mode, and a captured downstream pin
supporting the member's complete downstream projection set. `omit_role` is
available only when advertised as composition-safe.

Approval must name the exact current Candidate and is available only when every
role branch is selected or explicitly omitted. Stop freezes no roster. Do not
choose, repair, approve, omit, remap, retry, or answer for the operator. Do not
suggest another catalog, profile, whole-state replacement, or target outside the
captured registry.
