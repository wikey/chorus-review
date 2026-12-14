# Architecture

Chorus Review coordinates local processes and immutable evidence while keeping
model generation, admission, deterministic projections, and operator authority
separate. A verified bundle runs the workflow, and the run log records the facts
that authorize continuation.

## Authority from selection to admission

1. **Installed selection.** The executable verifies its bundle while the user
   `chorus-review/config.yaml` selects user-owned catalogs and a storage root
   for the run. The Review Bundle explicitly specifies the inputs for the run.
   For offline testing, `--catalog fixture` uses the bundled fixtures rather
   than a live provider.
2. **Captured root.** `internal/catalog` resolves v4 profile/v2 focus/v2 prompt
   identities, required plan support, and compatible v4 targets. Exact inputs,
   source bytes, physical bundle facts, schema/prompt bytes, and fixture binding
   (when used) are stored under the new run before dispatch. The captured graph
   identity selects the workflow and interaction contracts for that run.
3. **Authorization and request.** `internal/run` schedules only a stage's
   selected family and stores the assignment, selected target, and authorization.
   `internal/request` builds current executor-request v8 with captured prompt,
   source aliases, instructions, response contract, and binding. Changed original
   files and unselected prompts do not become new inputs.
4. **Execution and admission.** `internal/inference` launches a registered
   external client with literal argv or uses the in-process fixture. External
   clients own credentials and provider access. The product MCP server seals at
   most one submitted candidate. Provider content passes generation projection,
   canonical schema/strict decoder, and named semantic validation. A supplied
   operator recovery value has `generation: not_observed`. Process success,
   schema admission, or fixture output alone proves neither quality nor approval.
5. **Operator decisions.** The operator directs recovery, selects Framing and
   Options inputs, answers questions and portfolios, selects solutions,
   and accounts for external work. One current typed Cue names one pending
   interaction. Invalid/stale Cues do not append or retain rejected content.
6. **Log authority.** Only admitted `chorus-review.log-entry.v2` facts and their
   run-local referenced bytes authorize continuation. Reduction is
   content-independent with respect to external files. `report.md`, JSON/human
   `listen`, and archives present or transport those facts. They do not authorize
   new work.

## Durable layout and crash boundaries

`internal/store` stages a prospective private draft and publishes a run under
`<storage_root>/<run-id>/` with `run-log.jsonl`, `blobs/sha256/**`,
`writer.lock`, and optionally `report.md`. Blob identity is checked on
publication. Live blob reads do not rehash every byte, while archive ingress
verifies declared member digests. Referenced content is persisted **before**
its LF-terminated log entry. The v2 log admits a closed set of event kinds with
a 65,536-byte encoded-entry bound. Large facts live behind direct refs. The
initial `run_created` declares the run-local layout. Chorus refuses to execute
if the log ends with an incomplete entry or required content is missing.
Readers do not repair either condition.

Commands that change a run acquire a writer lock without waiting. `listen`
opens the log read-only.
Report rendering after attached command completion reads the logged snapshot
under its own publication lock. A report failure does not roll back earlier
log facts. The report is a twelve-section projection that labels complete,
partial, unavailable, not-run, and not-applicable evidence separately.

## Domain flow

`internal/review` decodes structured Review results. `internal/normalize`
assigns stable finding identities and grounding labels, but does not filter
findings based on quote quality. Once every configured role has a selected
response or valid omission and the required-role and minimum-response conditions
hold, Review publishes a factual completion record referencing its final
candidate. Consumers derive findings, role attribution, omissions, and per-role
downstream targets from that candidate. This record is not operator approval.

The completion record commits at the `review_completion` step's
`artifact_published` event. Closing the step records `stage_finished.outcome` as
the completion signal. Restart uses the ordinary log-derived graph machinery
and reuses admitted role results to finish missing publications.

The shared `reviewAuthorityPinV8` accessor prefers the completion record and
falls back to a supported run's approved record. It supplies downstream authority,
not a second way to select the workflow. The captured graph identity alone
selects the completion or captured approval contract. See the
[developer guide](developer-guide.md#review-completion-and-captured-contracts)
for the implementation boundaries.

`internal/deliberate` and `internal/run` coordinate Framing after the operator
selects its input (`framing_input`). Every profile follows the same sequence
of ballots, questions (if any), Counsel, and a portfolio choice. Aria uses one
Framing member, Contrasto uses three, and Ode uses five.

`internal/run` assembles each Counsel task from the complete selected findings,
captured sources, that role's own admitted original ballot, shared actual
questions and verbatim answers, and captured priority ceilings. Question
generation and operator inspection retain complete ballots, but Counsel tasks
exclude peer ballot bodies and generated role-position records.

`internal/deliberate` admits assessed items with separate resolution-basis,
disposition, priority, and effort judgments, plus optional advice and bundles.
Admission checks representation, references, coverage, membership, and ceilings,
not whether a judgment or cited rationale is true.

Presentations read recorded contributions without a second admission or
reconciliation. They expose partial work scaffolds, not complete selected
Problems. A bundle remains a proposal for joint consideration rather than a
Problem identity.

The operator supplies complete Problem meaning and authorizes the portfolio.
Chorus records it in `framing-output.v2`.

A separate `options_input` answer accounts for each final build Problem after
explicit work edits. Open Problems go into `options-frame.v2` with their
selected guidance, qualifications, and exclusions. A complete answer bound at
Options input carries its own answer reference and does not enter generation.
Original Counsel stays attributable evidence, not an automatic instruction source.

Counsel classifications and bundles do not change allocation in general or
assigned mode, candidate counts, or call families. Cross-scored profiles finish
all required generation before peer evaluation. Aria generates candidates
without evaluator scores. The operator chooses a solution at Choice for each
open Problem. When all Problems have bound answers, there is no Choice.

Both paths publish the same v4 handoff, with final portfolio order, actual
answer origins, and a planning-only authority statement. Report uses the exact
published brief reference.

The current `implementation_report` answer accounts for obligations and risk,
including unperformed work and unavailable evidence. The same accepted answer
publishes the terminal outcome. It is not followed by an inferred terminal Cue.
No-build, Stop, completed last-enabled-stage, and infrastructure failures have
distinct logged outcomes. Readers use admitted `stage_finished.outcome` and
actual output refs, not an inferred terminal status, to distinguish them.

## Concurrency, retries, and target custody

Chorus captures the Review, Framing, and Options limits with the run's
configuration. A limit of `0` lets all calls in a family run in parallel. A
positive limit groups consecutive calls into batches of that size or smaller,
so the run can work within an account's request cap or a local server's capacity.
The controller publishes results in roster or group order, regardless of which
calls finish first. Work still waits for its required inputs (for example,
Options generation and evaluation run as separate families). The limit governs
one stage in one run. A batch boundary does not establish that earlier uncertain
work has stopped or set a provider-wide ceiling.

Only eligible **never-started** calls resume automatically with original
assignments, requests, and batch positions. Started or uncertain attempts retain
failure evidence and require explicit operator recovery. Initial Review can
advance to a next captured target without a Cue only on a classified
pre-inference launch or wiring failure and only when captured fallback tolerance
and cleanup checks allow it. Current v4 profiles require that field explicitly. Installed Contrasto/Ode set `1` (Aria
`0`). An operator configuring backup targets must authorize their potential
effects.
No other failed call is silently retried. The run's original verified physical
bundle is required for continuation. Moving or changing it can prevent later
launches.

On Linux and OS X, external clients receive environment variables from the
process that starts Chorus. Chorus does not list or record those variables in
run evidence. Clients can use those variables, including credentials, and can
transmit captured sources and incur charges or consume subscription usage.
Chorus does not inspect provider usage.
The fixtures and offline gate exercise local behavior. They do not qualify a
route or isolate Chorus from a malicious client or local account.

## Native attempts

Linux uses a child-subreaper owner for external clients. On arm64 OS X,
`internal/run` selects the native owner for MCP stdio or the bundled Pi adapter
using the platform backend and verified bundle target. Both platforms use the
[captured user catalog](inference-clients.md#launch-profiles).
The writer synchronizes the exact attempt entry before the owner starts the
client. The owner supervises the attempt's process group.

For a catalog launch on OS X, Chorus needs four things to continue
without another operator decision:

- The MCP configuration for the attempt lists only Chorus's bounded submission
  server. This does not restrict what else the client can do.
- The owner samples the attempt's process group and sees no live members at
  that moment. Chorus also waits for the owner and its streams to finish
  within the operation deadline.
- Chorus finds no unexpected files or directories in the attempt's working
  directory, removes it, and verifies that it is gone.
- Chorus accepts the response and can read the process evidence.

An accepted result can remain saved even when Chorus cannot continue
automatically. These conditions do not establish cleanup for automatic fallback
or show whether work has started or remains outside the process group or at the
provider.

Reports and archives show admitted observations. During continuation the live
writer can admit a matching receipt, but it cannot recreate live ownership
or a missing supervision join from disk. Saved process identities confer no
signal authority. A named same-target retry and a separate onward-wave choice
cover only the exact requests, members, and disclosed risk. The writer rechecks
that scope before any new launch. Read-only views do not authorize launches.
See [Recovery and evidence](recovery-and-evidence.md#native-attempts-and-overlap).

## Read-only transport and limits

`internal/archive` writes flat v3 canonical USTAR from the log and complete
inventoried run-local blobs: `manifest.json`, `run-log.jsonl`, optional report,
then sorted blobs. The v3 manifest binds log digest and entry count. Ingress
checks tar framing, the 100-byte ASCII path limit, and manifest and member
integrity. It then validates the logged layout, reduction, and reference
membership. An archive is read-only transport and can contain unredacted sensitive source/operator/model
bytes. Verification is not a live execution eligibility test.

`listen` and report are observational and cannot launch a producer or fix
missing content. Reports follow recorded Counsel item, advice, support, and
bundle references without reassessing classifications or reconciling roles.
Live inspection and whole-run archive capture/opening remain generic evidence
readers. Archive capture does not depend on report links.

Current `fork SOURCE --storage-root CLEAN_ABSOLUTE` refuses
with `fork_restoration_deferred` before reading the source or creating a child.
There is no same-ID restore, in-place archive resume, native **cross-run**
research evaluation, or automatic implementation/verification of the brief.
Cross-scored Options *does* use its configured peer-evaluation call family.
