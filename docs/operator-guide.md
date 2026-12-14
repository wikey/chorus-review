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

If you are starting from source, follow the [developer staging procedure](developer-guide.md#stage-an-isolated-offline-exercise)
to produce a verified, relocatable bundle. Staging does not install Chorus or
activate a route. The offline fixture exercise there is optional developer
verification, not a prerequisite for reviewing your own documents.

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
`share/chorus-review/examples/review-bundle.yaml` shows the shape, not a runnable
fixture. Set `source_base_dir` to a clean absolute directory, replace the example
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

Once you choose your inputs, profile, and focus, use the ordinary `sing`
command. A supporting agent can prepare the Review Bundle and command for you
to check before you authorize the run. This example reviews an implementation
plan with Aria. Replace the bundle and Review Bundle paths. Do not add
`--catalog fixture` for your own documents.

```sh
/absolute/path/to/bundle/bin/chorus-review sing \
  --profile aria --focus implementation-readiness \
  --review-bundle /absolute/path/to/review-bundle.yaml
```

`sing` captures the chosen configuration and inputs, writes the run and attempt
evidence under configured storage, and may publish `report.md`. External work
can start immediately. The client can use configured credentials, send selected
content to the provider, and incur charges or consume subscription usage. If the
profile permits automatic fallback, Initial Review may launch another captured
target after a classified pre-inference failure. That classification does not
prove no provider was contacted. Check the sources and the full target chain
before authorizing the run.

If you used a goal mapping, open **Plan support** in the run's report to see
what Chorus extracted. It links the captured definition and the plan-support
record. `listen --format json` lists the evidence paths. If setup fails before
a run is created, correct the configuration or file named in the error. If a
run fails during extraction, read the diagnostic and check the indicated source
lines. The [configuration reference](configuration-reference.md#inspect-results-and-diagnose-failures)
explains the conditions that stop the review. Editing a mapping or source does
not change a captured run. Start a new run to use the revision.

## Follow operator decisions

Save the absolute run and pending-interaction locators from command results.
Read the completed Review result with `listen` or in the report before choosing
Framing input. Review completes when its required roles and minimum responses
are satisfied and every role has a selected response or valid omission. A valid
response with no findings can resolve a role. Completion does not approve the
findings, accept risk, or authorize Framing. A Review-only run reaches its final
outcome. Unresolved roles need an advertised recovery action.

When Chorus reports `status: awaiting_input`, read the current brief, linked
evidence, advertised actions, and response schema. A supporting agent can
summarize the evidence and prepare the answer file. The operator decides what
the file says and authorizes its submission. Use the run path in
place of `/absolute/storage/<run-id>`:

```sh
RUN='/absolute/storage/<run-id>'
/absolute/path/to/bundle/bin/chorus-review listen --format human "$RUN"
/absolute/path/to/bundle/bin/chorus-review listen --format json "$RUN"
/absolute/path/to/bundle/bin/chorus-review cue "$RUN" --answer /absolute/path/to/answer.yaml
```

`cue` takes the current `interaction_ref` and one complete answer. Invalid or
stale answers leave the interaction pending without retaining the rejected
bytes. Chorus records a valid answer before doing the work it authorizes. Like
`sing`, `cue` continues to the next decision or final outcome unless a failure,
refusal, or interruption stops it sooner. It can launch clients, use
credentials, send captured source, and incur charges or consume subscription
usage before it returns. See the [review workflow](review-workflow.md) for the
sequence of choices.

## Recover after a failure or interruption

Inspect the diagnostic and the run first. Use `sing --run "$RUN"` to continue
after an interruption, not as a routine follow-up to `cue`. If a decision is
already pending, continuation returns the same interaction and brief without
running more calls or appending log entries. It can resume eligible never-started
calls, but it does not automatically repeat a started or uncertain attempt. Use
the recovery actions in the brief rather than editing run evidence. See
[Recovery and evidence](recovery-and-evidence.md#interruption-continuation-and-refusal)
and [Native attempts and overlap](recovery-and-evidence.md#native-attempts-and-overlap).

Active runs depend on their original verified physical bundle. Resolve those
runs before moving, replacing, or upgrading that bundle. Use a new bundle for
new runs. An archive does not restore or re-anchor a run.

## Inspect and protect evidence

Use `listen` to inspect the live run log or a verified archive without launching
clients, appending to the log, or refreshing a report. To keep a portable copy,
archive to a path that does not already exist:

```sh
/absolute/path/to/bundle/bin/chorus-review archive "$RUN" --output /absolute/path/review.chorus
/absolute/path/to/bundle/bin/chorus-review listen --format json /absolute/path/review.chorus
```

An archive retains exact, unredacted source, model, operator, and evidence bytes.
Restrict access and inspect it before sharing. Archives are for read-only
inspection, not resumption or repair. Chorus refuses when required content is
missing or the archive is malformed rather than reconstructing it.

## Command forms

```text
chorus-review sing --profile ID --focus ID --review-bundle CLEAN_ABSOLUTE [--catalog fixture]
chorus-review sing --run RUN
chorus-review cue RUN --answer FILE
chorus-review listen [--format human|json] RUN-OR-ARCHIVE
chorus-review archive RUN --output FILE.chorus
chorus-review fork SOURCE --storage-root CLEAN_ABSOLUTE
chorus-review verify-bundle [--bundle-root ABSOLUTE]
chorus-review --help
chorus-review --version
```

`--help` and `--version` need neither storage nor a bundle. Only `verify-bundle`
accepts an explicit bundle root. Otherwise the physical executable identifies
and verifies its bundle. Commands that change a run emit one compact JSON
result line on stdout and send progress and diagnostics to stderr. `listen`
returns a read-only view. `fork` currently refuses with
`fork_restoration_deferred` without creating a child, for live or archived input.

## External routes and product limits

Chorus Review adds structured planning review to your existing planning workflow using your configured inference clients or routes.

Chorus does not install clients or activate routes. Neither fixtures nor
example registrations qualify a route. Source-build staging is not installation,
and offline fixture results are not evidence of live provider behavior.
Chorus does not implement the brief, share native research
across runs, or restore archives in place. Bundle integrity checks protect
against unintended local changes, not against a malicious operator, client,
or local root.
