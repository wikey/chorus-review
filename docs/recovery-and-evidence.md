# Recovery and Evidence

The run log is the source of truth. Chorus reconstructs run state from its
recorded facts for continuation and inspection. Operators make decisions and
direct recovery. Read-only inspection never appends facts or launches calls.

## Run-local custody

Initial storage comes from the user `chorus-review/config.yaml` clean absolute
`storage_root`. The live layout is:

```text
<storage_root>/<run-id>/
  run-log.jsonl
  blobs/sha256/<first-2>/<remaining-62>
  writer.lock
  report.md             # only after a successful report publish
```

A prospective run is staged privately, then promoted atomically without
replacing an existing ID. Selected configuration, exact source bytes, prompts,
requests, accepted answers, attempts, and projections are captured in **run-local**
blobs addressed by SHA-256 plus byte length. Each started provider attempt
retains its own evidence. Run directories and files use private permissions.
Commands that change the run take a writer lock without waiting.

The first `chorus-review.log-entry.v2` entry declares
`chorus-review.layout.run-local.v1`. Each admitted kind has a bounded reduction
effect. A complete encoded entry is at most **65,536 bytes** including its line
terminator. Large briefs/content belong in rooted blobs, not inline event
payloads. Publication stores referenced content before appending the
LF-terminated log entry. A torn/unreadable tail has a first unreadable sequence:
continuation and live `listen` refuse it instead of guessing missing facts. A
report may display the readable prefix with the damage identified.

## Exact capture and answer boundaries

The initial root captures selected configuration and Review Bundle bytes before
calls. Later requests use only those captured inputs and rooted outcomes, even
if original files are deleted. An authorized call records its target, authorization, and request. A
**started** attempt also records its outcome. A never-started call has no
invented attempt result. External inference clients submit through one MCP
tool. Stdout or prose is never an admitted model response. Provider output
must pass the selected generation projection, canonical schema, and semantic
policy. Chorus labels supplied recovery responses as operator-authored with
`generation: not_observed`. They must still pass canonical and semantic validation.

`awaiting_input` presents one immutable interaction with exact facts, brief,
allowed actions, and response schema. `cue RUN --answer FILE` accepts the current
`interaction_ref` only. Invalid bodies, stale/foreign IDs, unadvertised actions,
and incompatible targets leave the original pending interaction intact. Rejected
Cue bytes are **not** appended or retained. A valid Cue records the decision
before launching authorized calls. A recorded native disclosure can also become
stale as risk or eligibility changes. It does not authorize a launch when it
no longer matches. Do not serialize an assistant's guess as an operator decision.

A satisfied Review returns its result directly. Unresolved Review roles and
failed Framing or Options calls still need operator-directed recovery. The brief
lists the available choices, which may include retrying, choosing a compatible
target, supplying a complete response, or stopping. Accepted results cannot be
overwritten, and omitting a role is not a substitute for recovery. A supplied
response is never mislabeled as provider work. Framing input, portfolios,
questions, Options input and choice, and the implementation report remain
separate typed operator interactions. See [workflow](review-workflow.md).

Counsel recovery uses the captured role-local task and response contract,
including that role's own original ballot, selected findings, shared actual
questions and verbatim answers, and priority ceilings. It does not reconstruct
a different task from changed originals or infer an operator answer. Reopening
an accepted portfolio or Options selection uses its admitted meaning rather
than selecting advice again or reassessing the work.

## Completed Review results and captured contracts

A completed Review result remains available through `listen`, the report, and
archive inspection. It records the selected findings, role attribution, and
admitted omissions as processing evidence, not operator approval. Stopping at
Framing input preserves that result and starts no Framing calls.

An interruption while returning the result requires no approval Cue.
Continuation reuses admitted role results and finishes missing publications
rather than repeating settled calls or inventing an operator answer.

A supported run with an already captured pending Review-approval choice keeps
that exact contract. If its brief advertises `approve_review`, answer with the
schema and refs captured in that brief. Continuation does not convert a pending
interaction to the contract used by new runs. This compatibility does not add
an approval choice to a newly created run.

## Interruption, continuation, and refusal

```sh
chorus-review sing --run /absolute/storage/<run-id>
chorus-review listen --format human /absolute/storage/<run-id>
```

`sing --run` reconstructs the run from the admitted log, validates captured
identity, and reads required run-local blobs. It performs authorized work until
it reaches the next operator decision or final outcome. If a decision is already
pending, it returns the same brief and `interaction_ref` without new calls or log
entries. Continuation does not supply the answer.

It does not reread changed initial sources or user catalogs, run a report as a
producer, or repeat completed work. An authorized **never-started** call may
resume with its original assignment and batch. A started or uncertain attempt is **not**
automatically redispatched. Preserve failure evidence and use advertised
operator recovery. A missing required ref or inconsistent captured identity
refuses instead of inventing or repairing its content.

The active physical verified bundle remains bound to the run. Relocation,
replacement, or drift of that root refuses before a later launch. Moving a
complete bundle is for **new** runs, not for re-anchoring an active one.
Continuation does not infer cleanup from cancellation or from the absence of
an active controller.

A command can fail or be interrupted after recording some work. That work
remains in the log. A failure or refusal is not a request to repeat `sing --run`
until it succeeds. Read the diagnostic and inspect the run before choosing how
to continue. A recorded `running` status with no pending interaction does not
establish that an executor is still active or authorize a new operator answer.

## Native attempts and overlap

If an external launch is refused on OS X v27+, read the diagnostic and check
its captured [launch profile](inference-clients.md#launch-profiles). Continuation
keeps the captured target. Start a new run to use catalog changes.

On OS X, Chorus synchronizes the attempt entry before the owner starts the
client. It does not assess the client's full configuration. An exit, deadline,
or controller disconnect can prompt the live owner to sample its process group.
Even a sample showing no live members says nothing about work outside that
group or at the provider, including whether the client started other activity.

To advance across the guard without another decision, Chorus needs configured
MCP wiring that names only its bounded submission server for the attempt. It
also needs a sample of that exact owned group showing no live members, joined
with current live supervision. Chorus counts that join only when private
attempt-directory cleanup succeeds. It also needs an independently accepted
result with readable process evidence. Chorus can
retain an accepted result even if the wiring or scope evidence does not let the
run advance. A joined observation does not establish cleanup for automatic
fallback. Closing an attempt or wave in the log does not stop earlier work.

Read the pending brief and current uncertainty in `listen` before answering.
The brief names the work and discloses possible overlap with earlier local or
provider activity and possible additional provider cost. Use the exact response
schema named by the current brief. There are two different decisions:

- **Assignment recovery.** When offered, choose “Retry … on its current target”
  for the named assignment. In the response, `assignment_actions` carries the
  `retry_same_target` choice inside the `resolve_assignments` answer. The retry
  is fresh work at the captured target, not a replay of the earlier attempt or a
  chance to switch models. Select only the offered assignments. You can supply
  a complete response where offered or stop instead. The retry must match the
  exact captured request and named member and the risk in the current brief.
  It does not authorize fallback. If Chorus asks again for a remaining retry,
  answer the new brief rather than reusing the previous Cue.
- **Next ordinary wave.** When an eligible next wave needs to run despite
  earlier uncertainty, Chorus can offer a separate `proceed` or `stop` choice.
  `proceed` applies to the exact eligible requests, members, and targets in
  that wave under the captured concurrency limit and disclosed risk. It is
  not a retry, retargeting, or implicit fallback. If the risk or eligible work
  changes, the old disclosure does not authorize the changed work. `stop`
  preserves evidence without authorizing those calls. It does not stop work
  outside the owned group or cancel provider requests.

When you continue a run, Chorus reads admitted evidence. It does not assess
past launches against today's client files or restore authority to signal old
processes. If an attempt has no admitted sample, the live writer can record
one from a matching owner receipt. It cannot recover an unrecorded live
supervision join from disk. A missing or mismatched receipt does not turn a
started attempt into a never-started call. Continuation still needs readable
results and process evidence wherever it uses them. Read-only inspection
neither adopts receipts nor checks present cleanup.

## Reports and read-only inspection

`report.md` is a deterministic twelve-section **projection** of logged facts,
not a success verdict or execution input. After `sing` or a valid `cue` reaches
its next decision, outcome, or interruption, Chorus releases the run's writer
lock and attempts to publish the report. Publication reacquires the run's writer
lock and reads the committed log. If publication fails, the committed log stays
intact. For an uninterrupted command, Chorus returns `outcome: failed`,
`failure_code: report_publish_failed`, and `report: null` with the observed
run/log/status locators. During an interruption, it reports the publication
failure as a diagnostic and keeps exit code 130. `listen` never creates or
refreshes the report.

Human/JSON `listen` reads the current live log or verified archive without
appending or dispatch. It distinguishes the recorded last-stage
`stage_finished.outcome` and typed output from `no_build`, `stopped`, partial,
or unavailable evidence. A completed factual implementation-report section does
not establish that external work passed. Live continuation refuses to proceed
when required artifacts are missing. `listen` refuses if evidence it directly
reads is missing. A report can mark unavailable attempt evidence while still publishing a factual partial
view. Readers do not repair missing content or promote a projection into
authority.

Counsel inspection preserves recorded role judgments, items, optional advice,
bundles, and their evidence links. Reports traverse those recorded references
without fresh admission or reconciliation. Live inspection and archive
capture/opening use generic recorded evidence, and whole-run capture does not
depend on report links. Missing or corrupt bytes remain availability or
integrity faults, not a reason to reclassify or reconstruct Counsel.

## Flat v3 archives and fork refusal

```sh
chorus-review archive /absolute/storage/<run-id> \
  --output /absolute/path/review.chorus
chorus-review listen --format json /absolute/path/review.chorus
```

The output must not exist and must end in `.chorus`. The canonical uncompressed
USTAR snapshot contains `manifest.json`, `run-log.jsonl`, optional `report.md`,
then inventoried **run-local** blobs sorted by path. Manifest v3 records the
source log digest and entry count. The archive reader checks USTAR framing,
manifest declarations, member sizes/digests, and log layout/reduction/ref
membership before exposing content. The USTAR path limit is **100 ASCII bytes**.
Other bounds include a 16 MiB manifest, 100,000 payload members, and 64 GiB
aggregate payload. The same admitted snapshot produces the same bytes.
Archive verification is read-only and does **not** guarantee that the captured
run can continue. Live continuation performs additional identity checks.

Archives include exact, unredacted selected source, model, operator, and evidence
bytes. They exclude unrelated files, live locks and credential stores, but may
still contain sensitive material. Restrict permissions and inspect before
sharing. An archive is transport for inspection, not an executable run or a
repair source. The current `fork SOURCE --storage-root CLEAN_ABSOLUTE` command returns
`fork_restoration_deferred` before source read or child creation, for live and
archive inputs. There is no same-ID restore, in-place archive resume or
redaction operation. Native recovery facts and disclosures are evidence in an
archive, not live supervision or permission to dispatch after transport.
