# Operator Guide

Use this guide to prepare, run, and follow a planning review, whether you are
making the decisions yourself or helping the operator gather inputs and read
evidence. The operator answers every decision Chorus presents. For a supporting
coding agent, use the [agent operating instructions](agent-operating-instructions.md).

## Set up the bundle and user configuration

If you are using a release archive, follow the README in your verified archive
and check that release's notes for tested platforms, client/model combinations,
observed outcomes, and gaps. Keep the bundle's `bin/chorus-review` executable
and support files together.

For a source build, follow the [developer staging procedure](developer-guide.md#stage-an-isolated-offline-exercise).
Staging does not install Chorus or activate a route.

If you already have a verified bundle and user configuration, skip to
[checking the route](#check-your-inference-route). For a first setup, copy the
catalog files from `share/chorus-review/config/user-config-seed/` in the bundle
to `chorus-review/` under your OS user configuration directory. For example,
use `$XDG_CONFIG_HOME/chorus-review/` on Linux when `XDG_CONFIG_HOME` is set,
or `$HOME/Library/Application Support/chorus-review/` on OS X. Copy the files
from `share/chorus-review/prompts/user-config-seed/` into its `prompts/`
subdirectory.

Copy `config-template.yaml` to `config.yaml` in that directory and set
`storage_root` to a clean absolute path. Profile, focus, prompt, and target
catalog paths resolve relative to the configuration directory. The prompt
catalog expects its files under `prompts/`. See the
[configuration reference](configuration-reference.md#user-configuration-and-bundle-boundaries).
The ordinary target catalog starts empty.

## Check your inference route

Before a new review, check that the selected profile points to aliases for
your installed clients and that those aliases cover each enabled task. Follow
[Choose a route](inference-clients.md#choose-a-route) to register the client
and define the alias in the same user target catalog on Linux or OS X v27+.
Set up the account or API key with the client and check which credentials its
launch flags allow it to use. Catalog checks do not confirm provider access.

Use [stage batching](configuration-reference.md#stage-concurrency) to fit
parallel calls to your account's request cap or local server capacity. Review
the full target chain, including fallback targets, before starting.

## Choose what to review

Choose a focus for the planning decision and a profile for the depth and
perspectives you want. `design-review` needs a `spec`. `implementation-readiness`
needs a `plan`. Contrasto also requires goals, while Ode requires both goals
and project guidance. Both are optional for Aria.

List only the files you intend to share in your Review Bundle. The installed
`share/chorus-review/examples/review-bundle.yaml` shows the format. Set
`source_base_dir` to a clean absolute directory, replace the example
paths, and supply one `file` or `blob_ref` per source. The Review Bundle does not
set run storage. Chorus does not automatically run the project-guidance example
or the external authoring prompt. See [Presented Review Bundle](configuration-reference.md#presented-review-bundle).

## Use goals from your planning documents

Use a goal mapping when your plan already states goals and non-goals in a
regular format. Chorus extracts them with local patterns rather than asking
a model to infer them. The source checkout's `superpowers-plan` example reads
one `**Goal:**` paragraph and an optional list under `## Non-Goals`. The
[configuration reference](configuration-reference.md#goal-mappings) also
shows a mapping for documents with a `## Goals` list.

### Register the mapping

From the source checkout, copy the definition into your user configuration
directory. These commands assume `XDG_CONFIG_HOME` is set to the parent of
your existing `chorus-review/config.yaml`:

```sh
mkdir -p "$XDG_CONFIG_HOME/chorus-review/goal-mappings"
cp config/examples/goal-mappings/superpowers-plan.yaml \
  "$XDG_CONFIG_HOME/chorus-review/goal-mappings/superpowers-plan.yaml"
```

Add this entry to `goal_adapters` in `config.yaml`. Create the list if it does
not exist:

```yaml
goal_adapters:
  - adapter_id: superpowers-plan
    file: goal-mappings/superpowers-plan.yaml
```

### Select the plan in the Review Bundle

Replace the directory and filename with your plan's location. The matching
`source_ref` values connect the goal mapping to that file:

```yaml
review_bundle_version: 1
source_base_dir: /absolute/path/to/planning-documents
sources:
  - source_ref: plan
    artifact_role: plan
    file: implementation-plan.md
goal_contract:
  type: superpowers-plan
  source_ref: plan
```

## Start a review

This example reviews an implementation plan with Aria. Replace the absolute
paths and check the selected sources and full target chain before authorizing
`sing`. The executable locates its own bundle. Keep `CHORUS` set for later steps.

```sh
CHORUS=/absolute/path/to/bundle/bin/chorus-review
"$CHORUS" sing \
  --profile aria --focus implementation-readiness \
  --review-bundle /absolute/path/to/review-bundle.yaml
```

`sing` captures the chosen configuration and inputs, writes the run and attempt
evidence under configured storage, and may publish `report.md`. External work
can start immediately. The client can use configured credentials, send selected
content to the provider, and incur charges or consume subscription usage. If the
profile permits automatic fallback, Initial Review may launch another captured
target after a classified pre-inference failure. That classification does not
prove no provider was contacted.

If you used a goal mapping, open **Plan support** in the run's report to see
what Chorus extracted. It links the captured definition and the plan-support
record. `listen --format json` lists the evidence paths. If setup fails before
a run is created, correct the configuration or file named in the error. If a
run fails during extraction, read the diagnostic and check the indicated source
lines. The [configuration reference](configuration-reference.md#inspect-results-and-diagnose-failures)
explains the conditions that stop the review. Editing a mapping or source does
not change a captured run. Start a new run to use the revision.

## Follow operator decisions

Replace `RUN` with the absolute `run` path from the start result. These commands
only inspect that run. In the JSON view, `source` is the path and `run` is an ID.

```sh
RUN=/absolute/path/to/run
"$CHORUS" listen --format human "$RUN"
"$CHORUS" listen --format json "$RUN"
```

Read the completed Review result with `listen` or in the report before choosing
Framing input. Review completes when its required roles and minimum responses
are satisfied and every role has a selected response or valid omission. A valid
response with no findings can resolve a role. Completion does not approve the
findings, accept risk, or authorize Framing. A Review-only run reaches its final
outcome. Unresolved roles need an advertised recovery action.

At `awaiting_input`, follow the [brief and schema lookup](agent-operating-instructions.md#present-the-current-decision-and-submit-the-answer)
to read the current decision and offered actions. A supporting agent can prepare
one complete answer with the current `interaction_ref`. The operator decides
what it says and separately authorizes submission.

`cue` writes an accepted answer to the log before advancing. It can immediately
launch clients that use credentials, send captured source to providers, and
incur charges or consume subscription usage. Replace the private answer path.

```sh
"$CHORUS" cue "$RUN" --answer /absolute/path/to/answer.yaml
```

Check the result for the next decision, outcome, failure, or interruption.
Invalid or stale answers leave the decision pending without retaining rejected
bytes. See the [review workflow](review-workflow.md) for the sequence of choices.

## Recover after a failure or interruption

Inspect the diagnostic and run first. A pending decision needs an advertised
answer, not another `sing`. After an interruption, continue only with operator
authorization and the run's original verified bundle. Continuation can write
evidence and launch eligible calls that never started. Clients can use
credentials, send captured source to providers, and incur charges.

```sh
"$CHORUS" sing --run "$RUN"
```

Continuation does not automatically repeat started or uncertain attempts.
Use the recovery actions in the brief rather than editing run evidence. See
[Recovery and evidence](recovery-and-evidence.md#interruption-continuation-and-refusal)
and [Native attempts and overlap](recovery-and-evidence.md#native-attempts-and-overlap).

Active runs depend on their original verified physical bundle. Resolve those
runs before moving, replacing, or upgrading that bundle. Use a new bundle for
new runs. An archive does not restore or re-anchor a run.

## Inspect and protect evidence

`listen` inspects the live run or verifies and reads a selected archive without
launching clients, appending to the log, or refreshing a report.

```sh
"$CHORUS" listen --format json /absolute/path/review.chorus
```

To write a portable copy of the live run, choose a path that does not exist.

```sh
"$CHORUS" archive "$RUN" --output /absolute/path/review.chorus
```

An archive retains exact, unredacted source, model, operator, and evidence bytes.
Restrict access and inspect it before sharing. Archives are for read-only
inspection, not resumption or repair. Chorus refuses when required content is
missing or the archive is malformed rather than reconstructing it.

## Command forms

```text
chorus-review sing --profile ID --focus ID --review-bundle CLEAN_ABSOLUTE [--quiet]
chorus-review sing --run RUN [--quiet]
chorus-review cue RUN --answer FILE [--quiet]
chorus-review listen [--format human|json] RUN-OR-ARCHIVE
chorus-review archive RUN --output FILE.chorus
chorus-review fork SOURCE --storage-root CLEAN_ABSOLUTE
chorus-review verify-bundle [--bundle-root ABSOLUTE]
chorus-review --help
chorus-review --version
```

`--help` and `--version` need neither storage nor a bundle. `verify-bundle`
checks the executable's bundle or a clean absolute `--bundle-root` without
changing it. That option does not redirect other commands. Commands that change
a run keep their compact JSON results on stdout and send diagnostics to stderr.
`fork` currently refuses with `fork_restoration_deferred` without creating a
child, for live or archived input.

Fresh or continued `sing` and `cue` also try to show human-readable progress on
stderr. Use `--quiet` to suppress progress only. It does not change stdout
results, exit behavior, diagnostics, or required messages about recovery or
continuing work. Progress is available on supported terminals. Linux also
supports eligible anonymous stderr pipes, but macOS does not support ordinary
stderr pipes. Redirecting stderr to a regular file, or using an unsupported
destination or one Chorus cannot verify, omits progress without a fallback or
extra warning. Ordinary diagnostics and results remain available. Progress is
best effort and does not wait for a full or closed destination to drain, so
some lines may be missing. Progress and diagnostics share capacity. A progress
line can take space a later diagnostic needs. If the reader stops consuming
stderr, that diagnostic and the command's return can wait. `--quiet` avoids
progress writes but cannot unblock a diagnostic already waiting on a stalled
reader.

`--catalog fixture` is for the [fixed-input developer exercise](developer-guide.md#optionally-run-the-fixture).

## External routes and product limits

Chorus does not install clients or activate routes. Examples do not establish
provider access. Chorus does not implement the brief, share native research
across runs, or restore archives in place. Bundle checks protect against
unintended local changes, not against a malicious operator, client, or local root.
