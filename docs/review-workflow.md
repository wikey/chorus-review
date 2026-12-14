# Review Workflow

A run captures its Review Bundle sources and the selected profile, focus,
prompts, and targets. Models propose responses. Chorus checks and records them.
**The operator makes every consequential choice.** This page describes the
Review → Framing → Options sequence.

A normal `sing` or `cue` runs through authorized work to the next operator
decision or final outcome. An accepted answer can therefore produce the next
brief before the command returns. Failures and interruptions can stop it earlier.
See the [operator guide](operator-guide.md#follow-operator-decisions) for commands
and continuation guidance.

## Review and completion

Selected roles review the same captured sources with their own instructions.
Chorus validates submissions against the selected generation projection,
canonical schema, and semantic policy, then normalizes finding identities and
shows grounding evidence. Calls can overlap within the captured Review capacity.

Review completes when every configured role has an admitted response or a valid
omission, all required roles have selected responses, and the selected set meets
the configured minimum. A valid response with zero findings resolves its role.
Finding severity and apparent ease of remediation do not decide completion.

Chorus returns the completed result directly, with the selected findings, role
attribution, and admitted omissions. An operator-supplied response remains
operator-authored, not a provider result or independent review. Completion is a
processing fact. It does not approve findings, accept risk, or record passage
through a planning gate. A Review-only configuration ends here, and a run with
Framing enabled presents the separate input choice below.

An unresolved configured role keeps Review incomplete. Read the current brief's
advertised recovery or adjustment actions. Use only the retries, compatible
targets, supplied responses, omissions, or stop action that it permits. Do not
infer that a failed role can be omitted. Review needs no final approval Cue.

Each Cue names the current `interaction_ref`. Follow the
[brief and schema lookup](agent-operating-instructions.md#present-the-current-decision-and-submit-the-answer)
for the exact references and available actions. A refused answer is not a
decision. One narrow exception to the usual no-write behavior applies when an
exact recovery response bound to the current request contains duplicate JSON
members. Chorus can record `interaction_rejected` without keeping rejected
bytes, changing the pending revision, or launching work.

## Framing input and the component-preserving chorus

After Review completes, Framing (if enabled) presents `framing_input`. Use the
presented normalized input (`use_presented` with its `presented_input_ref`) when
the brief offers it. You can also submit a complete admissible alternate
(`submit_alternate`) or stop. A Review with zero findings offers only the
alternate and stop choices.

Chorus captures exactly the accepted input for later steps rather than inferring
it from a model's earlier answer or a changed file. No Framing calls start before
this answer. Stopping at the input choice preserves the completed Review result.

All packaged profiles follow the same sequence at different member counts.
Members independently ballot on the raw findings. Chorus uses complete ballots
to prepare any questions, which the operator answers before members provide Counsel.

### Read Counsel as independent assessments

Each Counsel role receives all selected findings, captured source context, its
own admitted original ballot, and the shared actual questions and verbatim
operator answers. It receives neither peer ballot bodies nor generated
role-position summaries. Shared question wording remains visible, and qualified,
corrective, or unresolved answers remain as written. Disabled or empty Questions
supply no answer to infer.

Each role covers every selected finding exactly once through assessed items.
An item's resolution basis expresses that role's judgment of what can settle
the remaining implementation choice.

- **Answer-directed** means an actual operator answer settles the direction,
  including retaining an existing design or removing proposed work.
- **Investigation-led** means a concrete implementation fact, established
  contract, or identifiable existing seam can settle it. A proposed inspection
  is not a claim that the inspection occurred.
- **Options-candidate** means materially different compliant approaches remain
  after applying the answers and relevant implementation facts. An answer can
  fix desired behavior while leaving an important implementation choice open.

Resolution basis, build/defer/won't-do disposition, priority, and effort are
separate judgments. None automatically routes work or selects it for Options.
Notes and advice are optional. A role may propose a bundle of at least two of
its own items for joint consideration, with a rationale and preserved boundaries.
Members keep their judgments. A bundle is not an accepted Problem or joint rating.

### Author the selected portfolio

The `framing_portfolio` brief presents recorded questions and answers, all
assessed items, and any advice or bundles with their original evidence links.
Concern-based titles are navigation labels, not supplied meaning or selected
identities. Every item supplies only a partial work scaffold, including
Options-candidate, defer, and won't-do items.

The operator authors and authorizes selected Problems, accounting for findings
across build, defer, and won't-do. You can adopt, split, or combine groupings
through a complete portfolio response or base refinement. Refinement supports
copy and region-replacement forms.
Retained candidate-derived Problems need complete operator purpose, outcome,
boundaries, and disposition rationale, not meaning inferred from a label or
bundle. Chorus records the accepted portfolio in the completed Framing output.

Calls that lack a usable response wait for operator-directed recovery. The
`assignment_recovery` interaction advertises exact unresolved assignments and
compatible targets. An operator may retry, select a compatible target, supply a
complete response that passes validation, or stop. Chorus never silently
replays or replaces accepted or started work. Questions, portfolios, and input
selections each have their own response schema.

## Separate Options input and execution

When enabled, Options begins with `options_input` after Framing completes.
Read the binding notice before authorizing a refinement or submitting complete
input. Account for **every final build Problem exactly once** in one answer.

- **Settle straightforward work now.** If an answer to a Framing question or a
  check of an investigation-led item settles the approach, supply the Problem
  and your complete chosen solution in `chosen_answers`. This binds the solution
  for the handoff. It will not come back for Choice.
- **Leave genuine alternatives open.** Put the Problem in `inputs` with its
  guidance and retained qualifications. Identify what to explore, what
  restricts the solution, and any exclusions that apply to that Problem.

You can mix both kinds of work. An incomplete answer leaves the choice pending.
If the final portfolio has no build Problems, the run ends with `no_build` and
no Implementation Brief. An advertised Stop ends the run without authorizing
Options work. Neither outcome calls a model for Options.

Only open Problems take guidance and exclusions. Change the work explicitly
rather than implying a change through guidance.
When drawing on Counsel, use the exact contribution and local-item references
in the brief (including bundles), not matching wording or finding overlap.
Wholly operator-authored meaning needs no Counsel provenance.

Stored advice is not automatically selected guidance. Omission means neither an
instruction nor rejection and needs no per-item justification. An exclusion
rules out its stated meaning for that Problem without repealing independently
binding sources. The complete submitted work, guidance, qualifications, and
exclusions govern Options and remain beside the chosen solution in the
Implementation Brief. Generation explores only the choices left open.

General Options lets you specify exploration without assigning it to a member.
For Assigned Options, supply enough distinct exploration references **for each
open Problem** to give every member a direction. A general-exploration reference
counts once. Restrictions, Counsel classifications, and bundles do not count.
Chorus refuses insufficient directions rather than reducing the roster.

Only open Problems go to the configured models for option generation and any
cross-scoring. Aria generates candidates without evaluation.
Contrasto and Ode complete generation before members evaluate one another's
candidates for the same Problem. There is no additional synthesis stage.

Scores and ordering help the operator compare candidates, but do not choose a
solution. Missing required generation or evaluation results open recovery before
choice. At `option_choice`, the operator selects a complete generated or
operator-authored solution for each open Problem. Chorus combines those choices
with any answers already bound at Options input.

If you supply solutions for all the work you select to build, Chorus skips
generation, evaluation, and Choice. Both paths publish one Implementation Brief
in final portfolio order, with each solution's origin. This planning handoff
is distinct from `no_build`.

## Factual implementation report and terminal meaning

The brief records accepted decisions for preparing planning documents. It does
not certify a review gate or authorize implementation, installation, activation,
publication, or route changes. The operator decides separately whether to
implement after readiness. Chorus does not perform the work or verify cited
commits.

At `implementation_report`, follow the advertised actions and use the exact
linked brief. A factual report accounts for **each** obligation and original
risk, including missing evidence, work not performed, partial work, and new
risks. Include the terminal disposition, rationale, and accepted risk references.
An accepted report ends the run without a second confirmation, model audit, or
implementation launch. Completion means facts were recorded, not that the work
succeeded. Choose Stop only if offered and supply no report with it.

Review-only and Framing-only configurations can finish successfully on their
last enabled stage, with an explicit completed-stage outcome and output ref.
`no_build`, `stopped`, and infrastructure `failed` are different facts. Reports
and `listen` project those recorded facts even when earlier stages are partial
or original source files have been deleted. A recorded `running` status with no
pending interaction does not supply an operator decision. Check
[continuation and refusal](recovery-and-evidence.md#interruption-continuation-and-refusal)
rather than inventing the next answer.

## Profile summary

| Profile | Review | Framing | Options |
|---|---|---|---|
| Aria | 1 required generalist | component-preserving; 1 member | 1 generator; generated-only; up to 2 candidates |
| Contrasto | 6 roles; minimum 5 | component-preserving; 3 selected | 2 members; cross-scored; up to 2 each |
| Ode | 8 roles; minimum 6 | component-preserving; 5 selected | 3 members; cross-scored; up to 2 each |

Packaged profiles set Review, Framing, and Options call limits to `0`, `0`, and
`9`, respectively, and allow up to 100 immediate questions. Call limits apply to
a finite family within one run, not to a provider's overall capacity. These
settings do not qualify a route.
