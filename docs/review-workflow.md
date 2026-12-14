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
infer that a failed role can be omitted. New runs have no final Review-approval
action.

Every Cue names the current immutable `interaction_ref` and supplies one typed
response in the `chorus-review.cue-response.v2` wrapper. Obtain the exact response
schema, refs, and permitted actions from the pending brief. Do not copy an ID
from another run or invent an approval answer to finish Review. Invalid, stale,
or unadvertised answers append nothing and do not retain rejected content. See
[recovery](recovery-and-evidence.md) for captured-contract compatibility.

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

When enabled, Options begins with a separate `options_input` choice based on
the **completed** Framing output. Follow the captured brief and response schema.
For current runs, the operator authorizes a refinement or supplies complete
Options input. The answer accounts for each final build Problem exactly once:
either leave it open for Options or supply a complete chosen solution. The
binding notice explains what the answer will authorize. An incomplete answer
leaves the choice pending. Stop and no-build are distinct outcomes, and neither
launches Options generation.

Submit each build Problem with its explicit guidance and retained qualifications.
Mark guidance as exploration or restriction, and state scoped exclusions when
needed. Work edits require an explicit decision, not an inference from guidance.
When drawing on Counsel, use the exact contribution and local-item references
in the brief (including bundles), not matching wording or finding overlap.
Wholly operator-authored meaning needs no Counsel provenance.

Stored advice is not automatically selected guidance. Omission means neither an
instruction nor rejection and needs no per-item justification. An exclusion
rules out its stated meaning for that Problem without repealing independently
binding sources. The complete submitted work, guidance, qualifications, and
exclusions govern Options and remain beside the chosen solution in the
Implementation Brief. Generation explores only the choices left open.

General Options can carry explicit operator-authored open exploration without
assigning it to a member. Assigned Options requires enough distinct supplied
exploration references for its fixed members. A general-exploration reference
counts once. Restrictions, Counsel classifications, and bundles do not create
assignment slots. Insufficient references are refused, not filled by inventing
slots, reducing the roster, switching profiles, or bypassing allocation.

Members generate candidate implementations only for open Problems. Counsel
judgments and bundles do not change candidate counts or evaluation policy.
There is no additional synthesis stage. Aria uses generation only, without an
evaluator or evaluation score. Contrasto and Ode finish required generation
before evaluating one another's candidates.

Scores and ordering help the operator compare candidates, but do not choose a
solution. Missing required generation or evaluation results open recovery before
choice. At `option_choice`, the operator selects a complete generated or
operator-authored solution for each open Problem. Chorus combines those choices
with any answers already bound at Options input. If every build Problem already
has a chosen answer, Chorus skips generation, evaluation, and Choice. Both
paths publish one implementation brief v4 in final portfolio order, with each
solution's actual origin. An all-bound handoff is not a no-build outcome.

## Factual implementation report and terminal meaning

The brief records accepted decisions for preparing planning documents. It does
not certify a review gate or authorize implementation, installation, activation,
publication, or route changes. The operator decides separately whether to
implement after readiness. Chorus does not perform the work or verify cited
commits. The final `implementation_report` interaction presents the brief's
obligations and risks. The operator either stops, or
submits `chorus-review.implementation-report-response.v2` with a terminal
disposition and a factual report accounting for **each** obligation and original
risk, including missing evidence, work not performed, partial work and new
risks. The accepted report answer publishes its linked outcome and terminal
response in the same completion. There is no second terminal-confirmation Cue,
model audit, or automatic implementation launch. A report's completion means
facts were recorded, not that implementation succeeded. Stop is report-free.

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
